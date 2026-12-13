package main

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Site review 13 (deploy 92ced98): compute boards list the models they cannot rank, phone
// record history and score captions, compute n/a, size unknown, what a score is, compute n/a
// said once, provisional reasons, the place tooltip, one card when every challenge ties, a
// larger dot palette, no wraps inside durations and names, the wait format, the /bench intro
// and empty replies.

// globalCSS is the stylesheet without its @media blocks: the rules every screen gets.
func globalCSS(css string) string {
	var out strings.Builder
	for {
		i := strings.Index(css, "@media")
		if i < 0 {
			out.WriteString(css)
			return out.String()
		}
		out.WriteString(css[:i])
		depth, j := 0, strings.Index(css[i:], "{")+i
		for ; j < len(css); j++ {
			if css[j] == '{' {
				depth++
			} else if css[j] == '}' {
				if depth--; depth == 0 {
					break
				}
			}
		}
		css = css[j+1:]
	}
}

// A Least compute board lists, under its ranked rows, the models whose active parameter count
// is unknown, with their tokens and n/a for compute, as Fastest lists its busy-machine models.
func TestComputeBoardListsUnknownParams(t *testing.T) {
	env := newBenchEnv(t)
	fix := []byte(fixPatch)
	env.bench(env.alice, benchOpts{model: "qwen3.5:9b", patch: fix, tokens: 3000})
	env.bench(env.alice, benchOpts{model: "mystery", patch: fix, tokens: 700})
	env.bench(env.alice, benchOpts{model: "riddle", patch: fix, tokens: 500})
	board := env.get("/c/abc-001?sort=compute")
	table := board[strings.Index(board, "<tbody>"):]
	table = table[:strings.Index(table, "</tbody>")]
	head := `<tr class="unranked-head"><td colspan="6"><span class="unranked-note">Not ranked: active parameter count unknown. These models passed, but their compute cannot be worked out; their tokens are shown.</span></td></tr>`
	ranked, divider, riddle, mystery := strings.Index(table, "/model/qwen3.5:9b"), strings.Index(table, head), strings.Index(table, "/model/riddle"), strings.Index(table, "/model/mystery")
	if ranked < 0 || divider < ranked || riddle < divider || mystery < riddle {
		t.Fatalf("the ranked model, then the divider, then the unknown models by tokens: %s", table)
	}
	if strings.Count(table, `<tr class="unranked"><td><span class="muted rank-label" title="not ranked: active parameter count unknown">not ranked</span></td>`) != 2 || strings.Count(table, "<tr><td>1</td>") != 1 {
		t.Error("the unknown models are marked not ranked, the known one ranked #1")
	}
	unranked := table[divider:]
	if !strings.Contains(unranked, `<span class="token-value mono">n/a</span><span class="token-split mono score-secondary">500 tokens</span></td>`) || strings.Contains(unranked, "active params</span>") {
		t.Errorf("an unranked row shows n/a and its tokens, and no active params: %s", unranked)
	}
	if !strings.Contains(infoTip(board, "How this board works"), "A model whose active parameter count is unknown is listed under Not ranked, with its tokens.") || strings.Contains(board, "Unranked: no quiet run") {
		t.Error("the compute board explains its unranked section, in its own words")
	}
	// The model chips list them too, and the other boards are unchanged.
	if !strings.Contains(board, "model=riddle") || !strings.Contains(board, "model=mystery") {
		t.Error("the model chips must list the unranked models")
	}
	if tokens := env.get("/c/abc-001?sort=tokens"); strings.Contains(tokens, "Not ranked:") || strings.Contains(tokens, `class="unranked"`) {
		t.Error("Fewest tokens ranks every passing run and has no unranked section")
	}
	// The home table's Least compute column still shows the best ranked run.
	if home := env.get("/"); !strings.Contains(home, "<th>Least compute</th>") || strings.Contains(home, "n/r") {
		t.Error("home picks only ranked runs")
	}
}

