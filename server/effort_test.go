package main

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"testing"
)

// levelRuns adds graded board runs of model at a reasoning effort level ("" the default) on
// challenge, with harness and seeds from seed on; def is the default level the runs report.
func (env *roundsEnv) levelRuns(model, level, def, challenge, harness string, seed int64, solved, graded int) {
	env.t.Helper()
	for i := 0; i < graded; i++ {
		env.n++
		status := "failed"
		if i < solved {
			status = "passed"
		}
		var effort, deflt any
		if level != "" {
			effort = level
		}
		if def != "" {
			deflt = def
		}
		if _, e := env.db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at,track,preset_id,preset_sha256,seed,think_effort,think_default) VALUES(?,?,'u',?,10,10,20,0,?,'Q4','digest',?,?,'benchmark','minimal',?,?,?,?)", fmt.Sprintf("%024d", env.n), challenge, status, model, harness, env.n, currentPresetSHA("minimal"), seed+int64(i), effort, deflt); e != nil {
			env.t.Fatal(e)
		}
	}
}

// levelEach adds runs of model at level on every challenge in ids, on harness 0.2.0-dev.
func (env *roundsEnv) levelEach(model, level, def string, solved, graded int, ids ...string) {
	env.t.Helper()
	for _, id := range ids {
		env.levelRuns(model, level, def, id, "0.2.0-dev", int64(env.n+1)*100, solved, graded)
	}
}

var effortTagRe = regexp.MustCompile(`<a class="model-link" href="[^"]+"><span>([^<]+)</span></a></span><small class="stage effort-level">([^<]+)</small>`)

// effortTags is "model: label" for each labelled row of the page's overall board.
func effortTags(page string) []string {
	var out []string
	for _, m := range effortTagRe.FindAllStringSubmatch(overallSection(page), -1) {
		out = append(out, m[1]+": "+m[2])
	}
	return out
}

// A run at a level is checked on upload: a known level, as a JSON string, think_default only
// with think_effort, think_setting naming the level, and think matching it. One seed is one
// run per level, so the same seed at another level is a new run.
func TestEffortUploadIsChecked(t *testing.T) {
	env := newBenchEnv(t)
	at := func(level string, think bool, seed int64) benchOpts {
		return benchOpts{patch: []byte(fixPatch), think: think, seed: seed, start: map[string]any{"think_effort": level, "think_setting": level, "think_default": "high"}}
	}
	id := env.bench(env.alice, at("xhigh", true, 7))
	var effort, def string
	if e := env.db.QueryRow("SELECT think_effort,think_default FROM runs WHERE id=?", id).Scan(&effort, &def); e != nil || effort != "xhigh" || def != "high" {
		t.Fatalf("stored %q %q %v", effort, def, e)
	}
	if page := env.get("/r/" + id); !strings.Contains(page, `Reasoning effort</a></dt><dd class="big">xhigh</dd><dd>set with --think-effort; the model&#39;s default is high</dd>`) {
		t.Fatalf("the run page does not show the level: %s", page[strings.Index(page, "Reasoning effort")-200:][:600])
	}
	env.bench(env.alice, at("off", false, 8))
	plain := env.bench(env.alice, benchOpts{patch: []byte(fixPatch), seed: 7}) // the same seed at the default level
	var null bool
	env.db.QueryRow("SELECT think_effort IS NULL AND think_default IS NULL FROM runs WHERE id=?", plain).Scan(&null)
	if !null {
		t.Fatal("a run without a level must store NULL")
	}
	if page := env.get("/r/" + plain); strings.Contains(page, "Reasoning effort</a></dt>") {
		t.Fatal("a run without a level shows a level")
	}
	o := at("xhigh", true, 7)
	status, v := env.post(env.alice, "abc-001", benchTrace(o), o.patch, "bench", "1")
	if failure, _ := v["error"].(map[string]any); status != 409 || failure["code"] != "duplicate_run" || !strings.Contains(failure["message"].(string), "reasoning effort") {
		t.Fatalf("the same seed at the same level: %d %v, want 409 duplicate_run", status, v)
	}
	for _, tc := range []struct {
		name  string
		think bool
		start map[string]any
		want  string
	}{
		{"unknown level", true, map[string]any{"think_effort": "ultra", "think_setting": "ultra"}, `think_effort "ultra" is not one of off, low, medium, high, xhigh, max`},
		{"upper case", true, map[string]any{"think_effort": "HIGH", "think_setting": "HIGH"}, `think_effort "HIGH" is not one of`},
		{"not a string", true, map[string]any{"think_effort": 3, "think_setting": "auto"}, "think_effort must be a JSON string, not 3"},
		{"bool", false, map[string]any{"think_effort": false, "think_setting": "auto"}, "think_effort must be a JSON string, not false"},
		{"unknown default", true, map[string]any{"think_effort": "low", "think_setting": "low", "think_default": "turbo"}, `think_default "turbo" is not one of`},
		{"default without level", true, map[string]any{"think_default": "high"}, "think_default needs think_effort"},
		{"setting mismatch", true, map[string]any{"think_effort": "xhigh", "think_setting": "auto"}, `think_setting "auto" does not match think_effort "xhigh"`},
		{"off but thinking", true, map[string]any{"think_effort": "off", "think_setting": "off"}, "think_effort off sends think false, but run.start think is true"},
		{"level without thinking", false, map[string]any{"think_effort": "low", "think_setting": "low"}, `think_effort "low" sends thinking, but run.start think is false`},
	} {
		o := benchOpts{patch: []byte(fixPatch), think: tc.think, start: tc.start}
		status, v := env.post(env.alice, "abc-001", benchTrace(o), o.patch, "bench", "1")
		failure, _ := v["error"].(map[string]any)
		message, _ := failure["message"].(string)
		if status != 400 || failure["code"] != "invalid_bench_run" || !strings.Contains(message, tc.want) {
			t.Errorf("%s: %d %v, want invalid_bench_run with %q", tc.name, status, v, tc.want)
		}
	}
	var n int
	env.db.QueryRow("SELECT count(*) FROM runs").Scan(&n)
	if n != 3 {
		t.Fatalf("%d runs stored, want 3", n)
	}
}

