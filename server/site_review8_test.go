package main

import (
	"regexp"
	"strings"
	"testing"
)

// Each preset tab opens with its own intro, folded in its info toggle, which says what --submit
// uploads only through /about; the model name, not a Profile column, opens the model's profile,
// and the guided empty state shows its command in the copyable box rather than as inline code.
func TestBenchIntrosPerTabAndProfileLinks(t *testing.T) {
	env := newBenchEnv(t)
	run := env.bench(env.alice, benchOpts{model: "qwen3.5:9b", patch: []byte(fixPatch)})
	intros := map[string]string{
		"/bench":                    "<p>Minimal prompt: the model gets the task and nothing on how to work.</p>",
		"/bench?preset=guided":      "<p>Guided prompt: the task plus a work plan.",
		"/bench/custom":             "<p>Custom prompts: a person wrote each one.",
		"/c/abc-001?preset=minimal": "<p>Minimal prompt: the model gets the task and nothing on how to work.</p>",
		"/c/abc-001?preset=guided":  "<p>Guided prompt: the task plus a work plan.",
		"/c/abc-001?preset=custom":  "<p>Custom prompts: a person wrote each one.",
	}
	others := []string{"<p>Minimal prompt:", "<p>Guided prompt:", "<p>Custom prompts:"}
	for path, want := range intros {
		intro := infoTip(env.get(path), "How this board works")
		if !strings.HasPrefix(intro, want) {
			t.Errorf("%s: intro must open with %q: %s", path, want, intro)
		}
		for _, other := range others {
			if !strings.HasPrefix(want, other) && strings.Contains(intro, other) {
				t.Errorf("%s: intro repeats another tab's %q", path, other)
			}
		}
		if !strings.Contains(intro, `href="/about#uploads"`) || strings.Contains(intro, "picks which runs") {
			t.Errorf("%s: intro must link to /about#uploads and not suggest cherry-picking: %s", path, intro)
		}
		if words := len(strings.Fields(regexp.MustCompile(`<[^>]+>`).ReplaceAllString(intro, ""))); words > 120 {
			t.Errorf("%s: intro has %d words, want it short", path, words)
		}
	}
	board := env.get("/bench")
	if strings.Contains(board, `<th>Profile</th>`) || strings.Contains(board, `title="model profile">View</a>`) || !strings.Contains(board, `<a class="model-link" href="/model/qwen3.5:9b"`) || strings.Contains(board, `href="/r/`+run+`">View`) {
		t.Error("a /bench row's model name opens the model profile, with no Profile column and no run link")
	}
	guided := env.get("/bench?preset=guided")
	if strings.Contains(guided, "<code>puddle bench") || !strings.Contains(guided, `<p class="empty-state">No runs with the guided prompt yet. Try it:</p><pre class="commands">`) {
		t.Error("the guided empty state needs the command box")
	}
}

// /about says how many seeds, who runs and uploads the benchmark and what --submit sends,
// and its glossary covers the words the pages use.
func TestAboutUploadsSeedsAndGlossary(t *testing.T) {
	env := newBenchEnv(t)
	page := env.get("/about")
	for _, want := range []string{
		"fixed seeds: at least 3 runs per challenge (seeds 1, 2 and 3 by default)",
		`<h2 id="uploads">Who runs the benchmark</h2>`,
		"So far every run on the boards was run and uploaded by Hugo",
		"<code>puddle bench --submit</code> uploads every run that finishes (solved, failed, cap hit or timed out)",
		"<code>puddle submit --bench</code>, so uploading only some runs is possible",
		`<div id="tokens"><dt>Tokens in / out</dt>`,
		`<div id="active-params"><dt>Active parameters</dt>`,
		"A <strong>dense</strong> model uses all of them",
		"The <strong>thinking setting</strong> is the player&#39;s choice per run: <strong>auto</strong>",
		"no other model app (another Ollama or llama-server, say) is busy",
		"<dt>Agentic mode</dt>",
		`<a class="mono" href="/">← back to home</a>`,
	} {
		if !strings.Contains(page, want) && !strings.Contains(page, strings.ReplaceAll(want, "&#39;", "'")) {
			t.Errorf("/about lacks %q", want)
		}
	}
	for _, gone := range []string{"a fixed seed", "The boards count it only", "Mode: Agentic"} {
		if strings.Contains(page, gone) {
			t.Errorf("/about still says %q", gone)
		}
	}
}