// Efficiency built from the token boards alone says so in the cell, with a footnote; the
// score says what it is in the column tooltip and on the profile, next to the runs solved.
func TestSizeUnknownAndScoreMeaning(t *testing.T) {
	env := newBenchEnv(t)
	fix, almost := []byte(fixPatch), []byte(almostPatch)
	for _, c := range []string{"abc-001", "abc-002"} {
		for i := 0; i < 3; i++ {
			env.bench(env.alice, benchOpts{challenge: c, model: "qwen3.5:9b", patch: fix, tokens: 3000})
			patch := fix
			if c == "abc-002" && i > 0 {
				patch = almost
			}
			env.bench(env.alice, benchOpts{challenge: c, model: "mystery", patch: patch, tokens: 700})
		}
	}
	home := env.get("/")
	overall := home[strings.Index(home, `id="overall"`):]
	overall = overall[:strings.Index(overall, "</section>")]
	unknown := `<span class="muted" title="active parameter count unknown, so the model's compute cannot be worked out">n/a, size unknown</span></td>`
	if strings.Count(overall, unknown) != 1 {
		t.Error("only mystery's compute is n/a, size unknown")
	}
	row := overall[strings.Index(overall, "/model/mystery"):]
	row = row[:strings.Index(row, "</tr>")]
	if !strings.Contains(row, unknown) || strings.Contains(row, "Least compute board, 0 is last") {
		t.Errorf("the marker belongs to mystery's row, which has no compute figure: %s", row)
	}
	if !strings.Contains(overall, "<p>n/a, size unknown: no official active parameter count is known for the model. So it has no compute figure, and its efficiency uses speed and peak memory only.</p>") {
		t.Error("the footnote must explain n/a, size unknown")
	}
	th := `<th title="solve rate (per-challenge average, each challenge weighs the same; a solve after the repair round counts 0.75) first; speed, compute and peak memory move it by up to 10%; max 99.99">Score</th>`
	if !strings.Contains(home, th) || !strings.Contains(env.get("/bench"), th) {
		t.Error("the Score column says what a score is, on home and /bench")
	}
	// mystery: 3/3 and 1/3, so 4 of 6 runs but a solve rate of (100 + 33.3)/2 = 66.7; no quiet
	// run, no size and no peak memory, so no efficiency figure: 66.67 × 0.90 = 60.00.
	// The profile's overview has no score line (Hugo, 2026-12-13): its board row gives the
	// Score, and the board's note says how it works.
	profile := env.get("/model/mystery")
	if !strings.Contains(profile, "60.00") || strings.Contains(profile, "score-summary") || !strings.Contains(profile, "<summary>How scoring works</summary>") {
		t.Error("the profile's board row gives the score, with the scoring note")
	}
}

// The board's provisional reason is the profile's, challenge by challenge, and the place
// tooltip says how a place is counted.
func TestProvisionalReasonAndPlaceTitle(t *testing.T) {
	env := newBenchEnv(t)
	fix := []byte(fixPatch)
	for _, c := range []string{"abc-001", "abc-002"} {
		for i := 0; i < 3; i++ {
			env.bench(env.alice, benchOpts{challenge: c, model: "steady", patch: fix})
		}
	}
	for i := 0; i < 2; i++ {
		env.bench(env.alice, benchOpts{challenge: "abc-002", model: "late", patch: fix})
	}
	for _, c := range []string{"abc-001", "abc-002"} {
		env.bench(env.alice, benchOpts{challenge: c, model: "late", patch: fix})
	}
	const reason, shown = "only 1 run on abc-001", `only 1 run on <span class="cid">abc-001</span>`
	for _, path := range []string{"/", "/bench"} {
		page := env.get(path)
		if !strings.Contains(page, `<small class="provisional">provisional: `+shown+`</small>`) || !strings.Contains(page, `title="provisional: `+reason+`">prov.</span>`) {
			t.Errorf("%s: the provisional reason must be the profile's", path)
		}
		if strings.Contains(page, "under 3 runs on 1 challenge") {
			t.Errorf("%s: the counted form is only for long lists", path)
		}
		if !strings.Contains(page, `title="place = 1 &#43; the number of models with a higher score">1</span>`) {
			t.Errorf("%s: the place tooltip", path)
		}
	}
	// The profile's card says provisional alone; its board row gives the same reason.
	if late := env.get("/model/late"); !strings.Contains(late, `<dd class="big"><a href="/about#provisional">provisional</a></dd></div>`) || !strings.Contains(late, `<small class="provisional">provisional: `+shown+`</small>`) {
		t.Error("the profile gives the same reason")
	}
	// Too many reasons to list keep the counted form.
	counts := map[string]overallCount{"c1": {Graded: 1}, "c2": {Graded: 1}, "c3": {Graded: 2}, "c4": {Graded: 1}}
	if got := provisionalDetail(counts, []string{"c1", "c2", "c3", "c4"}, "under 3 runs on 4 challenges"); got != "under 3 runs on 4 challenges" {
		t.Errorf("counted form: %q", got)
	}
	if !strings.Contains(env.get("/bench"), "Placed models have at least 3 seeded runs per challenge. Every graded run counts.") {
		t.Error("the /bench intro must limit its 3 runs to placed models")
	}
	about := env.get("/about")
	if !strings.Contains(about, "has no compute figure. It is left unranked on compute rather than put last") || strings.Contains(about, "parameter count is missing") {
		t.Error("/about must use the same compute wording")
	}
}

