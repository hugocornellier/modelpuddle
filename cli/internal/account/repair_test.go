package account

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// A bench run with repair.json is uploaded as the repair of its server run (repair_of and
// repair_id); the server must answer with that same run, and other uploads carry neither field.
func TestSubmitBenchSendsTheRepairOfTheServerRun(t *testing.T) {
	var mu sync.Mutex
	var got []map[string]string
	answer := "srv1"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/runs" {
			if err := r.ParseMultipartForm(6 << 20); err != nil {
				t.Error(err)
			}
			mu.Lock()
			got = append(got, map[string]string{"repair_of": r.FormValue("repair_of"), "repair_id": r.FormValue("repair_id"), "has_of": boolString(r.MultipartForm.Value["repair_of"] != nil)})
			mu.Unlock()
			w.WriteHeader(http.StatusAccepted)
			io.WriteString(w, `{"run_id":"`+answer+`","status":"queued","attempt":2}`)
			return
		}
		io.WriteString(w, `{"run_id":"`+answer+`","status":"passed","mode":"blind","attempt":2,"repair_state":"graded","first_try":{"status":"failed","hidden_result":{"passed":1,"total":3}}}`)
	}))
	defer s.Close()
	c := &Client{Keychain: &memoryKeychain{tokens: map[string]string{s.URL: "pud_secret"}}, PollInterval: time.Millisecond}
	repaired := benchRun(t, "done", "0")
	if err := WriteRepair(repaired, RepairRecord{RemoteRunID: "srv1", RepairID: "rep1"}); err != nil {
		t.Fatal(err)
	}
	v, err := c.SubmitBench(context.Background(), s.URL, repaired)
	if err != nil || v.Attempt != 2 || v.FirstTry == nil || v.FirstTry.HiddenResult.Passed != 1 || v.RepairState != "graded" {
		t.Fatalf("verdict: %+v %v", v, err)
	}
	if _, err := c.SubmitBench(context.Background(), s.URL, benchRun(t, "done", "0")); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0]["repair_of"] != "srv1" || got[0]["repair_id"] != "rep1" || got[1]["has_of"] != "false" {
		t.Fatalf("fields: %v", got)
	}
	answer = "other"
	if _, err := c.SubmitBench(context.Background(), s.URL, repaired); err == nil || err.Error() != "invalid submission response" {
		t.Fatalf("a reply for another run: %v", err)
	}
	if err := WriteRepair(repaired, RepairRecord{RemoteRunID: "srv1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SubmitBench(context.Background(), s.URL, repaired); err == nil || !strings.Contains(err.Error(), "invalid repair.json") {
		t.Fatalf("a repair.json without its repair id: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("the broken repair.json was uploaded: %d uploads", len(got))
	}
}

func boolString(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// A 409 repair_closed reaches the caller as its own error; other 409s do not match it.
func TestSubmitBenchReportsRepairClosed(t *testing.T) {
	for _, tc := range []struct {
		code   string
		closed bool
	}{{CodeRepairClosed, true}, {CodeDuplicateRun, false}} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusConflict)
			io.WriteString(w, `{"error":{"code":"`+tc.code+`","message":"closed"}}`)
		}))
		c := &Client{Keychain: &memoryKeychain{tokens: map[string]string{s.URL: "pud_secret"}}, PollInterval: time.Millisecond}
		_, err := c.SubmitBench(context.Background(), s.URL, benchRun(t, "done", "0"))
		s.Close()
		if IsRepairClosed(err) != tc.closed || IsDuplicateRun(err) == tc.closed {
			t.Fatalf("%s: %v", tc.code, err)
		}
	}
}

// The verdict says when the result came after the repair round, with attempt 1's grade, and
// when a repair is on offer; a run without a repair round prints neither.
func TestFormatVerdictShowsTheRepairRound(t *testing.T) {
	base := Verdict{Status: "passed", Mode: ModeBlind, HiddenResult: &Counts{Passed: 3, Total: 3}, Permalink: "https://example.test/runs/r"}
	repaired := base
	repaired.Attempt = 2
	repaired.FirstTry = &FirstTry{Status: "failed", HiddenResult: &Counts{Passed: 1, Total: 3}}
	if got := FormatVerdict(repaired); !strings.Contains(got, "After one repair round; first try: FAILED, 1 of 3 tests.") {
		t.Fatalf("repaired verdict:\n%s", got)
	}
	offered := Verdict{Status: "failed", Mode: ModeBlind, Attempt: 1, RepairState: "offered", Repair: &RepairOffer{ID: "p", Report: "secret names"}, PublicResult: &Counts{Passed: 3, Total: 3}, HiddenResult: &Counts{Passed: 1, Total: 3}}
	got := FormatVerdict(offered)
	if !strings.Contains(got, "Repair offered: the bench sends the model the reviewer's report once.") || strings.Contains(got, "secret names") {
		t.Fatalf("offered verdict:\n%s", got)
	}
	if got := FormatVerdict(base); strings.Contains(got, "repair") || strings.Contains(got, "first try") {
		t.Fatalf("plain verdict:\n%s", got)
	}
}
