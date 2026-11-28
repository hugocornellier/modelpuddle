package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// Site review 12 (deploy 548ab0c): places versus rank ranges, one tie-break, profile cards,
// compute wording, board scores, passed runs that a cap ended, the thinking estimate,
// provisional rows, and small wording and date points.

// The live board reads as places: each place says how many models are clearly above it, the
// rank in redraws is only in its tooltip, a one-point interval is said in words, and the
// provisional model sits under its own divider with its runs instead of an interval.
func TestLiveBoardPlacesRead(t *testing.T) {
	var got []string
	for _, r := range overallScores(liveBoardInput()) {
		place := "prov."
		if r.Rank > 0 {
			place = fmt.Sprint(r.Rank)
			if r.Tied {
				place = "=" + place
			}
			place += " (" + r.AboveShort() + ")"
		}
		if r.FirstProvisional {
			got = append(got, "-- Provisional (not placed)")
		}
		got = append(got, place+" "+r.Model+" "+r.ScoreText+" "+r.ScoreLine)
	}
	want := []string{
		"=1 (none clearly above) muse-glimmer:30b 100 all 21 runs passed",
		"=1 (none clearly above) gemma4:12b 90 71 to 100",
		"=1 (none clearly above) glm-4.7-flash 90 67 to 100",
		"=1 (none clearly above) qwen3.5:9b 90 67 to 100",
		"=2 (1 clearly above) ornith:9b 76 52 to 95",
		"=2 (1 clearly above) qwen3.5:4b 67 38 to 90",
		"=2 (1 clearly above) qwen3:4b-instruct 48 19 to 76",
		"=2 (1 clearly above) qwen3:8b 38 10 to 71",
		"5 (4 clearly above) nemotron-3-nano:4b 29 5 to 62",
		"6 (5 clearly above) gemma4:e2b 24 5 to 48",
		"11 (10 clearly above) llama3.2:3b 0 no run passed",
		"-- Provisional (not placed)",
		"prov. nemotron-cascade-2:30b 95 (20 runs on 7 of 7 challenges)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("board:\n%s", strings.Join(got, "\n"))
	}
	for _, r := range overallScores(liveBoardInput()) {
		if r.Model == "qwen3:8b" && r.PlaceTitle() != "shared with another model · place = 1 + the number of models clearly above (their whole interval is higher) · rank in redraws #6 to #10" {
			t.Errorf("qwen3:8b place tooltip: %q", r.PlaceTitle())
		}
		if r.Model == "nemotron-cascade-2:30b" && r.ProvisionalDetail != "only 2 runs on webdev-001" {
			t.Errorf("cascade provisional detail: %q", r.ProvisionalDetail)
		}
	}
}

// One order on every board: score, then the low end of its interval, then the name. Same
// score, the narrower interval (higher low end) goes first, ahead of the name; same score and
// interval, by name. /bench used to fall back to solve rate and tokens instead.
func TestOneTieBreakEverywhere(t *testing.T) {
	env := newBenchEnv(t)
	fix, almost := []byte(fixPatch), []byte(almostPatch)
	runs := func(model string, passes map[string]int) {
		for _, c := range []string{"abc-001", "abc-002"} {
			for i := range 6 {
				patch := almost
				if i < passes[c] {
					patch = fix
				}
				env.bench(env.alice, benchOpts{challenge: c, model: model, patch: patch, tokens: 1000 + 100*i})
			}
		}
	}
	runs("a-wide", map[string]int{"abc-001": 6, "abc-002": 0})   // 50, 0 to 100
	runs("z-narrow", map[string]int{"abc-001": 3, "abc-002": 3}) // 50, a higher low end
	runs("m-twin", map[string]int{"abc-001": 3, "abc-002": 3})   // z-narrow's runs: by name
	order := func(page string) []string {
		var names []string
		for _, m := range regexp.MustCompile(`<a class="model-link" href="/model/([^"]+)"`).FindAllStringSubmatch(page, -1) {
			names = append(names, m[1])
		}
		return names
	}
	want := "m-twin z-narrow a-wide"
	for _, path := range []string{"/", "/bench"} {
		if got := strings.Join(order(env.get(path)), " "); !strings.HasPrefix(got, want) {
			t.Errorf("%s order %q, want %q", path, got, want)
		}
	}
	if got := strings.Join(order(env.get("/model/a-wide")[strings.Index(env.get("/model/a-wide"), `id="overall"`):]), " "); !strings.HasPrefix(got, want) {
		t.Errorf("profile board order %q, want %q", got, want)
	}
	// The order itself: ranked first, score, low end, name.
	for _, c := range []struct {
		aRanked, bRanked           bool
		aScore, bScore, aLow, bLow float64
		a, b                       string
		before                     bool
	}{
		{true, false, 10, 90, 0, 80, "a", "b", true},
		{true, true, 50, 60, 40, 10, "a", "b", false},
		{true, true, 50, 50, 10, 40, "a", "b", false},
		{true, true, 50, 50, 40, 40, "b", "a", false},
		{true, true, 50, 50, 40, 40, "a", "b", true},
	} {
		if got, decided := boardBefore(c.aRanked, c.bRanked, c.aScore, c.bScore, c.aLow, c.bLow, c.a, c.b); got != c.before || !decided {
			t.Errorf("boardBefore %+v = %v %v", c, got, decided)
		}
	}
	if _, decided := boardBefore(true, true, 50, 50, 40, 40, "a", "a"); decided {
		t.Error("the same model is left to the caller")
	}
}

