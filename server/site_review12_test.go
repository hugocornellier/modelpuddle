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

// The live board reads as places on the shown score, each Score cell one number, and the
// provisional model sits under its own divider. The fixture has no time, compute or peak
// memory, so every Score is 90% of the solve rate and the three at 90.5% still share =2.
func TestLiveBoardPlacesRead(t *testing.T) {
	var got []string
	for _, r := range overallScores(liveBoardInput()) {
		place := "prov."
		if r.Rank > 0 {
			place = fmt.Sprint(r.Rank)
			if r.Tied {
				place = "=" + place
			}
		}
		if r.FirstProvisional {
			got = append(got, "-- Provisional (not placed)")
		}
		got = append(got, place+" "+r.Model+" "+r.ScoreText)
	}
	want := []string{
		"1 muse-glimmer:30b 90.00",
		"=2 gemma4:12b 81.42",
		"=2 glm-4.7-flash 81.42",
		"=2 qwen3.5:9b 81.42",
		"5 ornith:9b 68.57",
		"6 qwen3.5:4b 60.00",
		"7 qwen3:4b-instruct 42.85",
		"8 qwen3:8b 34.28",
		"9 nemotron-3-nano:4b 25.71",
		"10 gemma4:e2b 21.42",
		"11 llama3.2:3b 0.00",
		"-- Provisional (not placed)",
		"prov. nemotron-cascade-2:30b 85.71",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("board:\n%s", strings.Join(got, "\n"))
	}
	for _, r := range overallScores(liveBoardInput()) {
		if r.Model == "qwen3:8b" && r.PlaceTitle() != "place = 1 + the number of models with a higher score" {
			t.Errorf("qwen3:8b place tooltip: %q", r.PlaceTitle())
		}
		if r.Model == "glm-4.7-flash" && r.PlaceTitle() != "shared: another model has the same score · place = 1 + the number of models with a higher score" {
			t.Errorf("glm place tooltip: %q", r.PlaceTitle())
		}
		if r.Model == "nemotron-cascade-2:30b" && (r.ProvisionalDetail != "only 2 runs on webdev-001" || r.ScoreSummary() != "Score 85.71. 95% range 72.85 to 90.00 over 20 runs on 7 of 7 challenges.") {
			t.Errorf("cascade provisional detail %q, summary %q", r.ProvisionalDetail, r.ScoreSummary())
		}
	}
}

