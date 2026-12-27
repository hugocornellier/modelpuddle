package main

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// A run's credit in the Score: a first-try solve 1, a solve after the repair round
// repairCredit, no solve 0 (a failed repair too).
func TestRepairCreditMath(t *testing.T) {
	if repairCredit != 0.75 || creditText(repairCredit) != "0.75" {
		t.Fatalf("repairCredit %v (%q)", repairCredit, creditText(repairCredit))
	}
	for _, c := range []struct {
		passed, repaired bool
		want             float64
	}{{true, false, 1}, {true, true, 0.75}, {false, false, 0}, {false, true, 0}} {
		if got := runCredit(c.passed, c.repaired); got != c.want {
			t.Errorf("runCredit(%v, %v) = %v, want %v", c.passed, c.repaired, got, c.want)
		}
	}
	for _, c := range []struct {
		x      overallCount
		credit float64
		rate   float64
	}{
		{overallCount{4, 3, 1}, 2.75, 0.6875}, // two first-try solves, one repaired, one unsolved
		{overallCount{3, 3, 3}, 2.25, 0.75},   // every solve after the repair round
		{overallCount{3, 2, 0}, 2, 2.0 / 3},   // an older harness: credit is the solve count
		{overallCount{3, 0, 0}, 0, 0},
		{overallCount{}, 0, 0}, // no graded runs
	} {
		if got := c.x.Credit(); got != c.credit {
			t.Errorf("%+v.Credit() = %v, want %v", c.x, got, c.credit)
		}
		if got := c.x.CreditRate(); got != c.rate {
			t.Errorf("%+v.CreditRate() = %v, want %v", c.x, got, c.rate)
		}
	}
	// Older-harness counts score exactly as the pass rate did.
	old := map[string]overallCount{"c1": {3, 2, 0}, "c2": {5, 1, 0}, "c3": {4, 4, 0}}
	if got, n := passRateScore(old, []string{"c1", "c2", "c3"}); got != 100*(2.0/3+1.0/5+4.0/4)/3 || n != 3 {
		t.Fatalf("older harness: %v over %d", got, n)
	}
	// Mixed: c1 is one first-try solve and one repaired (0.875), c2 unsolved; macro average.
	mixed := map[string]overallCount{"c1": {2, 2, 1}, "c2": {3, 0, 0}}
	if got, n := passRateScore(mixed, []string{"c1", "c2", "c3"}); got != 43.75 || n != 2 {
		t.Fatalf("mixed: %v over %d, want 43.75 over 2", got, n)
	}
	if repairNote(0) != "" || repairNote(2) != "2 solved after the repair round, each counting 0.75 in the Score" {
		t.Fatalf("repairNote: %q", repairNote(2))
	}
}

// oldResampledRate is resampledRate before the repair credit: the pass rate of n draws.
func oldResampledRate(rng *rand.Rand, x overallCount) float64 {
	if x.Solved == 0 || x.Solved == x.Graded {
		return float64(x.Solved) / float64(x.Graded)
	}
	passed := 0
	for range x.Graded {
		if rng.IntN(x.Graded) < x.Solved {
			passed++
		}
	}
	return float64(passed) / float64(x.Graded)
}

// With no repaired solves the bootstrap draws the same seeds and gives the same rates as
// before, so older-harness intervals do not move; repaired solves resample at repairCredit.
func TestRepairCreditBootstrap(t *testing.T) {
	for _, x := range []overallCount{{3, 0, 0}, {3, 1, 0}, {3, 2, 0}, {3, 3, 0}, {7, 4, 0}, {1, 1, 0}, {10, 9, 0}} {
		a, b := rand.New(rand.NewPCG(1, 2)), rand.New(rand.NewPCG(1, 2))
		for i := 0; i < 200; i++ {
			if got, want := resampledRate(a, x), oldResampledRate(b, x); got != want {
				t.Fatalf("%+v draw %d: %v, before %v", x, i, got, want)
			}
		}
		if a.Uint64() != b.Uint64() {
			t.Fatalf("%+v: a different number of draws", x)
		}
	}
	// Every solve repaired: always 0.75, no draws.
	rng, twin := rand.New(rand.NewPCG(3, 4)), rand.New(rand.NewPCG(3, 4))
	if got := resampledRate(rng, overallCount{3, 3, 3}); got != 0.75 || rng.Uint64() != twin.Uint64() {
		t.Fatalf("all repaired: %v", got)
	}
	// Mixed: each draw is a mean of 1, 0.75 and 0 credits, and the draws average the rate.
	x := overallCount{4, 3, 1}
	sum := 0.0
	const draws = 20000
	for i := 0; i < draws; i++ {
		r := resampledRate(rng, x)
		if q := r * 4 / 0.25; math.Abs(q-math.Round(q)) > 1e-9 || r < 0 || r > 1 {
			t.Fatalf("draw %v is not a mean of 4 credits", r)
		}
		sum += r
	}
	if mean := sum / draws; math.Abs(mean-x.CreditRate()) > 0.01 {
		t.Fatalf("mean draw %v, want about %v", mean, x.CreditRate())
	}
	// The cache tells a repaired solve from a first-try one.
	challenges := []string{"c1"}
	first := cachedBootstrapScores(challenges, map[string]map[string]overallCount{"m": {"c1": {10, 8, 0}}}, map[string]bool{"m": true}, map[string]float64{"m": 1}, nil)
	repaired := cachedBootstrapScores(challenges, map[string]map[string]overallCount{"m": {"c1": {10, 8, 4}}}, map[string]bool{"m": true}, map[string]float64{"m": 1}, nil)
	if repaired["m"].Low >= first["m"].Low || repaired["m"].High >= first["m"].High {
		t.Fatalf("intervals: first try %+v, repaired %+v", first["m"], repaired["m"])
	}
}

