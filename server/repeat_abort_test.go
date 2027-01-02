package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const (
	engineRepeatText = "prediction aborted, token repeat limit reached"
	// stoppedLine is what the run page's conversation says after the stopped reply.
	stoppedLine = "The engine stopped this reply because the model repeated the same token more than 100 times in a row: the run ended here, and the patch it had was graded"
)

// stoppedReply is the reply the engine stopped for repetition, as the CLI writes it: no counts, no
// durations, and the time it took in latency_ms and inference_wall_ms.
func stoppedReply(ms int) map[string]any {
	return map[string]any{"event": "llm.response", "text": "the the the", "thinking": nil, "tool_calls": nil, "prompt_eval_count": nil, "eval_count": nil, "prompt_eval_duration_ms": nil, "eval_duration_ms": nil, "latency_ms": ms, "inference_wall_ms": ms, "streamed_chunks": 1, "repeat_abort": true, "engine_error": engineRepeatText}
}

// stoppedRun is a run of one counted reply (2,000 ms) whose next reply, of 300 ms, the engine
// stopped for repetition, with patch as its final patch.
func stoppedRun(patch string) benchOpts {
	return on030(benchOpts{model: "stuck", patch: []byte(patch), reason: endRepeatAbort, late: []map[string]any{stoppedReply(300)}, end: map[string]any{"inference_ms": 2300}, endFields: map[string]any{"error": engineRepeatText}})
}

type storedRun struct {
	status, code, reason, repair string
	passed, total, ms, tokens    int64
}

func (env *benchEnv) stored(id string) storedRun {
	env.t.Helper()
	var r storedRun
	if err := env.db.QueryRow(`SELECT status,COALESCE(error_code,''),end_reason,COALESCE(repair_state,''),COALESCE(hidden_passed,-1),COALESCE(hidden_total,-1),inference_ms,tokens_total FROM runs WHERE id=?`, id).Scan(&r.status, &r.code, &r.reason, &r.repair, &r.passed, &r.total, &r.ms, &r.tokens); err != nil {
		env.t.Fatal(err)
	}
	return r
}

// A run the engine stopped for repetition is graded like a run that ran out of time: on the patch it
// had then, solved when every test passes, and with a timed-out run's partial credit when not. Only
// its end reason and its time (the stopped reply's 300 ms) differ.
func TestRepeatAbortIsGradedLikeATimeout(t *testing.T) {
	env := newRepairEnv(t)
	t.Cleanup(func() { benchPartialCredit = false })
	benchPartialCredit = true
	env.storeBaselineOf("abc-001", 2, 6)
	for _, tc := range []struct {
		name, patch string
		want        storedRun
		credit      float64
	}{
		{"every test passes", fixPatch, storedRun{"passed", "", endRepeatAbort, "none", 6, 6, 2300, 1000}, 0},
		{"hidden tests fail", almostPatch, storedRun{"failed", "", endRepeatAbort, "none", 4, 6, 2300, 1000}, partialCreditMax / 2},
		{"included tests fail", rejectPatch, storedRun{"failed", "", endRepeatAbort, "none", 2, 6, 2300, 1000}, 0},
		{"no patch", "", storedRun{"failed", "no_patch", endRepeatAbort, "", -1, -1, 2300, 1000}, 0},
	} {
		stopped := env.bench(env.alice, stoppedRun(tc.patch))
		timedOut := env.bench(env.alice, on030(benchOpts{model: "slow", patch: []byte(tc.patch), reason: "timeout"}))
		got, timeout := env.stored(stopped), env.stored(timedOut)
		if got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
		timeout.reason, timeout.ms = endRepeatAbort, timeout.ms+300
		if got != timeout {
			t.Errorf("%s: %+v, but a timed-out run is %+v", tc.name, got, timeout)
		}
		credit, e := runPartialCredit(env.db, stopped)
		timeoutCredit, e2 := runPartialCredit(env.db, timedOut)
		if e != nil || e2 != nil || credit != tc.credit || credit != timeoutCredit {
			t.Errorf("%s: partial credit %v (%v), a timed-out run's %v (%v), want %v", tc.name, credit, e, timeoutCredit, e2, tc.credit)
		}
	}
	// The home board counts the two models the same.
	in := env.overallOf(t)
	stuck, slow := rowOf(t, in, "stuck"), rowOf(t, in, "slow")
	if stuck.Solved != 1 || stuck.Graded != 4 || stuck.Solved != slow.Solved || stuck.Graded != slow.Graded || stuck.SolveRate != slow.SolveRate {
		t.Errorf("the board has %+v for the stopped runs and %+v for the timed-out ones", stuck, slow)
	}
}