// Back links all read "← back to <parent>", the nav marks the section that parent is in, and
// a run's player is "by", never "Player".
func TestBackLinksAndByLine(t *testing.T) {
	env := newBenchEnv(t)
	run := env.bench(env.alice, benchOpts{model: "qwen3.5:9b", patch: []byte(fixPatch)})
	player := regexp.MustCompile(`by <a href="(/u/[^"]+)"`).FindStringSubmatch(env.get("/r/" + run))
	if player == nil {
		t.Fatal("the run page names no player")
	}
	back := regexp.MustCompile(`>← ([^<]*(?:<span class="cid">[^<]*</span>)?)</a>`)
	current := regexp.MustCompile(`<nav aria-label="Primary">.*?<a href="[^"]*" aria-current="page">([^<]*)</a>`)
	for path, want := range map[string][2]string{
		"/c/abc-001":        {"back to home", "Challenges"},
		"/bench":            {"back to home", "Benchmark"},
		"/about":            {"back to home", "About"},
		"/model/qwen3.5:9b": {"back to benchmark", "Benchmark"},
		"/r/" + run:         {"back to abc-001", "Challenges"},
		player[1]:           {"back to home", "Challenges"},
	} {
		page := env.get(path)
		if m := current.FindStringSubmatch(page); m == nil || m[1] != want[1] {
			t.Errorf("%s: nav marks %v, want %s", path, m, want[1])
		}
		links := back.FindAllStringSubmatch(page, -1)
		if len(links) == 0 {
			t.Errorf("%s: no back link", path)
		}
		for _, l := range links {
			if text := regexp.MustCompile(`<[^>]*>`).ReplaceAllString(l[1], ""); text != want[0] {
				t.Errorf("%s: back link %q, want %q", path, l[1], want[0])
			}
		}
		if strings.Contains(page, "Player <a") || strings.Contains(page, "<th>Player</th>") {
			t.Errorf("%s: says Player where it should say by", path)
		}
	}
	if !strings.Contains(env.get("/r/"+run), `<p class="run-meta">by <a href="/u/`) {
		t.Error("the run page names its player with by")
	}
}

// The overall board leads efficiency and speed with the raw typical values and marks the board
// place below as a small labelled place, and the profile labels its median tokens apart
// from the best-run board ranks.
func TestBoardPlaceHintsAndProfileLabels(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "qwen3.5:9b", patch: []byte(fixPatch), endFields: quietMachine(true)})
	for _, path := range []string{"/", "/model/qwen3.5:9b"} {
		page := env.get(path)
		if !strings.Contains(page, `<small class="board-place" title="speed rating out of 100, where 100 is best: first on every Fastest board`) || !strings.Contains(page, `<small class="board-place" title="compute rating out of 100, where 100 is best: first on every Least compute board`) || !strings.Contains(page, `">2.0 s</span><small title="typical time: the geometric mean over challenges of each challenge&#39;s median quiet solved run`) || !strings.Contains(page, `">avg per challenge</small>`) {
			t.Errorf("%s: efficiency and speed need the board place hint", path)
		}
	}
	profile := env.get("/model/qwen3.5:9b")
	if !strings.Contains(profile, `<th title="median tokens of a solved run">Median tokens/solve</th>`) || !strings.Contains(profile, `<th title="each board ranks the model's best run">Board rank · best run</th>`) &&
		!strings.Contains(profile, `<th title="each board ranks the model&#39;s best run">Board rank · best run</th>`) {
		t.Error("the profile must label median tokens apart from best-run ranks")
	}
}

