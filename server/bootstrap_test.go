package main

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
)

// bootstrapBoard is a small board: five challenges, models that pass some seeds and fail others.
func bootstrapBoard() ([]string, map[string]map[string]overallCount, map[string]bool) {
	challenges := []string{"c1", "c2", "c3", "c4", "c5"}
	counts := map[string]map[string]overallCount{
		"a": {"c1": {3, 3}, "c2": {3, 2}, "c3": {3, 3}, "c4": {5, 4}, "c5": {3, 1}},
		"b": {"c1": {3, 2}, "c2": {3, 2}, "c3": {3, 1}, "c4": {3, 3}, "c5": {3, 0}},
		"p": {"c1": {3, 2}, "c2": {1, 1}}, // provisional
	}
	return challenges, counts, map[string]bool{"a": true, "b": true}
}

// The bootstrap is seeded: the same board gives the same intervals and rank ranges every time,
// and a model added to the board leaves the other models' intervals as they were.
func TestBootstrapDeterministic(t *testing.T) {
	challenges, counts, ranked := bootstrapBoard()
	first, second := bootstrapScores(challenges, counts, ranked, nil), bootstrapScores(challenges, counts, ranked, nil)
	if !reflect.DeepEqual(first, second) || len(first) != 3 {
		t.Fatalf("two runs differ: %+v %+v", first, second)
	}
	for m, s := range first {
		score, _ := passRateScore(counts[m], challenges)
		if s.Low > score || s.High < score || s.Low < 0 || s.High > 100 || s.Low == s.High {
			t.Errorf("%s: interval %v to %v around %v", m, s.Low, s.High, score)
		}
		if (s.RankLow == 0) != !ranked[m] || s.RankLow > s.RankHigh || s.RankHigh > 2 {
			t.Errorf("%s: rank range %d to %d", m, s.RankLow, s.RankHigh)
		}
	}
	counts["z"] = map[string]overallCount{"c1": {3, 1}, "c2": {3, 1}, "c3": {3, 1}, "c4": {3, 1}, "c5": {3, 1}}
	ranked["z"] = true
	more := bootstrapScores(challenges, counts, ranked, nil)
	for _, m := range []string{"a", "b", "p"} {
		if more[m].Low != first[m].Low || more[m].High != first[m].High {
			t.Errorf("%s: interval moved when z joined: %+v, was %+v", m, more[m], first[m])
		}
	}
	// The cache gives back the same result, and a changed count recomputes.
	cached := cachedBootstrapScores(challenges, counts, ranked, nil)
	if again := cachedBootstrapScores(challenges, counts, ranked, nil); !reflect.DeepEqual(cached, more) || reflect.ValueOf(again).Pointer() != reflect.ValueOf(cached).Pointer() {
		t.Error("the cache must return the stored result for the same board")
	}
	counts["z"]["c1"] = overallCount{3, 3}
	if changed := cachedBootstrapScores(challenges, counts, ranked, nil); reflect.ValueOf(changed).Pointer() == reflect.ValueOf(cached).Pointer() || reflect.DeepEqual(changed["z"], cached["z"]) {
		t.Error("a changed count must recompute")
	}
	// The efficiency factor scales the redrawn scores and is part of the cache key.
	plain := cachedBootstrapScores(challenges, counts, ranked, nil)
	scaled := cachedBootstrapScores(challenges, counts, ranked, map[string]float64{"z": 0.97})
	if reflect.ValueOf(scaled).Pointer() == reflect.ValueOf(plain).Pointer() || math.Abs(scaled["z"].High-0.97*plain["z"].High) > 1e-9 || scaled["a"] != plain["a"] {
		t.Errorf("a factor must recompute and scale only its model: %+v, plain %+v", scaled["z"], plain["z"])
	}
}