// Every challenge at one solve rate is one card, not identical Strongest and Weakest; a single
// challenge run is one card too.
func TestOneCardWhenEveryChallengeTies(t *testing.T) {
	row := func(id string, rate float64, text string) modelChallengeRow {
		return modelChallengeRow{ID: id, BoardURL: "/c/" + id, RateText: text, rate: rate, Graded: 3}
	}
	if p := ratePick([]modelChallengeRow{row("a", 1, "3/3"), row("b", 1, "3/3"), row("c", 1, "3/3")}, true); p.Label != "Every challenge" || p.Big != "3/3 solved" || p.Detail != "the same solve rate on all 3 challenges run" || len(p.Links) != 0 {
		t.Errorf("all tied: %+v", p)
	}
	if p := ratePick([]modelChallengeRow{row("a", 1, "3/3")}, true); p.Label != "Only challenge run" || p.Detail != "3/3 solved" || len(p.Links) != 1 {
		t.Errorf("one challenge: %+v", p)
	}
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "solo", patch: []byte(fixPatch)})
	page := env.get("/model/solo")
	if !strings.Contains(page, `<dt>Only challenge run</dt><dd class="big"><a class="cid" href="/c/abc-001">abc-001</a></dd></div>`) || strings.Contains(page, "<dt>Strongest</dt>") || strings.Contains(page, "<dt>Weakest</dt>") {
		t.Error("one challenge run is one card")
	}
}

// The ring palette has 14 colours that read on both themes, and a family of 14 models gives
// every one its own.
func TestPaletteReadsOnBothThemes(t *testing.T) {
	css := string(mustAsset(t, "static/style.css"))
	luminance := func(hex string) float64 {
		var l float64
		for i, w := range []float64{0.2126, 0.7152, 0.0722} {
			v, _ := strconv.ParseUint(hex[2*i:2*i+2], 16, 8)
			x := float64(v) / 255
			if x <= 0.04045 {
				x /= 12.92
			} else {
				x = math.Pow((x+0.055)/1.055, 2.4)
			}
			l += w * x
		}
		return l
	}
	contrast := func(a, b float64) float64 { return (math.Max(a, b) + 0.05) / (math.Min(a, b) + 0.05) }
	dark, light := luminance("12141d"), luminance("ffffff")
	seen := map[string]bool{}
	for i := 0; i < modelColourCount; i++ {
		m := regexp.MustCompile(`--mc` + strconv.Itoa(i) + `:#([0-9a-f]{6})[;}]`).FindStringSubmatch(css)
		if m == nil {
			t.Fatalf("no colour for c%d", i)
		}
		if seen[m[1]] {
			t.Errorf("c%d repeats #%s", i, m[1])
		}
		seen[m[1]] = true
		if l := luminance(m[1]); contrast(l, dark) < 2.5 || contrast(l, light) < 1.9 {
			t.Errorf("c%d #%s is faint on one theme: %.1f on dark, %.1f on light", i, m[1], contrast(l, dark), contrast(l, light))
		}
	}
	if modelColourCount != 14 || strings.Contains(css, "--mc14:") || strings.Contains(css, ".model-badge.c14{") {
		t.Error("the palette and modelColourCount must agree on 14 colours")
	}
	env := newBenchEnv(t)
	for i := 0; i < 14; i++ {
		env.bench(env.alice, benchOpts{model: "m" + strconv.Itoa(i), patch: []byte(fixPatch)})
	}
	colors, e := (&app{c: env.c, db: env.db}).modelBadges()
	if e != nil || len(colors) != 14 {
		t.Fatalf("colours: %v %v", colors, e)
	}
	used := map[int]bool{}
	for _, c := range colors {
		used[c.Colour] = true
	}
	if len(used) != 14 {
		t.Errorf("14 models of one family must get 14 colours: %v", colors)
	}
}

