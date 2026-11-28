package main

import (
	"strings"
	"testing"
)

// Under Speed and Compute the boards show a speed rating and a compute rating, so "score" only
// ever means the Score column: no page says "board score", and a model of unknown size reads
// "no compute rating".
func TestBoardsSayRatingNotBoardScore(t *testing.T) {
	env := newBenchEnv(t)
	fix := []byte(fixPatch)
	for _, c := range []string{"abc-001", "abc-002"} {
		for range 3 {
			env.bench(env.alice, benchOpts{challenge: c, model: "qwen3.5:9b", patch: fix, tokens: 3000, endFields: quietMachine(true)})
			env.bench(env.alice, benchOpts{challenge: c, model: "mystery", patch: fix, tokens: 700})
		}
	}
	speed := `<small class="board-place" title="speed rating out of 100, where 100 is best: first on every Fastest board, 0 is last; not part of the Score">speed rating `
	compute := `<small class="board-place" title="compute rating out of 100, where 100 is best: first on every Least compute board, 0 is last; not part of the Score">compute rating `
	unknown := `<small class="size-unknown" title="active parameter count unknown">no compute rating</small>`
	for _, path := range []string{"/", "/bench", "/model/qwen3.5:9b", "/model/mystery"} {
		page := env.get(path)
		if strings.Count(page, speed) != 2 || strings.Count(page, compute) != 1 || strings.Count(page, unknown) != 1 {
			t.Errorf("%s: each row needs a speed rating, and a compute rating or no compute rating", path)
		}
		if !strings.Contains(page, "speed rating out of 100 from the Fastest boards (100 is best, not part of the Score)") || !strings.Contains(page, "compute rating out of 100 from the Least compute boards (100 is best, not part of the Score)") {
			t.Errorf("%s: the Speed and Compute headers must explain the ratings", path)
		}
	}
	for _, path := range []string{"/", "/bench", "/model/qwen3.5:9b", "/model/mystery", "/about"} {
		page := strings.ToLower(env.get(path))
		for _, old := range []string{"board score", "compute score", "speed score"} {
			if strings.Contains(page, old) {
				t.Errorf("%s still says %q", path, old)
			}
		}
	}
	if about := env.get("/about"); !strings.Contains(about, "<strong>speed rating</strong> and the <strong>compute rating</strong>), where 100 is best") || !strings.Contains(about, "The ratings are not part of the Score.") {
		t.Error("/about must explain the speed and compute ratings")
	}
}