// Known cases: a model that passes every seed of every challenge has the interval 100 to 100
// and is always first; one that fails every run has 0 to 0 and is always last; two models with
// the same runs share each resample's rank.
func TestBootstrapKnownCases(t *testing.T) {
	challenges := []string{"c1", "c2", "c3"}
	counts := map[string]map[string]overallCount{
		"all":   {"c1": {3, 3}, "c2": {4, 4}, "c3": {3, 3}},
		"none":  {"c1": {3, 0}, "c2": {3, 0}, "c3": {5, 0}},
		"none2": {"c1": {3, 0}, "c2": {3, 0}, "c3": {3, 0}},
	}
	stats := bootstrapScores(challenges, counts, map[string]bool{"all": true, "none": true, "none2": true}, nil)
	want := map[string]scoreStats{"all": {100, 100, 1, 1}, "none": {0, 0, 2, 2}, "none2": {0, 0, 2, 2}}
	if !reflect.DeepEqual(stats, want) {
		t.Fatalf("got %+v, want %+v", stats, want)
	}
	if intervalText(100, 100) != "99.99 to 99.99" || intervalText(81.649, 94.351) != "81.64 to 94.35" || rankRangeText(2, 4) != "rank in redraws #2 to #4" || rankRangeText(1, 1) != "rank in redraws #1" || rankRangeText(0, 0) != "" {
		t.Error("interval or rank range text")
	}
	// Each challenge weighs the same, whatever its seed count: 10/10 and 0/2 make 50, not 83.
	if score, n := passRateScore(map[string]overallCount{"c1": {10, 10}, "c2": {2, 0}}, []string{"c1", "c2", "c3"}); score != 50 || n != 2 {
		t.Errorf("score %v over %d challenges", score, n)
	}
}

// Places are standard competition ranking on the shown score: 1 + the number of placed models
// whose two-decimal score is higher. Rows share a place ("=") only when their shown scores are
// equal, also when the scores differ before rounding; provisional rows take no place.
func TestScorePlacesCompetition(t *testing.T) {
	rows := []placeRow{
		{"a", 1000, true}, {"b", 952, true}, {"c", 952, true}, {"d", 900, true}, {"e", 900, true}, {"f", 900, true}, {"g", 0, true},
		{"p", 999, false}, {"q", 952, false},
	}
	place, shared := scorePlaces(rows)
	if !reflect.DeepEqual(place, []int{1, 2, 2, 4, 4, 4, 7, 0, 0}) || !reflect.DeepEqual(shared, []bool{false, true, true, true, true, true, false, false, false}) {
		t.Fatalf("place %v shared %v", place, shared)
	}
	// 95.239 and 95.231 differ before rounding but both show 95.23, so they share =1; 95.229
	// shows 95.22 and is third, not =1.
	var keys []placeRow
	for i, score := range []float64{95.239, 95.231, 95.229} {
		keys = append(keys, placeRow{fmt.Sprint(i), shownHundredths(score), true})
	}
	if place, shared := scorePlaces(keys); !reflect.DeepEqual(place, []int{1, 1, 3}) || !reflect.DeepEqual(shared, []bool{true, true, false}) {
		t.Errorf("rounded ties: %v %v", place, shared)
	}
	// Several rows of one model (as on /bench) count once above the others and do not tie each other.
	if place, shared := scorePlaces([]placeRow{{"m", 800, true}, {"m", 800, true}, {"n", 700, true}}); !reflect.DeepEqual(place, []int{1, 1, 2}) || shared[0] || shared[1] {
		t.Errorf("one model's rows: %v %v", place, shared)
	}
}

// One challenge's bench board shows the plain pass rate with one decimal, always: 100.0, 0.0,
// and 95.238 as 95.2; a half rounds up.
func TestTenthsTextOneDecimal(t *testing.T) {
	for score, want := range map[float64]string{100: "100.0", 0: "0.0", 95.238: "95.2", 200.0 / 3: "66.7", 100.0 / 3: "33.3", 12.25: "12.3", 99.96: "100.0", 0.04: "0.0"} {
		if got := tenthsText(score); got != want {
			t.Errorf("tenthsText(%v) = %q, want %q", score, got, want)
		}
	}
	if shownTenths(95.238) != 952 || shownTenths(100) != 1000 {
		t.Error("shownTenths")
	}
}

