package main

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func ns(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }
func ni(n int64) sql.NullInt64   { return sql.NullInt64{Int64: n, Valid: true} }

// failRun is a failed benchmark run on harness 0.3.1-dev: end reason end and error code code
// ("" for none).
func failRun(end, code string) failFacts {
	f := failFacts{Track: "benchmark", Status: "failed", Harness: "0.3.1-dev"}
	if end != "" {
		f.EndReason = ns(end)
	}
	if code != "" {
		f.ErrorCode = ns(code)
	}
	return f
}

// withFirstTry records f's current result as its first try (attempt1_*) and sets the repair
// state; the final columns are then the repair round's, set by the caller.
func withFirstTry(f failFacts, state string) failFacts {
	f.A1Status, f.A1EndReason, f.A1ErrorCode = ns("failed"), f.EndReason, f.ErrorCode
	f.RepairState = ns(state)
	return f
}

// repairedTo is f with its repair round graded: the run's final columns are the repair
// round's end reason and error code.
func repairedTo(f failFacts, end, code string) failFacts {
	f = withFirstTry(f, "graded")
	f.EndReason, f.ErrorCode = ns(end), sql.NullString{}
	if code != "" {
		f.ErrorCode = ns(code)
	}
	return f
}

// Every combination of the current harness's failed benchmark runs (the 0.3.1-dev
// distribution on modelpuddle.com, 2026-12-13), the older harnesses' rows with no first-try
// columns, the caps the CLI writes, and the runs that get no label.
func TestFailReasonOf(t *testing.T) {
	hiddenFail := failRun("done", "")
	old := time.Now().Add(-2 * repairWindow).UnixNano()
	fresh := time.Now().UnixNano()
	offered := func(at int64) failFacts {
		f := withFirstTry(hiddenFail, "offered")
		f.OfferedAt = ni(at)
		return f
	}
	capped := func(cap, code string) failFacts {
		f := withFirstTry(failRun("cap_hit", code), "none")
		if code == "no_patch" {
			f = failRun("cap_hit", "no_patch")
			f.RepairState = ns("none")
		}
		f.FirstCap = cap
		return f
	}
	repairCap := func(cap string) failFacts {
		f := repairedTo(hiddenFail, "cap_hit", "")
		f.RepairCap = cap
		return f
	}
	freestyle := failRun("", "")
	freestyle.Track = "freestyle"
	passed := repairedTo(hiddenFail, "done", "")
	passed.Status = "passed"
	unkept := failRun("done", "")
	unkept.RepairState = ns("graded")
	olderNoEnd := failRun("", "")
	olderNoEnd.Harness = "0.1.0-dev"
	older := func(end, code string) failFacts {
		f := failRun(end, code)
		f.Harness = "0.2.0-dev"
		return f
	}
	const (
		stopped  = "It stopped on its own, but its patch failed the hidden tests"
		noRecord = "This run's record does not say how its first try ended."
	)
	cases := []struct {
		name         string
		f            failFacts
		kind, detail string
	}{
		// Attempt 1 ended on its own with a wrong patch: a wrong fix, whatever the repair did.
		{"done, repair graded, repair done", repairedTo(hiddenFail, "done", ""), failWrongFix, stopped + ", and the repair round's fix failed too."},
		{"done, repair graded, repair no patch", repairedTo(hiddenFail, "done", "no_patch"), failWrongFix, stopped + ", and the repair round ended without a patch."},
		{"done, repair graded, repair timed out", repairedTo(hiddenFail, "timeout", ""), failWrongFix, stopped + ", and the repair round ran out of time."},
		{"done, repair graded, repair filled the context", repairCap(contextFullCap), failWrongFix, stopped + ", and the repair round filled the context window."},
		{"done, repair graded, repair request cap", repairCap(requestCap), failWrongFix, stopped + ", and the repair round hit the request limit."},
		{"done, repair graded, repair token cap", repairCap(tokenCap), failWrongFix, stopped + ", and the repair round hit the token limit."},
		{"done, repair graded, repair turn cap", repairCap(turnCap), failWrongFix, stopped + ", and the repair round hit the turn limit."},
		{"done, repair graded, repair cap unknown", repairCap(""), failWrongFix, stopped + ", and the repair round hit a limit."},
		{"done, repair offered", offered(fresh), failWrongFix, stopped + ". A repair round is open."},
		{"done, repair expired", offered(old), failWrongFix, stopped + ", and the repair round never came back."},
		{"done, no repair", withFirstTry(hiddenFail, "none"), failWrongFix, "It stopped on its own, but its patch failed the tests."},
		{"done, patch broke the tests", withFirstTry(failRun("done", "invalid_test_report"), "none"), failWrongFix, "It stopped on its own, but its patch broke the tests, so they could not run."},
		{"done, no patch", failRun("done", "no_patch"), failWrongFix, "It stopped on its own without a patch."},
		// Attempt 1 ran out of budget: never sent back.
		{"timeout", withFirstTry(failRun("timeout", ""), "none"), failTime, "It ran out of time, and the patch it had then failed the tests."},
		{"timeout, no patch", failRun("timeout", "no_patch"), failTime, "It ran out of time before it had a patch."},
		{"timeout, patch broke the tests", withFirstTry(failRun("timeout", "invalid_test_report"), "none"), failTime, "It ran out of time, and the patch it had then failed the tests."},
		{"context full", capped(contextFullCap, ""), failContext, "The conversation filled the model's context window, and the patch it had then failed the tests."},
		{"context full, no patch", capped(contextFullCap, "no_patch"), failContext, "The conversation filled the model's context window before it had a patch."},
		{"request cap", capped(requestCap, ""), failRequests, "It used up its model requests for a turn, and the patch it had then failed the tests."},
		{"request cap, no patch", capped(requestCap, "no_patch"), failRequests, "It used up its model requests for a turn before it had a patch."},
		{"token cap", capped(tokenCap, ""), failTokens, "It used up its token budget, and the patch it had then failed the tests."},
		{"turn cap", capped(turnCap, ""), failTurns, "It used up its turns, and the patch it had then failed the tests."},
		{"cap not in the trace", capped("", ""), failCap, "It reached one of the bench's caps, and the patch it had then failed the tests."},
		{"cap not in the trace, no patch", capped("", "no_patch"), failCap, "It reached one of the bench's caps before it had a patch."},
		{"cap the server does not know", capped("budget cap reached", ""), failCap, "It reached one of the bench's caps, and the patch it had then failed the tests."},
		// Older harnesses: no first-try columns, no repair; the end reason is the run's.
		{"older, done", older("done", ""), failWrongFix, "It stopped on its own, but its patch failed the tests."},
		{"older, done, no patch", older("done", "no_patch"), failWrongFix, "It stopped on its own without a patch."},
		{"older, done, broke the tests", older("done", "invalid_test_report"), failWrongFix, "It stopped on its own, but its patch broke the tests, so they could not run."},
		{"older, timeout", older("timeout", ""), failTime, "It ran out of time, and the patch it had then failed the tests."},
		{"older, cap hit", older("cap_hit", ""), failCap, "It reached one of the bench's caps, and the patch it had then failed the tests."},
		// What the record does not say gets the neutral label, never a guess.
		{"no end reason", olderNoEnd, failUnknown, noRecord},
		{"unknown end reason", older("abandoned", ""), failUnknown, noRecord},
		{"repaired, first try not kept", unkept, failUnknown, noRecord},
		{"first try with no end reason", func() failFacts { f := withFirstTry(hiddenFail, "none"); f.A1EndReason = sql.NullString{}; return f }(), failUnknown, noRecord},
		// No label: a run that did not fail, or a freestyle run.
		{"passed after the repair", passed, "", ""},
		{"passed", func() failFacts {
			f := withFirstTry(failRun("done", ""), "none")
			f.Status = "passed"
			return f
		}(), "", ""},
		{"freestyle", freestyle, "", ""},
		{"error", func() failFacts { f := failRun("done", "grader_error"); f.Status = "error"; return f }(), "", ""},
	}
	for _, c := range cases {
		got := failReasonOf(c.f)
		if got.Kind != c.kind || got.Detail != c.detail || got.Label != failLabels[c.kind] {
			t.Errorf("%s: %+v, want %s %q", c.name, got, c.kind, c.detail)
		}
		for _, word := range []string{"cap_hit", "no_patch", "timeout", "attempt"} {
			if strings.Contains(got.Label+got.Detail, word) {
				t.Errorf("%s: %q uses the column word %q", c.name, got.Label+" "+got.Detail, word)
			}
		}
	}
	split := failSplit{failWrongFix: 29, failTime: 8, failContext: 3, failUnknown: 1}
	if got := split.String(); got != "29 wrong fix, 8 ran out of time, 3 ran out of context, 1 reason not recorded" {
		t.Errorf("split: %q", got)
	}
	if got := (failSplit{}).String(); got != "" {
		t.Errorf("empty split: %q", got)
	}
}

