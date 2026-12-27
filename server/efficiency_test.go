package main

import (
	"regexp"
	"strings"
	"testing"
)

// Efficiency is speed and compute (PLAN.md 04:55): tokens are not scored on their own, and a
// model of unknown size gets no compute score.

// The Fewest tokens boards count for nothing: reversing them leaves every score unchanged.
func TestComputeScoreIgnoresTokens(t *testing.T) {
	in := func(tokens []string) overallInput {
		return overallInput{
			Challenges: []string{"c1"},
			Counts:     map[string]map[string]overallCount{"a": {"c1": {3, 3, 0}}, "b": {"c1": {3, 3, 0}}},
			Boards: map[string]map[string][]string{
				"tokens":  {"c1": tokens},
				"compute": {"c1": {"a", "b"}},
				"time":    {"c1": {"b", "a"}},
			},
		}
	}
	for _, order := range [][]string{{"a", "b"}, {"b", "a"}} {
		got := map[string][2]string{}
		for _, x := range overallScores(in(order)) {
			got[x.Model] = [2]string{x.ComputeText, x.SpeedText}
		}
		if got["a"] != [2]string{"100", "0"} || got["b"] != [2]string{"0", "100"} {
			t.Errorf("tokens board %v changed the scores: %v", order, got)
		}
	}
}

// Unknown size: a solved model has no compute score; one that solved nothing is 0 anyway.
func TestComputeScoreSizeUnknown(t *testing.T) {
	rows := overallScores(overallInput{
		Challenges: []string{"c1", "c2"},
		Counts:     map[string]map[string]overallCount{"solver": {"c1": {3, 1, 0}, "c2": {3, 0, 0}}, "none": {"c1": {3, 0, 0}, "c2": {3, 0, 0}}},
		Boards:     map[string]map[string][]string{"tokens": {"c1": {"solver"}}, "time": {"c1": {"solver"}}},
	})
	got := map[string]overallRow{}
	for _, x := range rows {
		got[x.Model] = x
	}
	if x := got["solver"]; x.HasCompute || x.ComputeText != "" || x.TypicalCompute != "" {
		t.Errorf("solved, size unknown: no compute score: %+v", x)
	}
	if x := got["none"]; x.ComputeText != "0" || x.TypicalCompute != "" {
		t.Errorf("solved nothing: compute score 0 whatever the size: %+v", x)
	}
}

func TestFormatComputeShort(t *testing.T) {
	for flops, want := range map[int64]string{
		0:       "0.0 TFLOP",
		1.5e12:  "1.5 TFLOP",
		9.94e12: "9.9 TFLOP",
		2e13:    "20 TFLOP",
		6e14:    "600 TFLOP",
		1.2e16:  "12k TFLOP",
	} {
		if got := formatComputeShort(flops); got != want {
			t.Errorf("formatComputeShort(%d) = %q, want %q", flops, got, want)
		}
	}
}

// Home and /bench show the same columns in the same order, and no token-based score.
func TestBoardColumnsEfficiency(t *testing.T) {
	env := newBenchEnv(t)
	for _, c := range []string{"abc-001", "abc-002"} {
		for range 3 {
			env.bench(env.alice, benchOpts{challenge: c, model: "qwen3.5:9b", patch: []byte(fixPatch), tokens: 3000})
		}
	}
	th := regexp.MustCompile(`<th[^>]*>([^<]*)</th>`)
	headers := func(page, id string) string {
		i := strings.Index(page, id)
		if i < 0 {
			t.Fatalf("no %s", id)
		}
		head := page[i:]
		head = head[:strings.Index(head, "</thead>")]
		var names []string
		for _, m := range th.FindAllStringSubmatch(head, -1) {
			names = append(names, m[1])
		}
		return strings.Join(names, ", ")
	}
	home, bench := env.get("/"), env.get("/bench")
	if got := headers(home, `id="overall"`); got != "Place, Model, Score, Solved, Speed, Compute, Peak memory" {
		t.Errorf("home columns: %s", got)
	}
	if got := headers(bench, `aria-label="Benchmark"`); !strings.HasPrefix(got, "Place, Model, Score, Solved, Speed, Compute, Peak memory, Quant") {
		t.Errorf("/bench columns: %s", got)
	}
	for path, page := range map[string]string{"/": home, "/bench": bench} {
		for _, bad := range []string{"Efficiency", "tokens/solve", "tokens only", "Fewest tokens part"} {
			if strings.Contains(page, bad) {
				t.Errorf("%s still shows %q", path, bad)
			}
		}
	}
	if label := `TFLOP</span><small title="typical compute per solve, averaged per challenge: `; !strings.Contains(home, `<span class="token-value" title="typical compute per solve, averaged per challenge: `) || !strings.Contains(home, label) || !strings.Contains(bench, label) {
		t.Error("home and /bench show the typical compute, labeled per solve")
	}
}
