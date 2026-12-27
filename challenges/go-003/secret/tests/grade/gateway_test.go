package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"example.com/gateway/src/clock"
)

const testConfig = `{"rules": [
	{"name": "search", "methods": ["GET"], "prefix": "/v1/search", "rate": "60/min", "burst": 5},
	{"name": "export", "methods": ["POST"], "prefix": "/v1/export", "rate": "10/min", "burst": 4, "cost": 2}
]}`

var start = time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)

const ms = time.Millisecond

type rig struct {
	t   *testing.T
	gw  *Gateway
	clk *clock.Fake
}

func setup(t *testing.T) *rig {
	t.Helper()
	cfg, err := ParseConfig([]byte(testConfig))
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewFake(start)
	up := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	gw, err := New(Options{Config: cfg, Upstream: up, Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	return &rig{t, gw, clk}
}

// at moves the clock to d after the start of the test.
func (r *rig) at(d time.Duration) { r.clk.Set(start.Add(d)) }

// send makes one request for key. It returns whether it was let through
// and, for a 429, the Retry-After in seconds, which must agree with the
// body's retry_after.
func (r *rig) send(method, path, key string) (bool, int) {
	r.t.Helper()
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set("X-API-Key", key)
	w := httptest.NewRecorder()
	r.gw.ServeHTTP(w, req)
	switch w.Code {
	case http.StatusOK:
		return true, 0
	case http.StatusTooManyRequests:
	default:
		r.t.Fatalf("%s %s: status %d: %s", method, path, w.Code, w.Body)
	}
	header := w.Header().Get("Retry-After")
	secs, err := strconv.Atoi(header)
	var body struct {
		RetryAfter int `json:"retry_after"`
	}
	if err != nil || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.RetryAfter != secs {
		r.t.Fatalf("%s %s: 429 with Retry-After %q and body %s", method, path, header, w.Body)
	}
	return false, secs
}

func (r *rig) search(key string) (bool, int) { r.t.Helper(); return r.send("GET", "/v1/search", key) }
func (r *rig) export(key string) (bool, int) { r.t.Helper(); return r.send("POST", "/v1/export", key) }

// allow expects n requests in a row to be let through and the next one
// refused, and returns the refused one's Retry-After.
func (r *rig) allow(n int, send func(string) (bool, int), key string) int {
	r.t.Helper()
	for i := 0; i < n; i++ {
		if ok, _ := send(key); !ok {
			r.t.Fatalf("request %d of %d was refused", i+1, n)
		}
	}
	ok, after := send(key)
	if ok {
		r.t.Fatalf("request %d was let through; want only %d", n+1, n)
	}
	return after
}

// expect checks one search at d.
func (r *rig) expect(d time.Duration, wantOK bool, wantAfter int) {
	r.t.Helper()
	r.at(d)
	ok, after := r.search("alice")
	if ok != wantOK || (!ok && after != wantAfter) {
		r.t.Fatalf("search at %v = %v (Retry-After %d); want %v (Retry-After %d)", d, ok, after, wantOK, wantAfter)
	}
}

func (r *rig) expectExport(d time.Duration, wantOK bool, wantAfter int) {
	r.t.Helper()
	r.at(d)
	ok, after := r.export("alice")
	if ok != wantOK || (!ok && after != wantAfter) {
		r.t.Fatalf("export at %v = %v (Retry-After %d); want %v (Retry-After %d)", d, ok, after, wantOK, wantAfter)
	}
}

func TestRetryEvery700ms(t *testing.T) {
	r := setup(t)
	r.allow(5, r.search, "alice")
	// Tokens come back at whole seconds; each is taken by the first retry
	// after it. Retries never land on a whole second.
	got, want := 0, 0
	for d := 750 * ms; d < 21*time.Second; d += 700 * ms {
		r.at(d)
		ok, _ := r.search("alice")
		earned := int(d / time.Second)
		if ok != (earned > want) {
			t.Fatalf("retry at %v let through = %v after %d of %d tokens; want one a second", d, ok, got, earned)
		}
		if ok {
			got++
			want++
		}
	}
	if got != 20 {
		t.Fatalf("let through %d times in 20s; want 20", got)
	}
}

func TestRefusedRequestsDoNotDelay(t *testing.T) {
	r := setup(t)
	r.allow(5, r.search, "alice")
	r.expect(300*ms, false, 1)
	r.expect(600*ms, false, 1)
	r.expect(900*ms, false, 1)
	r.expect(1100*ms, true, 0)
	r.expect(1200*ms, false, 1)
	r.expect(1900*ms, false, 1)
	r.expect(2050*ms, true, 0)
}

func TestSweepDoesNotDelay(t *testing.T) {
	r := setup(t)
	r.allow(5, r.search, "alice")
	for _, d := range []time.Duration{200 * ms, 400 * ms, 800 * ms} {
		r.at(d)
		r.gw.Sweep()
	}
	r.expect(900*ms, false, 1)
	r.expect(1100*ms, true, 0)
	r.at(1900 * ms)
	r.gw.Sweep()
	r.expect(1950*ms, false, 1)
	r.expect(2050*ms, true, 0)
	// An idle client whose bucket the sweep dropped still gets just its burst.
	r.at(time.Hour)
	r.gw.Sweep()
	r.at(time.Hour + 500*ms)
	if after := r.allow(5, r.search, "alice"); after != 1 {
		t.Fatalf("Retry-After %d after the burst; want 1", after)
	}
	// A bucket one token short of full is kept, and earns that token only.
	r.at(2 * time.Hour)
	if ok, _ := r.search("bob"); !ok {
		t.Fatal("first search for bob refused")
	}
	r.at(2*time.Hour + 100*ms)
	r.gw.Sweep()
	r.allow(4, r.search, "bob")
}

func TestPartialRefill(t *testing.T) {
	r := setup(t)
	r.allow(5, r.search, "alice")
	r.at(2500 * ms)
	if after := r.allow(2, r.search, "alice"); after != 1 {
		t.Fatalf("Retry-After %d; want 1", after)
	}
	r.expect(3100*ms, true, 0)
	r.expect(3200*ms, false, 1)
	r.expect(4050*ms, true, 0)
}

func TestFullBucketEarnsNothing(t *testing.T) {
	r := setup(t)
	if ok, _ := r.search("alice"); !ok {
		t.Fatal("first search refused")
	}
	// Full again from 1s on; the 2.7s after that earn nothing.
	r.at(3700 * ms)
	r.allow(5, r.search, "alice")
	r.expect(4500*ms, false, 1)
	r.expect(4800*ms, true, 0)

	r.at(time.Minute + 300*ms)
	r.allow(5, r.search, "alice")
	r.expect(time.Minute+1100*ms, false, 1)
	r.expect(time.Minute+1400*ms, true, 0)

	// The same for a rule with a slower rate: one export at 61.4s, full
	// again from 73.4s, emptied at 76.4s.
	if ok, _ := r.export("alice"); !ok {
		t.Fatal("first export refused")
	}
	r.at(time.Minute + 16400*ms)
	r.allow(2, r.export, "alice")
	r.expectExport(time.Minute+21400*ms, false, 7)
	r.expectExport(time.Minute+28900*ms, true, 0)
}

func TestTokensStopAtBurst(t *testing.T) {
	r := setup(t)
	r.allow(5, r.search, "alice")
	// Not a whole number of seconds: the 0.3s past the last token, spent
	// full, earns nothing either.
	r.at(time.Hour + 300*ms)
	if after := r.allow(5, r.search, "alice"); after != 1 {
		t.Fatalf("Retry-After %d; want 1", after)
	}
	r.expect(time.Hour+1100*ms, false, 1)
	r.expect(time.Hour+1400*ms, true, 0)
	r.allow(2, r.export, "alice")
	r.at(2*time.Hour + 4500*ms)
	if after := r.allow(2, r.export, "alice"); after != 12 {
		t.Fatalf("export Retry-After %d; want 12", after)
	}
}

func TestRetryAfterRoundsUp(t *testing.T) {
	r := setup(t)
	r.allow(5, r.search, "alice")
	r.expect(200*ms, false, 1)
	r.expect(999*ms, false, 1)

	// Exports cost 2 of 4 tokens and earn one back every 6s.
	r = setup(t)
	r.allow(2, r.export, "alice")
	r.expectExport(1*time.Second, false, 11)
	r.expectExport(3500*ms, false, 9)
	r.expectExport(5900*ms, false, 7)
	r.expectExport(6100*ms, false, 6)
	r.expectExport(9900*ms, false, 3)
	r.expectExport(10*time.Second, false, 2)
	r.expectExport(11950*ms, false, 1)
	r.expectExport(12*time.Second, true, 0)
}

func TestRetryAfterIsWhenAllowed(t *testing.T) {
	r := setup(t)
	r.allow(2, r.export, "alice")
	at := 3500 * ms
	r.expectExport(at, false, 9)
	r.expectExport(at+8*time.Second, false, 1)
	r.expectExport(at+9*time.Second, true, 0)

	at = 15 * time.Second
	r.at(at)
	_, after := r.export("alice")
	if after != 9 {
		t.Fatalf("export Retry-After %d at %v; want 9", after, at)
	}
	r.expectExport(at+time.Duration(after)*time.Second, true, 0)
}

func TestClientsAndRulesSeparate(t *testing.T) {
	r := setup(t)
	r.allow(5, r.search, "alice")
	r.allow(5, r.search, "bob")
	r.allow(2, r.export, "alice")
	r.at(1500 * ms)
	r.allow(1, r.search, "alice")
	r.allow(1, r.search, "bob")
	r.allow(2, r.export, "carol")
	r.expectExport(1500*ms, false, 11)
}