// effortRow is a row of one level of model m for pickEffort.
func effortRow(m, l string, shown int, timeMS int64, compute float64, provisional string) overallRow {
	return overallRow{Model: m + effortSep + l, Shown: shown, ScoreText: fmt.Sprintf("%.2f", float64(shown)/100), TimeShown: timeMS, Compute: compute, Provisional: provisional, Covered: 1, Graded: 3}
}

// The boards keep the default level unless a complete level beats its Score by more than
// effortMargin; ties go to the default, then the faster level, then less compute.
func TestPickEffortMarginAndTies(t *testing.T) {
	margin := int(effortMargin * 100)
	for _, tc := range []struct {
		name   string
		rows   []overallRow
		prefer map[string]string
		want   string
	}{
		{"only the default", []overallRow{effortRow("m", "", 9000, 1000, 0.5, "")}, nil, ""},
		{"exactly the margin is not enough", []overallRow{effortRow("m", "", 9000, 1000, 0.5, ""), effortRow("m", "xhigh", 9000+margin, 1000, 0.5, "")}, nil, ""},
		{"more than the margin", []overallRow{effortRow("m", "", 9000, 1000, 0.5, ""), effortRow("m", "xhigh", 9000+margin+1, 1000, 0.5, "")}, nil, "xhigh"},
		{"the best of the levels past the margin", []overallRow{effortRow("m", "low", 9400, 500, 0.9, ""), effortRow("m", "", 9000, 1000, 0.5, ""), effortRow("m", "xhigh", 9500, 2000, 0.1, "")}, nil, "xhigh"},
		{"an equal Score stays on the default", []overallRow{effortRow("m", "low", 9000, 1, 1, ""), effortRow("m", "", 9000, 9000, 0, "")}, nil, ""},
		{"a provisional level never beats a complete default", []overallRow{effortRow("m", "", 5000, 1000, 0.5, ""), effortRow("m", "xhigh", 9999, 1000, 0.5, "not run on c-002")}, nil, ""},
		{"tied levels: the faster", []overallRow{effortRow("m", "", 8000, 1000, 0.5, ""), effortRow("m", "xhigh", 9500, 3000, 0.9, ""), effortRow("m", "low", 9500, 2000, 0.1, "")}, nil, "low"},
		{"tied levels and times: less compute", []overallRow{effortRow("m", "", 8000, 1000, 0.5, ""), effortRow("m", "xhigh", 9500, 2000, 0.4, ""), effortRow("m", "low", 9500, 2000, 0.6, "")}, nil, "low"},
		{"a level with a time before one without", []overallRow{effortRow("m", "", 8000, 1000, 0.5, ""), effortRow("m", "xhigh", 9500, -1, 0.9, ""), effortRow("m", "low", 9500, 60000, 0.1, "")}, nil, "low"},
		{"default not complete: the best complete level", []overallRow{effortRow("m", "", 9900, 1000, 0.5, "not run on c-002"), effortRow("m", "low", 8000, 1000, 0.5, ""), effortRow("m", "xhigh", 8500, 1000, 0.5, "")}, nil, "xhigh"},
		{"default not run: the only complete level", []overallRow{effortRow("m", "low", 8000, 1000, 0.5, ""), effortRow("m", "xhigh", 9500, 1000, 0.5, "only 2 runs on c-001")}, nil, "low"},
		{"none complete: the qualifying pick", []overallRow{effortRow("m", "", 9000, 1000, 0.5, "x"), effortRow("m", "xhigh", 8000, 1000, 0.5, "x")}, map[string]string{"m": "xhigh"}, "xhigh"},
		{"none complete: the default", []overallRow{effortRow("m", "", 1000, 1000, 0.5, "x"), effortRow("m", "xhigh", 8000, 1000, 0.5, "x")}, map[string]string{"m": "low"}, ""},
		{"none complete, no default: the most covered", []overallRow{effortRow("m", "low", 9000, 1000, 0.5, "x"), func() overallRow { x := effortRow("m", "xhigh", 100, 1000, 0.5, "x"); x.Covered = 2; return x }()}, nil, "xhigh"},
	} {
		picks := pickEffort(tc.rows, tc.prefer)
		p, ok := picks["m"]
		if len(picks) != 1 || !ok || p.Level != tc.want || p.Levels != len(tc.rows) || p.Why == "" {
			t.Errorf("%s: %+v, want level %q", tc.name, picks, tc.want)
		}
	}
	// Models are picked apart: one model's levels never decide another's.
	picks := pickEffort([]overallRow{effortRow("a", "", 5000, 1, 0, ""), effortRow("a", "xhigh", 9000, 1, 0, ""), effortRow("b", "", 5000, 1, 0, ""), effortRow("b", "low", 5100, 1, 0, "")}, nil)
	if len(picks) != 2 || picks["a"].Level != "xhigh" || picks["b"].Level != "" {
		t.Fatalf("two models: %+v", picks)
	}
	for _, tc := range []struct {
		p    effortPick
		want string
	}{
		{effortPick{Levels: 1}, ""},
		{effortPick{Levels: 1, Default: "high"}, ""},
		{effortPick{Levels: 2, Default: "high"}, "effort: high (default)"},
		{effortPick{Levels: 2}, "effort: default"},
		{effortPick{Level: "xhigh", Levels: 2, Default: "high"}, "effort: xhigh"},
		{effortPick{Level: "low", Levels: 1}, "effort: low"},
	} {
		if got := tc.p.Label(); got != tc.want {
			t.Errorf("label of %+v: %q, want %q", tc.p, got, tc.want)
		}
	}
}

