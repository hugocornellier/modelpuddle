package main

import (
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
	if intervalText(100, 100) != "100 to 100" || intervalText(81.6, 94.4) != "82 to 94" || rankRangeText(2, 4) != "rank #2 to #4" || rankRangeText(1, 1) != "rank #1" || rankRangeText(0, 0) != "" {
		t.Error("interval or rank range text")
	}
	// Each challenge weighs the same, whatever its seed count: 10/10 and 0/2 make 50, not 83.
	if score, n := passRateScore(map[string]overallCount{"c1": {10, 10}, "c2": {2, 0}}, []string{"c1", "c2", "c3"}); score != 50 || n != 2 {
		t.Errorf("score %v over %d challenges", score, n)
	}
}

// Rows tie when their interval overlaps the row above's; a chain of overlaps is one group, and
// the group takes the place of its first row. Provisional rows take no place.
func TestTieGroups(t *testing.T) {
	spans := []tieSpan{
		{90, 100, true}, {85, 95, true}, {80, 88, true}, // a chain: 1, =1, =1
		{40, 60, true}, {30, 45, true}, // =4, =4
		{10, 20, true},  // 6, alone
		{50, 99, false}, // provisional
		{0, 100, false}, // provisional
	}
	place, group, size := tieGroups(spans)
	if !reflect.DeepEqual(place, []int{1, 1, 1, 4, 4, 6, 0, 0}) || !reflect.DeepEqual(group[:6], []int{0, 0, 0, 1, 1, 2}) || !reflect.DeepEqual(size, []int{3, 3, 3, 2, 2, 1, 0, 0}) {
		t.Fatalf("place %v group %v size %v", place, group, size)
	}
	// Intervals that only meet at a point overlap; apart by any margin they do not.
	if place, _, _ := tieGroups([]tieSpan{{50, 100, true}, {0, 50, true}, {0, 49.9, true}}); !reflect.DeepEqual(place, []int{1, 1, 1}) {
		t.Errorf("meeting intervals: %v", place)
	}
	if place, _, _ := tieGroups([]tieSpan{{60, 100, true}, {0, 59, true}}); !reflect.DeepEqual(place, []int{1, 2}) {
		t.Errorf("separate intervals: %v", place)
	}
	if rowClass(true, true, 1) != "current-model tied tie-b" || rowClass(false, true, 2) != "tied tie-a" || rowClass(false, false, 0) != "" {
		t.Error("row classes")
	}
}

// The home page, /bench, the challenge boards and the profiles show the score with its 95%
// interval and the rank range, and mark tied rows; /about explains both.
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
	solid := `<td>1</td><td class="model-name">`
	tied := `<tr class="tied tie-b"><td><span class="tie-place" title="tied: 95% intervals overlap">=2</span><small class="tie-note">tied</small></td>`
	cell := func(score, interval, rank string) string {
		return `<td><span class="token-value mono">` + score + `</span><small class="mono score-interval" title="95% interval of the score">` + interval + `</small><small class="mono rank-range" title="95% range of the rank">` + rank + `</small></td>`
	}
	for _, path := range []string{"/", "/bench", "/model/weak"} {
		page := env.get(path)
		for _, want := range []string{solid, tied, cell("100", "100 to 100", "rank #1"), cell("0", "0 to 0", "rank #2"), `href="/about#interval"`, `href="/about#tied"`} {
			if !strings.Contains(page, want) {
				t.Errorf("%s lacks %q", path, want)
			}
		}
		if strings.Count(page, `<small class="tie-note">tied</small>`) != 2 {
			t.Errorf("%s: weak and weak2 are the only tied rows", path)
		}
	}
	if page := env.get("/model/weak"); !strings.Contains(page, `<dt>Overall rank</dt><dd class="big">tied #2 of 3</dd><dd>score 0, <a href="/about#interval">95% interval</a> 0 to 0 · rank #2 · <a href="/#overall">overall board</a></dd>`) {
		t.Error("the profile must give the tied place, the interval and the rank range")
	}
	if page := env.get("/model/solid"); !strings.Contains(page, `<dd class="big">#1 of 3</dd><dd>score 100, <a href="/about#interval">95% interval</a> 100 to 100 · rank #1 · `) {
		t.Error("an untied profile")
	}
	// A challenge board scores that challenge alone, so its interval comes from the seeds.
	if board := env.get("/c/abc-001?preset=minimal"); !strings.Contains(board, cell("100", "100 to 100", "rank #1")) || !strings.Contains(board, tied) {
		t.Error("the challenge board must carry the interval, rank range and ties")
	}
	about := env.get("/about")
	for _, want := range []string{"A model that passes every seed of every challenge has the interval 100 to 100", "Tokens are not comparable across models, since each model counts them with its own tokenizer, and speed depends on the machine.", "the middle 95% of the ranks the model took"} {
		if !strings.Contains(about, want) {
			t.Errorf("/about lacks %q", want)
		}
	}
	// Phone: the new cells keep to their columns and set no width floor.
	css := string(styleBytes)
	for _, want := range []string{".score-interval,.rank-range{font-size:.7rem;white-space:nowrap;margin-top:3px}", ".table-scroll tr.tied>td:first-child{box-shadow:inset 3px 0 0 var(--teal)}", ".table-scroll tr.tied.tie-b>td:first-child{box-shadow:inset 3px 0 0 var(--amber)}"} {
		if !strings.Contains(css, want) {
			t.Errorf("style lacks %q", want)
		}
	}
	tail := css[strings.Index(css, ".tie-place{"):]
	if strings.Contains(tail, "width") {
		t.Error("the tie and interval styles must not set a width")
	}
}
