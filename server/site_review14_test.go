package main

import (
	"regexp"
	"strings"
	"testing"
)

// visibleText is a page's text without its tags, so class names such as "unranked" do not count.
func visibleText(page string) string {
	return regexp.MustCompile(`<[^>]+>`).ReplaceAllString(page, " ")
}

// A run that changed no file is "No patch" on every page that names its outcome: the run page,
// the model's run history and seed dots, and the player's recent runs. "Tests could not run"
// and the build-broken text stay for patches that broke the build, so no page uses them for it.
func TestNoPatchReadsTheSameEverywhere(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "np", patch: []byte(fixPatch)})
	run := env.bench(env.alice, benchOpts{model: "np"})
	var code string
	env.db.QueryRow("SELECT COALESCE(error_code,'') FROM runs WHERE id=?", run).Scan(&code)
	if code != "no_patch" {
		t.Fatalf("an empty patch must fail as no_patch, got %q", code)
	}
	link := `<a class="result-help" href="/about#no-patch" title="the model never edited a file">No patch</a>`
	runPage := env.get("/r/" + run)
	model := env.get("/model/np")
	player := regexp.MustCompile(`by <a href="(/u/[^"]+)"`).FindStringSubmatch(runPage)
	if player == nil {
		t.Fatal("run page names no player")
	}
	pages := map[string]string{"/r/" + run: runPage, "/model/np": model, player[1]: env.get(player[1])}
	for _, sort := range []string{"", "?sort=time", "?sort=compute", "?sort=tokens", "?preset=minimal"} {
		pages["/c/abc-001"+sort] = env.get("/c/abc-001" + sort)
	}
	if !strings.Contains(runPage, `FAILED · No patch<small>The model never edited a file, so there was nothing to test.</small>`) {
		t.Error("the run page verdict says No patch with why")
	}
	if !strings.Contains(model, `<td class="bad">`+link+`</td>`) || !strings.Contains(model, ": failed, no patch") {
		t.Error("the model's run history and seed dots say No patch")
	}
	if !strings.Contains(pages[player[1]], `<td class="result-cell">`+link+"<small>The model never edited a file, so there was nothing to test.</small></td>") {
		t.Error("the player's recent runs say No patch")
	}
	for path, page := range pages {
		if strings.Contains(page, "Tests could not run") || strings.Contains(page, couldNotRunDetail) || strings.Contains(page, "changed no file") {
			t.Errorf("%s: a no-patch run must not read as a broken build", path)
		}
	}
	about := env.get("/about")
	if !strings.Contains(about, `<div id="no-patch"><dt>No patch</dt><dd>The run ended without changing any file, so there was nothing to test. Either the model never edited a file, or every edit it tried failed`) || !strings.Contains(about, `<div id="could-not-run">`) {
		t.Error("/about defines No patch beside Tests could not run")
	}
}

// A reply with content whose engine reported 0 tokens in and out says so, in place of zeros;
// a reply with nothing in it keeps "empty response".
func TestUnreportedTokensLabel(t *testing.T) {
	blocks := traceBlocks([]byte(`{"event":"llm.response","text":"Now let me run the tests:","prompt_eval_count":0,"eval_count":0}
{"event":"llm.response","text":"","prompt_eval_count":0,"eval_count":0}
{"event":"llm.response","text":"done","prompt_eval_count":10,"eval_count":2}
`), true)
	if len(blocks) != 3 || !blocks[0].Unreported || blocks[0].Empty || blocks[1].Unreported || !blocks[1].Empty || blocks[2].Unreported {
		t.Fatalf("only the first reply has content and no tokens: %+v", blocks)
	}
	env := newBenchEnv(t)
	late := []map[string]any{
		{"event": "llm.response", "text": "Now let me run the tests:", "prompt_eval_count": 0, "eval_count": 0, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0},
		{"event": "llm.response", "text": "", "prompt_eval_count": 0, "eval_count": 0, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0},
	}
	page := env.get("/r/" + env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch), late: late}))
	if strings.Count(page, `<aside class="ledger"><span class="muted" title="the engine reported 0 prompt and 0 completion tokens for a reply that has content">tokens not reported by the engine</span>`) != 1 {
		t.Error("the reply with text says its tokens were not reported")
	}
	if strings.Count(page, `>empty response</p>`) != 1 || strings.Count(page, "<span>prompt 0</span>") != 1 {
		t.Error("the empty reply keeps empty response and its zeros")
	}
}

// A model keeps one badge colour on every page, by its first run on any challenge (both models
// here are in the "same" monogram family; their colourStarts, 11 and 1, are both free).
func TestModelColorSameOnEveryPage(t *testing.T) {
	env := newBenchEnv(t)
	fix := []byte(fixPatch)
	env.bench(env.alice, benchOpts{challenge: "abc-002", model: "same-first", patch: fix})
	env.bench(env.alice, benchOpts{challenge: "abc-001", model: "same-second", patch: fix})
	env.bench(env.alice, benchOpts{challenge: "abc-001", model: "same-first", patch: fix})
	dot := func(page, model string) string {
		m := regexp.MustCompile(badgePattern + `<a class="model-link" href="/model/` + model + `"`).FindStringSubmatch(page)
		if m == nil {
			return ""
		}
		return m[1]
	}
	one, two := env.get("/c/abc-001"), env.get("/c/abc-002")
	if dot(one, "same-first") != "c11" || dot(two, "same-first") != "c11" || dot(one, "same-second") != "c1" {
		t.Errorf("first is c11 on both challenges and second c1: %q %q %q", dot(one, "same-first"), dot(two, "same-first"), dot(one, "same-second"))
	}
	for _, path := range []string{"/", "/bench", "/c/abc-001?sort=tokens"} {
		if page := env.get(path); dot(page, "same-first") != "c11" || dot(page, "same-second") != "c1" {
			t.Errorf("%s: %q %q", path, dot(page, "same-first"), dot(page, "same-second"))
		}
	}
}

