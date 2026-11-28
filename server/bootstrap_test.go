package main

import (
	"fmt"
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
	first, second := bootstrapScores(challenges, counts, ranked), bootstrapScores(challenges, counts, ranked)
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
	more := bootstrapScores(challenges, counts, ranked)
	for _, m := range []string{"a", "b", "p"} {
		if more[m].Low != first[m].Low || more[m].High != first[m].High {
			t.Errorf("%s: interval moved when z joined: %+v, was %+v", m, more[m], first[m])
		}
	}
	// The cache gives back the same result, and a changed count recomputes.
	cached := cachedBootstrapScores(challenges, counts, ranked)
	if again := cachedBootstrapScores(challenges, counts, ranked); !reflect.DeepEqual(cached, more) || reflect.ValueOf(again).Pointer() != reflect.ValueOf(cached).Pointer() {
		t.Error("the cache must return the stored result for the same board")
	}
	counts["z"]["c1"] = overallCount{3, 3}
	if changed := cachedBootstrapScores(challenges, counts, ranked); reflect.ValueOf(changed).Pointer() == reflect.ValueOf(cached).Pointer() || reflect.DeepEqual(changed["z"], cached["z"]) {
		t.Error("a changed count must recompute")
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
	stats := bootstrapScores(challenges, counts, map[string]bool{"all": true, "none": true, "none2": true})
	want := map[string]scoreStats{"all": {100, 100, 1, 1}, "none": {0, 0, 2, 2}, "none2": {0, 0, 2, 2}}
	if !reflect.DeepEqual(stats, want) {
		t.Fatalf("got %+v, want %+v", stats, want)
	}
	if intervalText(100, 100) != "100 to 100" || intervalText(81.6, 94.4) != "82 to 94" || rankRangeText(2, 4) != "rank in redraws #2 to #4" || rankRangeText(1, 1) != "rank in redraws #1" || rankRangeText(0, 0) != "" {
		t.Error("interval or rank range text")
	}
	// Each challenge weighs the same, whatever its seed count: 10/10 and 0/2 make 50, not 83.
	if score, n := passRateScore(map[string]overallCount{"c1": {10, 10}, "c2": {2, 0}}, []string{"c1", "c2", "c3"}); score != 50 || n != 2 {
		t.Errorf("score %v over %d challenges", score, n)
	}
}

// Places follow the Chatbot Arena rule: 1 + the number of ranked rows whose low end is above
// the row's high end. Overlaps do not chain: a row is placed below every row that is clearly
// above it, whatever lies between them. Provisional rows take no place.
func TestIntervalPlaces(t *testing.T) {
	spans := []placeSpan{
		{100, 100, true}, {60, 100, true}, {55, 100, true}, // nobody clearly above: =1
		{10, 71, true}, {20, 80, true}, // only the 100 to 100 row is above: =2
		{5, 30, true},   // the rows above 30 at their low end, 100, 60 and 55: 4
		{0, 4, true},    // every ranked row but itself: 7
		{50, 99, false}, // provisional
		{0, 100, false}, // provisional, and not counted above anyone
	}
	place, shared := intervalPlaces(spans)
	if !reflect.DeepEqual(place, []int{1, 1, 1, 2, 2, 4, 7, 0, 0}) || !reflect.DeepEqual(shared, []bool{true, true, true, true, true, false, false, false, false}) {
		t.Fatalf("place %v shared %v", place, shared)
	}
	// Intervals that only meet at a point do not separate the rows; apart by any margin they do.
	if place, _ := intervalPlaces([]placeSpan{{50, 100, true}, {0, 50, true}}); !reflect.DeepEqual(place, []int{1, 1}) {
		t.Errorf("meeting intervals: %v", place)
	}
	if place, shared := intervalPlaces([]placeSpan{{60, 100, true}, {0, 59, true}}); !reflect.DeepEqual(place, []int{1, 2}) || shared[0] || shared[1] {
		t.Errorf("separate intervals: %v %v", place, shared)
	}
	// A place belongs to the row alone, so it need not follow the board's score order: a narrow
	// interval just under a sure row is placed 2 while a wide one with a lower score stays =1.
	if place, _ := intervalPlaces([]placeSpan{{90, 90, true}, {80, 85, true}, {20, 95, true}}); !reflect.DeepEqual(place, []int{1, 2, 1}) {
		t.Errorf("places out of score order: %v", place)
	}
}

// The live board of 2026-11-27 (12 models, 7 challenges, 3 seeds each): chained ties put 10 of
// 11 ranked models at =1; the Arena rule spreads them over five places. The cascade has 2 runs
// on webdev-001, so it is provisional.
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
		"=1 muse-glimmer:30b 100 100 to 100", "=1 gemma4:12b 90 71 to 100", "=1 glm-4.7-flash 90 67 to 100", "=1 qwen3.5:9b 90 67 to 100",
		"=2 ornith:9b 76 52 to 95", "=2 qwen3.5:4b 67 38 to 90", "=2 qwen3:4b-instruct 48 19 to 76", "=2 qwen3:8b 38 10 to 71",
		"5 nemotron-3-nano:4b 29 5 to 62", "6 gemma4:e2b 24 5 to 48", "11 llama3.2:3b 0 0 to 0",
		"prov. nemotron-cascade-2:30b 95 81 to 100",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("board:\n%s", strings.Join(got, "\n"))
	}
}