// Every board shows a model once, at one level, with that level's runs alone: alpha's xhigh
// runs (6/6) beat its default ones (4/6) by more than the margin, so the boards show 6/6, not
// the pooled 10/12. beta has only its default level and no label.
func TestEffortBoardsShowEachModelOnceNeverPooled(t *testing.T) {
	env := newRoundsEnv(t, "c-001", "c-002")
	both := []string{"c-001", "c-002"}
	env.levelEach("alpha", "", "", 2, 3, both...)
	env.levelEach("alpha", "xhigh", "high", 3, 3, both...)
	env.levelEach("beta", "", "", 3, 3, both...)
	home := env.get("/")
	sameLines(t, "home", boardLines(t, home), "=1 alpha", "=1 beta")
	sameLines(t, "labels", effortTags(home), "alpha: effort: xhigh")
	if !strings.Contains(home, "reasoning effort levels</a> has one row, at its best level") {
		t.Fatal("the scoring tip does not explain the levels")
	}
	sameLines(t, "/leaderboard", boardLines(t, env.get("/leaderboard")), "=1 alpha", "=1 beta")
	if rows := benchRows(t, env.get("/bench")); len(rows) != 2 || rateOf(rows, "alpha") != "6/6" || rateOf(rows, "beta") != "6/6" {
		t.Fatalf("/bench: %+v", rows)
	}
	if !strings.Contains(overallSection(home), `<span class="token-value mono">6/6</span>`) || strings.Contains(home, "10/12") || strings.Contains(home, "4/6") {
		t.Fatal("home pools alpha's levels")
	}
	for _, id := range both {
		page := env.get("/c/" + id + "?preset=minimal")
		rows := benchRows(t, page)
		if len(rows) != 2 || rateOf(rows, "alpha") != "3/3" || strings.Count(page, `<small class="stage effort-level">effort: xhigh</small>`) != 1 {
			t.Fatalf("/c/%s: %+v", id, rows)
		}
	}

	// A level that only matches the default does not replace it: with alpha's default runs
	// as good as its xhigh ones, the boards show the default, named as the default.
	env.levelEach("gamma", "", "", 3, 3, both...)
	env.levelEach("gamma", "low", "high", 3, 3, both...)
	home = env.get("/")
	sameLines(t, "home with gamma", boardLines(t, home), "=1 alpha", "=1 beta", "=1 gamma")
	sameLines(t, "labels with gamma", effortTags(home), "alpha: effort: xhigh", "gamma: effort: high (default)")
	if rows := benchRows(t, env.get("/bench")); len(rows) != 3 || rateOf(rows, "gamma") != "6/6" {
		t.Fatalf("/bench with gamma: %+v", rows)
	}
}

