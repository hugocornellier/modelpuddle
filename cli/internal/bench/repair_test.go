package bench

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"modelpuddle.com/puddle/internal/account"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/trace"
)

const (
	repairReport = "A reviewer ran more tests on your work. These failed:\n- dates: formats the date (expected 1, got 2)\nFix the code so they pass. You cannot see these tests."
	// revertCall undoes fixCall, so the public tests fail again.
	revertCall = `{"role":"assistant","tool_calls":[{"function":{"name":"edit_file","arguments":{"path":"src/useProfile.ts","old_text":"[userId]","new_text":"[options]"}}}]}`
)

// offerGrade is a server that grades attempt 1 as failed on hidden tests and offers a repair.
// It checks that attempt 1 is a complete, uploadable trace when it is graded.
func offerGrade(t *testing.T, calls *atomic.Int32, wait time.Duration) Grade {
	return func(ctx context.Context, runDir string) (account.Verdict, error) {
		calls.Add(1)
		if err := trace.CheckBenchSubmission(runDir); err != nil {
			t.Errorf("attempt 1 is not uploadable: %v", err)
		}
		if _, ok, _ := account.ReadRepair(runDir); ok {
			t.Error("attempt 1 carries repair.json")
		}
		if _, ok := ctx.Deadline(); !ok {
			t.Error("the grade wait has no deadline")
		}
		time.Sleep(wait)
		return account.Verdict{RunID: "srvrun", Status: "failed", PublicResult: &account.Counts{Passed: 3, Total: 3}, HiddenResult: &account.Counts{Passed: 1, Total: 3}, Repair: &account.RepairOffer{ID: "rep1", Report: repairReport}}, nil
	}
}

func harnessKinds(evs []map[string]any) string {
	var kinds []string
	for _, e := range evs {
		if e["event"] == "harness.msg" {
			kinds = append(kinds, e["kind"].(string))
		}
	}
	return strings.Join(kinds, ",")
}

// A run whose attempt 1 passes its public tests but fails hidden ones gets one repair round
// in the same conversation: the server's report as a harness message, then attempt 2 ends
// the same trace, which is marked for upload as the repair of the server run.
func TestRepairRoundRunsInTheSameConversation(t *testing.T) {
	f := newFakeOllama(t, func(i int) string {
		return []string{readCall, fixCall, testCall, stopReply, testCall, stopReply}[min(i, 6)-1]
	})
	var calls atomic.Int32
	began := time.Now()
	line, err := RunOneGraded(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 3}, minimal(t), nil, offerGrade(t, &calls, time.Second))
	elapsed := time.Since(began)
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 || line.Repair != "done" || line.Submitted || line.Reason != "done" || !line.Solved || line.RepairNudges != 0 || line.Nudges != 0 {
		t.Fatalf("line: %+v", line)
	}
	ft := line.FirstTry
	if ft == nil || ft.Status != "failed" || ft.RemoteRunID != "srvrun" || ft.HiddenPassed != 1 || ft.HiddenTotal != 3 || ft.Reason != "done" || ft.Passed != 3 || ft.TotalTokens != 48 {
		t.Fatalf("first try: %+v", ft)
	}
	if line.TotalTokens != 48+2*12 || line.TotalTokens <= ft.TotalTokens {
		t.Fatalf("the totals count both attempts: %d (attempt 1 %d)", line.TotalTokens, ft.TotalTokens)
	}
	if line.WallMS > elapsed.Milliseconds()-900 {
		t.Fatalf("wall_ms %d counts the grade wait (elapsed %v)", line.WallMS, elapsed)
	}
	evs := events(t, line.RunDir)
	if count(evs, "run.end") != 2 || count(evs, "repair.start") != 1 || count(evs, "run.start") != 1 {
		t.Fatalf("events: %d run.end, %d repair.start", count(evs, "run.end"), count(evs, "repair.start"))
	}
	if got := harnessKinds(evs); got != "preset,repair" {
		t.Fatalf("harness messages: %s", got)
	}
	var rs, report, last map[string]any
	for i, e := range evs {
		if e["event"] == "repair.start" {
			rs = e
			if evs[i-1]["event"] != "run.end" || evs[i-1]["reason"] != "done" {
				t.Fatalf("repair.start follows %v", evs[i-1])
			}
		}
		if e["event"] == "harness.msg" && e["kind"] == "repair" {
			report = e
		}
	}
	last = evs[len(evs)-1]
	sum := sha256.Sum256([]byte(repairReport))
	if rs["remote_run_id"] != "srvrun" || rs["repair_id"] != "rep1" || rs["report_sha256"] != hex.EncodeToString(sum[:]) || rs["wall_seconds"] != float64(450) {
		t.Fatalf("repair.start: %v", rs)
	}
	if report["text"] != repairReport {
		t.Fatalf("repair message: %v", report)
	}
	if last["event"] != "run.end" || last["reason"] != "done" || last["attempt"] != float64(2) || last["repair_nudges"] != float64(0) {
		t.Fatalf("final run.end: %v", last)
	}
	if totals := last["totals"].(map[string]any); totals["total_tokens"] != float64(line.TotalTokens) || totals["harness_turns"] != float64(2) {
		t.Fatalf("final totals: %v", totals)
	}
	// The repair request carries the whole conversation: the preset, then the report.
	if len(f.messages) != 6 || len(f.messages[4]) != 2 || f.messages[4][0] != minimal(t).Text || f.messages[4][1] != repairReport {
		t.Fatalf("repair request messages: %q", f.messages)
	}
	rec, ok, err := account.ReadRepair(line.RunDir)
	if err != nil || !ok || rec.RemoteRunID != "srvrun" || rec.RepairID != "rep1" {
		t.Fatalf("repair.json: %+v %v %v", rec, ok, err)
	}
	if err := trace.CheckBenchSubmission(line.RunDir); err != nil {
		t.Fatalf("attempt 2 is not uploadable: %v", err)
	}
}

