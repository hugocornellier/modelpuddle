package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"example.com/gateway/src/clock"
)

const testConfig = `{"rules": [
	{"name": "search", "methods": ["GET"], "prefix": "/v1/search", "rate": "60/min", "burst": 5},
	{"name": "export", "methods": ["POST"], "prefix": "/v1/export", "rate": "10/min", "burst": 4, "cost": 2}
]}`

var start = time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)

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

// search sends GET /v1/search for key and reports whether it was let
// through and, if not, its Retry-After.
func (r *rig) search(key string) (bool, string) {
	r.t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/v1/search?q=lamps", nil)
	req.Header.Set("X-API-Key", key)
	w := httptest.NewRecorder()
	r.gw.ServeHTTP(w, req)
	switch w.Code {
	case http.StatusOK:
		return true, ""
	case http.StatusTooManyRequests:
		return false, w.Header().Get("Retry-After")
	}
	r.t.Fatalf("status %d: %s", w.Code, w.Body)
	return false, ""
}

func (r *rig) drain(key string) {
	r.t.Helper()
	for i := 0; i < 5; i++ {
		if ok, _ := r.search(key); !ok {
			r.t.Fatalf("search %d of the burst was refused", i+1)
		}
	}
	if ok, _ := r.search(key); ok {
		r.t.Fatal("a sixth search was let through")
	}
}

func TestBurstThenThrottle(t *testing.T) {
	r := setup(t)
	r.drain("alice")
	req := httptest.NewRequest(http.MethodGet, "/v1/search", nil)
	req.Header.Set("X-API-Key", "alice")
	w := httptest.NewRecorder()
	r.gw.ServeHTTP(w, req)
	var body struct {
		Error      string `json:"error"`
		Rule       string `json:"rule"`
		RetryAfter int    `json:"retry_after"`
	}
	if w.Code != http.StatusTooManyRequests || json.Unmarshal(w.Body.Bytes(), &body) != nil {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if body.Error != "rate_limited" || body.Rule != "search" || body.RetryAfter != 1 || w.Header().Get("Retry-After") != "1" {
		t.Fatalf("429 = %+v, Retry-After %q", body, w.Header().Get("Retry-After"))
	}
	if ok, _ := r.search("bob"); !ok {
		t.Fatal("another key was refused")
	}
}

func TestRetryingClientGetsBackIn(t *testing.T) {
	r := setup(t)
	r.drain("alice")
	var got []time.Duration
	for d := 250 * time.Millisecond; d < 10*time.Second; d += 500 * time.Millisecond {
		r.at(d)
		if ok, _ := r.search("alice"); ok {
			got = append(got, d)
		}
	}
	// One token back each second, taken by the first retry after it.
	want := []time.Duration{1250, 2250, 3250, 4250, 5250, 6250, 7250, 8250, 9250}
	if len(got) != len(want) {
		t.Fatalf("let through at %v; want once a second", got)
	}
	for i := range want {
		if got[i] != want[i]*time.Millisecond {
			t.Fatalf("let through at %v; want once a second", got)
		}
	}
}

func TestRetryAfterUnderOneSecond(t *testing.T) {
	r := setup(t)
	r.drain("alice")
	r.at(200 * time.Millisecond)
	if ok, after := r.search("alice"); ok || after != "1" {
		t.Fatalf("search 0.2s after the burst = %v, Retry-After %q; want refused, 1", ok, after)
	}
}

func TestIdleClientRefillsToBurst(t *testing.T) {
	r := setup(t)
	r.drain("alice")
	r.at(time.Hour)
	r.drain("alice")
}
