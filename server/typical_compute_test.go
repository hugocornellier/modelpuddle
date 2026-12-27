package main

import (
	"math"
	"regexp"
	"strings"
	"testing"
)

// typicalCompute is the geometric mean over challenges of each challenge's median solved run's
// nominal compute, over the challenges with one; each challenge counts once, however many runs
// it has. A model with no parameter count has no compute values, so no typical compute.
func TestTypicalComputeGeometricMean(t *testing.T) {
	for _, c := range []struct {
		name  string
		in    map[string][]int64
		flops int64
		n     int
		title string // ComputeTitle on a board of 3 challenges
	}{
		{"size unknown", nil, 0, 0, ""},
		{"empty challenge left out", map[string][]int64{"c1": {}}, 0, 0, ""},
		// One challenge: its median, (2e13 + 6e13)/2.
		{"one challenge", map[string][]int64{"c1": {6e13, 2e13}}, 4e13, 1, ", over 1 of 3 challenges"},
		// sqrt(1e14 × 4e14) = 2e14; the many runs on c2 count once.
		{"two challenges", map[string][]int64{"c1": {1e14}, "c2": {4e14, 4e14, 4e14, 4e14, 4e14}}, 2e14, 2, ", over 2 of 3 challenges"},
		// Medians 2e12, 4e12 and 8e12: cube root of 64e36 = 4e12.
		{"all challenges", map[string][]int64{"c1": {2e12}, "c2": {1e12, 4e12, 9e12}, "c3": {7e12, 9e12}}, 4e12, 3, ""},
		// Only some challenges have a solve: the mean is over those, c3 adds nothing.
		{"some challenges", map[string][]int64{"c1": {3e12}, "c2": {12e12}, "c3": nil}, 6e12, 2, ", over 2 of 3 challenges"},
	} {
		flops, n := typicalCompute(c.in)
		if math.Abs(float64(flops-c.flops)) > float64(c.flops)*1e-12 || n != c.n {
			t.Errorf("%s: typicalCompute %d over %d, want %d over %d", c.name, flops, n, c.flops, c.n)
		}
		if n == 0 {
			continue
		}
		title := overallRow{ComputeChallenges: n, Total: 3}.ComputeTitle()
		if want := "typical compute per solve, averaged per challenge: the geometric mean over challenges of each challenge's median solved run" + c.title; title != want {
			t.Errorf("%s: title %q, want %q", c.name, title, want)
		}
	}
	// The overall board: a model with no parameter count has no typical compute (the board
	// shows n/a, size unknown), and one that solved only some challenges is over those.
	rows := overallScores(overallInput{
		Challenges:    []string{"c1", "c2"},
		Counts:        map[string]map[string]overallCount{"part": {"c1": {3, 3, 0}, "c2": {3, 0, 0}}, "mystery": {"c1": {3, 3, 0}, "c2": {3, 3, 0}}},
		Boards:        map[string]map[string][]string{"compute": {"c1": {"part"}}},
		HasParams:     map[string]bool{"part": true},
		SolvedCompute: map[string]map[string][]int64{"part": {"c1": {8e12, 9e12, 7e12}}},
	})
	got := map[string]overallRow{}
	for _, x := range rows {
		got[x.Model] = x
	}
	if x := got["part"]; x.TypicalCompute != "8.0 TFLOP" || x.ComputeChallenges != 1 || x.ComputeTitle() != computeTitle(1, 2) || !strings.HasSuffix(x.ComputeTitle(), ", over 1 of 2 challenges") {
		t.Errorf("part: %q over %d (%s)", x.TypicalCompute, x.ComputeChallenges, x.ComputeTitle())
	}
	if x := got["mystery"]; x.TypicalCompute != "" || x.ComputeChallenges != 0 || x.HasCompute || x.ComputeText != "" {
		t.Errorf("mystery (size unknown) must have no compute value or rating: %+v", x)
	}
}

// The flint:40b against inkling-2-mini case for compute: a model that uses less compute on
// most challenges but has many runs on the costly one has an equal or higher pooled median,
// yet must show the lower typical compute, as its compute rating says.
func TestTypicalComputeLeanerOnMostChallenges(t *testing.T) {
	// lean: 10 TFLOP on c1 to c6, and seven runs at 300 TFLOP on c7. heavy: 20 TFLOP (three runs
	// each) on c1 to c6, one run at 300 TFLOP on c7.
	flops := map[string]map[string][]int64{"lean": {}, "heavy": {}}
	counts := map[string]map[string]overallCount{"lean": {}, "heavy": {}}
	var challenges []string
	for _, c := range []string{"c1", "c2", "c3", "c4", "c5", "c6"} {
		challenges = append(challenges, c)
		flops["lean"][c], flops["heavy"][c] = []int64{10e12}, []int64{20e12, 20e12, 20e12}
		counts["lean"][c], counts["heavy"][c] = overallCount{3, 3, 0}, overallCount{3, 3, 0}
	}
	challenges = append(challenges, "c7")
	flops["lean"]["c7"] = []int64{300e12, 300e12, 300e12, 300e12, 300e12, 300e12, 300e12}
	flops["heavy"]["c7"] = []int64{300e12}
	counts["lean"]["c7"], counts["heavy"]["c7"] = overallCount{7, 7, 0}, overallCount{3, 3, 0}
	pooled := func(model string) int64 {
		var all []int64
		for _, f := range flops[model] {
			all = append(all, f...)
		}
		return median(all)
	}
	if pooled("lean") < pooled("heavy") {
		t.Fatalf("the case needs lean's pooled median (%d) at or above heavy's (%d)", pooled("lean"), pooled("heavy"))
	}
	compute := map[string][]string{}
	for _, c := range challenges {
		compute[c] = []string{"lean", "heavy"}
	}
	rows := overallScores(overallInput{Challenges: challenges, Counts: counts, Boards: map[string]map[string][]string{"compute": compute}, HasParams: map[string]bool{"lean": true, "heavy": true}, SolvedCompute: flops})
	got := map[string]overallRow{}
	for _, x := range rows {
		got[x.Model] = x
	}
	lean, heavy := got["lean"], got["heavy"]
	leanF, _ := typicalCompute(flops["lean"])
	heavyF, _ := typicalCompute(flops["heavy"])
	// lean: 10 × 30^(1/7) = 16.3 TFLOP, shown 16; heavy: 20 × 15^(1/7) = 29.4, shown 29.
	if leanF >= heavyF || lean.TypicalCompute != "16 TFLOP" || heavy.TypicalCompute != "29 TFLOP" || lean.ComputeChallenges != 7 || lean.ComputeTitle() != computeTitle(7, 7) {
		t.Errorf("typical compute: lean %q (%d), heavy %q (%d)", lean.TypicalCompute, leanF, heavy.TypicalCompute, heavyF)
	}
	if lean.Compute <= heavy.Compute {
		t.Errorf("lean must have the higher compute rating: %v vs %v", lean.Compute, heavy.Compute)
	}
}

