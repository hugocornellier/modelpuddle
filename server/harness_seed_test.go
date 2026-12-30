package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// rules025 is the bench_rules a 0.2.5-dev run reports: 0.2.4-dev's.
func rules025() map[string]any {
	return map[string]any{"nudge": benchNudge, "nudge_untested": benchRules023.NudgeUntested, "nudge_edited": benchRules023.NudgeEdited, "nudge_thinking_call": benchRules024.NudgeThinkingCall, "max_nudges": 3, "run_timeout_seconds": 900, "request_timeout_seconds": 600}
}

// on025 is a 0.2.5-dev run of o: 0.2.4-dev's rules on the engine it pins, Ollama 0.40.21.
func on025(o benchOpts) benchOpts {
	o.harness = "0.2.5-dev"
	o.start = map[string]any{"bench_rules": rules025(), "engine_version": "0.40.21"}
	return o
}

// Harness 0.2.5-dev is 0.2.4-dev's rules on engine Ollama 0.40.21: the server takes its runs
// only when run.start says they ran there.
func TestBench025NeedsItsEngine(t *testing.T) {
	env := newBenchEnv(t)
	id := env.bench(env.alice, on025(benchOpts{patch: []byte(fixPatch)}))
	if run := env.get("/r/" + id); !strings.Contains(run, "0.2.5-dev") || !strings.Contains(run, "0.40.21") {
		t.Fatal("the 0.2.5-dev run page lacks its harness or engine")
	}
	thinking := benchRules024.NudgeThinkingCall
	env.bench(env.alice, func() benchOpts {
		o := on025(benchOpts{patch: []byte(fixPatch)})
		o.nudges = []string{thinking + " " + benchRules023.NudgeUntested, benchNudge}
		return o
	}())
	for _, tc := range []struct {
		name   string
		engine any
		rules  map[string]any
		want   string
	}{
		{"older engine", "0.40.18", rules025(), `harness 0.2.5-dev runs on engine 0.40.21, but engine_version is "0.40.18"`},
		{"no engine_version", nil, rules025(), `but engine_version is ""`},
		{"engine with a v", "v0.40.21", rules025(), `but engine_version is "v0.40.21"`},
		{"0.2.3-dev rules", "0.40.21", map[string]any{"nudge": benchNudge, "nudge_untested": benchRules023.NudgeUntested, "nudge_edited": benchRules023.NudgeEdited, "max_nudges": 3, "run_timeout_seconds": 900, "request_timeout_seconds": 600}, "bench_rules do not match"},
	} {
		o := benchOpts{patch: []byte(fixPatch), harness: "0.2.5-dev", start: map[string]any{"bench_rules": tc.rules, "engine_version": tc.engine}}
		status, v := env.post(env.alice, "abc-001", benchTrace(o), o.patch, "bench", "1")
		failure, _ := v["error"].(map[string]any)
		message, _ := failure["message"].(string)
		if status != 400 || failure["code"] != "invalid_bench_run" || !strings.Contains(message, tc.want) {
			t.Errorf("%s: %d %v, want invalid_bench_run with %q", tc.name, status, v, tc.want)
		}
	}
	// The older harnesses keep taking any engine.
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch), harness: "0.2.2-dev", start: map[string]any{"engine_version": "0.40.21"}})
}