// One order on every board: shown score, then the shown typical time, then the speed rating,
// then the share of hidden tests passed, then the name. These models have no quiet run, so no
// time and no speed value: the hidden share decides.
// The hidden share counts a solved run as every test, a failed run's hidden_passed over the
// challenge's full suite, and a blank or build-collapsed total as none. It orders rows within a
// place and never changes the place.
func TestTieOrderHiddenShareThenName(t *testing.T) {
	env := newBenchEnv(t)
	fix, almost := []byte(fixPatch), []byte(almostPatch)
	for _, model := range []string{"a-mid", "b-twin", "c-blank", "m-twin", "solid"} {
		for _, c := range []string{"abc-001", "abc-002"} {
			for i := range 6 {
				patch := almost
				if i < 3 || model == "solid" {
					patch = fix
				}
				env.bench(env.alice, benchOpts{challenge: c, model: model, patch: patch, tokens: 1000 + 100*i})
			}
		}
	}
	// Score 50 each. Failed runs pass 5 of 6 hidden tests (b-twin, m-twin: share 33/36), 4 of 6
	// (a-mid: 30/36), or have a collapsed total on one challenge and a blank one on the other
	// (c-blank: 18/36).
	for _, q := range []string{
		"UPDATE runs SET hidden_passed=4 WHERE model_name='a-mid' AND status='failed'",
		"UPDATE runs SET hidden_passed=0,hidden_total=1 WHERE model_name='c-blank' AND status='failed' AND challenge_id='abc-001'",
		"UPDATE runs SET hidden_passed=NULL,hidden_total=NULL WHERE model_name='c-blank' AND status='failed' AND challenge_id='abc-002'",
	} {
		if _, e := env.db.Exec(q); e != nil {
			t.Fatal(e)
		}
	}
	order := func(page string) []string {
		var names []string
		for _, m := range regexp.MustCompile(`<a class="model-link" href="/model/([^"]+)"`).FindAllStringSubmatch(page, -1) {
			names = append(names, m[1])
		}
		return names
	}
	want := "solid b-twin m-twin a-mid c-blank"
	tied := `<span class="place tie-place" title="shared: another model has the same score · place = 1 &#43; the number of models with a higher score">=2</span>`
	for _, path := range []string{"/", "/bench"} {
		page := env.get(path)
		if got := strings.Join(order(page), " "); !strings.HasPrefix(got, want) {
			t.Errorf("%s order %q, want %q", path, got, want)
		}
		if strings.Count(page, tied) != 4 {
			t.Errorf("%s: the four models at 50.0 share =2 whatever their hidden share", path)
		}
	}
	profile := env.get("/model/a-mid")
	if got := strings.Join(order(profile[strings.Index(profile, `id="overall"`):]), " "); !strings.HasPrefix(got, want) {
		t.Errorf("profile board order %q, want %q", got, want)
	}
	// The order itself: ranked first, shown score, shown typical time (shorter first, none last),
	// speed rating (none last), hidden share, name.
	for _, c := range []struct {
		a, b   boardKey
		before bool
	}{
		{boardKey{true, 100, -1, -1, 0, "a"}, boardKey{false, 900, 1000, 100, 1, "b"}, true},
		{boardKey{true, 500, 1000, 100, 1, "a"}, boardKey{true, 600, 90000, 0, 0, "b"}, false},
		{boardKey{true, 500, -1, 85, 0.1, "z"}, boardKey{true, 500, -1, 46, 0.9, "a"}, true},
		{boardKey{true, 500, -1, 0, 0.1, "z"}, boardKey{true, 500, -1, -1, 0.9, "a"}, true},
		{boardKey{false, 500, -1, 85, 0.1, "z"}, boardKey{false, 500, -1, 46, 0.9, "a"}, true},
		{boardKey{true, 500, -1, 50, 0.4, "a"}, boardKey{true, 500, -1, 50, 0.9, "b"}, false},
		{boardKey{true, 500, -1, 50, 0.9, "b"}, boardKey{true, 500, -1, 50, 0.4, "a"}, true},
		{boardKey{true, 500, -1, -1, 0.5, "b"}, boardKey{true, 500, -1, -1, 0.5, "a"}, false},
		{boardKey{true, 500, -1, -1, 0.5, "a"}, boardKey{true, 500, -1, -1, 0.5, "b"}, true},
		// The shown time wins over a speed rating that says otherwise (19.4 s at 63 before
		// 20.4 s at 64), whatever the hidden share and name.
		{boardKey{true, 500, 19400, 63, 0.1, "z"}, boardKey{true, 500, 20400, 64, 0.9, "a"}, true},
		{boardKey{true, 500, 20400, 64, 0.9, "a"}, boardKey{true, 500, 19400, 63, 0.1, "z"}, false},
		// A time, however long, goes before no time, whatever the rating.
		{boardKey{true, 500, 3600000, 0, 0, "z"}, boardKey{true, 500, -1, 100, 1, "a"}, true},
		{boardKey{true, 500, -1, 100, 1, "a"}, boardKey{true, 500, 3600000, 0, 0, "z"}, false},
		// 19.42 s and 19.38 s both show "19.4 s", so the speed rating decides.
		{boardKey{true, 500, shownTime(19420), 64, 0.1, "z"}, boardKey{true, 500, shownTime(19380), 63, 0.9, "a"}, true},
		{boardKey{true, 500, shownTime(19380), 63, 0.9, "a"}, boardKey{true, 500, shownTime(19420), 64, 0.1, "z"}, false},
		// 1 m 02 s both ways, then the hidden share.
		{boardKey{true, 500, shownTime(61600), 50, 0.9, "z"}, boardKey{true, 500, shownTime(62400), 50, 0.1, "a"}, true},
	} {
		if got, decided := boardBefore(c.a, c.b); got != c.before || !decided {
			t.Errorf("boardBefore %+v = %v %v", c, got, decided)
		}
	}
	if _, decided := boardBefore(boardKey{true, 500, 19400, 50, 0.5, "a"}, boardKey{true, 500, 19400, 50, 0.5, "a"}); decided {
		t.Error("the same model is left to the caller")
	}
}

