package trace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const benchRepair = `{"event":"repair.start","remote_run_id":"r1","repair_id":"p1"}`

// Append reopens a finished trace after its run.end for the repair round, and refuses a
// trace that did not end.
func TestAppendReopensAFinishedTraceForTheRepairRound(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "trace.jsonl")
	w, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"run.start", "run.end"} {
		if err := w.Event(kind, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Event("repair.start", nil); err != ErrOutOfOrder {
		t.Fatalf("the closed writer takes no more events: %v", err)
	}
	w.Close()
	a, err := Append(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"repair.start", "harness.msg", "run.end"} {
		if err := a.Event(kind, map[string]any{"kind": "repair"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.Event("llm.request", nil); err != ErrOutOfOrder {
		t.Fatalf("event after the final run.end: %v", err)
	}
	a.Close()
	b, _ := os.ReadFile(path)
	var kinds []string
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var e struct{ Event string }
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		kinds = append(kinds, e.Event)
	}
	if got := strings.Join(kinds, ","); got != "schema,run.start,run.end,repair.start,harness.msg,run.end" {
		t.Fatalf("events: %s", got)
	}
	for _, body := range []string{benchTrace(benchSchema, benchStart, benchPreset), benchTrace(benchSchema, benchStart, benchEnd("done")) + `{"event":"run.end"`} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Append(path); err == nil || !strings.Contains(err.Error(), "does not end with run.end") {
			t.Fatalf("Append on an unfinished trace: %v", err)
		}
	}
	if _, err := Append(filepath.Join(dir, "missing.jsonl")); err == nil {
		t.Fatal("Append on a missing trace")
	}
}

// The bench order rules allow attempt 1's run.end inside the trace once, directly followed
// by repair.start, as the server does.
func TestBenchSubmissionAllowsOneRepairRound(t *testing.T) {
	for _, tc := range []struct {
		name, trace, wantErr string
	}{
		{"repair round", benchTrace(benchSchema, benchStart, benchPreset, benchReply, benchEnd("done"), benchRepair, `{"event":"harness.msg","kind":"repair","text":"fix"}`, benchReply, benchEnd("done")), ""},
		{"repair round that timed out", benchTrace(benchSchema, benchStart, benchPreset, benchReply, benchEnd("done"), benchRepair, benchReply, benchEnd("timeout")), ""},
		{"two repair rounds", benchTrace(benchSchema, benchStart, benchPreset, benchReply, benchEnd("done"), benchRepair, benchReply, benchEnd("done"), benchRepair, benchReply, benchEnd("done")), "run.end inside the run"},
		{"run.end without repair.start", benchTrace(benchSchema, benchStart, benchPreset, benchReply, benchEnd("done"), benchReply, benchEnd("done")), "run.end inside the run"},
		{"repair.start without run.end", benchTrace(benchSchema, benchStart, benchPreset, benchReply, benchRepair, benchReply, benchEnd("done")), "repair.start inside the run"},
		{"repair.start after the final run.end", benchTrace(benchSchema, benchStart, benchPreset, benchReply, benchEnd("done"), benchRepair), "schema, run.start"},
		{"run.end then event then repair.start", benchTrace(benchSchema, benchStart, benchPreset, benchReply, benchEnd("done"), benchReply, benchRepair, benchReply, benchEnd("done")), "run.end inside the run"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckBenchSubmission(writeTrace(t, tc.trace))
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("CheckBenchSubmission() = %v, want %q", err, tc.wantErr)
			}
		})
	}
}