// The live board of 2026-11-27 (12 models, 7 challenges, 3 seeds each): places follow the shown
// score, and the cascade has 2 runs on webdev-001, so it is provisional. The fixture has no
// time, compute or peak memory, so every efficiency is 0 and every score is 95% of the solve
// rate: the three models at 90.5% solved still share =2 at 85.95. The interval stays on each row
// for the profile, scaled the same way.
func TestLivePlaces(t *testing.T) {
	in := liveBoardInput()
	var got []string
	for _, r := range overallScores(in) {
		place := "prov."
		if r.Rank > 0 {
			place = fmt.Sprint(r.Rank)
			if r.Tied {
				place = "=" + place
			}
		}
		got = append(got, place+" "+r.Model+" "+r.ScoreText+" "+r.IntervalText)
	}
	want := []string{
		"1 muse-glimmer:30b 95.00 95.00 to 95.00", "=2 gemma4:12b 85.95 67.85 to 95.00", "=2 glm-4.7-flash 85.95 63.33 to 95.00", "=2 qwen3.5:9b 85.95 63.33 to 95.00",
		"5 ornith:9b 72.38 49.76 to 90.47", "6 qwen3.5:4b 63.33 36.19 to 85.95", "7 qwen3:4b-instruct 45.23 18.09 to 72.38", "8 qwen3:8b 36.19 9.04 to 67.85",
		"9 nemotron-3-nano:4b 27.14 4.52 to 58.80", "10 gemma4:e2b 22.61 4.52 to 45.23", "11 llama3.2:3b 0.00 0.00 to 0.00",
		"prov. nemotron-cascade-2:30b 90.47 76.90 to 95.00",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("board:\n%s", strings.Join(got, "\n"))
	}
}

// Every board (the home page, /bench, the profile's copy of the overall board) shows the place,
// "=" only on shared places, and the Score as one plain number: no interval, caption or second
// line in the cell. The profile gives the 95% range, the rank in redraws and the run count in
// words; /about says what the Score is and that equal Scores share a place.
func TestPlainScoreOnPages(t *testing.T) {
	env := newBenchEnv(t)
	fix, almost := []byte(fixPatch), []byte(almostPatch)
	for _, c := range []string{"abc-001", "abc-002"} {
		for range 3 {
			env.bench(env.alice, benchOpts{challenge: c, model: "solid", patch: fix})
			env.bench(env.alice, benchOpts{challenge: c, model: "weak", patch: almost})
			env.bench(env.alice, benchOpts{challenge: c, model: "weak2", patch: almost})
		}
	}
	// html/template writes the + as &#43;; a browser shows it as +.
	const rule = "place = 1 &#43; the number of models with a higher score"
	solid := `<td><span class="place" title="` + rule + `">1</span></td><td class="model-name">`
	tied := `<td><span class="place tie-place" title="shared: another model has the same score · ` + rule + `">=2</span></td>`
	cell := func(score string) string { return `<td><span class="token-value mono">` + score + `</span></td>` }
	for _, path := range []string{"/", "/bench", "/model/weak"} {
		page := env.get(path)
		for _, want := range []string{solid, tied, cell("95.00"), cell("0.00"), `href="/about#tied"`, `<th>Place</th>`} {
			if !strings.Contains(page, want) {
				t.Errorf("%s lacks %q", path, want)
			}
		}
		if strings.Count(page, `<span class="place tie-place"`) != 2 || strings.Contains(page, "<th>Rank</th>") {
			t.Errorf("%s: weak and weak2 are the only tied rows", path)
		}
		board := page[strings.Index(page, "<table"):]
		board = board[:strings.Index(board, "</table>")]
		for _, gone := range []string{"score-interval", "above-note", "clearly above", " to 95.00", "redraws", "95%", "runs passed", "no run passed"} {
			if strings.Contains(board, gone) {
				t.Errorf("%s: the board's cells must not show %q", path, gone)
			}
		}
	}
	if page := env.get("/model/weak"); !strings.Contains(page, `<dt>Overall place</dt><dd class="big" title="shared: another model has the same score · `+rule+`">=2 of 3</dd><dd class="score-summary">Score 0.00. 95% range 0.00 to 0.00 over 6 runs. Rerun with other seeds, it would likely place #2.</dd><dd><a href="/about#interval">what the range means</a> · <a href="/about#scoring"`) {
		t.Error("the profile must give the tied place, the score with its range and runs, and the rank in redraws")
	}
	if page := env.get("/model/solid"); !strings.Contains(page, `<dt>Overall place</dt><dd class="big" title="`+rule+`">1 of 3</dd><dd class="score-summary">Score 95.00. 95% range 95.00 to 95.00 over 6 runs. Rerun with other seeds, it would likely place #1.</dd>`) {
		t.Error("an untied profile")
	}
	about := env.get("/about")
	for _, want := range []string{
		"Score puts solving first: its base is the percentage of runs solved, averaged over the challenges so each counts the same.",
		"The top Score is 99.99 (100.00 is never shown), and a model that solves nothing scores 0.00.",
		"Models with the same shown Score share a place",
		"each model's profile page shows the 95% range of its Score and how many runs it stands on",
		"(1, =2, =2, 4)", "then by name. That order never changes the place.",
		"A model that passes every seed of every challenge has a range of one value, its Score",
		"The range does not decide places.",
	} {
		if !strings.Contains(about, want) {
			t.Errorf("/about lacks %q", want)
		}
	}
	for _, gone := range []string{"clearly above", "whole 95% range is", "rank in redraws #2 to #4"} {
		if strings.Contains(about, gone) {
			t.Errorf("/about still says %q", gone)
		}
	}
	css := string(styleBytes)
	if strings.Contains(css, "tr.tied") {
		t.Error("style: no group bars")
	}
	// A long model name stays in its sticky column, cut short rather than drawn over the score.
	if !strings.Contains(css, "max-width:11rem;box-shadow:1px 0 0 var(--border)}") || !strings.Contains(css, ".table-scroll td.model-name .model-line{display:block;overflow:hidden;text-overflow:ellipsis}") {
		t.Error("style: long model names keep to their column")
	}
	tail := css[strings.Index(css, ".tie-place{"):]
	if strings.Contains(tail, "width") {
		t.Error("the tie styles must not set a width")
	}
}

