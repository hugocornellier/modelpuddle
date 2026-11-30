package main

import (
	"math"
	"regexp"
	"strings"
	"testing"
)

// typicalTime is the geometric mean over challenges of each challenge's median quiet solved
// run, over the challenges with one; each challenge counts once, however many runs it has.
func TestTypicalTimeGeometricMean(t *testing.T) {
	for _, c := range []struct {
		name  string
		in    map[string][]int64
		ms    int64
		n     int
		title string // TimeTitle on a board of 3 challenges
	}{
		{"none", nil, 0, 0, ""},
		{"empty challenge left out", map[string][]int64{"c1": {}}, 0, 0, ""},
		// One challenge: its median, (8,000 + 130,000)/2.
		{"one challenge", map[string][]int64{"c1": {130000, 8000}}, 69000, 1, ", over 1 of 3 challenges"},
		// sqrt(10,000 × 40,000) = 20,000; the many runs on c2 count once.
		{"two challenges", map[string][]int64{"c1": {10000}, "c2": {40000, 40000, 40000, 40000, 40000}}, 20000, 2, ", over 2 of 3 challenges"},
		// Medians 2,000, 4,000 and 8,000 (c2's median of three, c3's of 7,000 and 9,000):
		// cube root of 64e9 = 4,000.
		{"all challenges", map[string][]int64{"c1": {2000}, "c2": {1000, 4000, 9000}, "c3": {7000, 9000}}, 4000, 3, ""},
		// Only some challenges have a quiet solve: the mean is over those, c3 adds nothing.
		{"some challenges", map[string][]int64{"c1": {3000}, "c2": {12000}, "c3": nil}, 6000, 2, ", over 2 of 3 challenges"},
		// A zero time counts as 1 ms rather than taking the mean to 0.
		{"zero time", map[string][]int64{"c1": {0}, "c2": {10000}}, 100, 2, ", over 2 of 3 challenges"},
	} {
		ms, n := typicalTime(c.in)
		if ms != c.ms || n != c.n {
			t.Errorf("%s: typicalTime %d over %d, want %d over %d", c.name, ms, n, c.ms, c.n)
		}
		if n == 0 {
			continue
		}
		title := overallRow{TimeChallenges: n, Total: 3}.TimeTitle()
		if want := "typical time: the geometric mean over challenges of each challenge's median quiet solved run" + c.title; title != want {
			t.Errorf("%s: title %q, want %q", c.name, title, want)
		}
	}
	// The mean is geometric: one long challenge does not swamp the rest. Six challenges at
	// 10 s and one at 300 s: 10 × 30^(1/7) = 16.3 s, where the arithmetic mean is 51.4 s.
	long := map[string][]int64{"c7": {300000}}
	for _, c := range []string{"c1", "c2", "c3", "c4", "c5", "c6"} {
		long[c] = []int64{10000}
	}
	if ms, n := typicalTime(long); n != 7 || ms != int64(math.Round(10000*math.Pow(30, 1.0/7))) || formatTypical(ms) != "16.3 s" {
		t.Errorf("long challenge: %d over %d (%s)", ms, n, formatTypical(ms))
	}
	if got := formatTypical(107000); got != "1 m 47 s" {
		t.Errorf("formatTypical(107000) = %q", got)
	}
}