// The same on the rendered boards: the home page's overall board, a model profile's and /bench
// show each model's typical compute, labeled avg per solve with no "~", never the pooled median; the
// tooltip says how many challenges a model that solved only some is over; a model with no
// parameter count shows n/a, size unknown. One challenge's per-preset board keeps the median
// per solve.
func TestTypicalComputeOnBoards(t *testing.T) {
	env := newBenchEnv(t)
	fix := []byte(fixPatch)
	run := func(challenge, model string, tokens, times int) {
		for range times {
			env.bench(env.alice, benchOpts{challenge: challenge, model: model, patch: fix, tokens: tokens})
		}
	}
	// With 10B active, compute is 2e10 × tokens. lean: abc-001 at 20 TFLOP once, abc-002 at
	// 100 TFLOP three times: pooled median 100, typical sqrt(20 × 100) = 45. heavy: abc-001 at
	// 30 TFLOP three times, abc-002 at 120 TFLOP once: pooled median 30, typical sqrt(30 × 120)
	// = 60. part: abc-001 only, 8.0 TFLOP. mystery: no parameter count.
	run("abc-001", "lean", 1000, 1)
	run("abc-002", "lean", 5000, 3)
	run("abc-001", "heavy", 1500, 3)
	run("abc-002", "heavy", 6000, 1)
	run("abc-001", "part", 400, 1)
	run("abc-001", "mystery", 1000, 1)
	if _, e := env.db.Exec("UPDATE runs SET total_params=10000000000,active_params=10000000000 WHERE model_name IN ('lean','heavy','part')"); e != nil {
		t.Fatal(e)
	}
	all := strings.ReplaceAll(computeTitle(2, 2), "'", "&#39;")
	part := strings.ReplaceAll(computeTitle(1, 2), "'", "&#39;")
	for _, path := range []string{"/", "/bench", "/leaderboard"} {
		page := env.get(path)
		cell := func(model string) string {
			m := regexp.MustCompile(`<a class="model-link" href="/model/` + model + `"[^>]*><span>` + model + `</span></a>.*?</tr>`).FindString(page)
			if m == "" {
				t.Fatalf("%s: no row for %s", path, model)
			}
			return m
		}
		for model, want := range map[string]string{"lean": ">45 TFLOP</span>", "heavy": ">60 TFLOP</span>", "part": ">8.0 TFLOP</span>"} {
			row := cell(model)
			if !strings.Contains(row, want+`<small title="`) || !strings.Contains(row, `">avg per solve</small></td>`) || strings.Contains(row, "~") {
				t.Errorf("%s: %s's compute cell lacks %q labeled avg per solve: %s", path, model, want, row)
			}
		}
		if row := cell("lean"); strings.Contains(row, "100 TFLOP") || !strings.Contains(row, `title="`+all+`"`) {
			t.Errorf("%s: lean shows the pooled median or the wrong tooltip: %s", path, row)
		}
		if row := cell("part"); !strings.Contains(row, `title="`+part+`"`) {
			t.Errorf("%s: part's tooltip must say over 1 of 2 challenges: %s", path, row)
		}
		if row := cell("mystery"); !strings.Contains(row, ">n/a, size unknown</span>") || strings.Contains(row, "per solve") {
			t.Errorf("%s: mystery must show n/a, size unknown: %s", path, row)
		}
		if !strings.Contains(page, `<th title="typical compute per solve, averaged per challenge: the geometric mean over challenges of each challenge&#39;s median solved run, in nominal compute (2 × active parameters × tokens; part of the Score&#39;s efficiency)">Compute</th>`) {
			t.Errorf("%s: the Compute header must explain the typical compute", path)
		}
	}
	// One challenge's per-preset board keeps its plain median per solve.
	board := env.get("/c/abc-002?preset=minimal")
	if strings.Contains(board, "typical compute") || !strings.Contains(board, `<th title="median nominal compute of a solved run`) || !strings.Contains(board, "~100 TFLOP<small>per solve</small>") {
		t.Error("a challenge's per-preset board must show the plain median per solve")
	}
}