// runCaps reads the first try's cap from trace.jsonl, or from attempt1.trace.jsonl once the
// repair round is in, and the repair round's from trace.jsonl, from the tail of a long trace.
func TestFailRunCaps(t *testing.T) {
	dir := t.TempDir()
	write := func(id, name, cap string, pad int) {
		os.MkdirAll(filepath.Join(dir, "runs", id), 0o755)
		end, _ := json.Marshal(map[string]any{"event": "run.end", "reason": "cap_hit", "cap": cap, "totals": map[string]any{"total_tokens": 1}})
		body := strings.Repeat(`{"event":"llm.response","text":"`+strings.Repeat("x", 1000)+`"}`+"\n", pad) + string(end) + "\n"
		if e := os.WriteFile(filepath.Join(dir, "runs", id, name), []byte(body), 0o644); e != nil {
			t.Fatal(e)
		}
	}
	write("long", "trace.jsonl", contextFullCap, 200) // about 200 KB, past the 64 KB tail
	f := withFirstTry(failRun("cap_hit", ""), "none")
	f.runCaps(dir, "long")
	if f.FirstCap != contextFullCap || failReasonOf(f).Kind != failContext {
		t.Fatalf("long trace: %q", f.FirstCap)
	}
	write("rep", "attempt1.trace.jsonl", requestCap, 0)
	write("rep", "trace.jsonl", tokenCap, 0)
	r := repairedTo(failRun("cap_hit", ""), "cap_hit", "")
	r.runCaps(dir, "rep")
	if r.FirstCap != requestCap || r.RepairCap != tokenCap || failReasonOf(r).Kind != failRequests {
		t.Fatalf("repaired run: first %q, repair %q", r.FirstCap, r.RepairCap)
	}
	// No trace: no cap, so the neutral cap label; a run that hit no cap reads no file.
	m := withFirstTry(failRun("cap_hit", ""), "none")
	m.runCaps(dir, "missing")
	if m.FirstCap != "" || failReasonOf(m).Kind != failCap {
		t.Fatalf("missing trace: %+v", m)
	}
	d := withFirstTry(failRun("done", ""), "none")
	d.runCaps(dir, "long")
	if d.FirstCap != "" {
		t.Fatal("a run that hit no cap must not read a cap")
	}
}