// The stopped reply's time counts, no other total is taken, and an end reason the server does not
// know is still refused.
func TestRepeatAbortUploadChecks(t *testing.T) {
	env := newRepairEnv(t)
	for _, claim := range []int{2000, 2299, 2301, 300} {
		o := stoppedRun(fixPatch)
		o.end = map[string]any{"inference_ms": claim}
		if status, v := env.post(env.alice, "abc-001", benchTrace(o), o.patch, "bench", "1"); status != 400 || !strings.Contains(fmt.Sprint(v), "inconsistent inference total") {
			t.Errorf("claiming %d ms: %d %v", claim, status, v)
		}
	}
	for _, reason := range []string{"error", "abandoned", "repeat", "repeat_aborted"} {
		o := stoppedRun(fixPatch)
		o.reason = reason
		if status, v := env.post(env.alice, "abc-001", benchTrace(o), o.patch, "bench", "1"); status != 400 || !strings.Contains(fmt.Sprint(v), "is not done, cap_hit, timeout or repeat_abort") {
			t.Errorf("end reason %s: %d %v", reason, status, v)
		}
	}
}

// The engine may stop the very first reply: the run has no counted reply, and its time is that
// reply's.
func TestRepeatAbortOnTheFirstReply(t *testing.T) {
	env := newRepairEnv(t)
	o := stoppedRun("")
	o.end = map[string]any{"inference_ms": 300, "prompt_tokens": 0, "completion_tokens": 0, "total_tokens": 0}
	var kept [][]byte
	for _, line := range bytes.Split(benchTrace(o), []byte("\n")) {
		if !bytes.Contains(line, []byte(`"text":"Done."`)) {
			kept = append(kept, line)
		}
	}
	status, v := env.post(env.alice, "abc-001", bytes.Join(kept, []byte("\n")), o.patch, "bench", "1")
	if status != 202 {
		t.Fatalf("upload: %d %v", status, v)
	}
	env.drain()
	id := v["run_id"].(string)
	if got, want := env.stored(id), (storedRun{"failed", "no_patch", endRepeatAbort, "", -1, -1, 300, 0}); got != want {
		t.Fatalf("%+v, want %+v", got, want)
	}
	if page := env.get("/r/" + id); !strings.Contains(page, "FAILED · Got stuck repeating · No patch") || !strings.Contains(page, repeatStopped+" before it had a patch.") {
		t.Fatal("the run page does not say why the run ended")
	}
	// Without the mark such a trace has no measured time, as before.
	plain := stoppedReply(300)
	delete(plain, "repeat_abort")
	for _, tc := range []struct {
		reply map[string]any
		want  bool
	}{{stoppedReply(300), true}, {plain, false}} {
		b, _ := json.Marshal(tc.reply)
		if got, err := timingFromTrace(b); err != nil || (got.Source.String == "measured") != tc.want {
			t.Fatalf("marked %v: %+v %v", tc.want, got, err)
		}
	}
}

// A stop in the repair round ends the round, and the patch it had then is graded, as when the round
// runs out of time: a passing one is a repaired solve, a failing one is not solved.
func TestRepeatAbortInTheRepairRound(t *testing.T) {
	env := newRepairEnv(t)
	for _, tc := range []struct {
		patch string
		want  storedRun
		page  string
	}{
		{fixPatch, storedRun{"passed", "", endRepeatAbort, "graded", 6, 6, 3300, 1500}, "PASSED · Got stuck repeating · All tests passed · " + repairedSolveText},
		{almostPatch, storedRun{"failed", "", endRepeatAbort, "graded", 4, 6, 3300, 1500}, "in the repair round the model got stuck repeating one token, so the engine stopped it."},
	} {
		id, attempt1, repairID, report := env.offered(benchOpts{model: "stuck"})
		lines := bytes.Split(bytes.TrimSpace(repairTrace(attempt1, id, repairID, report, []byte(tc.patch))), []byte("\n"))
		stopped, _ := json.Marshal(stoppedReply(300))
		end := bytes.Replace(lines[len(lines)-1], []byte(`"reason":"done"`), []byte(`"reason":"repeat_abort"`), 1)
		end = bytes.Replace(end, []byte(`"inference_ms":3000`), []byte(`"inference_ms":3300`), 1)
		trace := append(bytes.Join(append(lines[:len(lines)-1:len(lines)-1], stopped, end), []byte("\n")), '\n')
		if status, v := env.post(env.alice, "abc-001", trace, []byte(tc.patch), "bench", "1", "repair_of", id, "repair_id", repairID); status != 202 {
			t.Fatalf("repair upload: %d %v", status, v)
		}
		env.drain()
		if got := env.stored(id); got != tc.want {
			t.Errorf("%+v, want %+v", got, tc.want)
		}
		if page := env.get("/r/" + id); !strings.Contains(page, tc.page) {
			t.Errorf("the run page lacks %q", tc.page)
		}
	}
}