// The faster model comes first, before the hidden share and the name: z-fast shows the shorter
// time (1.0 s against 5.0 s; speed 100 and 0), and a-none, with no quiet run, has no time and no
// speed value and comes after both, though its hidden share is the highest and its name the
// first. The three solve as much, so efficiency now parts them: z-fast 50.00, a-slow 49.50 and
// a-none 47.50 (no efficiency figure) take places 2, 3 and 4. Exact ties keep this order
// (TestEffScoreExactTieFasterFirst).
func TestTieOrderFasterFirst(t *testing.T) {
	env := newBenchEnv(t)
	fix, almost := []byte(fixPatch), []byte(almostPatch)
	ms := map[string]int{"solid": 3000, "z-fast": 1000, "a-slow": 5000, "a-none": 2000}
	for _, model := range []string{"solid", "z-fast", "a-slow", "a-none"} {
		for _, c := range []string{"abc-001", "abc-002"} {
			for i := range 6 {
				patch := almost
				if i < 3 || model == "solid" {
					patch = fix
				}
				o := benchOpts{challenge: c, model: model, patch: patch, tokens: 1000 + 100*i, ms: ms[model]}
				if model != "a-none" {
					o.endFields = quietMachine(true)
				}
				env.bench(env.alice, o)
			}
		}
	}
	// Solve rate 50 each for the three models; failed runs pass 5 of 6 hidden tests (a-none),
	// 3 of 6 (a-slow) or 1 of 6 (z-fast).
	for _, q := range []string{
		"UPDATE runs SET hidden_passed=3 WHERE model_name='a-slow' AND status='failed'",
		"UPDATE runs SET hidden_passed=1 WHERE model_name='z-fast' AND status='failed'",
	} {
		if _, e := env.db.Exec(q); e != nil {
			t.Fatal(e)
		}
	}
	order := func(page string) []string {
		var names []string
		for _, m := range regexp.MustCompile(`<a class="model-link" href="/model/([^"]+)"`).FindAllStringSubmatch(page, -1) {
			names = append(names, m[1])
		}
		return names
	}
	want := "solid z-fast a-slow a-none"
	tied := `<span class="place tie-place" title="shared: another model has the same score · place = 1 &#43; the number of models with a higher score">=2</span>`
	for _, path := range []string{"/", "/bench"} {
		page := env.get(path)
		if got := strings.Join(order(page), " "); !strings.HasPrefix(got, want) {
			t.Errorf("%s order %q, want %q", path, got, want)
		}
		if got := strings.Join(placesOf(page), " "); strings.Contains(page, tied) || !strings.HasPrefix(got, "1 2 3 4") {
			t.Errorf("%s: efficiency parts the three models at a 50%% solve rate: places %q", path, got)
		}
		for _, shown := range []string{">1.0 s</span>", ">5.0 s</span>"} {
			if !strings.Contains(page, shown) {
				t.Errorf("%s lacks %q the order stands on", path, shown)
			}
		}
		if strings.Contains(page, "speed rating") {
			t.Errorf("%s shows a speed rating", path)
		}
	}
	if got := speedShown(t, env); got["z-fast"] != 100 || got["a-slow"] != 0 || got["a-none"] != -1 {
		t.Errorf("speed values %v, want z-fast 100, a-slow 0, a-none none", got)
	}
	profile := env.get("/model/a-slow")
	board := profile[strings.Index(profile, `id="overall"`):]
	if got := strings.Join(order(board), " "); !strings.HasPrefix(got, want) {
		t.Errorf("profile board order %q, want %q", got, want)
	}
	if got := strings.Join(placesOf(board), " "); strings.Contains(board, tied) || !strings.HasPrefix(got, "1 2 3 4") {
		t.Errorf("profile board: efficiency parts the three models at a 50%% solve rate: places %q", got)
	}
}

