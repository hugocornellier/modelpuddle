package main

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// timeAll sets the time-all-seeds setting for one test.
func timeAll(t *testing.T, value string) {
	t.Helper()
	if e := setBenchTimeAllSeeds(value); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { benchTimeAllSeeds = false })
}

// The setting is empty or 1, does nothing without a seed limit, and with one lifts the limit
// only for quiet solved runs, in the conditions that read a time.
func TestTimeAllSeedsSettingIsChecked(t *testing.T) {
	t.Cleanup(func() { benchTimeAllSeeds, benchMaxSeed = false, 0 })
	for _, bad := range []string{"0", "2", "true", "yes", "on", " 1", "1 "} {
		if e := setBenchTimeAllSeeds(bad); e == nil || !strings.Contains(e.Error(), "PUDDLE_BENCH_TIME_ALL_SEEDS must be empty or 1") {
			t.Fatalf("%q: %v", bad, e)
		}
	}
	plain := "r.track='benchmark'"
	if e := setBenchTimeAllSeeds("1"); e != nil || !benchTimeAllSeeds || timeAllSeeds() || timedRuns(plain+harnessCounted("r")) != plain {
		t.Fatalf("on, no limit: %v %v %q", e, timeAllSeeds(), timedRuns(plain+harnessCounted("r")))
	}
	maxSeed(t, "3")
	where := plain + harnessCounted("r")
	timed := timedRuns(where)
	if !timeAllSeeds() || !strings.HasPrefix(timed, plain+" AND (r.seed<=3 OR (r.seed>3 AND r.status='passed' AND r.machine_quiet=1 AND r.inference_source='measured' AND r.inference_ms IS NOT NULL AND EXISTS(SELECT 1 FROM runs seed_solve WHERE ") || !strings.Contains(timed, " AND seed_solve.seed<=3)") || timedRuns(timed) != timed {
		t.Fatalf("on, limit 3: %q", timed)
	}
	if e := setBenchTimeAllSeeds(""); e != nil || benchTimeAllSeeds || timedRuns(where) != where {
		t.Fatalf("off: %v %q", e, timedRuns(where))
	}
}

// overallOf reads the home board's input as the server does.
func (env *benchEnv) overallOf(t *testing.T) overallInput {
	t.Helper()
	in, e := (&app{c: env.c, db: env.db}).loadOverall()
	if e != nil {
		t.Fatal(e)
	}
	return in
}

// rowOf is one model's overall row.
func rowOf(t *testing.T, in overallInput, model string) overallRow {
	t.Helper()
	for _, x := range overallScores(in) {
		if x.Model == model {
			return x
		}
	}
	t.Fatalf("no overall row for %s", model)
	return overallRow{}
}

// timingPages are the pages a time shows on.
var timingPages = []string{"/", "/leaderboard", "/c/abc-001", "/c/abc-001?sort=time", "/c/abc-001?sort=tokens", "/c/abc-002?sort=time", "/c/abc-001?preset=minimal", "/bench", "/model/qwen3:8b", "/model/gemma4:12b"}

// pagesOf reads every timing page.
func (env *benchEnv) pagesOf() map[string]string {
	pages := map[string]string{}
	for _, path := range timingPages {
		pages[path] = env.get(path)
	}
	return pages
}

// samePages fails on a page that differs from before.
func samePages(t *testing.T, what string, before, after map[string]string) {
	t.Helper()
	for _, path := range timingPages {
		if before[path] != after[path] {
			t.Fatalf("%s: %s changed", what, path)
		}
	}
}

