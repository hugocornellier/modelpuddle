package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// hiddenSecret is a line of abc-001's hidden test source in the repair tests: a failure message
// that quotes it must not reach the model.
const hiddenSecret = "expect(parseDate('2024-02-30')).toBeNull()"

// repairRulesJSON is the bench_rules.repair a 0.3.0-dev run reports.
func repairRulesJSON() map[string]any {
	b, _ := json.Marshal(benchRules030.Repair)
	var v map[string]any
	json.Unmarshal(b, &v)
	return v
}

// on030 is a 0.3.0-dev run of o: 0.2.5-dev's rules and engine plus the repair round.
// getAs fetches path signed in to the site as name (alice or bob), and returns the page and
// its Cache-Control header.
func (env *benchEnv) getAs(name, path string) (string, string) {
	env.t.Helper()
	session := "session-" + name
	if _, e := env.db.Exec("INSERT OR IGNORE INTO sessions(id_hash,user_id,expires_at) VALUES(?,?,?)", hash(session), hash("dev:"+name), now()+3600); e != nil {
		env.t.Fatal(e)
	}
	req, _ := http.NewRequest(http.MethodGet, env.srv.URL+path, nil)
	req.AddCookie(&http.Cookie{Name: "puddle_session", Value: session})
	res, e := http.DefaultClient.Do(req)
	if e != nil {
		env.t.Fatal(e)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		env.t.Fatalf("%s as %s: %d %s", path, name, res.StatusCode, b)
	}
	return string(b), res.Header.Get("Cache-Control")
}

// rules030 are 0.3.0-dev's bench_rules: 0.2.5-dev's plus repair, token_count and
// reply_cut_thinking_chars.
func rules030() map[string]any {
	rules := rules025()
	rules["repair"] = repairRulesJSON()
	rules["token_count"] = "new"
	rules["reply_cut_thinking_chars"] = 4000
	return rules
}

func on030(o benchOpts) benchOpts {
	o.harness = "0.3.0-dev"
	start := map[string]any{"bench_rules": rules030(), "engine_version": "0.40.21"}
	for k, v := range o.start {
		start[k] = v
	}
	o.start = start
	return o
}

// hiddenFailures is what the fake grader reports for almostPatch: two hidden tests fail, one
// quoting the hidden source in its message and with a stack trace.
var hiddenFailures = []testFailure{
	{"dates > rejects 30 February", "\x1b[31mAssertionError: expected '2024-03-01' to be null\x1b[39m\n    at /grade/tests/dates.test.js:14:5\n> 14 |   " + hiddenSecret + "\n     |   ^"},
	{"dates > keeps leap days", "AssertionError: expected undefined to be '2024-02-29'"},
}

// newRepairEnv is newBenchEnv with a grader that reports which hidden tests failed, and a
// hidden test file holding hiddenSecret.
func newRepairEnv(t *testing.T) *benchEnv {
	env := newBenchEnvWith(t, map[string]string{"secret/tests/grade/dates.test.js": "import { parseDate } from '../src/a.js'\ntest('rejects 30 February', () => {\n  " + hiddenSecret + "\n})\n"})
	env.g.gradeDetail = func(_ context.Context, _, _ string, patch []byte) (gradingResult, []testFailure, error) {
		switch string(patch) {
		case fixPatch:
			return gradingResult{3, 3, 6, 6, 0}, nil, nil
		case rejectPatch:
			return gradingResult{1, 3, 2, 6, 0}, []testFailure{{"x", "y"}}, nil
		}
		return gradingResult{3, 3, 4, 6, 0}, hiddenFailures, nil
	}
	if b, e := os.ReadFile(filepath.Join(env.c.dataDir, "challenges", "abc-001", "secret", "tests", "grade", "dates.test.js")); e != nil || !strings.Contains(string(b), hiddenSecret) {
		t.Fatalf("the published hidden test: %v", e)
	}
	return env
}

// drain grades every queued run.
func (env *benchEnv) drain() {
	env.t.Helper()
	for {
		done, e := env.g.processNext(context.Background())
		if e != nil {
			env.t.Fatal(e)
		}
		if !done {
			return
		}
	}
}