// The board and the profile say place, never a second "rank": the column is Place, the
// footnote explains the gaps, the profile card is "Overall place", efficiency and speed are
// board scores, and the caption says what the board counts.
func TestPlaceWordingOnBoards(t *testing.T) {
	env := newBenchEnv(t)
	for _, c := range []string{"abc-001", "abc-002"} {
		for range 3 {
			env.bench(env.alice, benchOpts{challenge: c, model: "solid", patch: []byte(fixPatch)})
		}
	}
	line := "A place counts only the models whose whole 95% range is above this one, so places can skip numbers."
	for _, path := range []string{"/", "/bench", "/model/solid"} {
		page := env.get(path)
		if !strings.Contains(page, "<th>Place</th>") || strings.Contains(page, "<th>Rank</th>") || !strings.Contains(page, line) {
			t.Errorf("%s: Place column and footnote line", path)
		}
		if strings.Contains(page, "board place") || strings.Contains(page, "/100</small>") {
			t.Errorf("%s still says board place N/100", path)
		}
	}
	home := env.get("/")
	if !strings.Contains(home, `<small class="board-place" title="board score out of 100, where 100 is best: first on every Fastest board, 0 is last">board score `) {
		t.Error("speed must read board score, with 100 is best in its tooltip")
	}
	if !strings.Contains(home, `<span class="muted mono section-meta">every graded run on the 2 challenges · minimal prompt</span>`) || strings.Contains(home, "current best") {
		t.Error("the home caption must say what the board counts")
	}
	profile := env.get("/model/solid")
	if !strings.Contains(profile, `<dt>Overall place</dt><dd class="big">1 of 1</dd><dd><a href="/about#tied">no model clearly above</a> · rank in redraws #1</dd>`) || strings.Contains(profile, "Overall rank") {
		t.Error("the profile card must say Overall place, then the models above and the rank in redraws")
	}
}