// With a seed limit of 3 and the setting on, a quiet solved seed 4 run of a model that solved
// seeds 1 to 3 counts for its time: the typical time, the Fastest board (where it can take
// first place), the speed rating and the challenge card's Fastest. Solving does not change:
// solve counts, the solve rate, completeness, compute, tokens and the seeds the model page
// lists. Its run page says it counts for speed only. Turned off, every page is as before.
func TestTimeAllSeedsTimesQuietHigherSeeds(t *testing.T) {
	env := newBenchEnv(t)
	floor(t, "0.3.1-dev", "")
	for seed, ms := range map[int64]int{1: 30000, 2: 40000, 3: 50000} {
		env.bench(env.alice, on031(benchOpts{patch: []byte(fixPatch), seed: seed, ms: ms, endFields: quietMachine(true)}))
		env.bench(env.alice, on031(benchOpts{model: "gemma4:12b", patch: []byte(fixPatch), seed: seed, ms: 20000, endFields: quietMachine(true)}))
	}
	fast := env.bench(env.alice, on031(benchOpts{patch: []byte(fixPatch), seed: 4, ms: 10000, endFields: quietMachine(true)}))
	maxSeed(t, "3")
	before := env.overallOf(t)
	off := env.pagesOf()
	if got := before.Boards["time"]["abc-001"]; !reflect.DeepEqual(got, []string{"gemma4:12b", "qwen3:8b"}) {
		t.Fatalf("off: Fastest order %q", got)
	}
	if got := rowOf(t, before, "qwen3:8b"); got.TypicalTime != "40.0 s" || got.RateText != "3/3" {
		t.Fatalf("off: qwen3:8b typical %q solved %q", got.TypicalTime, got.RateText)
	}
	if run := env.get("/r/" + fast); !strings.Contains(run, "not counted: seed 4; the boards count seeds up to 3 of each challenge") {
		t.Fatal("off: the seed 4 run's page has no not-counted note")
	}
	if page := env.get("/api/rounds"); !strings.Contains(page, `"max_seed":3,"time_all_seeds":false}`) {
		t.Fatalf("off: /api/rounds %s", page)
	}

	timeAll(t, "1")
	in := env.overallOf(t)
	times := slices.Clone(in.QuietMS["qwen3:8b"]["abc-001"])
	slices.Sort(times)
	if !reflect.DeepEqual(times, []int64{10000, 30000, 40000, 50000}) {
		t.Fatalf("on: qwen3:8b quiet times %v", times)
	}
	if !reflect.DeepEqual(in.Counts, before.Counts) || !reflect.DeepEqual(in.SolvedCompute, before.SolvedCompute) || !reflect.DeepEqual(in.Hidden, before.Hidden) || !reflect.DeepEqual(in.Boards["tokens"], before.Boards["tokens"]) || !reflect.DeepEqual(in.Boards["compute"], before.Boards["compute"]) {
		t.Fatal("on: the seed 4 run changed solving, compute, tokens or hidden tests")
	}
	if got := in.Boards["time"]["abc-001"]; !reflect.DeepEqual(got, []string{"qwen3:8b", "gemma4:12b"}) {
		t.Fatalf("on: Fastest order %q", got)
	}
	was, now := rowOf(t, before, "qwen3:8b"), rowOf(t, in, "qwen3:8b")
	if now.TypicalTime != "35.0 s" || now.RateText != was.RateText || now.SolveRate != was.SolveRate || now.Provisional != was.Provisional || now.Covered != was.Covered || now.TypicalCompute != was.TypicalCompute {
		t.Fatalf("on: qwen3:8b typical %q (want 35.0 s), solved %q/%q rate %v/%v provisional %q/%q", now.TypicalTime, now.RateText, was.RateText, now.SolveRate, was.SolveRate, now.Provisional, was.Provisional)
	}
	board := env.get("/c/abc-001?sort=time")
	table := board[strings.Index(board, `aria-label="Leaderboard"`):]
	table = table[:strings.Index(table, "</table>")]
	if first := table[strings.Index(table, "<tr><td>"):]; !strings.HasPrefix(first[strings.Index(first, "/r/"):], "/r/"+fast) {
		t.Fatalf("on: the seed 4 run does not hold first place on Fastest: %s", table)
	}
	if !strings.Contains(board, "6 of 6 benchmark runs solved") {
		t.Fatal("on: the challenge's acceptance counts the seed 4 run")
	}
	home := env.get("/")
	row := home[strings.Index(home, `href="/c/abc-001"`):]
	row = row[:strings.Index(row, "</tr>")]
	if !strings.Contains(row, `<td class="mono">10.0 s</td>`) {
		t.Fatalf("on: home Fastest is not the seed 4 run: %s", row)
	}
	model := env.get("/model/qwen3:8b")
	if !strings.Contains(model, `<dt>Solved</dt><dd class="big">3/3</dd>`) || !strings.Contains(model, `<td class="mono">10.0 s</td>`) || strings.Contains(model, `title="seed 4: `) {
		t.Fatal("on: the model page counts the seed 4 run for solving, or not for its best time")
	}
	if rate := rateOf(benchRows(t, env.get("/c/abc-001?preset=minimal")), "qwen3:8b"); rate != "3/3" {
		t.Fatalf("on: challenge Benchmark board %q, want 3/3", rate)
	}
	if rate := rateOf(benchRows(t, env.get("/bench")), "qwen3:8b"); !strings.HasPrefix(rate, "3/3") {
		t.Fatalf("on: /bench %q, want 3/3", rate)
	}
	if run := env.get("/r/" + fast); !strings.Contains(run, "counts for speed only: seed 4; solving counts seeds up to 3 of each challenge") || strings.Contains(run, "not counted") {
		t.Fatal("on: the seed 4 run's page does not say it counts for speed only")
	}
	if page := env.get("/api/rounds"); !strings.Contains(page, `"max_seed":3,"time_all_seeds":true}`) {
		t.Fatalf("on: /api/rounds %s", page)
	}

	benchTimeAllSeeds = false
	samePages(t, "turned off again", off, env.pagesOf())
	if after := env.overallOf(t); !reflect.DeepEqual(after, before) {
		t.Fatal("turned off again: the overall input differs")
	}
}

