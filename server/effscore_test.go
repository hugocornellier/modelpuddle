package main

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"testing"
)

// The overall Score is 100 × solve rate × (0.90 + 0.10 × E), E the equal-weight mean of speed,
// compute and peak memory, each on a log scale between fixed anchors.

// effModel is one model on a 7-challenge, 3-seed board: how many seeds it solves (21 is all),
// and its typical time (s), typical compute (TFLOP) and peak memory (GB); 0 is missing.
type effModel struct {
	name               string
	solved             int
	seconds, tflop, gb float64
}

// effBoard builds the board: each challenge's quiet runs and solved compute have the model's
// typical value as their median, so the geometric mean over challenges is that value. Missing
// solves come off the last challenges.
func effBoard(models ...effModel) overallInput {
	challenges := []string{"c1", "c2", "c3", "c4", "c5", "c6", "c7"}
	in := overallInput{
		Challenges:    challenges,
		Counts:        map[string]map[string]overallCount{},
		Boards:        map[string]map[string][]string{},
		QuietMS:       map[string]map[string][]int64{},
		SolvedCompute: map[string]map[string][]int64{},
		Peaks:         map[string]peakMemory{},
	}
	for _, m := range models {
		in.Counts[m.name] = map[string]overallCount{}
		in.QuietMS[m.name] = map[string][]int64{}
		in.SolvedCompute[m.name] = map[string][]int64{}
		missing := 21 - m.solved
		for i := len(challenges) - 1; i >= 0; i-- {
			c := challenges[i]
			fail := min(missing, 3)
			missing -= fail
			in.Counts[m.name][c] = overallCount{3, 3 - fail, 0}
			if 3-fail == 0 {
				continue
			}
			if m.seconds > 0 {
				in.QuietMS[m.name][c] = []int64{int64(math.Round(m.seconds * 1000))}
			}
			if m.tflop > 0 {
				in.SolvedCompute[m.name][c] = []int64{int64(math.Round(m.tflop * 1e12))}
			}
		}
		if m.gb > 0 {
			in.Peaks[peakKey(m.name)] = peakMemory{Bytes: int64(math.Round(m.gb * 1e9))}
		}
	}
	return in
}