// repaired uploads attempt 1 for model (it gets a repair offer), then the repair with patch,
// and grades it.
func (env *benchEnv) repaired(model string, seed int64, patch string) string {
	env.t.Helper()
	id, attempt1, repairID, report := env.offered(benchOpts{model: model, seed: seed})
	if status, v := env.post(env.alice, "abc-001", repairTrace(attempt1, id, repairID, report, []byte(patch)), []byte(patch), "bench", "1", "repair_of", id, "repair_id", repairID); status != 202 {
		env.t.Fatalf("repair: %d %v", status, v)
	}
	env.drain()
	return id
}

// The boards, profile, run page and API with first-try, repaired, failed-repair, open-offer
// and older-harness runs side by side.
func TestRepairCreditBoards(t *testing.T) {
	env := newRepairEnv(t)
	floor(t, "", "")
	v2Rounds(t, "abc-001", "", "")
	firsty := env.bench(env.alice, on030(benchOpts{patch: []byte(fixPatch), model: "firsty", seed: 1}))
	fixer := env.repaired("fixer", 1, fixPatch)
	stuck := env.repaired("stuck", 1, almostPatch)
	older := env.bench(env.alice, on025(benchOpts{patch: []byte(fixPatch), model: "older", seed: 1}))
	open, _, _, _ := env.offered(benchOpts{model: "open", seed: 1})
	// mixed: a repaired solve, a first-try solve and an older-harness failure.
	env.repaired("mixed", 1, fixPatch)
	env.bench(env.alice, on030(benchOpts{patch: []byte(fixPatch), model: "mixed", seed: 2}))
	env.bench(env.alice, on025(benchOpts{patch: []byte(almostPatch), model: "mixed", seed: 3}))

	in, e := (&app{c: env.c, db: env.db}).loadOverall()
	if e != nil {
		t.Fatal(e)
	}
	wantCounts := map[string]overallCount{"firsty": {1, 1, 0}, "fixer": {1, 1, 1}, "stuck": {1, 0, 0}, "older": {1, 1, 0}, "open": {1, 0, 0}, "mixed": {3, 2, 1}}
	wantBase := map[string]float64{"firsty": 100, "fixer": 75, "stuck": 0, "older": 100, "open": 0, "mixed": 100 * 1.75 / 3}
	for model, want := range wantCounts {
		if got := in.Counts[model]["abc-001"]; got != want {
			t.Errorf("%s counts %+v, want %+v", model, got, want)
		}
	}
	for _, x := range overallScores(in) {
		want, ok := wantBase[x.Model]
		if !ok {
			continue
		}
		if base := x.Score / efficiencyFactor(x.Efficiency); math.Abs(base-want) > 1e-9 {
			t.Errorf("%s: score base %v, want %v", x.Model, base, want)
		}
		if x.Repaired != wantCounts[x.Model].Repaired || x.Solved != wantCounts[x.Model].Solved {
			t.Errorf("%s: row solved %d, repaired %d", x.Model, x.Solved, x.Repaired)
		}
	}

	// The challenge board and /bench: solved counts stay whole runs, the Score takes the credit.
	for _, path := range []string{"/c/abc-001?preset=minimal", "/bench"} {
		page := env.get(path)
		rows := benchRows(t, page)
		score := map[string]float64{}
		for _, r := range rows {
			score[r.model], _ = strconv.ParseFloat(r.score, 64)
		}
		for model, want := range map[string]string{"firsty": "1/1", "fixer": "1/1", "stuck": "0/1", "mixed": "2/3"} {
			if got := rateOf(rows, model); !strings.HasPrefix(got, want) {
				t.Errorf("%s: %s rate %q, want %s", path, model, got, want)
			}
		}
		// The efficiency moves a score by at most 10%.
		if s := score["fixer"]; s < 67.5 || s > 75 {
			t.Errorf("%s: fixer scores %v, want 75 less up to 10%%", path, s)
		}
		if s := score["firsty"]; s < 90 || s > 100 || score["fixer"] >= s {
			t.Errorf("%s: firsty scores %v (fixer %v)", path, s, score["fixer"])
		}
		if !strings.Contains(page, `title="1 solved after the repair round, each counting 0.75 in the Score">100% solved</span>`) {
			t.Errorf("%s: no repaired-solve tooltip", path)
		}
	}

	// The overall boards (qualifying and the leaderboard) take the same rows.
	for _, path := range []string{"/leaderboard/qualifying", "/leaderboard"} {
		if page := env.get(path); !strings.Contains(page, `title="1 solved after the repair round, each counting 0.75 in the Score"`) || !strings.Contains(page, "a solve after the repair round counts 0.75") {
			t.Errorf("%s lacks the repaired-solve tooltip or the score meaning", path)
		}
	}

	// GET /api/runs/<id>: credit on every graded benchmark run, repaired_solve on 0.3.0 runs.
	for id, want := range map[string]struct {
		credit   float64
		repaired any
	}{firsty: {1, false}, fixer: {0.75, true}, stuck: {0, false}, older: {1, nil}, open: {0, false}} {
		_, got := env.runAPI(env.alice, id)
		if got["credit"] != want.credit || got["repaired_solve"] != want.repaired {
			t.Errorf("run %s: credit %v repaired_solve %v, want %v %v", id, got["credit"], got["repaired_solve"], want.credit, want.repaired)
		}
	}

	// GET /api/rounds: repaired_solves and repair_credit beside the first-try record.
	for model, want := range map[string][3]int{"fixer": {0, 1, 1}, "firsty": {1, 0, 0}, "stuck": {0, 1, 0}, "mixed": {1, 1, 1}} {
		res, e := http.Get(env.srv.URL + "/api/rounds?model=" + model)
		if e != nil {
			t.Fatal(e)
		}
		var v struct {
			Model roundsModel `json:"model"`
		}
		json.NewDecoder(res.Body).Decode(&v)
		res.Body.Close()
		if m := v.Model; m.FirstTrySolved != want[0] || m.RepairedRuns != want[1] || m.RepairedSolves != want[2] || m.RepairCredit != 0.75 {
			t.Errorf("/api/rounds %s: %+v", model, m)
		}
	}
	if all := env.get("/api/rounds"); !strings.Contains(all, `"repaired_solves":1`) || !strings.Contains(all, `"repair_credit":0.75`) {
		t.Errorf("/api/rounds lacks the repair credit fields")
	}

	// The run page says what a repaired solve counts, and what a failed repair counts.
	if page := env.get("/r/" + fixer); !strings.Contains(page, "PASSED · ") || strings.Count(page, "solved after one repair (counts 0.75)") < 2 {
		t.Error("the repaired run's page does not say it counts 0.75")
	}
	if page := env.get("/r/" + stuck); !strings.Contains(page, "still failing after the repair, so it counts 0 in the Score") || strings.Contains(page, "solved after one repair") {
		t.Error("the failed repair's page")
	}
	if page := env.get("/r/" + firsty); strings.Contains(page, "solved after one repair") {
		t.Error("a first-try solve says it was repaired")
	}

	// The profile's overview is labels and values only (Hugo, 2026-12-13): the repair credit is
	// said once, in the board's scoring note on /leaderboard (the profile has no board), and the
	// First try card is gone.
	if !strings.Contains(env.get("/leaderboard"), "solved after the one repair counts 0.75.") {
		t.Error("/leaderboard lacks the scoring note's repair credit")
	}
	if strings.Contains(env.get("/model/fixer"), "solved after the one repair counts 0.75.") {
		t.Error("/model/fixer still has the board's scoring note")
	}
	for _, path := range []string{"/model/fixer", "/model/stuck"} {
		profile := env.get(path)
		overview := profile[strings.Index(profile, `<dl class="summary-grid overview-grid">`):]
		overview = overview[:strings.Index(overview, "</dl>")]
		for _, gone := range []string{"solved after the repair round, each counting", "solved that way", "First try</a>", "run repaired"} {
			if strings.Contains(overview, gone) {
				t.Errorf("%s still shows %q in its overview", path, gone)
			}
		}
	}
}

