package main

import (
	"database/sql"
	"net/url"
	"strings"
	"testing"
)

// nbsp turns each "~" of a test's expected text into the no-break space the page writes.
func nbsp(s string) string { return strings.ReplaceAll(s, "~", "\u00a0") }

// A no-patch run whose edits all failed says so, never that the model never edited a file: on
// the run page's verdict, its Final patch box and the profiles, with each failed tool call
// marked in the conversation. A run that made no edit keeps "never edited a file".
func TestNoPatchSaysEditsFailed(t *testing.T) {
	env := newBenchEnv(t)
	call := map[string]any{"event": "tool.call", "name": "edit_file", "arguments": map[string]any{"path": "src/a.js", "old_text": "x", "new_text": "y"}}
	failed := map[string]any{"event": "tool.result", "name": "edit_file", "output": "error: old_text not found in src/a.js", "bytes": 38, "truncated": false}
	read := map[string]any{"event": "tool.call", "name": "read_file", "arguments": map[string]any{"path": "src/a.js"}}
	readResult := map[string]any{"event": "tool.result", "name": "read_file", "output": "x", "bytes": 1, "truncated": false}
	tried := env.bench(env.alice, benchOpts{model: "np", late: []map[string]any{read, readResult, call, failed, call, failed}})
	never := env.bench(env.alice, benchOpts{model: "np"})
	page := env.get("/r/" + tried)
	for _, want := range []string{
		"FAILED · No patch<small>No edit succeeded (2 attempts failed), so there was nothing to test.</small>",
		`<h2 class="section-label">Final patch</h2><pre class="diff empty">No patch: no edit succeeded (2 attempts failed).</pre>`,
		`<summary>edit_file · src/a.js · <span class="bad">failed</span></summary>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("failed-edit run page lacks %q", want)
		}
	}
	if strings.Contains(page, "never edited") || strings.Contains(page, `<summary>read_file · src/a.js · <span class="bad">`) || strings.Count(page, `<span class="bad">failed</span></summary>`) != 2 {
		t.Error("only the failed calls are marked, and the run must not say the model never edited a file")
	}
	model := env.get("/model/np")
	if !strings.Contains(model, `title="no edit succeeded (2 attempts failed)">No patch</a>`) || !strings.Contains(model, ": failed, no patch: no edit succeeded (2 attempts failed)") || !strings.Contains(model, ": failed, no patch: the model never edited a file") {
		t.Error("the model's run history and seed dots give each run's own reason")
	}
	if page = env.get("/r/" + never); !strings.Contains(page, "No patch: the model never edited a file.</pre>") || strings.Contains(page, "attempts failed") {
		t.Error("a run with no edit keeps never edited a file")
	}
	for tally, want := range map[editTally]string{
		{}:                                     "no edit took effect",
		{Known: true}:                          "the model never edited a file",
		{Attempts: 1, Failed: 1, Known: true}:  "no edit succeeded (1 attempt failed)",
		{Attempts: 3, Failed: 1, Known: true}:  "no edit took effect",
		{Attempts: 2, Applied: 2, Known: true}: "its edits left no change",
	} {
		if got := tally.noPatchWhy(); got != want {
			t.Errorf("%+v: %q, want %q", tally, got, want)
		}
	}
	if about := env.get("/about"); !strings.Contains(about, "Either the model never edited a file, or every edit it tried failed") {
		t.Error("the glossary covers failed edits")
	}
}

// The Machine card's reason says what kept a busy run from being quiet, or that a quiet run met
// both parts of the rule, in cores and minutes, and a quiet run's peak over the limit reads as
// allowed rather than as a contradiction.
func TestMachineWhyStatesTheRule(t *testing.T) {
	stored := func(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }
	quietCPU := `"load_max":3,"load_median":2,"other_cpu_max":150,"other_cpu_median":40,"samples":30,"foreign_gpu_procs":0,"quiet":true`
	for record, want := range map[string]string{
		`{"machine":{` + quietCPU + `},"quiet_gate":{"waited_ms":600000,"timed_out":true,"reason":"quiet for 42s of the 1m0s needed"}}`:                                                        "the machine never stayed quiet for a full minute before the run (quiet for only 42~s of the 1~min needed when the 10~min wait ran out)",
		`{"machine":{` + quietCPU + `},"quiet_gate":{"waited_ms":90000,"timed_out":true,"reason":"other programs use 2.4 cores, needs below 2.0 (busiest pid 9: cpu 131.4%)"}}`:                "the machine never stayed quiet for a full minute before the run: when the 1~min~30~s wait ran out, other programs were using 2.4 cores (limit 2.0); busiest other program: 1.3 cores",
		`{"machine":{"load_max":9,"load_median":5,"other_cpu_max":400,"other_cpu_median":300,"samples":9,"foreign_gpu_procs":2,"quiet":false},"quiet_gate":{"waited_ms":0,"timed_out":false}}`: "it got busy during the run: 2 other model apps were busy and other programs used 3.0 cores (median, limit 2.0)",
		`{"machine":{` + quietCPU + `},"quiet_gate":{"waited_ms":42000,"timed_out":false}}`:                                                                                                    "the machine was quiet for a full minute before the run, and other programs stayed under 2.0 cores during it (peak 1.5)",
		`{"machine":{"load_max":3,"load_median":2,"other_cpu_max":250,"other_cpu_median":50,"samples":30,"foreign_gpu_procs":0,"quiet":true},"quiet_gate":{"waited_ms":0,"timed_out":false}}`:  "the machine was quiet for a full minute before the run, and other programs' median stayed under 2.0 cores during it (peak 2.5: short peaks over the limit are allowed)",
		`{"machine":{` + quietCPU + `}}`: "other programs stayed under 2.0 cores during the run (peak 1.5)",
		`{"machine":{"load_max":3,"load_median":2,"samples":30,"foreign_gpu_procs":0,"quiet":true}}`: "the system load (1-min avg) stayed under 6 during the run, by the older rule",
		`{"quiet_gate":{"waited_ms":0,"timed_out":false}}`:                                           "",
	} {
		if got := machineWhy(stored(record)); got != nbsp(want) {
			t.Errorf("%s:\n got %q\nwant %q", record, got, nbsp(want))
		}
	}
	if got := machineText(stored(`{"quiet_gate":{"waited_ms":600000,"timed_out":true,"reason":"quiet for 42s of the 1m0s needed"}}`)); got != nbsp("machine not sampled · waited~10~min for a quiet minute, then ran anyway (quiet for only 42~s of the 1~min needed)") {
		t.Errorf("an unsampled run's gate reason: %q", got)
	}
	if about := newBenchEnv(t).get("/about"); !strings.Contains(about, "<strong>Before it</strong>, the machine stayed quiet for a full minute in a row") || !strings.Contains(about, "so a short peak above 2 cores is allowed") || !strings.Contains(about, "2 hours by default") {
		t.Error("the glossary states both parts of the quiet rule")
	}
}

// With a model filter, the record history is that model's own progression on the board, even
// when the board ranks none of its runs, and says whose it is; with none it says why.
func TestModelFilteredRecordHistory(t *testing.T) {
	env := newBenchEnv(t)
	patch := []byte(fixPatch)
	at := int64(1_700_000_000_000_000_000)
	bench := func(o benchOpts) string {
		id := env.bench(env.alice, o)
		at += 1_000_000_000
		if _, e := env.db.Exec("UPDATE runs SET completed_at=?,submitted_at=? WHERE id=?", at, at, id); e != nil {
			t.Fatal(e)
		}
		return id
	}
	other := bench(benchOpts{model: "fast-model", patch: patch, ms: 2000, endFields: quietMachine(true)})
	busySlow := bench(benchOpts{model: "qwen3:8b", patch: patch, ms: 60000, endFields: quietMachine(false)})
	busyFast := bench(benchOpts{model: "qwen3:8b", patch: patch, ms: 54600, endFields: quietMachine(false)})
	busySlower := bench(benchOpts{model: "qwen3:8b", patch: patch, ms: 70000, endFields: quietMachine(false)})
	ornithMore := bench(benchOpts{model: "ornith:35b", patch: patch, tokens: 3000, endFields: quietMachine(true)})
	ornithLess := bench(benchOpts{model: "ornith:35b", patch: patch, tokens: 2000, endFields: quietMachine(true)})
	bench(benchOpts{model: "never-passes", patch: []byte(almostPatch)})
	if _, e := env.db.Exec("UPDATE runs SET active_params=NULL WHERE model_name='ornith:35b'"); e != nil {
		t.Fatal(e)
	}
	history := func(path string) string {
		page := env.get(path)
		i := strings.Index(page, `<section class="records">`)
		if i < 0 {
			t.Fatalf("%s has no record history", path)
		}
		return page[i : i+strings.Index(page[i:], "</section>")]
	}
	fastest := history("/c/abc-001?model=" + url.QueryEscape("qwen3:8b"))
	if !strings.Contains(fastest, `<h2 class="section-label table-title">Record history for qwen3:8b</h2>`) || !strings.Contains(fastest, "/r/"+busySlow) || !strings.Contains(fastest, "/r/"+busyFast) || strings.Contains(fastest, "/r/"+busySlower) || strings.Contains(fastest, "/r/"+other) {
		t.Errorf("qwen3:8b's busy-only Fastest history: %s", fastest)
	}
	if !strings.Contains(fastest, `<span class="margin">(-5.4`) || strings.Count(fastest, `>busy</a>)`) != 2 || strings.Contains(fastest, "No passing runs") {
		t.Errorf("qwen3:8b's records are marked busy with their margin: %s", fastest)
	}
	// A later quiet run is ranked, so it is a record however slow, with no margin over busy runs.
	quiet := bench(benchOpts{model: "qwen3:8b", patch: patch, ms: 80000, endFields: quietMachine(true)})
	fastest = history("/c/abc-001?model=" + url.QueryEscape("qwen3:8b"))
	if i := strings.Index(fastest, "/r/"+quiet); i < 0 || strings.Contains(fastest[i:], `class="margin"`) {
		t.Errorf("a first ranked run is a record without a margin: %s", fastest)
	}
	if all := history("/c/abc-001"); strings.Contains(all, "/r/"+busySlow) || strings.Contains(all, "/r/"+busyFast) || !strings.Contains(all, "/r/"+other) || strings.Contains(all, "Record history for") {
		t.Errorf("the unfiltered history keeps to ranked runs: %s", all)
	}
	compute := history("/c/abc-001?sort=compute&model=" + url.QueryEscape("ornith:35b"))
	if !strings.Contains(compute, "Record history for ornith:35b") || !strings.Contains(compute, "/r/"+ornithMore) || !strings.Contains(compute, "/r/"+ornithLess) || !strings.Contains(compute, "compute n/a · 2,000 tokens") || !strings.Contains(compute, `<span class="margin">(-1,000 tokens)</span>`) {
		t.Errorf("ornith:35b's Least compute history with unknown compute: %s", compute)
	}
	if empty := history("/c/abc-001?sort=tokens&model=never-passes"); !strings.Contains(empty, "Record history for never-passes") || !strings.Contains(empty, `<p class="muted">never-passes has no passing run on this board.</p>`) {
		t.Errorf("a model with no pass says so: %s", empty)
	}
}

// Small fixes from the round 16 review: the Fewest tokens explainer, phone size tabs that wrap,
// tie wording, the sampler kept whole, a timed-out empty reply, the compute rank's reason and
// the glossary's two kinds of source build.
func TestSiteReview16SmallFixes(t *testing.T) {
	env := newBenchEnv(t)
	solved := env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch), seed: 4242, start: map[string]any{"sampler": map[string]any{"top_p": 0.95, "seed": 4242}}})
	explainer := `<p>Fewest tokens ranks by <a href="/about#tokens" target="_top">input + output tokens</a> per solved run. The same on any hardware.</p>`
	if !strings.Contains(infoTip(env.get("/c/abc-001?sort=tokens"), "How this board works"), explainer) || strings.Contains(env.get("/c/abc-001?sort=time"), "Fewest tokens ranks") || strings.Contains(env.get("/c/abc-001?sort=compute"), "Fewest tokens ranks") {
		t.Error("only the Fewest tokens board has its explainer")
	}
	if board := env.get("/c/abc-001"); !strings.Contains(board, `<nav class="tabs size-tabs" aria-label="Model size">`) {
		t.Error("the size tabs carry their class")
	}
	if rules := cssRules(t); !hasRule(rules, phoneMedia, ".tabs.size-tabs", "flex-wrap:wrap", "overflow:visible") {
		t.Error("on a phone the size tabs wrap instead of scrolling")
	}
	row := func(id string, solved, graded int) modelChallengeRow {
		return modelChallengeRow{ID: id, BoardURL: "/c/" + id, Solved: solved, Graded: graded, rate: float64(solved) / float64(graded)}
	}
	if p := ratePick([]modelChallengeRow{row("a-001", 3, 3), row("b-001", 2, 2), row("c-001", 1, 3)}, true); p.Detail != "tied at 100% solved with 1 other challenge" {
		t.Errorf("a tie of 3/3 and 2/2: %q", p.Detail)
	}
	if page := env.get("/r/" + solved); !strings.Contains(page, nbsp("top_p~0.95")) {
		t.Error("the sampler keeps each key with its value")
	}
	empty := map[string]any{"event": "llm.response", "text": "", "prompt_eval_count": 0, "eval_count": 0, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0}
	timedOut := env.get("/r/" + env.bench(env.alice, benchOpts{model: "m", reason: "timeout", late: []map[string]any{empty}}))
	if !strings.Contains(timedOut, `<p class="muted empty-response">empty response: timed out before the model answered</p>`) || strings.Count(timedOut, "timed out before the model answered") != 1 {
		t.Error("a timed-out empty final reply says the time ran out")
	}
	if done := env.get("/r/" + env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch), late: []map[string]any{empty}})); strings.Contains(done, "timed out before") || !strings.Contains(done, `empty-response" title=`) {
		t.Error("an empty reply in a run that did not time out keeps its plain label")
	}
	about := env.get("/about")
	if !strings.Contains(about, "and the build recorded no version number") || !strings.Contains(about, `<div id="dev-version"><dt>Development build</dt><dd>`) || !strings.Contains(about, "0.4.2-dev is a build on the way to 0.4.2") {
		t.Error("the glossary tells an unreleased build from a development build")
	}
}

// Every page's meta and og:description start with the tagline; the home page, which opens with
// the board, no longer shows it as a headline.
func TestTaglineInMeta(t *testing.T) {
	env := newBenchEnv(t)
	const tagline = "Local models, real coding bugs, server-graded."
	home := env.get("/")
	if strings.Contains(home, "<h1>"+tagline+"</h1>") || strings.Contains(home, "guiding local models") {
		t.Error("the home page has no hero headline")
	}
	for _, path := range []string{"/", "/leaderboard", "/bench", "/about", "/c/abc-001"} {
		page := env.get(path)
		for _, tag := range []string{`<meta name="description" content="` + tagline + ` `, `<meta property="og:description" content="` + tagline + ` `} {
			if !strings.Contains(page, tag) || strings.Count(page, tag) != 1 {
				t.Errorf("%s lacks %s", path, tag)
			}
		}
	}
}
