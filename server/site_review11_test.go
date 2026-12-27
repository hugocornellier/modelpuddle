package main

import (
	"regexp"
	"strings"
	"testing"
)

// The player tables agree: both say Track and show the challenge ID with its title under it.
// Recent runs leads with the challenge and its result, so a phone shows the outcome first.
func TestPlayerTablesAgree(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch)})
	page := env.get("/u/Alice")
	table := func(label string) string {
		s := page[strings.Index(page, `aria-label="`+label+`"`):]
		return s[:strings.Index(s, "</table>")]
	}
	best, recent := table("Best results"), table("Recent runs")
	cell := `<td><a class="cid" href="/c/abc-001">abc-001</a><small>Fix it abc-001</small></td>`
	for name, html := range map[string]string{"Best results": best, "Recent runs": recent} {
		if !strings.Contains(html, "<th>Track</th>") || strings.Contains(html, "<th>Board</th>") {
			t.Errorf("%s does not say Track", name)
		}
		if !strings.Contains(html, cell) || !strings.Contains(html, "<td>Benchmark · minimal</td>") {
			t.Errorf("%s does not show the ID, title and track the same way: %s", name, html)
		}
	}
	if !strings.Contains(recent, "<thead><tr><th>Challenge</th><th>Result</th><th>Track</th><th>Date (UTC)</th>") || !strings.Contains(recent, cell+`<td class="result-cell">All tests passed</td><td>Benchmark · minimal</td><td class="mono">`) {
		t.Error("Recent runs does not lead with the challenge and its result")
	}
	css := string(mustAsset(t, "static/style.css"))
	if !strings.Contains(css, ".player-table td small{margin-top:3px}") {
		t.Error("the title under the ID has no spacing")
	}
	// On a phone the result's explanation wraps under it, so the Result column fits the screen.
	if !strings.Contains(css, ".player-table td.result-cell small{white-space:normal;width:10rem}") {
		t.Error("the result explanation does not wrap on phones")
	}
}

// The run page tells one story about versions and thinking: the harness version is labelled as
// the harness (linked to the glossary) inside a named CLI release, and thinking says whether the
// run used it, with the setting, instead of a separate "Thinking setting" card.
func TestRunPageHarnessAndThinkingStory(t *testing.T) {
	env := newBenchEnv(t)
	thought := env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch), think: true, late: []map[string]any{thoughtReply}})
	silent := env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch), think: true})
	plain := env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch)})
	harness := `<a href="/about#harness">Harness</a> <span class="nowrap">0.2.0-dev</span>, in CLI <span class="nowrap">0.5.0</span></dd>`
	for run, want := range map[string]string{
		thought: "<dd>Thinking: used (setting auto)</dd>",
		silent:  "<dd>Thinking: not used (setting auto)</dd>",
		plain:   "<dd>Thinking: not used (setting auto)</dd>",
	} {
		page := env.get("/r/" + run)
		if !strings.Contains(page, harness+want) {
			t.Errorf("run page summary lacks %q", harness+want)
		}
		if strings.Contains(page, "Thinking setting") || strings.Contains(page, "Bench harness") || regexp.MustCompile(`thinking (on|off)</dd>`).MatchString(page) {
			t.Error("run page still splits the thinking story")
		}
	}
	dev := env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch), start: map[string]any{"cli_version": "dev"}})
	if page := env.get("/r/" + dev); !strings.Contains(page, `<a href="/about#harness">Harness</a> <span class="nowrap">0.2.0-dev</span>, in an <a href="/about#dev-build">unreleased build</a> of the CLI</dd>`) || strings.Contains(page, ", in CLI") {
		t.Error("a development build names no CLI release")
	}
}

// The model page has no Nudges card (Hugo, 2026-12-13); the glossary keeps its terms.
func TestModelNudgesCardLinksGlossary(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "m", patch: []byte(almostPatch), reason: "cap_hit"})
	env.bench(env.alice, benchOpts{model: "m", patch: []byte(almostPatch), reason: "cap_hit"})
	page := env.get("/model/m")
	if strings.Contains(page, `<dt><a href="/about#nudges">Nudges</a></dt>`) || strings.Contains(page, `<a href="/about#cap-hit">cap hits</a>`) {
		t.Error("the profile still has a Nudges card")
	}
	about := env.get("/about")
	for _, id := range []string{`id="nudges"`, `id="cap-hit"`, `id="harness"`} {
		if !strings.Contains(about, id) {
			t.Errorf("glossary lacks %s", id)
		}
	}
}