// The repair round has its own nudges, at most three, while the public tests fail.
func TestRepairRoundNudgesAtMostThreeTimes(t *testing.T) {
	f := newFakeOllama(t, func(i int) string {
		if i <= 7 {
			return []string{readCall, fixCall, testCall, stopReply, revertCall, testCall, stopReply}[i-1]
		}
		return stopReply
	})
	var calls atomic.Int32
	line, err := RunOneGraded(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 3}, minimal(t), nil, offerGrade(t, &calls, 0))
	if err != nil {
		t.Fatal(err)
	}
	if line.Repair != "done" || line.Reason != "done" || line.Solved || line.RepairNudges != 3 || line.Nudges != 3 || line.Passed >= line.Total {
		t.Fatalf("line: %+v", line)
	}
	evs := events(t, line.RunDir)
	if got := harnessKinds(evs); got != "preset,repair,nudge,nudge,nudge" {
		t.Fatalf("harness messages: %s", got)
	}
	if last := evs[len(evs)-1]; last["nudges"] != float64(3) || last["repair_nudges"] != float64(3) {
		t.Fatalf("final run.end: %v", last)
	}
	if err := trace.CheckBenchSubmission(line.RunDir); err != nil {
		t.Fatal(err)
	}
}

// No repair round when the server offers none, when attempt 1 is not eligible (the grade is
// not even asked for), or when the grade fails; the trace then ends at attempt 1.
func TestRepairRoundOnlyWhenOffered(t *testing.T) {
	passing := []string{readCall, fixCall, testCall, stopReply}
	for _, tc := range []struct {
		name    string
		replies []string
		verdict account.Verdict
		err     error
		repair  string
		graded  int32
		sent    bool
	}{
		{"hidden tests pass", passing, account.Verdict{RunID: "s", Status: "passed"}, nil, "none", 1, true},
		{"failed without an offer", passing, account.Verdict{RunID: "s", Status: "failed"}, nil, "none", 1, true},
		{"grade failed", passing, account.Verdict{}, errors.New("server down"), "grade failed: server down", 1, false},
		{"public tests fail", []string{testCall, stopReply}, account.Verdict{RunID: "s", Status: "failed", Repair: &account.RepairOffer{ID: "x", Report: "r"}}, nil, "not eligible", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeOllama(t, func(i int) string { return tc.replies[min(i, len(tc.replies))-1] })
			var calls atomic.Int32
			grade := func(ctx context.Context, runDir string) (account.Verdict, error) {
				calls.Add(1)
				return tc.verdict, tc.err
			}
			line, err := RunOneGraded(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 3}, minimal(t), nil, grade)
			if err != nil {
				t.Fatal(err)
			}
			if line.Repair != tc.repair || calls.Load() != tc.graded || line.Submitted != tc.sent || line.Reason != "done" || (tc.graded == 1 && tc.err == nil) != (line.FirstTry != nil) {
				t.Fatalf("line: %+v (graded %d)", line, calls.Load())
			}
			evs := events(t, line.RunDir)
			assertBenchOrder(t, evs)
			if count(evs, "repair.start") != 0 {
				t.Fatal("repair.start without an offer")
			}
			if _, err := os.Stat(filepath.Join(line.RunDir, account.RepairFile)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("repair.json: %v", err)
			}
		})
	}
	f := newFakeOllama(t, func(i int) string { return passing[min(i, 4)-1] })
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 3}, minimal(t), nil)
	if err != nil || line.Repair != "" || line.FirstTry != nil || line.Submitted {
		t.Fatalf("a run without --submit has no repair round: %+v %v", line, err)
	}
}