// A higher seed's time counts only for a model with a counted solve on that challenge: one
// that failed seeds 1 to 3 there gets no time from a seed 4 solve, even with solves on other
// challenges. Nothing changes from the setting being off.
func TestTimeAllSeedsNeedsACountedSolve(t *testing.T) {
	env := newBenchEnv(t)
	floor(t, "0.3.1-dev", "")
	for seed := int64(1); seed <= 3; seed++ {
		env.bench(env.alice, on031(benchOpts{patch: []byte(almostPatch), seed: seed, ms: 30000, endFields: quietMachine(true)}))
		env.bench(env.alice, on031(benchOpts{challenge: "abc-002", patch: []byte(fixPatch), seed: seed, ms: 30000, endFields: quietMachine(true)}))
		env.bench(env.alice, on031(benchOpts{model: "gemma4:12b", patch: []byte(fixPatch), seed: seed, ms: 20000, endFields: quietMachine(true)}))
	}
	lucky := env.bench(env.alice, on031(benchOpts{patch: []byte(fixPatch), seed: 4, ms: 1000, endFields: quietMachine(true)}))
	maxSeed(t, "3")
	before, off := env.overallOf(t), env.pagesOf()
	timeAll(t, "1")
	in := env.overallOf(t)
	if _, ok := in.QuietMS["qwen3:8b"]["abc-001"]; ok || !reflect.DeepEqual(in.Boards["time"]["abc-001"], []string{"gemma4:12b"}) {
		t.Fatalf("on: a model with no counted solve got a time: %v %q", in.QuietMS["qwen3:8b"], in.Boards["time"]["abc-001"])
	}
	if !reflect.DeepEqual(in, before) {
		t.Fatal("on: the overall input differs from off")
	}
	samePages(t, "on", off, env.pagesOf())
	if run := env.get("/r/" + lucky); !strings.Contains(run, "not counted: seed 4; the boards count seeds up to 3 of each challenge") || strings.Contains(run, "counts for speed only") {
		t.Fatal("on: the guarded seed 4 run's page does not say not counted")
	}
}

// A failed higher-seed run, and a solved one on a busy machine, stay out of everything with
// the setting on, as with it off.
func TestTimeAllSeedsLeavesFailedAndBusyRunsOut(t *testing.T) {
	env := newBenchEnv(t)
	floor(t, "0.3.1-dev", "")
	for seed := int64(1); seed <= 3; seed++ {
		env.bench(env.alice, on031(benchOpts{patch: []byte(fixPatch), seed: seed, ms: 30000, endFields: quietMachine(true)}))
		env.bench(env.alice, on031(benchOpts{model: "gemma4:12b", patch: []byte(fixPatch), seed: seed, ms: 20000, endFields: quietMachine(true)}))
	}
	failed := env.bench(env.alice, on031(benchOpts{patch: []byte(almostPatch), seed: 4, ms: 1000, endFields: quietMachine(true)}))
	busy := env.bench(env.alice, on031(benchOpts{patch: []byte(fixPatch), seed: 5, ms: 1000, endFields: quietMachine(false)}))
	maxSeed(t, "3")
	before, off := env.overallOf(t), env.pagesOf()
	timeAll(t, "1")
	if in := env.overallOf(t); !reflect.DeepEqual(in, before) || len(in.QuietMS["qwen3:8b"]["abc-001"]) != 3 || in.Counts["qwen3:8b"]["abc-001"].Graded != 3 {
		t.Fatalf("on: a failed or busy higher seed changed the overall input: %v %v", in.QuietMS["qwen3:8b"], in.Counts["qwen3:8b"])
	}
	samePages(t, "on", off, env.pagesOf())
	for seed, id := range map[int]string{4: failed, 5: busy} {
		if run := env.get("/r/" + id); !strings.Contains(run, "not counted: seed "+string(rune('0'+seed))+"; the boards count seeds up to 3 of each challenge") || strings.Contains(run, "counts for speed only") {
			t.Fatalf("on: the seed %d run's page does not say not counted", seed)
		}
	}
}