// The model page lists each level side by side and marks the one the boards use, with no
// notes under the table (Hugo, Dec 13); a model with only its default level has no such section.
func TestEffortModelPageSection(t *testing.T) {
	env := newRoundsEnv(t, "c-001", "c-002")
	both := []string{"c-001", "c-002"}
	env.levelEach("alpha", "", "", 2, 3, both...)
	env.levelEach("alpha", "xhigh", "high", 3, 3, both...)
	env.levelEach("beta", "", "", 3, 3, both...)
	page := env.get("/model/alpha")
	start := strings.Index(page, `<section id="effort">`)
	if start < 0 {
		t.Fatal("no Reasoning effort section")
	}
	section := page[start : start+strings.Index(page[start:], "</section>")]
	text := tagRe.ReplaceAllString(section, " ")
	for _, want := range []string{"high (default)", "xhigh on the boards", "4/6", "6/6", "How the level is chosen", "by more than 2.00"} {
		if !strings.Contains(strings.Join(strings.Fields(text), " "), want) {
			t.Errorf("section lacks %q: %s", want, strings.Join(strings.Fields(text), " "))
		}
	}
	for _, gone := range []string{"effort-uses", "boards show <b>", "beats the default level", "no other complete level beats"} {
		if strings.Contains(section, gone) {
			t.Errorf("section still has the level notes: %q", gone)
		}
	}
	if strings.Index(section, "high (default)") > strings.Index(section, "xhigh") {
		t.Error("the default level must come first")
	}
	if strings.Contains(env.get("/model/beta"), `<section id="effort">`) {
		t.Fatal("a model with only its default level has the section")
	}
	if !strings.Contains(env.get("/about"), "beats it by more than "+fmt.Sprintf("%.2f", effortMargin)) {
		t.Fatal("/about does not state effortMargin")
	}
}