// Each failed run says why it failed on the run page, in the model's run history and seed
// marks, and in the player's recent runs; the challenge page splits its failed board runs by
// the same labels, and the scoring help defines them.
func TestFailureLabelsOnPages(t *testing.T) {
	env := newRepairEnv(t)
	// A wrong fix that the repair round did not mend.
	wrong, attempt1, repairID, report := env.offered(benchOpts{model: "why"})
	if status, v := env.post(env.alice, "abc-001", repairTrace(attempt1, wrong, repairID, report, []byte(almostPatch)), []byte(almostPatch), "bench", "1", "repair_of", wrong, "repair_id", repairID); status != 202 {
		t.Fatalf("repair upload: %d %v", status, v)
	}
	env.drain()
	timedOut := env.bench(env.alice, on030(benchOpts{model: "why", reason: "timeout", patch: []byte(almostPatch)}))
	full := env.bench(env.alice, on030(benchOpts{model: "why", reason: "cap_hit", patch: []byte(almostPatch), endFields: map[string]any{"cap": contextFullCap}}))
	requests := env.bench(env.alice, on030(benchOpts{model: "why", reason: "cap_hit", endFields: map[string]any{"cap": requestCap}}))
	solved := env.bench(env.alice, on030(benchOpts{model: "why", patch: []byte(fixPatch)}))
	var state, status string
	env.db.QueryRow("SELECT repair_state,status FROM runs WHERE id=?", wrong).Scan(&state, &status)
	if state != "graded" || status != "failed" {
		t.Fatalf("the repaired run is %s, %s", state, status)
	}
	const (
		wrongDetail    = "It stopped on its own, but its patch failed the hidden tests, and the repair round&#39;s fix failed too."
		timeDetail     = "It ran out of time, and the patch it had then failed the tests."
		contextDetail  = "The conversation filled the model&#39;s context window, and the patch it had then failed the tests."
		requestsDetail = "It used up its model requests for a turn before it had a patch."
	)
	for id, want := range map[string][]string{
		wrong:    {"FAILED · Wrong fix · 4 of 6 tests passed", "<small>" + wrongDetail + "</small>"},
		timedOut: {"FAILED · Ran out of time · 4 of 6 tests passed", "<small>" + timeDetail + "</small>"},
		full:     {"FAILED · Ran out of context · 4 of 6 tests passed", "<small>" + contextDetail + "</small>", "<dd class=\"big\">cap hit</dd><dd>the conversation filled the context window</dd>"},
		requests: {"FAILED · Hit the request limit · No patch", "<small>" + requestsDetail + "</small>", "<dd class=\"big\">cap hit</dd><dd>it used up its model requests for a turn</dd>"},
	} {
		page := env.get("/r/" + id)
		for _, w := range want {
			if !strings.Contains(page, w) {
				t.Errorf("run page %s lacks %q", id, w)
			}
		}
	}
	if page := env.get("/r/" + solved); strings.Contains(page, "Wrong fix") || strings.Contains(page, "Ran out of") || !strings.Contains(page, "PASSED · ") {
		t.Error("a solved run must have no failure label")
	}
	model := env.get("/model/why")
	player := regexp.MustCompile(`by <a href="(/u/[^"]+)"`).FindStringSubmatch(env.get("/r/" + wrong))
	if player == nil {
		t.Fatal("run page names no player")
	}
	profile := env.get(player[1])
	for label, detail := range map[string]string{"Wrong fix": wrongDetail, "Ran out of time": timeDetail, "Ran out of context": contextDetail, "Hit the request limit": requestsDetail} {
		cell := `<small title="` + detail + `">` + label + `</small>`
		if !strings.Contains(model, cell) {
			t.Errorf("run history lacks %q", cell)
		}
		if !strings.Contains(profile, cell) {
			t.Errorf("recent runs lack %q", cell)
		}
		if !strings.Contains(model, ": failed, "+strings.ToLower(label)+`"`) && !strings.Contains(model, ": failed, "+strings.ToLower(label)+", no patch") {
			t.Errorf("seed marks lack %q", label)
		}
	}
	if strings.Count(model, `<small title="`) != 4 {
		t.Errorf("run history labels %d runs, want the 4 failed ones", strings.Count(model, `<small title="`))
	}
	// The challenge page: the same board runs as Acceptance.
	challenge := env.get("/c/abc-001")
	if !strings.Contains(challenge, "<dd>1 of 5 benchmark runs solved (20.0%)</dd>") || !strings.Contains(challenge, "<div><dt>Failed runs</dt><dd>1 wrong fix, 1 ran out of time, 1 ran out of context, 1 hit the request limit</dd></div>") {
		t.Error("the challenge page must split its failed board runs by why")
	}
	if page := env.get("/c/abc-002"); strings.Contains(page, "Failed runs") {
		t.Error("a challenge with no failed runs shows no split")
	}
	if about := env.get("/about"); !strings.Contains(about, "A failed run is labelled by how its first try ended: <strong>Wrong fix</strong>") {
		t.Error("the scoring help must define the labels")
	}
}