// The run page, the model page and the About page say what happened in plain words.
func TestRepeatAbortOnPages(t *testing.T) {
	env := newRepairEnv(t)
	both := []string{
		`<dd class="big">stuck repeating</dd><dd>the engine stopped a reply that repeated the same token more than 100 times in a row</dd>`,
		`<p class="test-line">` + stoppedLine + `</p>`,
	}
	for _, tc := range []struct {
		patch     string
		want, not []string
	}{
		{fixPatch, []string{"PASSED · Got stuck repeating · All tests passed", "<small>" + repeatStopped + ", but the patch it had then passed every test.</small>", passedAtStop}, []string{"FAILED · ", "not solved"}},
		{almostPatch, []string{"FAILED · Got stuck repeating · 4 of 6 tests passed", "<small>" + repeatStopped + ", and the patch it had then failed the tests.</small>"}, []string{"PASSED · ", passedAtStop}},
	} {
		page := env.get("/r/" + env.bench(env.alice, stoppedRun(tc.patch)))
		for _, want := range append(tc.want, both...) {
			if !strings.Contains(page, want) {
				t.Errorf("the run page lacks %q", want)
			}
		}
		for _, not := range tc.not {
			if strings.Contains(page, not) {
				t.Errorf("the run page says %q", not)
			}
		}
	}
	model := env.get("/model/stuck")
	for _, want := range []string{">Got stuck repeating</small>", `stuck repeating<small class="end-note">` + passedAtStop + `</small>`} {
		if !strings.Contains(model, want) {
			t.Errorf("the model page's run history lacks %q", want)
		}
	}
	about := env.get("/about")
	for _, want := range []string{`<div id="stuck"><dt>Stuck repeating</dt>`, "the code it had is graded, just like a run that reaches the time limit", "timed out or stuck repeating) as soon as it ends", "hit a cap, got stuck repeating, ended in an error"} {
		if !strings.Contains(about, want) {
			t.Errorf("the About page lacks %q", want)
		}
	}
	if strings.Contains(about, "even if the code it had passes every test") {
		t.Error("the About page still says such a run is never solved")
	}
	done := env.get("/r/" + env.bench(env.alice, on030(benchOpts{model: "stuck", patch: []byte(fixPatch)})))
	if strings.Contains(done, stoppedLine) || strings.Contains(done, "stuck repeating") {
		t.Error("a finished run is shown as stopped")
	}
}

func TestRepeatAbortFailReason(t *testing.T) {
	for _, tc := range []struct {
		name         string
		f            failFacts
		kind, detail string
	}{
		{"with a patch", withFirstTry(failRun(endRepeatAbort, ""), "none"), failRepeat, repeatStopped + ", and the patch it had then failed the tests."},
		{"no patch", failRun(endRepeatAbort, "no_patch"), failRepeat, repeatStopped + " before it had a patch."},
		{"in the repair round", repairedTo(failRun("done", ""), endRepeatAbort, ""), failWrongFix, "It stopped on its own, but its patch failed the hidden tests, and in the repair round the model got stuck repeating one token, so the engine stopped it."},
	} {
		got := failReasonOf(tc.f)
		if got.Kind != tc.kind || got.Detail != tc.detail || got.Label != failLabels[tc.kind] || got.Label == "" {
			t.Errorf("%s: %+v, want %s %q", tc.name, got, tc.kind, tc.detail)
		}
		for _, word := range []string{"cap_hit", "no_patch", "timeout", "attempt", "repeat_abort"} {
			if strings.Contains(got.Detail, word) {
				t.Errorf("%s: the text says %q: %s", tc.name, word, got.Detail)
			}
		}
	}
	if s := (failSplit{failRepeat: 2, failTime: 1}).String(); s != "1 ran out of time, 2 got stuck repeating" {
		t.Errorf("split: %s", s)
	}
	// A solved one is in no count of failures.
	solved := failRun(endRepeatAbort, "")
	solved.Status = "passed"
	if got := failReasonOf(solved); got != (failReason{}) || repeatSolved.Kind != "" {
		t.Errorf("a solved run has the fail reason %+v", got)
	}
}

// A summary the engine stopped leaves the full reply before it over the window, as a time limit
// does; nothing else is let through.
func TestRepeatAbortContextWindow(t *testing.T) {
	over := func(reason string, lastTool int) score {
		return score{EndReason: reason, Replies: []replyWindow{{Line: 5, Prompt: 900, Eval: 50}, {Line: 9, Prompt: 990, Eval: 50}}, LastReply: 10, LastToolResult: lastTool}
	}
	for _, tc := range []struct {
		name       string
		s          score
		compacting bool
		ok         bool
	}{
		{"stopped while compacting", over(endRepeatAbort, 6), true, true},
		{"timed out while compacting", over("timeout", 6), true, true},
		{"its tools ran", over(endRepeatAbort, 11), true, false},
		{"no compaction rule", over(endRepeatAbort, 6), false, false},
		{"finished", over("done", 6), true, false},
	} {
		if err := checkContextWindow(tc.s, 1000, nil, tc.compacting); (err == nil) != tc.ok {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}