// The tie order goes by the time the visitor reads, not the speed rating, when they disagree.
// a-rating places better on the Fastest boards (first on abc-001 by 50 ms, second on abc-002:
// rating 83), but z-time shows the shorter time (3.2 s against 8.9 s; rating 67), so z-time is
// listed first. By name or rating alone the order would differ. The shown time is also what the
// efficiency reads, so the three models at a 50% solve rate now take places 2, 3 and 4.
func TestTieOrderShownTimeOverRating(t *testing.T) {
	env := newBenchEnv(t)
	fix, almost := []byte(fixPatch), []byte(almostPatch)
	ms := map[string]map[string]int{
		"solid":    {"abc-001": 20000, "abc-002": 20000},
		"a-rating": {"abc-001": 10000, "abc-002": 8000},
		"m-third":  {"abc-001": 10050, "abc-002": 9000},
		"z-time":   {"abc-001": 10100, "abc-002": 1000},
	}
	for _, model := range []string{"solid", "a-rating", "m-third", "z-time"} {
		for _, c := range []string{"abc-001", "abc-002"} {
			for i := range 6 {
				patch := almost
				if i < 3 || model == "solid" {
					patch = fix
				}
				env.bench(env.alice, benchOpts{challenge: c, model: model, patch: patch, tokens: 1000 + 100*i, ms: ms[model][c], endFields: quietMachine(true)})
			}
		}
	}
	order := func(page string) []string {
		var names []string
		for _, m := range regexp.MustCompile(`<a class="model-link" href="/model/([^"]+)"`).FindAllStringSubmatch(page, -1) {
			names = append(names, m[1])
		}
		return names
	}
	want := "solid z-time a-rating m-third"
	tied := `<span class="place tie-place" title="shared: another model has the same score · place = 1 &#43; the number of models with a higher score">=2</span>`
	for _, path := range []string{"/", "/bench", "/model/m-third"} {
		page := env.get(path)
		if i := strings.Index(page, `id="overall"`); path == "/model/m-third" && i >= 0 {
			page = page[i:]
		}
		if got := strings.Join(order(page), " "); !strings.HasPrefix(got, want) {
			t.Errorf("%s order %q, want %q", path, got, want)
		}
		if got := strings.Join(placesOf(page), " "); strings.Contains(page, tied) || !strings.HasPrefix(got, "1 2 3 4") {
			t.Errorf("%s: efficiency parts the three models at a 50%% solve rate: places %q", path, got)
		}
		for _, shown := range []string{">3.2 s</span>", ">8.9 s</span>", ">9.5 s</span>"} {
			if !strings.Contains(page, shown) {
				t.Errorf("%s lacks %q the order stands on", path, shown)
			}
		}
		if strings.Contains(page, "speed rating") {
			t.Errorf("%s shows a speed rating", path)
		}
	}
	if got := speedShown(t, env); got["a-rating"] != 83 || got["z-time"] != 67 || got["m-third"] != 50 {
		t.Errorf("speed values %v, want a-rating 83, z-time 67, m-third 50", got)
	}
}

// placesOf is the place column of a page's board, in row order.
func placesOf(page string) []string {
	var places []string
	for _, m := range regexp.MustCompile(`<span class="place(?: tie-place)?" title="[^"]*">(=?\d+)</span>`).FindAllStringSubmatch(page, -1) {
		places = append(places, m[1])
	}
	return places
}

// speedShown is each model's speed rating as boardBefore compares it, from the home page's
// overall board; the boards do not show it.
func speedShown(t *testing.T, env *benchEnv) map[string]int {
	t.Helper()
	in, e := (&app{db: env.db}).loadOverall()
	if e != nil {
		t.Fatal(e)
	}
	got := map[string]int{}
	for _, x := range overallScores(in) {
		got[x.Model] = x.SpeedShown
	}
	return got
}

// shownTime is the typical time at the precision formatTypical shows: two times are equal to
// it exactly when their text is, and it never goes down as the time goes up. The one pair of
// texts for the same time, "60.0 s" (59.95 s to 59.999 s) and "1 m 00 s", are equal too.
func TestShownTimeMatchesText(t *testing.T) {
	prev, prevText := shownTime(0), formatTypical(0)
	for ms := int64(1); ms <= 4000000; ms++ {
		got, text := shownTime(ms), formatTypical(ms)
		sameText := text == prevText || prevText == "60.0 s" && text == "1 m 00 s"
		if got < prev || (got == prev) != sameText {
			t.Fatalf("shownTime(%d) = %d (%q) after %d (%q)", ms, got, text, prev, prevText)
		}
		prev, prevText = got, text
	}
	for ms, want := range map[int64]int64{19437: 19400, 19450: 19400, 19451: 19500, 59960: 60000, 61499: 61000, 61500: 62000} {
		if got := shownTime(ms); got != want {
			t.Errorf("shownTime(%d) = %d, want %d", ms, got, want)
		}
	}
}