// With a floor set, a seed counts once, on its newest harness: a rerun on 0.2.5-dev replaces
// the 0.2.4-dev run of the same seed as soon as it is graded, so a model partway through the
// rerun keeps one run per seed (no hole, no double count), and its old run's page says why.
func TestNewestHarnessRunOfASeedCounts(t *testing.T) {
	env := newBenchEnv(t)
	floor(t, "0.2.3-dev", "strict")
	rules024 := map[string]any{"nudge": benchNudge, "nudge_untested": benchRules023.NudgeUntested, "nudge_edited": benchRules023.NudgeEdited, "nudge_thinking_call": benchRules024.NudgeThinkingCall, "max_nudges": 3, "run_timeout_seconds": 900, "request_timeout_seconds": 600}
	old := func(model string, seed int64, patch string) string {
		return env.bench(env.alice, benchOpts{patch: []byte(patch), model: model, seed: seed, harness: "0.2.4-dev", start: map[string]any{"bench_rules": rules024}})
	}
	var olds []string
	for seed := int64(1); seed <= 3; seed++ {
		olds = append(olds, old("mixed", seed, almostPatch))
		old("control", seed, almostPatch)
	}
	// A 0.2.0-dev run (the helper's default harness) is below the floor.
	below := env.bench(env.alice, benchOpts{patch: []byte(fixPatch), model: "mixed", seed: 4})
	board := func() []parsedRow { return benchRows(t, env.get("/c/abc-001?preset=minimal")) }
	check := func(when, mixed, control string) {
		t.Helper()
		rows := board()
		if rateOf(rows, "mixed") != mixed || rateOf(rows, "control") != control {
			t.Fatalf("%s: mixed %q control %q, want %s and %s", when, rateOf(rows, "mixed"), rateOf(rows, "control"), mixed, control)
		}
	}
	check("before the rerun", "0/3", "0/3")
	first := env.bench(env.alice, on025(benchOpts{patch: []byte(fixPatch), model: "mixed", seed: 1}))
	check("one seed rerun", "1/3", "0/3")
	if page := env.get("/model/mixed"); !strings.Contains(page, `<dt>Solved</dt><dd class="big">1/3</dd>`) {
		t.Fatal("one seed rerun: the model page does not count 3 runs")
	}
	if rate := rateOf(benchRows(t, env.get("/bench")), "mixed"); !strings.HasPrefix(rate, "1/3") {
		t.Fatalf("one seed rerun: /bench %q, want 1/3", rate)
	}
	if run := env.get("/r/" + olds[0]); !strings.Contains(run, "not counted: this seed was run again on harness 0.2.5-dev, and the boards count that run instead") {
		t.Fatal("the replaced run's page has no note")
	}
	for _, id := range []string{first, olds[1]} {
		if run := env.get("/r/" + id); strings.Contains(run, "not counted") {
			t.Fatalf("counted run %s says not counted", id)
		}
	}
	if run := env.get("/r/" + below); !strings.Contains(run, "not counted: older harness (0.2.0-dev)") {
		t.Fatal("a run below the floor lost its older-harness note")
	}
	// A run that is not graded (queued, rejected) replaces nothing.
	waiting := benchOpts{patch: []byte(fixPatch), model: "mixed", seed: 2}
	waiting = on025(waiting)
	if status, v := env.post(env.alice, "abc-001", benchTrace(waiting), waiting.patch, "bench", "1"); status != 202 {
		t.Fatalf("queued upload: %d %v", status, v)
	}
	check("a queued rerun", "1/3", "0/3")
	if _, e := env.db.Exec("UPDATE runs SET status='rejected' WHERE model_name='mixed' AND seed=2 AND harness_version='0.2.5-dev'"); e != nil {
		t.Fatal(e)
	}
	check("a rejected rerun", "1/3", "0/3")
	if _, e := env.db.Exec("DELETE FROM runs WHERE model_name='mixed' AND seed=2 AND harness_version='0.2.5-dev'"); e != nil {
		t.Fatal(e)
	}
	// Another model's, or another prompt's, run of the same seed is not this cell's.
	env.bench(env.alice, on025(benchOpts{patch: []byte(fixPatch), model: "other", seed: 3}))
	env.bench(env.alice, on025(benchOpts{patch: []byte(fixPatch), model: "mixed", seed: 3, preset: "guided", text: guidedPrompt}))
	check("other cells' seed 3", "1/3", "0/3")
	// A failed rerun replaces a run too: the newest harness's result is the one that counts.
	env.bench(env.alice, on025(benchOpts{patch: []byte(almostPatch), model: "mixed", seed: 2}))
	env.bench(env.alice, on025(benchOpts{patch: []byte(fixPatch), model: "mixed", seed: 3}))
	check("rerun done", "2/3", "0/3")
	// Unset, the floor leaves every run counted, as before.
	floor(t, "", "")
	check("floor unset", "3/7", "0/3")
}

// In switch mode each side of the floor counts one run per seed, so a newer harness's rerun
// of a seed neither adds a run to the cell nor flips the switch early.
func TestNewestHarnessRunOfASeedInSwitchMode(t *testing.T) {
	env := newBenchEnv(t)
	floor(t, "0.2.4-dev", "switch")
	rules023 := map[string]any{"nudge": benchNudge, "nudge_untested": benchRules023.NudgeUntested, "nudge_edited": benchRules023.NudgeEdited, "max_nudges": 3, "run_timeout_seconds": 900, "request_timeout_seconds": 600}
	rules024 := rules025()
	for seed := int64(1); seed <= 3; seed++ {
		env.bench(env.alice, benchOpts{patch: []byte(almostPatch), seed: seed, harness: "0.2.3-dev", start: map[string]any{"bench_rules": rules023}})
	}
	rate := func() string { return rateOf(benchRows(t, env.get("/c/abc-001?preset=minimal")), "qwen3:8b") }
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch), seed: 1, harness: "0.2.4-dev", start: map[string]any{"bench_rules": rules024}})
	env.bench(env.alice, on025(benchOpts{patch: []byte(fixPatch), seed: 1}))
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch), seed: 2, harness: "0.2.4-dev", start: map[string]any{"bench_rules": rules024}})
	// Three runs at the floor or newer, but two seeds: the older side still counts.
	if got := rate(); got != "0/3" {
		t.Fatalf("two seeds rerun: %q, want 0/3", got)
	}
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch), seed: 3, harness: "0.2.4-dev", start: map[string]any{"bench_rules": rules024}})
	if got := rate(); got != "3/3" {
		t.Fatalf("three seeds rerun: %q, want 3/3", got)
	}
}