// liveBoardInput is the live board of 2026-11-27: 12 models, 7 challenges, 3 seeds each, but
// 2 on the cascade's webdev-001.
func liveBoardInput() overallInput {
	challenges := []string{"dart-001", "decompile-001", "flutter-001", "go-001", "python-001", "sql-001", "webdev-001"}
	solved := map[string][]int{
		"gemma4:12b":             {3, 3, 3, 3, 2, 2, 3},
		"gemma4:e2b":             {0, 0, 2, 1, 1, 1, 0},
		"glm-4.7-flash":          {3, 3, 3, 3, 3, 1, 3},
		"llama3.2:3b":            {0, 0, 0, 0, 0, 0, 0},
		"muse-glimmer:30b":       {3, 3, 3, 3, 3, 3, 3},
		"nemotron-3-nano:4b":     {1, 0, 1, 3, 1, 0, 0},
		"nemotron-cascade-2:30b": {3, 3, 3, 3, 2, 3, 2},
		"ornith:9b":              {3, 2, 1, 3, 2, 2, 3},
		"qwen3.5:4b":             {1, 1, 3, 3, 3, 1, 2},
		"qwen3.5:9b":             {3, 3, 3, 3, 3, 1, 3},
		"qwen3:4b-instruct":      {0, 0, 2, 2, 2, 3, 1},
		"qwen3:8b":               {2, 1, 0, 3, 0, 2, 0},
	}
	in := overallInput{Challenges: challenges, Counts: map[string]map[string]overallCount{}}
	for m, s := range solved {
		in.Counts[m] = map[string]overallCount{}
		for i, c := range challenges {
			graded := 3
			if m == "nemotron-cascade-2:30b" && c == "webdev-001" {
				graded = 2
			}
			in.Counts[m][c] = overallCount{graded, s[i]}
		}
	}
	return in
}
