package main

import (
	"strings"
	"testing"
)

// The model boards have no Challenges column: a model is placed only with runs on every
// challenge, and a provisional row says what it lacks. On /bench, a row that is one of several
// setups of a placed model and ran fewer challenges says so under its name.
func TestBoardsHaveNoChallengesColumn(t *testing.T) {
	env := newBenchEnv(t)
	fix := []byte(fixPatch)
	other := "sha256:" + strings.Repeat("9", 64)
	for range 3 {
		env.bench(env.alice, benchOpts{challenge: "abc-001", model: "pm", patch: fix})
		env.bench(env.alice, benchOpts{challenge: "abc-002", model: "pm", patch: fix})
	}
	env.bench(env.alice, benchOpts{challenge: "abc-001", model: "pm", digest: other, patch: fix})
	for range 3 {
		env.bench(env.alice, benchOpts{challenge: "abc-001", model: "pv", patch: fix})
	}
	missing := `provisional: not run on <span class="cid">abc-002</span></small>`
	for _, path := range []string{"/", "/bench", "/leaderboard"} {
		page := env.get(path)
		if strings.Contains(page, "<th>Challenges</th>") || strings.Contains(page, `<td class="mono">2/2</td>`) || strings.Contains(page, `<td class="mono">1/2</td>`) {
			t.Errorf("%s still has a Challenges column", path)
		}
		if !strings.Contains(page, missing) {
			t.Errorf("%s does not say what the provisional model lacks", path)
		}
	}
	bench := env.get("/bench")
	if strings.Count(bench, `<small class="row-coverage">this setup ran 1 of 2 challenges</small>`) != 1 || strings.Contains(bench, "this setup ran 2 of 2") {
		t.Error("/bench marks only the setup row that ran fewer challenges than its model")
	}
	if strings.Contains(env.get("/c/abc-001?preset=minimal"), `<small class="row-coverage">`) {
		t.Error("a one-challenge board has no setup coverage note")
	}
}