// insertRun adds one graded minimal-prompt bench run of model on challenge, on harness, with
// seed, and returns its id.
func (env *roundsEnv) insertRun(model, challenge, harness string, seed int, passed bool) string {
	env.t.Helper()
	env.n++
	status := "failed"
	if passed {
		status = "passed"
	}
	id := fmt.Sprintf("%024d", env.n)
	if _, e := env.db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at,track,preset_id,preset_sha256,seed) VALUES(?,?,'u',?,10,10,20,0,?,'Q4','digest',?,?,'benchmark','minimal',?,?)", id, challenge, status, model, harness, env.n, currentPresetSHA("minimal"), seed); e != nil {
		env.t.Fatal(e)
	}
	return id
}

// roundsOf is /api/rounds' settings and models by name.
func (env *roundsEnv) roundsOf() (string, map[string]roundsModel) {
	env.t.Helper()
	var all struct {
		V2MinHarness string        `json:"v2_min_harness"`
		Models       []roundsModel `json:"models"`
	}
	if e := json.Unmarshal([]byte(env.get("/api/rounds")), &all); e != nil {
		env.t.Fatal(e)
	}
	by := map[string]roundsModel{}
	for _, m := range all.Models {
		by[m.Model] = m
	}
	return all.V2MinHarness, by
}

