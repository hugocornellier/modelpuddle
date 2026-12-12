package main

import (
	"strings"
	"testing"
)

// infoTip is the body of the page's info toggle with that label, "" when it has none.
func infoTip(page, label string) string {
	open := `<details class="info-tip"><summary>` + label + `</summary><div class="info-body">`
	i := strings.Index(page, open)
	if i < 0 {
		return ""
	}
	body := page[i+len(open):]
	return body[:strings.Index(body, "</div></details>")]
}

// Every page's explanation sits folded in a details toggle with a short label; the tables stay
// as they are, no board-explanation paragraph carries the long text any more, and /about keeps
// its full text.
func TestExplanationsFoldedInInfoTips(t *testing.T) {
	env := newBenchEnv(t)
	for _, c := range []string{"abc-001", "abc-002"} {
		for range 3 {
			env.bench(env.alice, benchOpts{challenge: c, model: "solid", patch: []byte(fixPatch)})
		}
	}
	env.bench(env.alice, benchOpts{model: "newcomer", patch: []byte(fixPatch)})
	for _, tc := range []struct{ path, label, want string }{
		{"/", "How scoring works", "<p>Score: the share of runs solved, averaged over the challenges, comes first."},
		{"/bench", "How this board works", "<p>Minimal prompt: the model gets the task and nothing on how to work.</p>"},
		{"/bench?preset=guided", "How this board works", "<p>Guided prompt: the task plus a work plan."},
		{"/c/abc-001", "How this board works", "<p>Fastest ranks by inference time, which depends on the hardware."},
		{"/c/abc-001?sort=compute", "How this board works", "<p>Least compute ranks by "},
		{"/c/abc-001?preset=minimal", "How this board works", "<p>One row per model, ranked by Score"},
		{"/model/solid", "How scoring works", "So models that solve as much are ordered by how efficient they are."},
		{"/model/solid", "What the columns mean", "<p>Best time: the fastest solved run on a "},
	} {
		page := env.get(tc.path)
		if body := infoTip(page, tc.label); !strings.Contains(body, tc.want) {
			t.Errorf("%s: the %q toggle lacks %q: %q", tc.path, tc.label, tc.want, body)
		}
		for _, long := range []string{"Score is the percentage of runs solved", "The minimal prompt gives the model", "Inference time depends on the hardware", "Benchmark runs with the current minimal prompt"} {
			if strings.Contains(page, long) {
				t.Errorf("%s: still shows the old long note %q", tc.path, long)
			}
		}
	}
	// The challenge board says it once: no intro paragraph above its sort tabs.
	if board := env.get("/c/abc-001"); strings.Count(board, `<details class="info-tip">`) != 1 || strings.Contains(board, `<p class="board-explanation">Benchmark runs`) {
		t.Error("/c/abc-001: one info toggle for the board, no intro paragraph")
	}
	// /bench: one toggle under the preset tabs, before the table; the table has no Profile column.
	bench := env.get("/bench")
	tip, table := strings.Index(bench, `<details class="info-tip"><summary>How this board works</summary>`), strings.Index(bench, `<table class="fastest-table score-board">`)
	if tip < 0 || table < 0 || tip > table || strings.Index(bench, `aria-label="Preset"`) > tip {
		t.Error("/bench: the info toggle sits between the preset tabs and the table")
	}
	head := bench[table:]
	head = head[:strings.Index(head, "</thead>")]
	if strings.Contains(head, "Profile") || strings.Count(head, "</th>") != 8 || strings.Contains(bench, `title="model profile">View</a>`) {
		t.Errorf("/bench: 8 columns, no Profile column: %s", head)
	}
	// The tie order: the higher unrounded Score, then the faster model first, in /about.
	about := env.get("/about")
	for _, want := range []string{"Within a shared place, the higher unrounded Score is listed first. Exactly equal Scores go by the faster model (shorter avg time per challenge), then by how high the model places on the challenges' Fastest boards, then the one whose runs passed more hidden tests, then by name. That order never changes the place.", "With exactly the same Score, the faster model (shorter avg time per challenge) is listed first.</dd>"} {
		if !strings.Contains(about, want) {
			t.Errorf("/about lacks %q", want)
		}
	}
	if strings.Contains(about, `class="info-tip"`) || strings.Contains(about, "listed by the share of hidden tests") {
		t.Error("/about keeps its full text, with the new tie order")
	}
	// One component, styled from style.css, that hides the default marker.
	rules := cssRules(t)
	if !hasRule(rules, "", ".info-tip>summary", "cursor:pointer", "list-style:none") || !hasRule(rules, "", ".info-tip>summary::-webkit-details-marker", "display:none") || !hasRule(rules, "", ".info-body", "border-left:2px solid var(--border)") {
		t.Error("style: the info toggle component")
	}
}
