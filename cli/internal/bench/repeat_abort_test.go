package bench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"modelpuddle.com/puddle/internal/account"
	"modelpuddle.com/puddle/internal/agent"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/trace"
)

const repeatAbort = "prediction aborted, token repeat limit reached"

// stoppedReplies is every llm.response marked repeat_abort.
func stoppedReplies(evs []map[string]any) []map[string]any {
	var out []map[string]any
	for _, e := range evs {
		if e["event"] == "llm.response" && e["repeat_abort"] == true {
			out = append(out, e)
		}
	}
	return out
}

// A reply the engine stops because the model repeated one token ends the run as repeat_abort, with
// the patch and the tests it had, the time up to the stop and the engine's message kept, no further
// request, and an upload allowed. The server grades the patch. The local record calls only a run
// that ended done solved, so here it does not, as after a time limit.
func TestRepeatAbortEndsTheRun(t *testing.T) {
	const wait = 300 * time.Millisecond
	f := newFakeOllama(t, func(i int) string {
		if i >= 4 {
			time.Sleep(wait)
			return malformedStream(readCall, repeatAbort)
		}
		return []string{readCall, fixCall, testCall}[i-1]
	})
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, minimal(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if line.Reason != "repeat_abort" || line.Solved || !line.Finished() || line.Error != repeatAbort || line.Total == 0 || line.Passed != line.Total || line.TotalTokens != 16 || line.Nudges != 0 || len(f.requests) != 4 {
		t.Fatalf("line %+v after %d requests", line, len(f.requests))
	}
	evs := events(t, line.RunDir)
	assertBenchOrder(t, evs)
	// The stopped reply's tool call did not run.
	if count(evs, "tool.call") != 3 || count(evs, "llm.malformed") != 0 {
		t.Fatalf("%d tool calls, %d malformed", count(evs, "tool.call"), count(evs, "llm.malformed"))
	}
	stopped := stoppedReplies(evs)
	if len(stopped) != 1 {
		t.Fatalf("%d replies marked repeat_abort", len(stopped))
	}
	r := stopped[0]
	took, _ := r["inference_wall_ms"].(float64)
	if took < float64(wait.Milliseconds()) || took != r["latency_ms"] || r["prompt_eval_count"] != nil || r["eval_count"] != nil || r["engine_error"] != repeatAbort || r["thinking"] != "I will read the file." {
		t.Fatalf("the stopped reply: %v", r)
	}
	end := evs[len(evs)-1]
	totals := end["totals"].(map[string]any)
	if end["reason"] != "repeat_abort" || end["error"] != repeatAbort || float64(line.InferenceMS) != 15+took || totals["inference_ms"] != 15+took {
		t.Fatalf("run.end %v, line %+v, the stopped reply took %v ms", end, line, took)
	}
	if patch, err := os.ReadFile(filepath.Join(line.RunDir, "final.patch")); err != nil || len(patch) == 0 {
		t.Fatalf("final patch %q, %v", patch, err)
	}
	if err := trace.CheckBenchSubmission(line.RunDir); err != nil {
		t.Fatalf("not uploadable: %v", err)
	}
	if !account.BenchEndReasons[line.Reason] {
		t.Fatal("repeat_abort is not an end reason that is uploaded")
	}
}

// The stop may come on the first request, and as an HTTP error instead of a line in the stream.
func TestRepeatAbortOnTheFirstRequest(t *testing.T) {
	for _, reply := range []string{malformedStream("", repeatAbort), "400:" + repeatAbort} {
		f := newFakeOllama(t, func(int) string { return reply })
		line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, minimal(t), nil)
		if err != nil {
			t.Fatal(err)
		}
		evs := events(t, line.RunDir)
		stopped := stoppedReplies(evs)
		if line.Reason != "repeat_abort" || line.Solved || line.TotalTokens != 0 || len(f.requests) != 1 || len(stopped) != 1 || float64(line.InferenceMS) != stopped[0]["latency_ms"] {
			t.Fatalf("line %+v after %d requests, %d stopped replies", line, len(f.requests), len(stopped))
		}
		if err := trace.CheckBenchSubmission(line.RunDir); err != nil {
			t.Fatal(err)
		}
	}
}

// Any other engine error, even one that only contains the message, still ends the run as error,
// with no reply recorded for it, and is not uploaded.
func TestErrorsNearARepeatAbortStillEndAsError(t *testing.T) {
	for _, msg := range []string{
		"chat: " + repeatAbort,
		repeatAbort + " (retry)",
		"prediction aborted",
		"model runner has unexpectedly stopped, this may be due to resource limitations or an internal error",
	} {
		f := newFakeOllama(t, func(i int) string {
			return []string{readCall, fixCall, testCall, malformedStream("", msg)}[min(i, 4)-1]
		})
		line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, minimal(t), nil)
		if err != nil {
			t.Fatal(err)
		}
		evs := events(t, line.RunDir)
		if line.Reason != "error" || line.Finished() || line.Solved || line.Error != msg || line.InferenceMS != 15 || len(stoppedReplies(evs)) != 0 || count(evs, "llm.response") != 3 {
			t.Fatalf("%q: line %+v, %d replies", msg, line, count(evs, "llm.response"))
		}
		if account.BenchEndReasons[line.Reason] {
			t.Fatal("an error run is uploaded")
		}
	}
}