// A Weakest pick goes by solve rate alone: challenges that share the rate are named as tied
// with it, never split by a hidden tokens tie-break, and an unsolved pick no longer says "not
// on the Fewest tokens board".
func TestWeakestPickListsTies(t *testing.T) {
	row := func(id string, rate float64, rateText string, solved int, rank string) modelChallengeRow {
		return modelChallengeRow{ID: id, BoardURL: "/c/" + id, RateText: rateText, Solved: solved, TokensRank: rank, rate: rate, Graded: 3}
	}
	played := []modelChallengeRow{row("a-001", 1, "3/3", 3, "#1"), row("b-001", 0, "0/3", 0, "·"), row("c-001", 0, "0/3", 0, "·")}
	weak := ratePick(played, false)
	if weak.Label != "Weakest" || len(weak.Links) != 1 || weak.Links[0].ID != "b-001" || len(weak.Others) != 1 || weak.Others[0].ID != "c-001" || weak.Detail != "tied at 0% solved with 1 other challenge" {
		t.Errorf("tied unsolved weakest: %+v", weak)
	}
	strong := ratePick(played, true)
	if len(strong.Links) != 1 || strong.Links[0].ID != "a-001" || len(strong.Others) != 0 || strong.Detail != "3/3 solved, its highest solve rate" {
		t.Errorf("strongest: %+v", strong)
	}
	// Tied on rate with different board places: still tied, the places are not a tie-break.
	split := []modelChallengeRow{row("a-001", .5, "1/2", 1, "#1"), row("b-001", .5, "2/4", 2, "#3"), row("c-001", 1, "2/2", 2, "#2")}
	if p := ratePick(split, false); len(p.Links) != 1 || p.Links[0].ID != "a-001" || len(p.Others) != 1 || p.Detail != "tied at 50% solved with 1 other challenge" {
		t.Errorf("rate tie must stay a tie: %+v", p)
	}
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{challenge: "abc-001", model: "m", patch: []byte(fixPatch)})
	env.bench(env.alice, benchOpts{challenge: "abc-002", model: "m", patch: []byte(almostPatch)})
	if page := env.get("/model/m"); !strings.Contains(page, `<dt>Weakest</dt><dd class="big"><a class="cid" href="/c/abc-002">abc-002</a></dd><dd>0/1 solved, its lowest solve rate</dd>`) || strings.Contains(page, "not on the Fewest tokens board") {
		t.Error("profile pick markup wrong")
	}
}

// Run pages: the model's Markdown renders as safe HTML (its own HTML stays text), the
// ledger's running total says "so far", and neither the headline time nor the harness
// version breaks across lines.
func TestRunPageMarkdownLedgerAndNoBreaks(t *testing.T) {
	env := newBenchEnv(t)
	text := "## Plan\nThe bug is in **parse** and `a < b` fails.\n\n- read the file\n- fix <script>alert(1)</script>\n1. run tests\n\n```go\nif x < y {\n\t**not bold**\n}\n```\n<img src=x onerror=alert(2)>"
	reply := map[string]any{"event": "llm.response", "text": text, "prompt_eval_count": 0, "eval_count": 0, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0}
	page := env.get("/r/" + env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch), late: []map[string]any{reply}}))
	want := `<div class="model-text"><p><strong>Plan</strong></p><p>The bug is in <strong>parse</strong> and <code>a &lt; b</code> fails.</p><ul><li>read the file</li><li>fix &lt;script&gt;alert(1)&lt;/script&gt;</li></ul><ol><li>run tests</li></ol><pre><code>if x &lt; y {` + "\n\t" + `**not bold**` + "\n" + `}</code></pre><p>&lt;img src=x onerror=alert(2)&gt;</p></div>`
	if !strings.Contains(page, want) {
		i := strings.Index(page, `<div class="model-text">`)
		t.Errorf("markdown:\n got %s\nwant %s", page[i:i+len(want)+40], want)
	}
	if strings.Contains(page, "<script>alert") || strings.Contains(page, "<img src=x") {
		t.Error("model HTML must never pass through")
	}
	if !regexp.MustCompile(`<strong>total so far [0-9.,k]+</strong>`).MatchString(page) {
		t.Error("the ledger total must say so far")
	}
	if !regexp.MustCompile(`: passed, [0-9.]+\x{00a0}(s|ms|min)</h1>`).MatchString(page) || !strings.Contains(page, `<a href="/about#harness">Harness</a> <span class="nowrap">`) {
		t.Error("the headline time and harness version must not break")
	}
}