// The About page and the score tooltips say what a repaired solve counts, in plain words.
func TestRepairCreditAboutText(t *testing.T) {
	env := newBenchEnv(t)
	about := env.get("/about")
	for _, want := range []string{
		`A task solved on the first try counts 1, solved after the one <a href="#repair">repair</a> counts 0.75, and not solved 0.`,
		"In the Score, a task solved on the first try counts 1, solved after the one repair counts 0.75, and still failing counts 0.",
		"the share of its runs solved (a solve after the repair counts 0.75)",
	} {
		if !strings.Contains(about, want) {
			t.Errorf("/about lacks %q", want)
		}
	}
	for _, stale := range []string{"is not scored", "within at most one repair round", "—"} {
		if strings.Contains(about, stale) {
			t.Errorf("/about still says %q", stale)
		}
	}
	for _, s := range []string{scoreMeaning, challengeScoreMeaning} {
		if !strings.Contains(s, "a solve after the repair round counts 0.75") {
			t.Errorf("score meaning %q", s)
		}
	}
	if bench := env.get("/bench"); !strings.Contains(bench, `<th title="solve rate (per-challenge average, each challenge weighs the same; a solve after the repair round counts 0.75) first;`) {
		t.Error("/bench's Score column lacks the repair credit")
	}
}