// With rounds on, the level is picked per round, and /api/rounds names it, leaving the field
// out for the default.
func TestEffortRoundsPickPerRound(t *testing.T) {
	env := newRoundsEnv(t, "q-001", "n-001")
	v2Rounds(t, "q-001", "", "2")
	// On q-001 the default and xhigh are equal: the qualifying round keeps the default. On
	// n-001 xhigh solves every run and the default none: v2 (both challenges) shows xhigh.
	env.levelRuns("alpha", "", "", "q-001", "0.2.0-dev", 100, 3, 3)
	env.levelRuns("alpha", "xhigh", "high", "q-001", "0.2.0-dev", 100, 3, 3)
	env.levelRuns("alpha", "", "", "n-001", "0.2.0-dev", 200, 0, 3)
	env.levelRuns("alpha", "xhigh", "high", "n-001", "0.2.0-dev", 200, 3, 3)
	env.levelEach("beta", "", "", 3, 3, "q-001", "n-001")
	var all struct {
		Models []map[string]any `json:"models"`
	}
	if e := json.Unmarshal([]byte(env.get("/api/rounds")), &all); e != nil {
		t.Fatal(e)
	}
	got := map[string]string{}
	for _, m := range all.Models {
		got[m["model"].(string)] = fmt.Sprintf("q=%v v2=%v", m["qualifying_effort"], m["v2_effort"])
	}
	if len(got) != 2 || got["alpha"] != "q=<nil> v2=xhigh" || got["beta"] != "q=<nil> v2=<nil>" {
		t.Fatalf("/api/rounds levels: %v", got)
	}
	sameLines(t, "v2 board", effortTags(env.get("/leaderboard/v2")), "alpha: effort: xhigh")
	sameLines(t, "qualifying board", effortTags(env.get("/leaderboard/qualifying")), "alpha: effort: high (default)")
	// A challenge's board shows the level of the challenge's round.
	if page := env.get("/c/q-001?preset=minimal"); !strings.Contains(page, "effort: high (default)") || strings.Contains(page, "effort: xhigh") {
		t.Fatal("q-001's board must show the qualifying level")
	}
	if page := env.get("/c/n-001?preset=minimal"); !strings.Contains(page, "effort: xhigh") || rateOf(benchRows(t, page), "alpha") != "3/3" {
		t.Fatal("n-001's board must show the v2 level")
	}
}

// Under a harness floor a seed counts once, on its newest harness, within one level: a rerun
// at another level is another run and never replaces it.
func TestEffortNewestSeedPerLevel(t *testing.T) {
	for _, mode := range []string{"strict", "switch"} {
		env := newRoundsEnv(t, "c-001")
		floor(t, "0.2.0-dev", mode)
		env.levelRuns("alpha", "", "", "c-001", "0.2.0-dev", 1, 0, 3)          // seeds 1-3, failed
		env.levelRuns("alpha", "xhigh", "high", "c-001", "0.2.1-dev", 1, 3, 3) // the same seeds, at xhigh, newer
		env.levelRuns("alpha", "low", "high", "c-001", "0.2.0-dev", 1, 0, 3)   // seeds 1-3 at low, failed
		env.levelRuns("alpha", "low", "high", "c-001", "0.2.1-dev", 1, 3, 3)   // and rerun at low: replaces them
		counted := map[string]string{}
		rows, e := env.db.Query("SELECT COALESCE(r.think_effort,''),sum(r.status='passed')||'/'||count(*) FROM runs r WHERE " + boardRunsAll("r") + " GROUP BY 1")
		if e != nil {
			t.Fatal(e)
		}
		for rows.Next() {
			var level, rate string
			rows.Scan(&level, &rate)
			counted[level] = rate
		}
		rows.Close()
		if len(counted) != 3 || counted[""] != "0/3" || counted["xhigh"] != "3/3" || counted["low"] != "3/3" {
			t.Fatalf("%s: counted %v, want the default's 0/3, xhigh 3/3, low's rerun 3/3", mode, counted)
		}
	}
}