// The home page, /bench, the challenge boards and the profiles show the place with how many
// models are clearly above it (the rank in redraws in its tooltip), the score with its 95%
// interval, in words when it is one point, and mark shared places; /about explains both.
func TestScoreIntervalOnPages(t *testing.T) {
	env := newBenchEnv(t)
	fix, almost := []byte(fixPatch), []byte(almostPatch)
	for _, c := range []string{"abc-001", "abc-002"} {
		for range 3 {
			env.bench(env.alice, benchOpts{challenge: c, model: "solid", patch: fix})
			env.bench(env.alice, benchOpts{challenge: c, model: "weak", patch: almost})
			env.bench(env.alice, benchOpts{challenge: c, model: "weak2", patch: almost})
		}
	}
	placeCell := func(place, title, above string) string {
		class := "place"
		if strings.HasPrefix(place, "=") {
			class = "place tie-place"
		}
		return `<td><span class="` + class + `" title="` + title + `">` + place + `</span><small class="above-note">` + above + `</small></td>`
	}
	// html/template writes the + as &#43;; a browser shows it as +.
	const rule = "place = 1 &#43; the number of models clearly above (their whole interval is higher)"
	solid := placeCell("1", rule+" · rank in redraws #1", "none clearly above") + `<td class="model-name">`
	tied := `<tr>` + placeCell("=2", "shared with another model · "+rule+" · rank in redraws #2", "1 clearly above")
	cell := func(score, line, title string) string {
		return `<td><span class="token-value mono">` + score + `</span><small class="mono score-interval" title="` + title + `">` + line + `</small></td>`
	}
	for _, path := range []string{"/", "/bench", "/model/weak"} {
		page := env.get(path)
		for _, want := range []string{solid, tied, cell("100", "all 6 runs passed", "95% interval of the score: 100 to 100"), cell("0", "no run passed", "95% interval of the score: 0 to 0"), `href="/about#interval"`, `href="/about#tied"`, `<th>Place</th>`} {
			if !strings.Contains(page, want) {
				t.Errorf("%s lacks %q", path, want)
			}
		}
		if strings.Count(page, `<span class="place tie-place"`) != 2 || strings.Contains(page, "rank-range") || strings.Contains(page, "<th>Rank</th>") {
			t.Errorf("%s: weak and weak2 are the only tied rows, and the board shows no rank range", path)
		}
	}
	if page := env.get("/model/weak"); !strings.Contains(page, `<dt>Overall place</dt><dd class="big">=2 of 3</dd><dd><a href="/about#tied">1 model clearly above</a> · rank in redraws #2</dd><dd>score 0, <a href="/about#interval">95% interval</a> 0 to 0 · <a href="/#overall">overall board</a></dd>`) {
		t.Error("the profile must give the tied place, the models above, the rank in redraws and the interval")
	}
	if page := env.get("/model/solid"); !strings.Contains(page, `<dt>Overall place</dt><dd class="big">1 of 3</dd><dd><a href="/about#tied">no model clearly above</a> · rank in redraws #1</dd><dd>score 100, <a href="/about#interval">95% interval</a> 100 to 100 · `) {
		t.Error("an untied profile")
	}
	// A challenge board scores that challenge alone, so its interval comes from the seeds.
	if board := env.get("/c/abc-001?preset=minimal"); !strings.Contains(board, cell("100", "all 3 runs passed", "95% interval of the score: 100 to 100")) || !strings.Contains(board, `<span class="place tie-place" title="shared with another model · `+rule+` · rank in redraws #2">=2</span>`) {
		t.Error("the challenge board must carry the interval, rank range and ties")
	}
	about := env.get("/about")
	for _, want := range []string{"A model that passes every seed of every challenge has the interval 100 to 100", "Tokens are not comparable across models, since each model counts them with its own tokenizer, and speed depends on the machine.", "the middle 95% of the ranks the model took", "a model is placed below another only when its whole 95% range is below that model's range", "A place counts only the models whose whole 95% range is above this one, so places can skip numbers", "rank in redraws #2 to #4"} {
		if !strings.Contains(about, want) {
			t.Errorf("/about lacks %q", want)
		}
	}
	// Phone: the new cells keep to their columns and set no width floor.
	css := string(styleBytes)
	if !strings.Contains(css, ".score-interval{font-size:.7rem;white-space:nowrap;margin-top:3px}") || strings.Contains(css, "tr.tied") {
		t.Error("style: the score lines, and no group bars")
	}
	// A long model name stays in its sticky column, cut short rather than drawn over the score.
	if !strings.Contains(css, "max-width:11rem;box-shadow:1px 0 0 var(--border)}") || !strings.Contains(css, ".table-scroll td.model-name .model-line{display:block;overflow:hidden;text-overflow:ellipsis}") {
		t.Error("style: long model names keep to their column")
	}
	tail := css[strings.Index(css, ".tie-place{"):]
	if strings.Contains(tail, "width") {
		t.Error("the tie and interval styles must not set a width")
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