// Phones: board model names stay whole with the thinking badge under them, tables keep the
// ranked column in view (natural width, no 760px floor), and scrolling tables fade at the
// right edge while columns are hidden.
func TestPhoneBoardsAndScrollFade(t *testing.T) {
	css := string(mustAsset(t, "static/style.css"))
	js := string(mustAsset(t, "static/theme.js"))
	l := ".table-scroll table:not(.challenge-table):not(.model-challenges):not(.history-table):not(.player-table)"
	for _, want := range []string{
		".tag{display:inline-block;white-space:nowrap;",
		l + "{min-width:100%;width:max-content}",
		l + " td.model-name{width:8.5rem}",
		".table-scroll .model-line,.table-scroll .model-line a{white-space:nowrap;overflow-wrap:normal}",
		".table-scroll .model-name .tag.thinking{display:table;margin:4px 0 0}",
		".table-scroll.more{-webkit-mask-image:linear-gradient(to right,#000 calc(100% - 40px),transparent)",
		".table-scroll.fits::before{display:none}",
		// A player page's tables have no rank column: natural width, cells never broken mid-word.
		".table-scroll table.player-table{min-width:100%;width:max-content}.player-table td,.player-table th{white-space:nowrap;overflow-wrap:normal}",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("style.css lacks %q", want)
		}
	}
	if !strings.Contains(js, `box.classList.toggle("more", hidden - box.scrollLeft > 1)`) || !strings.Contains(js, `document.addEventListener("turbo:frame-load", markScrollers)`) {
		t.Error("theme.js must mark scrolling tables")
	}
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "muse-glimmer:30b", patch: []byte(fixPatch), think: true, late: []map[string]any{thoughtReply}})
	for _, path := range []string{"/bench", "/c/abc-001?preset=minimal", "/c/abc-001"} {
		if page := env.get(path); !strings.Contains(page, `<span>muse-glimmer:30b</span></a></span>`) {
			t.Errorf("%s: the model name needs its nowrap line", path)
		}
	}
	player := env.get("/u/" + regexp.MustCompile(`by <a href="/u/([^"]+)"`).FindStringSubmatch(env.get("/r/" + env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch)})))[1])
	if strings.Count(player, `<table class="player-table">`) != 2 {
		t.Error("both player page tables need the player-table class")
	}
}

// /bench gives each model its own dot colour, the same the challenge boards use: all four are in
// the "m" family, and m-three's colourStart (2) is m-two's, so it takes the next free colour, 3.
func TestBenchBoardDotsPerModel(t *testing.T) {
	env := newBenchEnv(t)
	for _, m := range []string{"m-one", "m-two", "m-three"} {
		env.bench(env.alice, benchOpts{model: m, patch: []byte(fixPatch)})
	}
	env.bench(env.alice, benchOpts{challenge: "abc-002", model: "m-four", patch: []byte(fixPatch)})
	dot := regexp.MustCompile(badgePattern + `<a class="model-link" href="/model/([^"]+)"`)
	got := map[string]string{}
	for _, m := range dot.FindAllStringSubmatch(env.get("/bench"), -1) {
		got[m[2]] = m[1]
	}
	if want := map[string]string{"m-one": "c10", "m-two": "c2", "m-three": "c3", "m-four": "c0"}; len(got) != 4 || got["m-one"] != want["m-one"] || got["m-two"] != want["m-two"] || got["m-three"] != want["m-three"] || got["m-four"] != want["m-four"] {
		t.Errorf("/bench dots %v, want %v", got, want)
	}
	board := map[string]string{}
	for _, m := range dot.FindAllStringSubmatch(env.get("/c/abc-001?preset=minimal"), -1) {
		board[m[2]] = m[1]
	}
	for m, c := range board {
		if got[m] != c {
			t.Errorf("%s is %s on the challenge board but %s on /bench", m, c, got[m])
		}
	}
}

func mustAsset(t *testing.T, name string) []byte {
	t.Helper()
	b, err := assets.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