// The live top four on 2026-11-30, every seed of every challenge solved.
var effTopFour = []effModel{
	{"flint:40b", 21, 17.2, 97, 25.2},
	{"inkling-2-mini", 21, 26.5, 196, 31.8},
	{"nemotron-cascade-2:30b", 21, 64, 352, 20.5},
	{"muse-glimmer:30b", 21, 93, 1600, 15.9},
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// Each metric is a log scale from its hi anchor (0) to its lo anchor (1), clamped: the
// geometric midpoint of the anchors is 0.5.
func TestEffScoreLogScaleAndClamp(t *testing.T) {
	for _, c := range []struct{ v, lo, hi, want float64 }{
		{60, speedLo, speedHi, 0.5},
		{1, speedLo, speedHi, 1},
		{3600, speedLo, speedHi, 0},
		{0.2, speedLo, speedHi, 1},
		{7200, speedLo, speedHi, 0},
		{math.Sqrt(1e5), computeLo, computeHi, 0.5},
		{0.5, computeLo, computeHi, 1},
		{2e5, computeLo, computeHi, 0},
		{16, peakLo, peakHi, 0.5},
		{0.9, peakLo, peakHi, 1},
		{512, peakLo, peakHi, 0},
	} {
		if got := logScale(c.v, c.lo, c.hi); !near(got, c.want) {
			t.Errorf("logScale(%v, %v, %v) = %v, want %v", c.v, c.lo, c.hi, got, c.want)
		}
	}
	if speedLo != 1 || speedHi != 3600 || computeLo != 1 || computeHi != 1e5 || peakLo != 1 || peakHi != 256 || !near(speedWeight+computeWeight+peakWeight, 1) || efficiencyShare != 0.10 {
		t.Error("anchors, weights or share changed")
	}
}

// A missing metric (0 or less) is left out and the others' weights count in full; none at all
// is E = 0.
func TestEffScoreMissingMetricRenormalized(t *testing.T) {
	for _, c := range []struct{ seconds, tflop, gb, want float64 }{
		{60, math.Sqrt(1e5), 16, 0.5},
		{60, 0, 16, 0.5},
		{60, 1, 0, 0.75},
		{0, 0, 16, 0.5},
		{1, 0, 0, 1},
		{0, 0, 0, 0},
		{1, 1, 1, 1},
		{3600, 1e5, 256, 0},
		{1, 1e5, 256, 1.0 / 3},
	} {
		if got := efficiency(c.seconds, c.tflop, c.gb); !near(got, c.want) {
			t.Errorf("efficiency(%v, %v, %v) = %v, want %v", c.seconds, c.tflop, c.gb, got, c.want)
		}
	}
	if !near(efficiencyFactor(0), 0.90) || !near(efficiencyFactor(1), 1) || !near(efficiencyFactor(0.5), 0.95) {
		t.Error("efficiencyFactor is 0.90 + 0.10 × E")
	}
}

// Two decimals, floored, never above 99.99.
func TestEffScoreShownCapAndFloor(t *testing.T) {
	for score, want := range map[float64]string{
		100: "99.99", 99.999: "99.99", 99.99: "99.99", 99.985: "99.98", 97.839: "97.83", 97.83: "97.83",
		95.238: "95.23", 50: "50.00", 0.009: "0.00", 0: "0.00", 12.5 * 0.95: "11.87",
	} {
		if got := scoreText(score); got != want {
			t.Errorf("scoreText(%v) = %q, want %q", score, got, want)
		}
	}
	if shownHundredths(100) != 9999 || shownHundredths(97.83) != 9783 {
		t.Error("shownHundredths")
	}
}

// A model that solves nothing scores 0.00 whatever its efficiency, and a perfect one 99.99.
func TestEffScoreZeroSolvedAndTop(t *testing.T) {
	rows := overallScores(effBoard(effModel{"none", 0, 1, 1, 1}, effModel{"all", 21, 1, 1, 1}))
	got := map[string]overallRow{}
	for _, x := range rows {
		got[x.Model] = x
	}
	if x := got["none"]; x.Score != 0 || x.ScoreText != "0.00" || x.IntervalText != "0.00 to 0.00" || x.Rank != 2 {
		t.Errorf("0 solved: %+v", x)
	}
	if x := got["all"]; !near(x.Score, 100) || x.ScoreText != "99.99" || x.IntervalText != "99.99 to 99.99" || x.Rank != 1 {
		t.Errorf("all solved, perfect efficiency: %+v", x)
	}
}

// The live top four all solve 21/21; efficiency now orders them, each in its own place:
// flint 95.57, inkling 95.05, nemotron-cascade 94.79, muse-glimmer 94.35.
func TestEffScoreTopFourOrdered(t *testing.T) {
	rows := overallScores(effBoard(effTopFour[3], effTopFour[1], effTopFour[2], effTopFour[0]))
	var got []string
	for _, x := range rows {
		got = append(got, fmt.Sprintf("%d %v %s %s", x.Rank, x.Tied, x.Model, x.ScoreText))
		if want := 100 * efficiencyFactor(efficiency(effTopFour[x.Rank-1].seconds, effTopFour[x.Rank-1].tflop, effTopFour[x.Rank-1].gb)); math.Abs(x.Score-want) > 1e-6 {
			t.Errorf("%s: score %v, want %v", x.Model, x.Score, want)
		}
	}
	want := []string{
		"1 false flint:40b 95.57",
		"2 false inkling-2-mini 95.05",
		"3 false nemotron-cascade-2:30b 94.79",
		"4 false muse-glimmer:30b 94.35",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("top four:\n%s", strings.Join(got, "\n"))
	}
}

// A model that misses one seed of 21 but has perfect efficiency (1 s, 1 TFLOP, 1 GB) scores
// 100 × (6 + 2/3)/7 = 95.23. It outranks every 21/21 model whose efficiency is under 0.5238:
// of the live top four, only flint (E 0.558, 95.57) stays ahead; inkling (95.05),
// nemotron-cascade (94.79) and muse-glimmer (94.35) fall below it. A 21/21 model at the worst
// anchors (1 hour, 100,000 TFLOP, 256 GB) scores the floor, 90.00.
func TestEffScorePerfectTwentyAmongFullSolvers(t *testing.T) {
	models := append([]effModel{}, effTopFour...)
	models = append(models, effModel{"perfect-20", 20, 1, 1, 1}, effModel{"worst-21", 21, 3600, 1e5, 256})
	var got []string
	for _, x := range overallScores(effBoard(models...)) {
		got = append(got, fmt.Sprintf("%d %s %s", x.Rank, x.Model, x.ScoreText))
	}
	want := []string{
		"1 flint:40b 95.57",
		"2 perfect-20 95.23",
		"3 inkling-2-mini 95.05",
		"4 nemotron-cascade-2:30b 94.79",
		"5 muse-glimmer:30b 94.35",
		"6 worst-21 90.00",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("board:\n%s", strings.Join(got, "\n"))
	}
	// The break-even: a 21/21 model passes a perfect 20/21 one once 0.90 + 0.10 E > 20/21.
	if e := (20.0/21 - 0.90) / 0.10; math.Abs(e-0.5238) > 1e-4 {
		t.Errorf("break-even E %v", e)
	}
}

// Exactly equal Scores keep the old tie order: both models clamp to E = 1 (under 1 s, no other
// figure), so both score 99.99 and share =1, and the faster one is listed first whatever its
// name.
func TestEffScoreExactTieFasterFirst(t *testing.T) {
	rows := overallScores(effBoard(effModel{"a-slow", 21, 0.8, 0, 0}, effModel{"z-fast", 21, 0.5, 0, 0}))
	if len(rows) != 2 || rows[0].Model != "z-fast" || rows[1].Model != "a-slow" || rows[0].Score != rows[1].Score || !rows[0].Tied || !rows[1].Tied || rows[0].Rank != 1 || rows[1].Rank != 1 || rows[0].ScoreText != "99.99" {
		t.Errorf("exact tie: %+v", rows)
	}
}

// One challenge's bench board uses the same Score over that challenge alone: S is the pass rate
// there, E comes from the median quiet solved time, the median solved compute and the peak memory.
// p solves 3 of 4 at the anchors' midpoints (60 s, sqrt(1e5) TFLOP, 16 GB): E 0.5, so
// 75 × 0.95 = 71.25. r solves as much at the best anchors: 75.00, ahead of p. q solves all 4 at
// the worst anchors: 90.00, first.
func TestEffScoreOneChallenge(t *testing.T) {
	in := overallInput{
		Challenges: []string{"c1"},
		Counts:     map[string]map[string]overallCount{"p": {"c1": {4, 3, 0}}, "q": {"c1": {4, 4, 0}}, "r": {"c1": {4, 3, 0}}},
		Boards:     map[string]map[string][]string{},
		QuietMS:    map[string]map[string][]int64{"p": {"c1": {20000, 60000, 300000}}, "q": {"c1": {3600000, 3600000, 7200000, 3600000}}, "r": {"c1": {500, 1000, 900}}},
		SolvedCompute: map[string]map[string][]int64{
			"p": {"c1": {1e14, int64(math.Round(math.Sqrt(1e5) * 1e12)), 1e17}},
			"q": {"c1": {1e17, 1e17, 1e17, 1e17}},
			"r": {"c1": {1e12, 1e12, 1e12}},
		},
		Peaks: map[string]peakMemory{"p": {Bytes: 16e9}, "q": {Bytes: 256e9}, "r": {Bytes: 1e9}},
	}
	var got []string
	for _, x := range overallScores(in) {
		got = append(got, fmt.Sprintf("%d %s %s %.4f", x.Rank, x.Model, x.ScoreText, x.Efficiency))
	}
	want := []string{"1 q 90.00 0.0000", "2 r 75.00 1.0000", "3 p 71.25 0.5000"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("one challenge:\n%s", strings.Join(got, "\n"))
	}
}

// The challenge page's Benchmark tab ranks by that Score, from that challenge's runs only: slow
// is fast on abc-002, which must not count on abc-001's board. fast solves 3 of 3 in 1 s (E 1):
// 99.99; slow solves 3 of 3 in 60 s (E 0.5): 95.00. Neither has a size or a peak memory reading.
func TestEffScoreChallengeBoardPage(t *testing.T) {
	env := newBenchEnv(t)
	fix := []byte(fixPatch)
	for range 3 {
		env.bench(env.alice, benchOpts{challenge: "abc-001", model: "slow", patch: fix, tokens: 1000, ms: 60000, endFields: quietMachine(true)})
		env.bench(env.alice, benchOpts{challenge: "abc-001", model: "fast", patch: fix, tokens: 1000, ms: 1000, endFields: quietMachine(true)})
		env.bench(env.alice, benchOpts{challenge: "abc-002", model: "slow", patch: fix, tokens: 1000, ms: 1000, endFields: quietMachine(true)})
	}
	page := env.get("/c/abc-001?preset=minimal")
	i := strings.Index(page, `aria-label="Benchmark"`)
	if i < 0 {
		t.Fatal("no Benchmark board")
	}
	board := page[i:]
	board = board[:strings.Index(board, "</table>")]
	var got []string
	for _, m := range regexp.MustCompile(`href="/model/([^"]+)"|<span class="token-value mono">([0-9.]+)</span></td>`).FindAllStringSubmatch(board, -1) {
		got = append(got, m[1]+m[2])
	}
	if s := strings.Join(got, " "); s != "fast 99.99 slow 95.00" {
		t.Errorf("abc-001 board: %q", s)
	}
	if p := strings.Join(placesOf(board), " "); p != "1 2" {
		t.Errorf("places %q", p)
	}
	if !strings.Contains(board, `<th title="`+challengeScoreMeaning+`">Score</th>`) {
		t.Error("the Score header says what a challenge's Score is")
	}
}