// Strongest and Weakest go by solve rate; a shared rate is named as a tie, every challenge at
// one rate is one card, and the board-place cards are gone.
func TestProfilePicksAlwaysBySolveRate(t *testing.T) {
	env := newBenchEnv(t)
	for _, c := range []string{"abc-001", "abc-002"} {
		env.bench(env.alice, benchOpts{challenge: c, model: "even", patch: []byte(fixPatch)})
	}
	page := env.get("/model/even")
	for _, want := range []string{
		`<dt>Every challenge</dt><dd class="big">1/1 solved</dd><dd>the same solve rate on all 2 challenges run</dd>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("profile lacks %q", want)
		}
	}
	if strings.Contains(page, "<dt>Strongest</dt>") || strings.Contains(page, "<dt>Weakest</dt>") {
		t.Error("when every challenge ties, one card replaces Strongest and Weakest")
	}
	if strings.Contains(page, "board place</dt>") || strings.Contains(page, "Best board place") || strings.Contains(page, "Worst board place") {
		t.Error("the board-place cards must be gone")
	}
	row := func(id string, rate float64, text string) modelChallengeRow {
		return modelChallengeRow{ID: id, BoardURL: "/c/" + id, RateText: text, rate: rate, Graded: 3}
	}
	five := []modelChallengeRow{row("a", 1, "3/3"), row("b", 1, "3/3"), row("c", 2.0/3, "2/3"), row("d", 1, "3/3"), row("e", 1, "3/3"), row("f", 1, "3/3")}
	if p := ratePick(five, true); p.Links[0].ID != "a" || len(p.Others) != 4 || p.Detail != "tied at 3/3 with 4 other challenges" {
		t.Errorf("five-way strongest: %+v", p)
	}
	if p := ratePick(five, false); p.Links[0].ID != "c" || len(p.Others) != 0 || p.Detail != "2/3 solved, its lowest solve rate" {
		t.Errorf("weakest: %+v", p)
	}
}

// A passed run that a cap or the clock ended says its last patch passed, on the run page and
// in the profile's run history; a run that ended done says nothing more.
func TestPassedAtCapNote(t *testing.T) {
	env := newBenchEnv(t)
	capped := env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch), reason: "cap_hit"})
	done := env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch)})
	failed := env.bench(env.alice, benchOpts{model: "m", patch: []byte(almostPatch), reason: "cap_hit"})
	note := "the patch it had when it stopped still passed every test"
	if page := env.get("/r/" + capped); !strings.Contains(page, `<dt>End reason</dt><dd class="big">cap hit</dd>`) || !strings.Contains(page, `<dd class="good">`+note+`</dd>`) {
		t.Error("a passed run at a cap must say its patch still passed")
	}
	for _, id := range []string{done, failed} {
		if strings.Contains(env.get("/r/"+id), note) {
			t.Errorf("%s: only a passed run at a cap gets the note", id)
		}
	}
	profile := env.get("/model/m")
	if strings.Count(profile, `<small class="end-note">`+note+`</small>`) != 1 || !strings.Contains(profile, `<td class="mono">cap hit<small class="end-note">`+note+`</small></td>`) {
		t.Error("the run history must carry the same note, once")
	}
}

// The thinking estimate counts tool calls as answer: a reply that thought and then only called
// a tool no longer shows thinking equal to its tokens out, even when an old CLI wrote it so.
func TestThinkingEstimateWithToolCalls(t *testing.T) {
	env := newBenchEnv(t)
	call := []map[string]any{{"function": map[string]any{"name": "write_file", "arguments": map[string]any{"path": "src/a.js", "content": strings.Repeat("x", 280)}}}}
	reply := map[string]any{"event": "llm.response", "thinking": strings.Repeat("t", 300), "tool_calls": call, "prompt_eval_count": 500, "eval_count": 1000, "thinking_tokens_est": 1000, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0}
	page := env.get("/r/" + env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch), think: true, late: []map[string]any{reply}}))
	if strings.Contains(page, "~1,000 thinking") || strings.Contains(page, "~1.0k thinking") {
		t.Error("thinking must not equal tokens out when the reply called a tool")
	}
	answer := len("write_file") + len(`{"content":"`+strings.Repeat("x", 280)+`","path":"src/a.js"}`)
	want := int64(float64(1000)*300/float64(300+answer) + 0.5)
	if !strings.Contains(page, "~"+formatCount(want)) {
		t.Errorf("thinking estimate ~%s missing", formatCount(want))
	}
	// A reply with no thinking text keeps the CLI's figure; one with thinking and text alone
	// splits by length.
	raw := func(s string) map[string]json.RawMessage {
		var v map[string]json.RawMessage
		json.Unmarshal([]byte(s), &v)
		return v
	}
	if n := replyThinking(raw(`{"eval_count":900,"thinking_tokens_est":400}`)); n != 400 {
		t.Errorf("no thinking text: %d, want the CLI's 400", n)
	}
	if n := replyThinking(raw(`{"eval_count":1000,"thinking":"` + strings.Repeat("t", 300) + `","text":"` + strings.Repeat("a", 100) + `"}`)); n != 750 {
		t.Errorf("thinking 300 + text 100: %d, want 750", n)
	}
}

// Provisional rows sit under a "Provisional (not placed)" divider on home and /bench and show
// their runs instead of an interval; the profile says why it is provisional.
func TestProvisionalDividerAndRuns(t *testing.T) {
	env := newBenchEnv(t)
	for _, c := range []string{"abc-001", "abc-002"} {
		for range 3 {
			env.bench(env.alice, benchOpts{challenge: c, model: "ranked", patch: []byte(fixPatch)})
		}
	}
	env.bench(env.alice, benchOpts{challenge: "abc-001", model: "newcomer", patch: []byte(fixPatch)})
	env.bench(env.alice, benchOpts{challenge: "abc-001", model: "newcomer", patch: []byte(fixPatch)})
	runs := `<small class="mono score-interval" title="provisional, so not placed; 95% interval over the challenges it has run: 100 to 100">(2 runs on 1 of 2 challenges)</small>`
	for path, divider := range map[string]string{"/": `<tr class="unranked-head"><td colspan="7">Provisional (not placed)</td></tr>`, "/bench": `<tr class="unranked-head"><td colspan="10">Provisional (not placed)</td></tr>`} {
		page := env.get(path)
		i, j, k := strings.Index(page, `href="/model/ranked"`), strings.Index(page, divider), strings.Index(page, `href="/model/newcomer"`)
		if strings.Count(page, divider) != 1 || !(i < j && j < k) || !strings.Contains(page, runs) {
			t.Errorf("%s: divider between ranked and provisional rows, and the provisional runs line", path)
		}
		if !strings.Contains(page, "all 6 runs passed") {
			t.Errorf("%s: a one-point ranked interval reads in words", path)
		}
	}
	if page := env.get("/model/newcomer"); !strings.Contains(page, `<dd>not placed yet: only 2 runs on abc-001, not run on abc-002; a place needs 3 runs on every challenge (<a href="/about#provisional">provisional</a>)</dd><dd>score 100 (2 runs on 1 of 2 challenges), `) {
		t.Error("the provisional profile must say why, and how few runs its score rests on")
	}
	// Too many gaps to list one by one: both reasons are counted.
	counts := map[string]overallCount{"c1": {Graded: 1}, "c2": {Graded: 1}}
	if got := provisionalDetail(counts, []string{"c1", "c2", "c3", "c4", "c5"}, "not run on 3 of 5 challenges"); got != "not run on 3 of 5 challenges, under 3 runs on 2 challenges" {
		t.Errorf("provisionalDetail = %q", got)
	}
}

// Wording and dates: run pages use the glossary's Unreleased CLI build and give the time in
// UTC; run tables say their dates are UTC; compute n/a reads the same everywhere; and on a
// phone the current-model tint covers the sticky Model cell too.
func TestWordingDatesAndPhoneTint(t *testing.T) {
	env := newBenchEnv(t)
	id := env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch), start: map[string]any{"cli_version": "dev"}})
	run := env.get("/r/" + id)
	if !regexp.MustCompile(`<dt>Submitted</dt><dd>\d{4}-\d\d-\d\d \d\d:\d\d UTC</dd>`).MatchString(run) || !regexp.MustCompile(`· \d{4}-\d\d-\d\d \d\d:\d\d UTC ·`).MatchString(run) {
		t.Error("the run page must give its date and time in UTC")
	}
	if !strings.Contains(run, `<a href="/about#dev-build">Unreleased CLI build</a>`) || strings.Contains(run, "development build") {
		t.Error("the run page must use the glossary term")
	}
	for _, path := range []string{"/model/m", "/u/Alice"} {
		if !strings.Contains(env.get(path), "<th>Date (UTC)</th>") {
			t.Errorf("%s: run dates must say UTC", path)
		}
	}
	for _, path := range []string{"/", "/bench", "/model/m", "/r/" + id} {
		page := env.get(path)
		if strings.Contains(page, "no parameter count") || strings.Contains(page, "no size data") || strings.Contains(page, "parameter count not recorded") {
			t.Errorf("%s: old compute n/a wording", path)
		}
	}
	css := string(mustAsset(t, "static/style.css"))
	sticky := ".table-scroll table:not(.challenge-table):not(.model-challenges):not(.history-table):not(.player-table) tr>:nth-child(2){position:sticky"
	tint := ".table-scroll table.overall-table:not(.challenge-table):not(.model-challenges):not(.history-table):not(.player-table) tbody tr.current-model>td:nth-child(n){background:var(--selection)}"
	if !strings.Contains(css, sticky) || !strings.Contains(css, tint) || strings.Index(css, tint) < strings.Index(css, sticky) {
		t.Error("the phone tint must outrank the sticky cells' background, and come after them")
	}
}