// Home's Fewest tokens time says (busy) when that run was on a busy machine, as Fastest
// leaves it out, linking to the quiet-machine entry.
func TestHomeMarksBusyFewestTokensTime(t *testing.T) {
	busy := `9.6 s (<a href="/about#quiet" title="run on a busy machine, so the Fastest column leaves it out">busy</a>)</small>`
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "a", patch: []byte(fixPatch), tokens: 2000, ms: 12000, endFields: quietMachine(true)})
	if strings.Contains(env.get("/"), ">busy</a>") {
		t.Error("a quiet run is not marked busy")
	}
	env.bench(env.alice, benchOpts{model: "a", patch: []byte(fixPatch), tokens: 1500, ms: 9600, endFields: quietMachine(false)})
	if home := env.get("/"); !strings.Contains(home, busy) || !strings.Contains(home, "12.0 s") {
		t.Error("the busy run's time is marked, beside the quiet Fastest time")
	}
	if !strings.Contains(env.get("/about"), `id="quiet"`) {
		t.Error("the busy link needs its /about entry")
	}
}

// /bench names the hardware once when every run used the same machine, and keeps the Hardware
// column when machines differ. The place caption never wraps on desktop.
func TestBenchHardwareOnceWhenShared(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "a", patch: []byte(fixPatch)})
	env.bench(env.alice, benchOpts{model: "b", patch: []byte(fixPatch)})
	for _, path := range []string{"/bench", "/c/abc-001?preset=minimal"} {
		page := env.get(path)
		if strings.Contains(page, "<th>Hardware</th>") || strings.Contains(page, `class="hardware-cell"`) || !strings.Contains(page, `</table></div><p class="board-explanation board-common">All runs on Apple M4 Max.</p>`) {
			t.Errorf("%s: one machine is said once, with no column", path)
		}
	}
	env.bench(env.bob, benchOpts{model: "c", patch: []byte(fixPatch), start: map[string]any{"hardware": map[string]any{"chip": "Apple M2", "memory_bytes": 16 * 1024 * 1024 * 1024}}})
	page := env.get("/bench")
	if !strings.Contains(page, "<th>Hardware</th>") || strings.Count(page, `<td class="hardware-cell"`) != 3 || strings.Contains(page, "All runs on") {
		t.Error("two machines keep the Hardware column")
	}
}

// The profile's Overall place card is three short lines: the place or why there is none, the
// score with its 95% range and run count, and the links to what the range means and how the
// score works.
func TestOverallPlaceCardThreeLines(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "new", patch: []byte(fixPatch)})
	page := env.get("/model/new")
	start := strings.Index(page, "<dt>Overall place</dt>")
	if start < 0 {
		t.Fatal("no Overall place card")
	}
	card := page[start:]
	card = card[:strings.Index(card, "</div>")]
	if strings.Count(card, "<dd") != 3 || strings.Count(card, ">provisional<") != 1 || strings.Contains(card, "(provisional)") || strings.Contains(card, "overall board") {
		t.Errorf("three lines and one provisional: %s", card)
	}
	if !strings.Contains(card, `<dd class="score-summary">Score 90.00. 95% range 90.00 to 90.00 over 1 run on 1 of 2 challenges.</dd><dd><a href="/about#interval">what the range means</a> · <a href="/about#scoring" title="solve rate (per-challenge average, each challenge weighs the same; a solve after the repair round counts 0.75) first; speed, compute and peak memory move it by up to 10%; max 99.99">how the score works</a></dd>`) {
		t.Errorf("score line and the one link: %s", card)
	}
}

// Boards say "Not ranked" with a reason, never "Unranked" or "n/r", and /about has one entry
// for both kinds of board.
func TestNotRankedOneTerm(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "qwen3.5:9b", patch: []byte(fixPatch), endFields: quietMachine(true)})
	env.bench(env.alice, benchOpts{model: "mystery", patch: []byte(fixPatch), endFields: quietMachine(false)})
	for _, path := range []string{"/c/abc-001?sort=time", "/c/abc-001?sort=compute", "/", "/bench", "/about", "/model/mystery"} {
		text := visibleText(env.get(path))
		if strings.Contains(text, "Unranked") || strings.Contains(text, "n/r") {
			t.Errorf("%s: says Unranked or n/r", path)
		}
	}
	for path, head := range map[string]string{"/c/abc-001?sort=time": "Not ranked: no quiet run.", "/c/abc-001?sort=compute": "Not ranked: active parameter count unknown."} {
		if page := env.get(path); !strings.Contains(page, head) || !strings.Contains(page, `">not ranked</span></td>`) {
			t.Errorf("%s: the divider and the cell say not ranked", path)
		}
	}
	about := env.get("/about")
	if !strings.Contains(about, `<div id="not-ranked"><dt>Not ranked</dt>`) || !strings.Contains(about, "<strong>Fastest</strong>") || !strings.Contains(about, "<strong>Least compute</strong>") || strings.Contains(about, `id="unranked"`) {
		t.Error("/about has one Not ranked entry covering both boards")
	}
}

// The model profile's run history splits tokens into in and out, as the run page does.
func TestHistoryTokensInOut(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch), tokens: 6000})
	if page := env.get("/model/m"); !strings.Contains(page, `<td class="mono">6,000<small class="token-io">in 5,900 · out 100</small></td>`) {
		t.Error("the history shows in and out under the total")
	}
}