// Without a level anywhere, the board condition is the one before levels.
func TestEffortNoLevelsLeavesBoardsAsBefore(t *testing.T) {
	env := newRoundsEnv(t, "c-001")
	env.each("alpha", 3, 3, "c-001")
	a := &app{c: config{dataDir: env.dir}, db: env.db}
	if got, want := a.boardRuns("r"), boardRunsAll("r"); got != want {
		t.Fatalf("boardRuns %q, want %q", got, want)
	}
	if page := env.get("/"); strings.Contains(page, "effort") {
		t.Fatal("the home page mentions effort with no levels")
	}
	if strings.Contains(env.get("/model/alpha"), `id="effort"`) {
		t.Fatal("the model page has the section with no levels")
	}
}

// The pick compares the same Score the boards show, with a solve after the repair round
// counting repairCredit: levels that solve the same runs differ by where the solves came.
func TestEffortPickUsesTheRepairCredit(t *testing.T) {
	env := newRoundsEnv(t, "c-001", "c-002")
	both := []string{"c-001", "c-002"}
	// alpha solves every run at both levels, but at its default only after the repair round.
	env.levelEach("alpha", "", "", 3, 3, both...)
	env.levelEach("alpha", "xhigh", "high", 3, 3, both...)
	// beta is the other way round: xhigh needs the repair round, the default does not.
	env.levelEach("beta", "", "", 3, 3, both...)
	env.levelEach("beta", "xhigh", "high", 3, 3, both...)
	repaired := func(model, level string) {
		t.Helper()
		if _, e := env.db.Exec(`UPDATE runs SET repair_state='graded',attempt1_status='failed' WHERE model_name=? AND COALESCE(think_effort,'')=? AND status='passed'`, model, level); e != nil {
			t.Fatal(e)
		}
	}
	repaired("alpha", "")
	repaired("beta", "xhigh")
	home := env.get("/")
	sameLines(t, "home", boardLines(t, home), "=1 alpha", "=1 beta")
	sameLines(t, "labels", effortTags(home), "alpha: effort: xhigh", "beta: effort: high (default)")
	picks, e := (&app{c: config{dataDir: env.dir}, db: env.db}).loadEffortPicks()
	if e != nil {
		t.Fatal(e)
	}
	for _, r := range picks.Scored[effortAll] {
		name, level := splitEffortKey(r.Model)
		credited := (name == "alpha") == (level == "")
		if base := r.Score / efficiencyFactor(r.Efficiency); credited && math.Abs(base-100*repairCredit) > 1e-9 || !credited && math.Abs(base-100) > 1e-9 {
			t.Errorf("%s at %q: score base %v", name, level, base)
		}
	}
	if s := env.get("/model/alpha"); !strings.Contains(s, `<section id="effort">`) || !strings.Contains(s, "xhigh<small>on the boards</small>") {
		t.Fatal("alpha's model page has no effort section")
	}
}

// A held-back run does not name a model's default level: with a 0.3.1-dev ceiling, a 0.3.2-dev
// run reporting another default leaves the label as the counted runs report it, and with no
// ceiling it is the newest run's.
func TestHarnessCeilingHoldsEffortDefaultBack(t *testing.T) {
	env := newRoundsEnv(t, "c-001", "c-002")
	for _, id := range []string{"c-001", "c-002"} {
		env.levelRuns("gamma", "", "", id, "0.3.1-dev", int64(env.n+1)*100, 3, 3)
		env.levelRuns("gamma", "low", "high", id, "0.3.1-dev", int64(env.n+1)*100, 3, 3)
	}
	sameLines(t, "labels", effortTags(env.get("/")), "gamma: effort: high (default)")
	ceiling(t, "0.3.1-dev")
	env.levelRuns("gamma", "low", "medium", "c-001", "0.3.2-dev", int64(env.n+1)*100, 1, 1)
	sameLines(t, "labels, ceiling 0.3.1-dev", effortTags(env.get("/")), "gamma: effort: high (default)")
	benchCeiling = ""
	sameLines(t, "labels, no ceiling", effortTags(env.get("/")), "gamma: effort: medium (default)")
}