// A run that ended repeat_abort gets no repair round, as one that hit a cap or the clock does not:
// its grade is not even asked for.
func TestNoRepairRoundAfterARepeatAbort(t *testing.T) {
	f := newFakeOllama(t, func(i int) string {
		return []string{readCall, fixCall, testCall, malformedStream("", repeatAbort)}[min(i, 4)-1]
	})
	var calls atomic.Int32
	line, err := RunOneGraded(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 3}, minimal(t), nil, offerGrade(t, &calls, 0))
	if err != nil {
		t.Fatal(err)
	}
	if line.Reason != "repeat_abort" || line.Repair != "not eligible" || line.FirstTry != nil || line.Submitted || calls.Load() != 0 || len(f.requests) != 4 {
		t.Fatalf("line %+v, %d grades, %d requests", line, calls.Load(), len(f.requests))
	}
}

// A stop in the repair round ends attempt 2 the same way: attempt 2 is marked for upload, and the
// server grades its patch.
func TestRepeatAbortInTheRepairRound(t *testing.T) {
	f := newFakeOllama(t, func(i int) string {
		return []string{readCall, fixCall, testCall, stopReply, malformedStream("", repeatAbort)}[min(i, 5)-1]
	})
	var calls atomic.Int32
	line, err := RunOneGraded(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 3}, minimal(t), nil, offerGrade(t, &calls, 0))
	if err != nil {
		t.Fatal(err)
	}
	if line.Reason != "repeat_abort" || line.Solved || line.Repair != "done" || line.Submitted || line.FirstTry == nil || line.FirstTry.Reason != "done" || calls.Load() != 1 || len(f.requests) != 5 {
		t.Fatalf("line %+v, %d grades, %d requests", line, calls.Load(), len(f.requests))
	}
	evs := events(t, line.RunDir)
	if end := evs[len(evs)-1]; end["event"] != "run.end" || end["reason"] != "repeat_abort" || end["attempt"] != float64(2) || len(stoppedReplies(evs)) != 1 {
		t.Fatalf("final run.end: %v", end)
	}
	if rec, ok, err := account.ReadRepair(line.RunDir); err != nil || !ok || rec.RemoteRunID != "srvrun" {
		t.Fatalf("repair.json: %+v %v %v", rec, ok, err)
	}
	if err := trace.CheckBenchSubmission(line.RunDir); err != nil {
		t.Fatalf("attempt 2 is not uploadable: %v", err)
	}
}

// --resume skips a run that ended repeat_abort, a sweep uploads it, and it stays listed for
// upload until it is sent.
func TestSweepTreatsARepeatAbortAsFinished(t *testing.T) {
	home := t.TempDir()
	jobs := Plan([]string{"a"}, []challenge.Challenge{chal("x")}, 2, 1, RunsFirst)
	first := &sweepLog{}
	opts := fakeSweep(home, first, jobs, func(j Job) string {
		if j.Seed == 1 {
			return "repeat_abort"
		}
		return "error"
	})
	opts.Server = "https://example.test"
	sent := 0
	opts.Submit = func(context.Context, string) (account.Verdict, error) {
		sent++
		return account.Verdict{}, errors.New("network failure")
	}
	if _, err := Sweep(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	left, err := Unsubmitted(home, opts.Server)
	if err != nil || sent != 1 || len(left) != 1 || left[0].Reason != "repeat_abort" {
		t.Fatalf("%d uploads tried, unsubmitted %+v %v", sent, left, err)
	}
	second := &sweepLog{}
	again := fakeSweep(home, second, jobs, func(Job) string { return "done" })
	again.Resume = true
	if _, err := Sweep(context.Background(), again); err != nil || second.String() != "run:a/2 unload:a" {
		t.Fatalf("resume ran %q (%v), want only the errored seed 2", second.String(), err)
	}
}

// The stop is an end reason of its own; a stopped sweep and a time limit still win.
func TestRepeatAbortEndReason(t *testing.T) {
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tc := range []struct {
		ctx  context.Context
		err  error
		want string
	}{
		{context.Background(), errors.New(repeatAbort), `repeat_abort {"error":"` + repeatAbort + `"}`},
		{context.Background(), errors.New("x " + repeatAbort), `error {"error":"x ` + repeatAbort + `"}`},
		{context.Background(), &agent.TimeoutError{Limit: "run"}, `timeout {"timeout":"run"}`},
		{stopped, errors.New(repeatAbort), `abandoned {}`},
	} {
		reason, extra := EndReason(tc.ctx, tc.err)
		b, _ := json.Marshal(extra)
		if got := fmt.Sprintf("%s %s", reason, b); got != tc.want {
			t.Errorf("EndReason(%v) = %s, want %s", tc.err, got, tc.want)
		}
	}
	if s := describe(Line{Model: "m", ChallengeID: "c", Reason: "repeat_abort", Error: repeatAbort}); !strings.Contains(s, "repeat_abort") || !strings.Contains(s, repeatAbort) {
		t.Errorf("describe: %s", s)
	}
}