// The board and the profile say place, never a second "rank": the column is Place, the
// footnote explains the gaps, the profile card is "Leaderboard rank" (Hugo, 2026-12-13: the
// one place the word is wanted), speed shows no rating, and
// the caption says what the board counts.
func TestPlaceWordingOnBoards(t *testing.T) {
	env := newBenchEnv(t)
	for _, c := range []string{"abc-001", "abc-002"} {
		for range 3 {
			env.bench(env.alice, benchOpts{challenge: c, model: "solid", patch: []byte(fixPatch)})
		}
	}
	for _, path := range []string{"/", "/bench", "/model/solid"} {
		page := env.get(path)
		line := `Same Score, <a href="/about#tied">same place</a> (=2). The next place skips a number.`
		if path == "/bench" {
			line = `Same Score, <a href="/about#tied" target="_top">same place</a> (=2).`
		}
		if !strings.Contains(page, "<th>Place</th>") || strings.Contains(page, "<th>Rank</th>") || !strings.Contains(page, line) {
			t.Errorf("%s: Place column and footnote line", path)
		}
		if strings.Contains(page, "board place") || strings.Contains(page, "/100</small>") {
			t.Errorf("%s still says board place N/100", path)
		}
	}
	home := env.get("/")
	if strings.Contains(home, `<small class="board-place"`) || strings.Contains(home, "speed rating") {
		t.Error("the overall board shows no speed rating")
	}
	if strings.Contains(home, "every graded run on") || strings.Contains(home, "current best") {
		t.Error("the board heading has no caption")
	}
	profile := env.get("/model/solid")
	if !strings.Contains(profile, `<dt>Leaderboard rank</dt><dd class="big rank-value rank-first" title="place = 1 &#43; the number of models with a higher score"><span class="rank-hash">#</span><span class="rank-num">1</span></dd>`) || strings.Contains(profile, "Overall rank") || strings.Contains(profile, `<span class="rank-num">1</span></dd><dd`) {
		t.Errorf("the profile card must say Leaderboard rank, #1 alone, with the place rule in its tooltip: %.400s", profile[strings.Index(profile, "<dt>"):])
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
		`<dt>Every challenge</dt><dd class="big">1/1 solved</dd></div>`,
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
	if p := ratePick(five, true); p.Links[0].ID != "a" || len(p.Others) != 4 || p.Detail != "tied at 100% solved with 4 other challenges" {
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
	runs := `<td><span class="token-value mono">90.00</span></td>`
	for path, divider := range map[string]string{"/": `<tr class="unranked-head"><td colspan="7"><span class="unranked-note">Provisional (not placed)</span></td></tr>`, "/bench": `<tr class="unranked-head"><td colspan="8">Provisional (not placed)</td></tr>`} {
		page := env.get(path)
		i, j, k := strings.Index(page, `href="/model/ranked"`), strings.Index(page, divider), strings.Index(page, `href="/model/newcomer"`)
		if strings.Count(page, divider) != 1 || !(i < j && j < k) || !strings.Contains(page[k:], runs) {
			t.Errorf("%s: divider between ranked and provisional rows, and the provisional Score is one number", path)
		}
		board := page[i:]
		board = board[:strings.Index(board, "</table>")]
		if strings.Contains(board, "runs passed") || strings.Contains(board, "score-interval") || strings.Contains(board, "challenges)</small>") {
			t.Errorf("%s: no interval or run line under a Score", path)
		}
	}
	// The profile's tile is the word alone (Hugo, 2026-12-13); its board row says why.
	if page := env.get("/model/newcomer"); !strings.Contains(page, `<dd class="big"><a href="/about#provisional">provisional</a></dd></div>`) || !strings.Contains(page, `<small class="provisional">provisional: only 2 runs on <span class="cid">abc-001</span>, not run on <span class="cid">abc-002</span></small>`) || strings.Contains(page, "score-summary") {
		t.Error("the provisional profile must say provisional, with why on its board row")
	}
	// Too many gaps to list one by one: both reasons are counted.
	counts := map[string]overallCount{"c1": {Graded: 1}, "c2": {Graded: 1}}
	if got := provisionalDetail(counts, []string{"c1", "c2", "c3", "c4", "c5"}, "not run on 3 of 5 challenges"); got != "not run on 3 of 5 challenges, under 3 runs on 2 challenges" {
		t.Errorf("provisionalDetail = %q", got)
	}
}

// Wording and dates: run pages use the glossary's unreleased build and give the time in
// UTC; run tables say their dates are UTC; compute n/a reads the same everywhere; and on a
// phone the current-model tint covers the sticky Model cell too.
func TestWordingDatesAndPhoneTint(t *testing.T) {
	env := newBenchEnv(t)
	id := env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch), start: map[string]any{"cli_version": "dev"}})
	run := env.get("/r/" + id)
	if !regexp.MustCompile(`<dt>Submitted</dt><dd>\d{4}-\d\d-\d\d \d\d:\d\d UTC</dd>`).MatchString(run) || !regexp.MustCompile(`· \d{4}-\d\d-\d\d \d\d:\d\d UTC ·`).MatchString(run) {
		t.Error("the run page must give its date and time in UTC")
	}
	if !strings.Contains(run, `<a href="/about#dev-build">unreleased build</a>`) || strings.Contains(run, "development build") {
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