// The v2 rerun on a new harness: a model keeps complete v2 results all through its rerun, its
// qualifying results stay as they are, and PUDDLE_V2_MIN_HARNESS, once the reruns are done,
// counts only the new harness on the v2 challenges that are not qualifying ones.
func TestV2RerunOnNewHarness(t *testing.T) {
	env := newRoundsEnv(t, "q-001", "n-001")
	v2Rounds(t, "q-001", "q-001,n-001", "20")
	floor(t, "0.2.3-dev", "strict")
	t.Cleanup(func() { setV2Floor("") })
	var stale []string
	var qualifying string
	for seed := 1; seed <= 3; seed++ {
		for _, model := range []string{"alpha", "beta"} {
			if id := env.insertRun(model, "q-001", "0.2.4-dev", seed, seed != 3); model == "beta" && seed == 1 {
				qualifying = id
			}
			id := env.insertRun(model, "n-001", "0.2.4-dev", seed, false)
			if model == "beta" {
				stale = append(stale, id)
			}
		}
	}
	state := func(m roundsModel) string {
		v2 := "-"
		if m.V2Score != nil {
			v2 = fmt.Sprintf("%.2f", *m.V2Score)
		}
		return fmt.Sprintf("q=%t %.2f stage=%q done=%d complete=%t v2=%s", m.QualifyingComplete, m.QualifyingScore, m.Stage, m.V2Done, m.V2Complete, v2)
	}
	_, before := env.roundsOf()
	if !before["alpha"].V2Complete || !before["beta"].V2Complete {
		t.Fatalf("before the rerun: alpha %s, beta %s", state(before["alpha"]), state(before["beta"]))
	}
	rate := func(model string) string { return rateOf(benchRows(t, env.get("/c/n-001?preset=minimal")), model) }
	for seed := 1; seed <= 3; seed++ {
		env.insertRun("alpha", "n-001", "0.2.5-dev", seed, true)
		_, now := env.roundsOf()
		a := now["alpha"]
		if !a.V2Complete || a.V2Done != before["alpha"].V2Done || a.QualifyingScore != before["alpha"].QualifyingScore || a.QualifyingPlace != before["alpha"].QualifyingPlace {
			t.Fatalf("alpha after seed %d: %s, before %s", seed, state(a), state(before["alpha"]))
		}
		if got, want := rate("alpha"), fmt.Sprintf("%d/3", seed); got != want {
			t.Fatalf("alpha n-001 after seed %d: %q, want %q", seed, got, want)
		}
		if b, was := now["beta"], before["beta"]; !b.V2Complete || b.V2Done != was.V2Done || b.Stage != was.Stage || b.QualifyingScore != was.QualifyingScore {
			t.Fatalf("beta changed with alpha's rerun: %s, before %s", state(now["beta"]), state(before["beta"]))
		}
	}
	if rate("beta") != "0/3" {
		t.Fatalf("beta n-001: %q", rate("beta"))
	}
	// The v2 floor leaves beta's 0.2.4-dev runs out of v2's new challenge only.
	if e := setV2Floor("0.2.5-dev"); e != nil {
		t.Fatal(e)
	}
	floorSetting, now := env.roundsOf()
	if floorSetting != "0.2.5-dev" {
		t.Fatalf("v2_min_harness %q", floorSetting)
	}
	b := now["beta"]
	if b.V2Complete || b.Stage != "v2 in progress" || b.QualifyingScore != before["beta"].QualifyingScore || !b.QualifyingComplete {
		t.Fatalf("beta under the v2 floor: %s", state(b))
	}
	if a := now["alpha"]; !a.V2Complete {
		t.Fatalf("alpha under the v2 floor: %s", state(a))
	}
	if rate("beta") != "" || rate("alpha") != "3/3" {
		t.Fatalf("n-001 under the v2 floor: beta %q alpha %q", rate("beta"), rate("alpha"))
	}
	a := &app{db: env.db}
	note := func(id string) string {
		t.Helper()
		n, e := a.harnessNote(id, "0.2.4-dev")
		if e != nil {
			t.Fatal(e)
		}
		return n
	}
	if n := note(stale[0]); n != "not counted: older harness (0.2.4-dev); the v2 challenges count harness 0.2.5-dev and newer" {
		t.Fatalf("a run below the v2 floor: note %q", n)
	}
	if n := note(qualifying); n != "" {
		t.Fatalf("a qualifying 0.2.4-dev run under the v2 floor: note %q", n)
	}
	// With no global floor the v2 floor still applies, and qualifying runs keep counting.
	floor(t, "", "")
	if _, now = env.roundsOf(); now["beta"].V2Complete || !now["beta"].QualifyingComplete {
		t.Fatalf("v2 floor alone: beta %s", state(now["beta"]))
	}
	if n := note(stale[0]); !strings.Contains(n, "the v2 challenges count harness 0.2.5-dev and newer") || note(qualifying) != "" {
		t.Fatalf("v2 floor alone: note %q", n)
	}
}

// PUDDLE_V2_MIN_HARNESS must be a known harness and needs the rounds; unset, it adds nothing.
func TestV2FloorSettingIsChecked(t *testing.T) {
	t.Cleanup(func() { setV2Floor("") })
	if e := setV2Floor("0.9.9-dev"); e == nil || !strings.Contains(e.Error(), "not a benchmark harness") {
		t.Fatalf("unknown harness: %v", e)
	}
	if e := setV2Floor("0.2.5-dev"); e == nil || !strings.Contains(e.Error(), "needs PUDDLE_V2_QUALIFYING") {
		t.Fatalf("rounds off: %v", e)
	}
	v2Rounds(t, "q-001", "q-001,n-001", "20")
	if e := setV2Floor(""); e != nil || v2Floor != "" || harnessCounted("r") != "" {
		t.Fatalf("unset: %v %q %q", e, v2Floor, harnessCounted("r"))
	}
	if e := setV2Floor("0.2.4-dev"); e != nil || v2Floor != "0.2.4-dev" {
		t.Fatalf("0.2.4-dev: %v %q", e, v2Floor)
	}
	if got := harnessCounted("r"); got != " AND (r.challenge_id IN ('q-001') OR r.harness_version IN ('0.2.4-dev','0.2.5-dev','0.3.0-dev','0.3.1-dev','0.3.2-dev','0.3.3-dev','0.3.4-dev','0.3.5-dev','0.3.6-dev','0.3.7-dev','0.3.8-dev'))" {
		t.Fatalf("condition: %s", got)
	}
}

// The rank orders harness versions as versions, not text.
func TestHarnessRankOrdersVersions(t *testing.T) {
	got := harnessRank("h")
	if !strings.HasPrefix(got, "(CASE h WHEN '0.2.0-dev' THEN 1 ") || !strings.Contains(got, " WHEN '0.2.5-dev' THEN 6 ") || !strings.HasSuffix(got, " ELSE 0 END)") {
		t.Fatalf("rank: %s", got)
	}
}