// Durations and model names never wrap inside themselves, and the highlighted row rings its badge
// so a dark one still shows. On a phone the record history stacks its parts, and the score
// caption and the Not ranked note wrap inside the screen instead of being cut.
func TestNoWrapsInsideNamesAndDurations(t *testing.T) {
	css := string(mustAsset(t, "static/style.css"))
	global := globalCSS(css)
	for _, want := range []string{".model-line,.model-line a{white-space:nowrap;overflow-wrap:normal}", "td.mono{white-space:nowrap}", "tr.current-model .model-badge{box-shadow:0 0 0 1.5px var(--text)}", "td.mono .end-note{white-space:normal}", ".record-history{overflow-wrap:break-word}"} {
		if !strings.Contains(global, want) {
			t.Errorf("style lacks, on every screen, %q", want)
		}
	}
	phone := "@media(max-width:560px){.record-history>div{grid-template-columns:1fr;gap:4px}.record-history>div>:first-child{grid-column:auto}.table-scroll .unranked-note{display:block;max-width:calc(100vw - 80px);white-space:normal}}"
	if !strings.Contains(css, phone) || strings.Index(css, phone) < strings.Index(css, ".record-history>div{grid-template-columns:1fr auto}") {
		t.Error("the phone record history stacks, after the older two-column rule")
	}
	for ms, want := range map[int64]string{0: "0 s", 999: "0 s", 42000: "42 s", 60000: "1 min", 61000: "1 min 1 s", 573400: "9 min 33 s", 1800000: "30 min", 7200000: "120 min"} {
		if got := strings.ReplaceAll(formatWait(ms), " ", " "); got != want || strings.Contains(formatWait(ms), " ") {
			t.Errorf("formatWait(%d) = %q, want %q with no-break spaces", ms, formatWait(ms), want)
		}
	}
}

// A reply with no text, no thinking, no tool call and no tokens out says "empty response".
func TestEmptyResponseLabel(t *testing.T) {
	trace := []byte(`{"event":"llm.response","text":"","prompt_eval_count":0,"eval_count":0}
{"event":"llm.response","text":"","prompt_eval_count":10,"eval_count":0,"tool_calls":[{"function":{"name":"read","arguments":{}}}]}
{"event":"llm.response","text":"done","prompt_eval_count":10,"eval_count":2}
`)
	blocks := traceBlocks(trace, true)
	if len(blocks) != 3 || !blocks[0].Empty || blocks[1].Empty || blocks[2].Empty {
		t.Fatalf("only the first reply is empty: %+v", blocks)
	}
	env := newBenchEnv(t)
	empty := map[string]any{"event": "llm.response", "text": "", "prompt_eval_count": 0, "eval_count": 0, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0}
	id := env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch), late: []map[string]any{empty}})
	if page := env.get("/r/" + id); strings.Count(page, `<p class="muted empty-response" title="the model sent no text, no thinking and no tool call">empty response</p>`) != 1 {
		t.Error("the run page labels its one empty reply")
	}
}
