package account

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func benchRun(t *testing.T, reason string, humanTurns string) string {
	t.Helper()
	dir, trace, _ := testRun(t)
	trace = bytes.Replace(trace, []byte(`"model_identity"`), []byte(`"bench":true,"seed":1,"model_identity"`), 1)
	trace = bytes.Replace(trace, []byte(`"reason":"done"`), []byte(`"reason":"`+reason+`"`), 1)
	trace = bytes.Replace(trace, []byte(`"human_turns":1`), []byte(`"human_turns":`+humanTurns+`,"harness_turns":2`), 1)
	if err := os.WriteFile(filepath.Join(dir, "trace.jsonl"), trace, 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSubmitBenchSendsBenchFieldAndBlindMode(t *testing.T) {
	var mu sync.Mutex
	var fields []map[string]string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/runs" {
			if err := r.ParseMultipartForm(6 << 20); err != nil {
				t.Error(err)
			}
			mu.Lock()
			fields = append(fields, map[string]string{"mode": r.FormValue("mode"), "bench": r.FormValue("bench")})
			mu.Unlock()
			w.WriteHeader(http.StatusAccepted)
			io.WriteString(w, `{"run_id":"r1","status":"queued"}`)
			return
		}
		io.WriteString(w, `{"run_id":"r1","status":"failed","mode":"blind","hidden_result":{"passed":1,"total":4}}`)
	}))
	defer s.Close()
	k := &memoryKeychain{tokens: map[string]string{s.URL: "pud_secret"}}
	c := &Client{Keychain: k, PollInterval: time.Millisecond}
	for _, reason := range []string{"done", "cap_hit", "timeout"} {
		v, err := c.SubmitBench(context.Background(), s.URL, benchRun(t, reason, "0"))
		if err != nil || v.Status != "failed" || v.Score.HumanTurns != 0 {
			t.Fatalf("%s: %+v %v", reason, v, err)
		}
	}
	if len(fields) != 3 || fields[0]["mode"] != "blind" || fields[0]["bench"] != "1" {
		t.Fatalf("fields: %v", fields)
	}
	for _, tc := range []struct{ dir, want string }{
		{benchRun(t, "error", "0"), "rerun it"},
		{benchRun(t, "abandoned", "0"), "rerun it"},
		{benchRun(t, "done", "1"), "human turns"},
	} {
		if _, err := c.SubmitBench(context.Background(), s.URL, tc.dir); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("want %q, got %v", tc.want, err)
		}
	}
	plain, _, _ := testRun(t)
	if _, err := c.SubmitBench(context.Background(), s.URL, plain); err == nil || !strings.Contains(err.Error(), "not a benchmark run") {
		t.Fatalf("plain run as bench: %v", err)
	}
	if _, err := c.Submit(context.Background(), s.URL, benchRun(t, "done", "0"), ModeBlind); err == nil || !strings.Contains(err.Error(), "puddle submit --bench") {
		t.Fatalf("bench run through the normal path: %v", err)
	}
	if len(fields) != 3 {
		t.Fatalf("refused runs were uploaded: %d", len(fields))
	}
}

// The server's 409 duplicate_run and 429 bench_queue_full answers reach the caller as errors
// the sweep and puddle submit --bench can tell apart; other refusals match neither.
func TestSubmitBenchReportsDuplicateAndQueueFull(t *testing.T) {
	for _, tc := range []struct {
		status          int
		code            string
		duplicate, full bool
	}{
		{http.StatusConflict, CodeDuplicateRun, true, false},
		{http.StatusTooManyRequests, CodeBenchQueueFull, false, true},
		{http.StatusBadRequest, "invalid_bench_run", false, false},
		{http.StatusTooManyRequests, "rate_limited", false, false},
	} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			io.WriteString(w, `{"error":{"code":"`+tc.code+`","message":"refused for pud_secret"}}`)
		}))
		c := &Client{Keychain: &memoryKeychain{tokens: map[string]string{s.URL: "pud_secret"}}, PollInterval: time.Millisecond}
		_, err := c.SubmitBench(context.Background(), s.URL, benchRun(t, "done", "0"))
		s.Close()
		want := "server rejected request (" + tc.code + "): refused for [redacted]"
		if err == nil || err.Error() != want || IsDuplicateRun(err) != tc.duplicate || IsBenchQueueFull(err) != tc.full {
			t.Fatalf("%d %s: %v (duplicate %v, full %v)", tc.status, tc.code, err, IsDuplicateRun(err), IsBenchQueueFull(err))
		}
	}
}

// A bench upload with an empty patch is failed by the server at upload (HTTP 202 with status
// failed, then error no_patch from GET); a freestyle upload answered that way is still refused.
func TestSubmitBenchAcceptsNoPatchFailedAtUpload(t *testing.T) {
	gets := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/runs" {
			w.WriteHeader(http.StatusAccepted)
			io.WriteString(w, `{"run_id":"r1","status":"failed","mode":"blind","permalink":"http://x/r/r1","track":"benchmark"}`)
			return
		}
		gets++
		io.WriteString(w, `{"run_id":"r1","status":"failed","mode":"blind","track":"benchmark","end_reason":"done","error":{"code":"no_patch"}}`)
	}))
	defer s.Close()
	c := &Client{Keychain: &memoryKeychain{tokens: map[string]string{s.URL: "pud_secret"}}, PollInterval: time.Millisecond}
	v, err := c.SubmitBench(context.Background(), s.URL, benchRun(t, "done", "0"))
	if err != nil || v.Status != "failed" || v.Error == nil || v.Error.Code != "no_patch" || gets != 1 {
		t.Fatalf("%+v %v (gets %d)", v, err, gets)
	}
	plain, _, _ := testRun(t)
	if _, err := c.Submit(context.Background(), s.URL, plain, ModeBlind); err == nil || err.Error() != "invalid submission response" {
		t.Fatalf("freestyle upload answered failed: %v", err)
	}
}
