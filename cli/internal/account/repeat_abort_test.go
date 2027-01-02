package account

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A run that ended repeat_abort is uploaded like any finished run; error and abandoned are not.
func TestSubmitBenchSendsARepeatAbortedRun(t *testing.T) {
	var uploads atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/runs" {
			uploads.Add(1)
			w.WriteHeader(http.StatusAccepted)
			io.WriteString(w, `{"run_id":"r1","status":"queued"}`)
			return
		}
		io.WriteString(w, `{"run_id":"r1","status":"failed","mode":"blind","hidden_result":{"passed":4,"total":4}}`)
	}))
	defer s.Close()
	c := &Client{Keychain: &memoryKeychain{tokens: map[string]string{s.URL: "pud_secret"}}, PollInterval: time.Millisecond}
	v, err := c.SubmitBench(context.Background(), s.URL, benchRun(t, "repeat_abort", "0"))
	if err != nil || v.Status != "failed" || uploads.Load() != 1 {
		t.Fatalf("repeat_abort: %+v %v, %d uploads", v, err, uploads.Load())
	}
	for _, reason := range []string{"error", "abandoned"} {
		if _, err := c.SubmitBench(context.Background(), s.URL, benchRun(t, reason, "0")); err == nil || !strings.Contains(err.Error(), "rerun it") {
			t.Fatalf("%s: %v", reason, err)
		}
	}
	if uploads.Load() != 1 {
		t.Fatalf("%d uploads, want 1", uploads.Load())
	}
}