// runAPI is GET /api/runs/<id> as token.
func (env *benchEnv) runAPI(token, id string) (int, map[string]any) {
	env.t.Helper()
	req, _ := http.NewRequest("GET", env.srv.URL+"/api/runs/"+id, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, e := http.DefaultClient.Do(req)
	if e != nil {
		env.t.Fatal(e)
	}
	defer res.Body.Close()
	var v map[string]any
	json.NewDecoder(res.Body).Decode(&v)
	return res.StatusCode, v
}

// repairTrace is attempt 1's trace as uploaded, then the repair round the CLI writes:
// repair.start, the report as harness.msg kind repair, nudges, one reply, and the final
// run.end with both attempts' totals and patch.
func repairTrace(attempt1 []byte, runID, repairID, report string, patch []byte, nudges ...string) []byte {
	sum := sha256.Sum256([]byte(report))
	patchSum := sha256.Sum256(patch)
	out := bytes.NewBuffer(append([]byte(nil), attempt1...))
	add := func(v map[string]any) {
		b, _ := json.Marshal(v)
		out.Write(b)
		out.WriteByte('\n')
	}
	add(map[string]any{"event": "repair.start", "remote_run_id": runID, "repair_id": repairID, "report_sha256": hex.EncodeToString(sum[:]), "wall_seconds": 450, "first_try": map[string]any{"status": "failed"}})
	add(map[string]any{"event": "harness.msg", "kind": "repair", "text": report, "turn": 2})
	for i, n := range nudges {
		add(map[string]any{"event": "harness.msg", "kind": "nudge", "text": n, "turn": 3 + i})
	}
	// Under token_count "new", attempt 1's one reply (900 in, 100 out) plus this one's 400
	// new prompt tokens (1400 - 900 - 100) and 100 out: 1300 in, 200 out.
	add(map[string]any{"event": "llm.response", "text": "Fixed.", "prompt_eval_count": 1400, "eval_count": 100, "prompt_eval_duration_ms": 500, "eval_duration_ms": 500})
	add(map[string]any{"event": "run.end", "reason": "done", "totals": map[string]any{"prompt_tokens": 1300, "completion_tokens": 200, "total_tokens": 1500, "human_turns": 0, "inference_ms": 3000}, "final_patch_sha256": hex.EncodeToString(patchSum[:])})
	return out.Bytes()
}

// offered uploads a 0.3.0-dev attempt 1 that passes its public tests and fails hidden ones,
// grades it, and returns the run id, the attempt 1 trace, the repair id and the report.
func (env *benchEnv) offered(o benchOpts) (string, []byte, string, string) {
	env.t.Helper()
	if o.patch == nil {
		o.patch = []byte(almostPatch)
	}
	o = on030(o)
	trace := benchTrace(o)
	status, v := env.post(env.alice, "abc-001", trace, o.patch, "bench", "1")
	if status != 202 {
		env.t.Fatalf("attempt 1 upload: %d %v", status, v)
	}
	id := v["run_id"].(string)
	env.drain()
	_, got := env.runAPI(env.alice, id)
	offer, _ := got["repair"].(map[string]any)
	if got["repair_state"] != "offered" || offer == nil {
		env.t.Fatalf("attempt 1: no repair offer: %v", got)
	}
	return id, trace, offer["id"].(string), offer["report"].(string)
}

// The trigger: only a run that ended done, passed its public tests and failed hidden ones is
// sent back, and only when it was graded.
func TestRepairOfferTriggers(t *testing.T) {
	rules := *benchRules030.Repair
	for _, tc := range []struct {
		name   string
		reason string
		result gradingResult
		err    error
		want   bool
	}{
		{"done, public pass, hidden fail", "done", gradingResult{3, 3, 4, 6, 0}, nil, true},
		{"done, hidden all pass", "done", gradingResult{3, 3, 6, 6, 0}, nil, false},
		{"done, public fail", "done", gradingResult{2, 3, 4, 6, 0}, nil, false},
		{"done, no public tests counted", "done", gradingResult{0, 0, 4, 6, 0}, nil, false},
		{"done, no hidden tests counted", "done", gradingResult{3, 3, 0, 0, 0}, nil, false},
		{"timeout", "timeout", gradingResult{3, 3, 4, 6, 0}, nil, false},
		{"cap hit", "cap_hit", gradingResult{3, 3, 4, 6, 0}, nil, false},
		{"error", "error", gradingResult{3, 3, 4, 6, 0}, nil, false},
		{"grading error", "done", gradingResult{3, 3, 4, 6, 0}, gradeError{"no_patch", errors.New("empty")}, false},
	} {
		if got := offerRepair(rules, tc.reason, tc.result, tc.err); got != tc.want {
			t.Errorf("%s: offer %v, want %v", tc.name, got, tc.want)
		}
	}
	// The trigger set and the public-pass rule are config values.
	loose := rules
	loose.TriggerReasons, loose.RequirePublicPass = []string{"done", "cap_hit"}, false
	if !offerRepair(loose, "cap_hit", gradingResult{1, 3, 4, 6, 0}, nil) || offerRepair(loose, "timeout", gradingResult{3, 3, 4, 6, 0}, nil) {
		t.Fatal("a changed trigger set is not followed")
	}
}

// The report is the fixed template with one line per failing hidden test, at most
// report_max_bytes of them, and never a line of the hidden tests' source.
func TestRepairReportTemplateAndTruncation(t *testing.T) {
	rules := *benchRules030.Repair
	hidden := []string{hiddenSecret, "const secretFixture = loadFixture('leap-years.json')"}
	report := buildRepairReport(hiddenFailures, hidden, rules)
	want := "A reviewer ran more tests on your work. These failed:\n- dates > rejects 30 February: AssertionError: expected '2024-03-01' to be null\n- dates > keeps leap days: AssertionError: expected undefined to be '2024-02-29'\nFix the code so they pass. You cannot see these tests."
	if report != want {
		t.Fatalf("report:\n%s\nwant:\n%s", report, want)
	}
	// A message made only of hidden source, a test named after it, and an empty message.
	report = buildRepairReport([]testFailure{{"t1", "    " + hidden[1] + "\n" + hiddenSecret}, {"it " + hiddenSecret, "Error: boom"}, {"t3", ""}}, hidden, rules)
	for _, h := range hidden {
		if strings.Contains(report, h) || strings.Contains(report, "secretFixture") || strings.Contains(report, "parseDate(") {
			t.Fatalf("report leaks hidden source %q:\n%s", h, report)
		}
	}
	if !strings.Contains(report, "- t1: failed\n- a hidden test: Error: boom\n- t3: failed\n") {
		t.Fatalf("report of source-only messages:\n%s", report)
	}
	// No failures listed (a grade that gave no names) still says something fixed.
	if report = buildRepairReport(nil, nil, rules); !strings.Contains(report, "These failed:\n- (the failing tests gave no details)\nFix the code") {
		t.Fatalf("empty report:\n%s", report)
	}
	// Many long failures: the list stays within report_max_bytes and says how many it left out.
	var many []testFailure
	for i := 0; i < 40; i++ {
		many = append(many, testFailure{"suite > case number " + strings.Repeat("n", 30) + string(rune('A'+i%26)), "Error: " + strings.Repeat("é", 400)})
	}
	report = buildRepairReport(many, nil, rules)
	list := strings.TrimSuffix(strings.TrimPrefix(report, "A reviewer ran more tests on your work. These failed:\n"), "\nFix the code so they pass. You cannot see these tests.")
	if int64(len(list)) > rules.ReportMaxBytes || !strings.Contains(list, " more") || !strings.HasPrefix(list, "- suite > case number") {
		t.Fatalf("long report: %d bytes, list:\n%s", len(list), list)
	}
	lines := strings.Split(list, "\n")
	last := lines[len(lines)-1]
	if last != "- ... and "+itoa(40-(len(lines)-1))+" more" {
		t.Fatalf("long report ends %q after %d entries", last, len(lines)-1)
	}
	for _, line := range lines[:len(lines)-1] {
		if len(line) > 2+repairNameBytes+2+repairMessageBytes || !strings.HasSuffix(line, "...") {
			t.Fatalf("entry not capped: %d bytes", len(line))
		}
		if !strings.Contains(line, "é...") && !strings.HasSuffix(line, "é...") {
			t.Fatalf("entry cut inside a character: %q", line[len(line)-8:])
		}
	}
	// The grader's report parser names each failed hidden test with its messages.
	counts, e := countReport(json.RawMessage(`{"numTotalTests":3,"testResults":[{"name":"/grade/a.test.js","status":"failed","assertionResults":[{"status":"passed","fullName":"a ok"},{"status":"failed","fullName":"a bad","failureMessages":["Error: one","Error: two"]},{"status":"failed","title":"untitled"}]},{"name":"/grade/b.test.js","status":"failed","message":"SyntaxError: x","assertionResults":[]}]}`))
	if e != nil || len(counts.failures) != 3 || counts.failures[0] != (testFailure{"a bad", "Error: one\nError: two"}) || counts.failures[1] != (testFailure{"untitled", "test failed"}) || counts.failures[2] != (testFailure{"b.test.js", "the test file did not load: SyntaxError: x"}) {
		t.Fatalf("countReport failures: %+v %v", counts.failures, e)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// splitRepairTrace takes attempt 1 exactly as stored, then repair.start naming this run's
// offer, and gives the scoring view without attempt 1's run.end and repair.start.
func TestSplitRepairTrace(t *testing.T) {
	o := on030(benchOpts{patch: []byte(almostPatch), seed: 990001})
	stored := benchTrace(o)
	full := repairTrace(stored, "run1", "rep1", "the report", []byte(fixPatch))
	view, e := splitRepairTrace(full, stored, "run1", "rep1", "the report")
	if e != nil {
		t.Fatal(e)
	}
	got := strings.Split(strings.TrimSpace(string(view)), "\n")
	old := strings.Split(strings.TrimSpace(string(stored)), "\n")
	if len(got) != len(old)-1+3 || strings.Contains(string(view), "repair.start") || strings.Count(string(view), `"run.end"`) != 1 || !strings.Contains(got[len(old)-1], `"kind":"repair"`) {
		t.Fatalf("view:\n%s", view)
	}
	// run.start may change only in the keys the CLI rewrites at the end.
	o2 := o
	o2.start = map[string]any{"think": true, "reply_cap": 8192}
	for k, v := range o.start {
		o2.start[k] = v
	}
	o2.think = true
	rewritten := repairTrace(benchTrace(o2), "run1", "rep1", "the report", []byte(fixPatch))
	if _, e = splitRepairTrace(rewritten, stored, "run1", "rep1", "the report"); e != nil {
		t.Fatalf("think rewrite refused: %v", e)
	}
	for name, tc := range map[string]struct {
		trace                   []byte
		runID, repairID, report string
	}{
		"another run":           {full, "run2", "rep1", "the report"},
		"another offer":         {full, "run1", "rep2", "the report"},
		"another report":        {full, "run1", "rep1", "a report"},
		"attempt 1 changed":     {bytes.Replace(full, []byte(`"text":"Done."`), []byte(`"text":"Done!"`), 1), "run1", "rep1", "the report"},
		"model changed":         {bytes.Replace(full, []byte(`"qwen3:8b"`), []byte(`"qwen3:4b"`), 1), "run1", "rep1", "the report"},
		"no repair.start":       {append(append([]byte(nil), stored...), stored[bytes.Index(stored, []byte(`{"event":"harness.msg"`)):]...), "run1", "rep1", "the report"},
		"two repair.start":      {repairTrace(full, "run1", "rep1", "the report", []byte(fixPatch)), "run1", "rep1", "the report"},
		"shorter than attempt1": {stored, "run1", "rep1", "the report"},
	} {
		if _, e := splitRepairTrace(tc.trace, stored, tc.runID, tc.repairID, tc.report); e == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The whole round over HTTP: attempt 1 is graded and offered a repair, the owner alone reads
// the report, the repaired upload goes into the same run, is graded, and its result counts;
// the first try stays logged on the API, the run page and the model profile; a second repair
// is refused.
func TestRepairRoundEndToEnd(t *testing.T) {
	env := newRepairEnv(t)
	id, attempt1, repairID, report := env.offered(benchOpts{model: "worker", seed: 7})
	if strings.Contains(report, hiddenSecret) || !strings.HasPrefix(report, "A reviewer ran more tests on your work. These failed:\n- dates > rejects 30 February: AssertionError") {
		t.Fatalf("report:\n%s", report)
	}
	_, got := env.runAPI(env.alice, id)
	first, _ := got["first_try"].(map[string]any)
	if got["status"] != "failed" || got["attempt"] != float64(1) || first["status"] != "failed" || first["hidden_result"].(map[string]any)["passed"] != float64(4) {
		t.Fatalf("offered run: %v", got)
	}
	// Nobody else gets the report: another user's request is a 404, and the public run page
	// shows the offer but not the report while it is open.
	if status, v := env.runAPI(env.bob, id); status != 404 || v["repair"] != nil {
		t.Fatalf("bob reads the offer: %d %v", status, v)
	}
	page := env.get("/r/" + id)
	if strings.Contains(page, "AssertionError") || !strings.Contains(page, "Repair round") || !strings.Contains(page, "offered") {
		t.Fatal("the run page shows the open report, or no repair section")
	}
	// While offered, the run counts as failed, as attempt 1 was graded.
	if rate := rateOf(benchRows(t, env.get("/c/abc-001?preset=minimal")), "worker"); rate != "0/1" {
		t.Fatalf("board while offered: %q", rate)
	}
	// Bob cannot use Alice's offer, and a wrong repair id is refused.
	full := repairTrace(attempt1, id, repairID, report, []byte(fixPatch))
	if status, v := env.post(env.bob, "abc-001", full, []byte(fixPatch), "bench", "1", "repair_of", id, "repair_id", repairID); status != 404 || v["error"].(map[string]any)["code"] != "run_not_found" {
		t.Fatalf("bob's repair: %d %v", status, v)
	}
	if status, v := env.post(env.alice, "abc-001", repairTrace(attempt1, id, "wrong", report, []byte(fixPatch)), []byte(fixPatch), "bench", "1", "repair_of", id, "repair_id", "wrong"); status != 409 || v["error"].(map[string]any)["code"] != "repair_closed" {
		t.Fatalf("wrong repair id: %d %v", status, v)
	}
	status, v := env.post(env.alice, "abc-001", full, []byte(fixPatch), "bench", "1", "repair_of", id, "repair_id", repairID)
	if status != 202 || v["run_id"] != id || v["attempt"] != float64(2) || v["status"] != "queued" {
		t.Fatalf("repair upload: %d %v", status, v)
	}
	// One repair per run: the same upload again is closed.
	if status, v := env.post(env.alice, "abc-001", full, []byte(fixPatch), "bench", "1", "repair_of", id, "repair_id", repairID); status != 409 || v["error"].(map[string]any)["code"] != "repair_closed" {
		t.Fatalf("second repair: %d %v", status, v)
	}
	if _, got = env.runAPI(env.alice, id); got["repair_state"] != "submitted" || got["attempt"] != float64(2) || got["repair"] != nil {
		t.Fatalf("submitted run: %v", got)
	}
	env.drain()
	_, got = env.runAPI(env.alice, id)
	first, _ = got["first_try"].(map[string]any)
	if got["status"] != "passed" || got["repair_state"] != "graded" || got["attempt"] != float64(2) || got["repair"] != nil || first["status"] != "failed" || got["hidden_result"].(map[string]any)["passed"] != float64(6) {
		t.Fatalf("repaired run: %v", got)
	}
	// Linked: one run, attempt 1's files kept beside the final ones.
	var n int
	env.db.QueryRow("SELECT count(*) FROM runs WHERE model_name='worker'").Scan(&n)
	dir := filepath.Join(env.c.dataDir, "runs", id)
	a1, _ := os.ReadFile(filepath.Join(dir, "attempt1.trace.jsonl"))
	a1patch, _ := os.ReadFile(filepath.Join(dir, "attempt1.patch"))
	final, _ := os.ReadFile(filepath.Join(dir, "trace.jsonl"))
	finalPatch, _ := os.ReadFile(filepath.Join(dir, "final.patch"))
	if n != 1 || !bytes.Equal(a1, attempt1) || string(a1patch) != almostPatch || !bytes.Equal(final, full) || string(finalPatch) != fixPatch {
		t.Fatalf("linking: %d runs, attempt 1 kept %v/%v, final %v/%v", n, bytes.Equal(a1, attempt1), string(a1patch) == almostPatch, bytes.Equal(final, full), string(finalPatch) == fixPatch)
	}
	var tokens, a1tokens int64
	var a1end string
	env.db.QueryRow("SELECT tokens_total,attempt1_tokens_total,attempt1_end_reason FROM runs WHERE id=?", id).Scan(&tokens, &a1tokens, &a1end)
	if tokens != 1500 || a1tokens != 1000 || a1end != "done" {
		t.Fatalf("totals: run %d, attempt 1 %d (%s)", tokens, a1tokens, a1end)
	}
	// The Score counts the post-repair result; the first try is logged.
	if rate := rateOf(benchRows(t, env.get("/c/abc-001?preset=minimal")), "worker"); rate != "1/1" {
		t.Fatalf("board after the repair: %q", rate)
	}
	// The report names the failing hidden tests: only the run's owner sees it, on the run
	// page section and in the conversation; anyone else sees that it is hidden.
	failing := html.EscapeString("- dates > keeps leap days: AssertionError: expected undefined to be '2024-02-29'")
	owner, cache := env.getAs("alice", "/r/"+id)
	for _, want := range []string{"Attempt 2, the repair round.", "HARNESS · REPAIR", failing, "Reviewer's report, as sent to the model", "Repair round", "<dt>First try</dt><dd class=\"big\">FAILED", ">used<", "1,000 tokens"} {
		if !strings.Contains(owner, want) {
			t.Errorf("owner's run page lacks %q", want)
		}
	}
	if cache != "private, no-store" {
		t.Errorf("owner's run page Cache-Control %q", cache)
	}
	for viewer, page := range map[string]string{"signed out": env.get("/r/" + id), "bob": func() string { p, _ := env.getAs("bob", "/r/"+id); return p }()} {
		if strings.Contains(page, failing) || strings.Contains(page, "keeps leap days") || strings.Contains(page, "rejects 30 February") || strings.Contains(page, "as sent to the model") {
			t.Errorf("%s: run page shows the reviewer's report", viewer)
		}
		for _, want := range []string{"Attempt 2, the repair round.", "HARNESS · REPAIR", html.EscapeString(reportHidden), "only the run&#39;s owner can see it", ">used<", "1,000 tokens"} {
			if !strings.Contains(page, want) {
				t.Errorf("%s: run page lacks %q", viewer, want)
			}
		}
	}
	for _, page := range []string{owner, env.get("/r/" + id)} {
		if strings.Contains(page, html.EscapeString(hiddenSecret)) || strings.Contains(page, hiddenSecret) {
			t.Error("run page leaks the hidden source")
		}
	}
	profile := env.get("/model/worker")
	// The overview has no First try card any more (Hugo, 2026-12-13): the run page tells it.
	if !strings.Contains(profile, "<h1>worker</h1>") || strings.Contains(profile, "First try</a></dt>") || strings.Contains(profile, "run repaired") {
		t.Fatal("the model profile must render, without a First try card")
	}
}

// The repair upload's checks: the fields come in pairs with bench, the trace must continue
// attempt 1 as stored and open with the server's report, the repair keeps its own nudge
// budget, and a run with no open offer (none made, or past the window) is closed.
func TestRepairUploadChecks(t *testing.T) {
	env := newRepairEnv(t)
	id, attempt1, repairID, report := env.offered(benchOpts{})
	post := func(trace []byte, fields ...string) (int, string) {
		t.Helper()
		status, v := env.post(env.alice, "abc-001", trace, []byte(fixPatch), fields...)
		e, _ := v["error"].(map[string]any)
		code, _ := e["code"].(string)
		return status, code
	}
	full := repairTrace(attempt1, id, repairID, report, []byte(fixPatch))
	untested := benchRules023.NudgeUntested
	for _, tc := range []struct {
		name   string
		trace  []byte
		fields []string
		status int
		code   string
	}{
		{"repair_of without repair_id", full, []string{"bench", "1", "repair_of", id}, 400, "invalid_request"},
		{"repair_id without repair_of", full, []string{"bench", "1", "repair_id", repairID}, 400, "invalid_request"},
		{"without bench", full, []string{"repair_of", id, "repair_id", repairID}, 400, "invalid_request"},
		{"unknown run", full, []string{"bench", "1", "repair_of", "nosuchrun000000000000000", "repair_id", repairID}, 404, "run_not_found"},
		{"attempt 1 edited", bytes.Replace(full, []byte(`"text":"Done."`), []byte(`"text":"Done!"`), 1), []string{"bench", "1", "repair_of", id, "repair_id", repairID}, 400, "invalid_trace"},
		{"another report", bytes.Replace(full, []byte("These failed:"), []byte("These broke:"), 1), []string{"bench", "1", "repair_of", id, "repair_id", repairID}, 400, "invalid_trace"},
		{"report sent as text the server did not write", repairTrace(attempt1, id, repairID, report+" Hint: dates.", []byte(fixPatch)), []string{"bench", "1", "repair_of", id, "repair_id", repairID}, 400, "invalid_trace"},
		{"four repair nudges", repairTrace(attempt1, id, repairID, report, []byte(fixPatch), untested, untested, untested, untested), []string{"bench", "1", "repair_of", id, "repair_id", repairID}, 400, "invalid_bench_run"},
		{"a free-text message after the report", repairTrace(attempt1, id, repairID, report, []byte(fixPatch), "Look at February."), []string{"bench", "1", "repair_of", id, "repair_id", repairID}, 400, "invalid_bench_run"},
	} {
		if status, code := post(tc.trace, tc.fields...); status != tc.status || code != tc.code {
			t.Errorf("%s: %d %s, want %d %s", tc.name, status, code, tc.status, tc.code)
		}
	}
	// Three repair nudges are within the repair's own budget, after attempt 1's.
	if status, code := post(repairTrace(attempt1, id, repairID, report, []byte(fixPatch), untested, untested, untested), "bench", "1", "repair_of", id, "repair_id", repairID); status != 202 {
		t.Fatalf("three repair nudges: %d %s", status, code)
	}
	// A plain 0.3.0-dev upload cannot carry a report of its own.
	o := on030(benchOpts{patch: []byte(fixPatch)})
	selfMade := bytes.Replace(benchTrace(o), []byte(`{"event":"run.end"`), []byte(`{"event":"harness.msg","kind":"repair","text":"A reviewer ran more tests on your work. These failed:\n- x: y\nFix the code so they pass. You cannot see these tests.","turn":2}`+"\n"+`{"event":"run.end"`), 1)
	if !bytes.Contains(selfMade, []byte(`"kind":"repair"`)) {
		t.Fatal("the self-made report was not inserted")
	}
	if status, code := post(selfMade, "bench", "1"); status != 400 || code != "invalid_bench_run" {
		t.Fatalf("self-made report: %d %s", status, code)
	}
	// A run that got no offer is closed: it passed, or failed its public tests.
	for _, patch := range []string{fixPatch, rejectPatch} {
		o := on030(benchOpts{patch: []byte(patch)})
		trace := benchTrace(o)
		status, v := env.post(env.alice, "abc-001", trace, o.patch, "bench", "1")
		if status != 202 {
			t.Fatalf("upload %q: %d %v", patch, status, v)
		}
		other := v["run_id"].(string)
		env.drain()
		if _, got := env.runAPI(env.alice, other); got["repair_state"] != "none" || got["repair"] != nil || got["attempt"] != float64(1) {
			t.Fatalf("%q: %v", patch, got)
		}
		if status, code := post(repairTrace(trace, other, "x", "y", []byte(fixPatch)), "bench", "1", "repair_of", other, "repair_id", "x"); status != 409 || code != "repair_closed" {
			t.Fatalf("repair of a run with no offer: %d %s", status, code)
		}
	}
	// A repair that never comes back: the run stays failed with attempt 1's grade, and after
	// the window the offer reads expired and is closed.
	id2, attempt2, repairID2, report2 := env.offered(benchOpts{})
	if _, e := env.db.Exec("UPDATE runs SET repair_offered_at=? WHERE id=?", time.Now().Add(-repairWindow-time.Minute).UnixNano(), id2); e != nil {
		t.Fatal(e)
	}
	if _, got := env.runAPI(env.alice, id2); got["repair_state"] != "expired" || got["repair"] != nil || got["status"] != "failed" {
		t.Fatalf("expired offer: %v", got)
	}
	if status, code := post(repairTrace(attempt2, id2, repairID2, report2, []byte(fixPatch)), "bench", "1", "repair_of", id2, "repair_id", repairID2); status != 409 || code != "repair_closed" {
		t.Fatalf("expired repair: %d %s", status, code)
	}
	if page := env.get("/r/" + id2); !strings.Contains(page, "not returned") {
		t.Fatal("the expired run's page does not say the repair never came back")
	}
}

// A run that timed out or hit a cap is not sent back, even with hidden tests failing.
func TestRepairNotOfferedAfterTimeoutOrCap(t *testing.T) {
	env := newRepairEnv(t)
	for _, reason := range []string{"timeout", "cap_hit"} {
		o := on030(benchOpts{patch: []byte(almostPatch), reason: reason})
		if reason == "cap_hit" {
			o.endFields = map[string]any{"cap": "max_turns"}
		}
		status, v := env.post(env.alice, "abc-001", benchTrace(o), o.patch, "bench", "1")
		if status != 202 {
			t.Fatalf("%s upload: %d %v", reason, status, v)
		}
		env.drain()
		if _, got := env.runAPI(env.alice, v["run_id"].(string)); got["status"] != "failed" || got["repair_state"] != "none" || got["repair"] != nil {
			t.Fatalf("%s: %v", reason, got)
		}
	}
}

// bench_rules.repair must be the harness's exactly, and only 0.3.0-dev on has it.
func TestRepairRulesChecked(t *testing.T) {
	env := newRepairEnv(t)
	changed := repairRulesJSON()
	changed["wall_seconds"] = 900
	extra := repairRulesJSON()
	extra["hint"] = "x"
	without := rules030()
	delete(without, "repair")
	noCount := rules030()
	delete(noCount, "token_count")
	rawCount := rules030()
	rawCount["token_count"] = "reported"
	noQuote := rules030()
	delete(noQuote, "reply_cut_thinking_chars")
	for _, tc := range []struct {
		name string
		o    benchOpts
	}{
		{"0.3.0-dev without repair", benchOpts{harness: "0.3.0-dev", start: map[string]any{"bench_rules": without, "engine_version": "0.40.21"}}},
		{"0.3.0-dev with a longer repair", on030(benchOpts{start: map[string]any{"bench_rules": func() map[string]any { r := rules030(); r["repair"] = changed; return r }()}})},
		{"0.3.0-dev with an unknown repair field", on030(benchOpts{start: map[string]any{"bench_rules": func() map[string]any { r := rules030(); r["repair"] = extra; return r }()}})},
		{"0.2.5-dev with repair", benchOpts{harness: "0.2.5-dev", start: map[string]any{"bench_rules": func() map[string]any { r := rules025(); r["repair"] = repairRulesJSON(); return r }(), "engine_version": "0.40.21"}}},
		{"0.3.0-dev on another engine", on030(benchOpts{start: map[string]any{"engine_version": "0.40.18"}})},
		{"0.3.0-dev without token_count", on030(benchOpts{start: map[string]any{"bench_rules": noCount}})},
		{"0.3.0-dev with another token_count", on030(benchOpts{start: map[string]any{"bench_rules": rawCount}})},
		{"0.3.0-dev without reply_cut_thinking_chars", on030(benchOpts{start: map[string]any{"bench_rules": noQuote}})},
		{"0.2.5-dev with token_count", benchOpts{harness: "0.2.5-dev", start: map[string]any{"bench_rules": func() map[string]any { r := rules025(); r["token_count"] = "new"; return r }(), "engine_version": "0.40.21"}}},
	} {
		tc.o.patch = []byte(fixPatch)
		status, v := env.post(env.alice, "abc-001", benchTrace(tc.o), tc.o.patch, "bench", "1")
		if e, _ := v["error"].(map[string]any); status != 400 || e["code"] != "invalid_bench_run" {
			t.Errorf("%s: %d %v", tc.name, status, v)
		}
	}
}

// The grader takes a 0.3.0-dev run first among benchmark runs: its CLI waits for the grade.
func TestRepairRunsGradedFirst(t *testing.T) {
	env := newRepairEnv(t)
	older := on025(benchOpts{patch: []byte(fixPatch)})
	if status, v := env.post(env.alice, "abc-001", benchTrace(older), older.patch, "bench", "1"); status != 202 {
		t.Fatalf("0.2.5-dev upload: %d %v", status, v)
	}
	waiting := on030(benchOpts{patch: []byte(fixPatch)})
	status, v := env.post(env.bob, "abc-001", benchTrace(waiting), waiting.patch, "bench", "1")
	if status != 202 {
		t.Fatalf("0.3.0-dev upload: %d %v", status, v)
	}
	job, ok, e := env.g.claimNext()
	if e != nil || !ok || job.id != v["run_id"] || job.harness != "0.3.0-dev" {
		t.Fatalf("claimed %+v %v %v, want the 0.3.0-dev run %v", job, ok, e, v["run_id"])
	}
	if repairHarnesses() != "('','0.3.0-dev','0.3.1-dev','0.3.2-dev','0.3.3-dev','0.3.4-dev','0.3.5-dev','0.3.6-dev','0.3.7-dev','0.3.8-dev')" {
		t.Fatalf("repair harnesses: %s", repairHarnesses())
	}
}

// Boards with 0.2.5-dev and 0.3.0-dev runs mixed: with a floor, a seed counts once on its
// newest harness, and a repaired 0.3.0-dev run counts with its post-repair result; older
// runs are unchanged; /api/rounds gives each model its first-try record.
func TestRepairBoardsMixedHarnesses(t *testing.T) {
	env := newRepairEnv(t)
	floor(t, "0.2.5-dev", "strict")
	v2Rounds(t, "abc-001", "", "")
	// Seeds 1 to 3 on 0.2.5-dev all fail; seeds 1 and 2 are rerun on 0.3.0-dev: seed 1 is
	// repaired, seed 2 passes at once.
	for seed := int64(1); seed <= 3; seed++ {
		env.bench(env.alice, on025(benchOpts{patch: []byte(almostPatch), model: "mixed", seed: seed}))
	}
	if rate := rateOf(benchRows(t, env.get("/c/abc-001?preset=minimal")), "mixed"); rate != "0/3" {
		t.Fatalf("0.2.5-dev only: %q", rate)
	}
	id, attempt1, repairID, report := env.offered(benchOpts{model: "mixed", seed: 1})
	if rate := rateOf(benchRows(t, env.get("/c/abc-001?preset=minimal")), "mixed"); rate != "0/3" {
		t.Fatalf("seed 1 offered: %q", rate)
	}
	if status, v := env.post(env.alice, "abc-001", repairTrace(attempt1, id, repairID, report, []byte(fixPatch)), []byte(fixPatch), "bench", "1", "repair_of", id, "repair_id", repairID); status != 202 {
		t.Fatalf("repair: %d %v", status, v)
	}
	env.drain()
	env.bench(env.alice, on030(benchOpts{patch: []byte(fixPatch), model: "mixed", seed: 2}))
	if rate := rateOf(benchRows(t, env.get("/c/abc-001?preset=minimal")), "mixed"); rate != "2/3" {
		t.Fatalf("mixed board: %q, want 2/3 (seed 1 repaired, seed 2 first try, seed 3 on 0.2.5-dev)", rate)
	}
	if rate := rateOf(benchRows(t, env.get("/bench")), "mixed"); !strings.HasPrefix(rate, "2/3") {
		t.Fatalf("/bench: %q", rate)
	}
	if page := env.get("/r/" + id); strings.Contains(page, "not counted") {
		t.Fatal("the repaired run says not counted")
	}
	res, e := http.Get(env.srv.URL + "/api/rounds?model=mixed")
	if e != nil {
		t.Fatal(e)
	}
	var v struct {
		Model roundsModel `json:"model"`
	}
	json.NewDecoder(res.Body).Decode(&v)
	res.Body.Close()
	// First try: seed 1 failed, seed 2 passed, seed 3 (0.2.5-dev, attempt 1 only) failed.
	if m := v.Model; m.FirstTrySolved != 1 || m.FirstTryRuns != 3 || m.RepairedRuns != 1 || m.FirstTryRate < 0.333 || m.FirstTryRate > 0.334 {
		t.Fatalf("/api/rounds first try: %+v", m)
	}
	all := env.get("/api/rounds")
	if !strings.Contains(all, `"first_try_solve_rate"`) || !strings.Contains(all, `"0.3.0-dev"`) {
		t.Fatalf("/api/rounds: %s", all)
	}
	// Floor unset: every run counts again, the 0.2.5-dev seeds 1 and 2 too.
	floor(t, "", "")
	if rate := rateOf(benchRows(t, env.get("/c/abc-001?preset=minimal")), "mixed"); rate != "2/5" {
		t.Fatalf("no floor: %q", rate)
	}
}

// Failure messages as the challenge runners really print them (taken from graded workspaces
// on Dec 4) and the line each one becomes in the repair report.
func TestCleanFailureRunnerOutput(t *testing.T) {
	flutter := "Test failed. See exception logs above.\nThe test description was: added item appears in the list\n" +
		"══╡ EXCEPTION CAUGHT BY FLUTTER TEST FRAMEWORK ╞════════════════════════════════════════════════════\n" +
		"The following TestFailure was thrown running a test:\nExpected: exactly one matching candidate\n" +
		"  Actual: _AncestorWidgetFinder:<Found 0 widgets with type \"ListTile\" that are ancestors of widgets\nwith text \"milk\": []>\n" +
		"   Which: means none were found but one was expected\n\nWhen the exception was thrown, this was the stack:\n" +
		"#4      main.<anonymous closure> (file:///tmp/puddle-flutter.cgM7L7kn/repo/test/challenge_test.dart:15:5)\n<asynchronous suspension>\n" +
		"#5      testWidgets.<anonymous closure>.<anonymous closure> (package:flutter_test/src/widget_tester.dart:192:15)\n<asynchronous suspension>\n" +
		"#6      TestWidgetsFlutterBinding._runTestBody (package:flutter_test/src/binding.dart:1953:5)\n<asynchronous suspension>\n<asynchronous suspension>\n" +
		"(elided one frame from package:stack_trace)\n\nThis was caught by the test expectation on the following line:\n" +
		"  file:///tmp/puddle-flutter.cgM7L7kn/repo/test/challenge_test.dart line 15\nThe test description was:\n  added item appears in the list\n" +
		"════════════════════════════════════════════════════════════════════════════════════════════════════\n"
	cases := []struct {
		name, message, want string
		hidden              []string
	}{
		// sql-001 test_zero_total, from the runner before this fix: the traceback's last line
		// is the ndiff marker, which says nothing.
		{"python-old-marker", "?             ^", "failed", nil},
		// The same test with the fixed runner: the "?" marker lines of the diff are dropped.
		{"python-lists-differ", "AssertionError: Lists differ: [('Ana', 1, None)] != [('Ana', 0, 0)]\n\nFirst differing element 0:\n('Ana', 1, None)\n('Ana', 0, 0)\n\n- [('Ana', 1, None)]\n?          ^  ^^^^\n\n+ [('Ana', 0, 0)]\n?          ^  ^",
			"AssertionError: Lists differ: [('Ana', 1, None)] != [('Ana', 0, 0)] First differing element 0: ('Ana', 1, None) ('Ana', 0, 0) - [('Ana', 1, None)] + [('Ana', 0, 0)]", nil},
		{"python-tuples-msg", "AssertionError: Tuples differ: (1, 3, 8000) != (1, 3, 4000)\n\nFirst differing element 2:\n8000\n4000\n\n- (1, 3, 8000)\n?        ^\n\n+ (1, 3, 4000)\n?        ^\n : ('Lisbon', '2026-03-03')",
			"AssertionError: Tuples differ: (1, 3, 8000) != (1, 3, 4000) First differing element 2: 8000 4000 - (1, 3, 8000) + (1, 3, 4000) : ('Lisbon', '2026-03-03')", nil},
		{"python-import-error", "ImportError: Failed to import test module: test_files: SyntaxError: invalid syntax",
			"ImportError: Failed to import test module: test_files: SyntaxError: invalid syntax", nil},
		// An old-runner import failure quoted the hidden test's source; that line stays out.
		{"python-hidden-source", "ImportError: Failed to import test module: test_files\nTraceback (most recent call last):\n  File \"/tmp/x/secret/tests/grade/test_files.py\", line 3, in <module>\n    from files import resolve\nImportError: cannot import name 'resolve' from 'files'",
			"ImportError: Failed to import test module: test_files ImportError: cannot import name 'resolve' from 'files'", []string{"from files import resolve"}},
		{"go-test-failure", "=== RUN   TestEveryItemOnce\n    todos_test.go:52: size 1: all pages = [{1 one} {1 one} {2 two}], want each item exactly once\n--- FAIL: TestEveryItemOnce (0.00s)",
			"size 1: all pages = [{1 one} {1 one} {2 two}], want each item exactly once", nil},
		{"go-build-failure", "No tests discovered or go test failed: # example.com/todos/src [example.com/todos/src.test]\nsrc/todos.go:59:28: cannot use \"x\" (untyped string constant) as int value in return statement\nFAIL\texample.com/todos/src [build failed]",
			"No tests discovered or go test failed: # example.com/todos/src [example.com/todos/src.test] src/todos.go:59:28: cannot use \"x\" (untyped string constant) as int value in return statement FAIL example.com/todos/src [build failed]", nil},
		{"flutter-test-failure", flutter,
			"Expected: exactly one matching candidate Actual: _AncestorWidgetFinder:<Found 0 widgets with type \"ListTile\" that are ancestors of widgets with text \"milk\": []> Which: means none were found but one was expected", nil},
		{"dart-expect", "Expected: '1:05:09'\n  Actual: '1:65:9'\n   Which: is different.\n          Expected: 1:05:09\n            Actual: 1:65:9\n                      ^\n           Differ at offset 2\n\n",
			"Expected: '1:05:09' Actual: '1:65:9' Which: is different. Expected: 1:05:09 Actual: 1:65:9 Differ at offset 2", nil},
		{"vitest", "AssertionError: expected \"vi.fn()\" to be called 2 times, but got 6 times",
			"AssertionError: expected \"vi.fn()\" to be called 2 times, but got 6 times", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := cleanFailure(tc.message, tc.hidden); got != tc.want {
				t.Fatalf("cleanFailure:\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}