// The flint:40b against inkling-2-mini case: a model faster on most challenges but with many
// runs on the slow one has the slower pooled median, yet must show the lower typical time,
// on the overall board and the per-challenge one, as its speed rating says.
func TestTypicalTimeFasterOnMostChallenges(t *testing.T) {
	// fast: 10 s on c1 to c6, and seven runs on the 300 s challenge c7. slow: 20 s (three runs
	// each) on c1 to c6, one run on c7.
	quiet := map[string]map[string][]int64{"fast": {}, "slow": {}}
	counts := map[string]map[string]overallCount{"fast": {}, "slow": {}}
	var challenges []string
	for _, c := range []string{"c1", "c2", "c3", "c4", "c5", "c6"} {
		challenges = append(challenges, c)
		quiet["fast"][c], quiet["slow"][c] = []int64{10000}, []int64{20000, 20000, 20000}
		counts["fast"][c], counts["slow"][c] = overallCount{3, 3}, overallCount{3, 3}
	}
	challenges = append(challenges, "c7")
	quiet["fast"]["c7"] = []int64{300000, 300000, 300000, 300000, 300000, 300000, 300000}
	quiet["slow"]["c7"] = []int64{300000}
	counts["fast"]["c7"], counts["slow"]["c7"] = overallCount{7, 7}, overallCount{3, 3}
	pooled := func(model string) int64 {
		var all []int64
		for _, ms := range quiet[model] {
			all = append(all, ms...)
		}
		return median(all)
	}
	if pooled("fast") <= pooled("slow") {
		t.Fatalf("the case needs fast's pooled median (%d) above slow's (%d)", pooled("fast"), pooled("slow"))
	}
	time := map[string][]string{}
	for _, c := range challenges {
		time[c] = []string{"fast", "slow"}
	}
	rows := overallScores(overallInput{Challenges: challenges, Counts: counts, Boards: map[string]map[string][]string{"time": time}, QuietMS: quiet})
	got := map[string]overallRow{}
	for _, x := range rows {
		got[x.Model] = x
	}
	fast, slow := got["fast"], got["slow"]
	fastMS, _ := typicalTime(quiet["fast"])
	slowMS, _ := typicalTime(quiet["slow"])
	// fast: 10 × 30^(1/7) = 16.3 s; slow: 20 × 15^(1/7) = 29.4 s.
	if fastMS >= slowMS || fast.TypicalTime != "16.3 s" || slow.TypicalTime != "29.4 s" || fast.TimeChallenges != 7 || fast.TimeTitle() != typicalTitle(7, 7) {
		t.Errorf("typical times: fast %q (%d ms), slow %q (%d ms)", fast.TypicalTime, fastMS, slow.TypicalTime, slowMS)
	}
	if fast.Speed <= slow.Speed || rows[0].Model != "fast" {
		t.Errorf("fast must lead on speed and in the tie order: %+v", rows)
	}
}

// The same on the rendered boards: the home page's overall board and /bench show each model's
// typical time, labeled avg per challenge, never the pooled median, and the tooltip says how
// many challenges a model with quiet solves on only some is over.
func TestTypicalTimeOnBoards(t *testing.T) {
	env := newBenchEnv(t)
	fix := []byte(fixPatch)
	run := func(challenge, model string, ms, times int) {
		for range times {
			env.bench(env.alice, benchOpts{challenge: challenge, model: model, patch: fix, ms: ms, endFields: quietMachine(true)})
		}
	}
	// fast: abc-001 at 10 s once, abc-002 at 290 s three times: pooled median 4 m 50 s,
	// typical sqrt(10 × 290) = 53.9 s. slow: abc-001 at 20 s three times, abc-002 at 300 s
	// once: pooled median 20.0 s, typical sqrt(20 × 300) = 1 m 17 s. part: abc-001 only.
	run("abc-001", "fast", 10000, 1)
	run("abc-002", "fast", 290000, 3)
	run("abc-001", "slow", 20000, 3)
	run("abc-002", "slow", 300000, 1)
	run("abc-001", "part", 5000, 1)
	all := typicalTitle(2, 2)
	part := strings.ReplaceAll(typicalTitle(1, 2), "'", "&#39;")
	for _, path := range []string{"/", "/bench"} {
		page := env.get(path)
		cell := func(model string) string {
			m := regexp.MustCompile(`<a class="model-link" href="/model/` + model + `"[^>]*><span>` + model + `</span></a>.*?</tr>`).FindString(page)
			if m == "" {
				t.Fatalf("%s: no row for %s", path, model)
			}
			return m
		}
		for model, want := range map[string]string{"fast": ">53.9 s</span>", "slow": ">1 m 17 s</span>", "part": ">5.0 s</span>"} {
			row := cell(model)
			if !strings.Contains(row, want) || !strings.Contains(row, `">avg per challenge</small>`) {
				t.Errorf("%s: %s's speed cell lacks %q labeled avg per challenge: %s", path, model, want, row)
			}
		}
		if row := cell("fast"); strings.Contains(row, "4 m 50 s") || !strings.Contains(row, `title="`+strings.ReplaceAll(all, "'", "&#39;")+`"`) {
			t.Errorf("%s: fast shows the pooled median or the wrong tooltip: %s", path, row)
		}
		if row := cell("part"); !strings.Contains(row, `title="`+part+`"`) {
			t.Errorf("%s: part's tooltip must say over 1 of 2 challenges: %s", path, row)
		}
		if !strings.Contains(page, `<th title="typical time: the geometric mean over challenges of each challenge&#39;s median quiet solved run (part of the Score&#39;s efficiency)">Speed</th>`) {
			t.Errorf("%s: the Speed header must explain the typical time", path)
		}
	}
	// One challenge's per-preset board keeps its plain median.
	board := env.get("/c/abc-002?preset=minimal")
	if strings.Contains(board, "avg per challenge") || !strings.Contains(board, `<th title="median inference of a quiet solved run, and the speed rating`) || !strings.Contains(board, "4 m 50 s") {
		t.Error("a challenge's per-preset board must show the plain median")
	}
}