// A repair round cut short (the sweep stopped) is not uploaded: attempt 1, already graded on
// the server, stands, and the run is recorded as submitted.
func TestAbandonedRepairRoundLeavesAttemptOne(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := newFakeOllama(t, func(i int) string {
		if i == 5 {
			cancel()
			return ""
		}
		return []string{readCall, fixCall, testCall, stopReply}[min(i, 4)-1]
	})
	var calls atomic.Int32
	line, err := RunOneGraded(ctx, t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 3}, minimal(t), nil, offerGrade(t, &calls, 0))
	if err != nil {
		t.Fatal(err)
	}
	if line.Repair != "abandoned" || !line.Submitted || line.Reason != "done" || !line.Solved || line.FirstTry == nil || line.TotalTokens != 48 {
		t.Fatalf("line: %+v", line)
	}
	if _, ok, _ := account.ReadRepair(line.RunDir); ok {
		t.Fatal("an abandoned repair round is marked for upload")
	}
}

// A run with a repair round stays listed for upload after attempt 1's upload until its
// attempt 2 is uploaded to that server.
func TestUnsubmittedKeepsARepairedRunUntilAttemptTwo(t *testing.T) {
	home, runDir, server := t.TempDir(), t.TempDir(), "https://example.test"
	if err := appendLine(SummaryPath(home), Line{RunID: "r1", RunDir: runDir, Reason: "done"}); err != nil {
		t.Fatal(err)
	}
	left := func() int {
		l, err := Unsubmitted(home, server)
		if err != nil {
			t.Fatal(err)
		}
		return len(l)
	}
	if err := MarkSubmitted(home, server, "r1", account.Verdict{RunID: "s1", Status: "failed", Attempt: 1}); err != nil {
		t.Fatal(err)
	}
	if n := left(); n != 0 {
		t.Fatalf("attempt 1 uploaded, no repair round: %d left", n)
	}
	if err := account.WriteRepair(runDir, account.RepairRecord{RemoteRunID: "s1", RepairID: "p1"}); err != nil {
		t.Fatal(err)
	}
	if n := left(); n != 1 {
		t.Fatalf("attempt 2 waits for upload: %d left", n)
	}
	if err := MarkSubmitted(home, "https://other.test", "r1", account.Verdict{RunID: "s1", Status: "passed", Attempt: 2}); err != nil {
		t.Fatal(err)
	}
	if n := left(); n != 1 {
		t.Fatalf("attempt 2 uploaded to another server counts here: %d left", n)
	}
	if err := MarkSubmitted(home, server, "r1", account.Verdict{RunID: "s1", Status: "passed", Attempt: 2}); err != nil {
		t.Fatal(err)
	}
	if n := left(); n != 0 {
		t.Fatalf("attempt 2 uploaded: %d left", n)
	}
}

// The sweep uploads a run unless its upload already happened during the run (attempt 1
// graded and no repair round), and a 409 repair_closed counts as submitted: attempt 1 stands.
func TestSweepUploadsRepairedRunsAndSkipsGradedOnes(t *testing.T) {
	home := t.TempDir()
	log := &sweepLog{}
	opts := fakeSweep(home, log, Plan([]string{"a"}, []challenge.Challenge{chal("x")}, 3, 1, RunsFirst), func(Job) string { return "done" })
	run := opts.Run
	opts.Run = func(ctx context.Context, j Job, w *Watch) (Line, error) {
		l, err := run(ctx, j, w)
		l.RunDir = filepath.Join(home, l.RunID)
		l.FirstTry = &FirstTry{Status: "failed", HiddenPassed: 1, HiddenTotal: 3}
		switch j.Seed {
		case 1:
			l.Repair, l.Submitted = "none", true
		default:
			l.Repair = "done"
		}
		return l, err
	}
	opts.Server = "https://example.test"
	var uploaded []string
	var mu sync.Mutex
	opts.Submit = func(ctx context.Context, runDir string) (account.Verdict, error) {
		mu.Lock()
		defer mu.Unlock()
		uploaded = append(uploaded, filepath.Base(runDir))
		if filepath.Base(runDir) == "a-3" {
			return account.Verdict{}, &account.ServerError{Status: 409, Code: account.CodeRepairClosed, Message: "no open repair"}
		}
		return account.Verdict{RunID: "s", Status: "passed", Attempt: 2}, nil
	}
	var out strings.Builder
	opts.Out = &out
	if _, err := Sweep(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if strings.Join(uploaded, ",") != "a-2,a-3" {
		t.Fatalf("uploads: %v", uploaded)
	}
	text := out.String()
	for _, want := range []string{"(first try failed, hidden 1/3) (repair: none)", "(first try failed, hidden 1/3) (repair: done)", "upload of a-3: the server has no open repair for this run (repair_closed); attempt 1 stands, marked submitted"} {
		if !strings.Contains(text, want) {
			t.Fatalf("want %q in output:\n%s", want, text)
		}
	}
	subs, err := readLines[Submission](submittedPath(home))
	if err != nil || len(subs) != 2 || subs[0].Attempt != 2 || subs[1].Attempt != 2 {
		t.Fatalf("submitted: %+v %v", subs, err)
	}
}
