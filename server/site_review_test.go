package main

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// /about explains the score and every board word, the nav links it, and /leaderboard is the full
// overall board's own page (it used to redirect to the home page).
func TestAboutPageAndLeaderboardPage(t *testing.T) {
	env := newBenchEnv(t)
	page := env.get("/about")
	for _, id := range []string{"scoring", "glossary", "interval", "tied", "quiet", "provisional", "not-ranked", "no-patch", "could-not-run", "seed", "minimal", "nudges", "cap-hit", "compute", "digest", "quant", "thinking", "agentic"} {
		if !strings.Contains(page, `id="`+id+`"`) {
			t.Errorf("/about lacks #%s", id)
		}
	}
	if !strings.Contains(page, "<title>About · ModelPuddle</title>") || !strings.Contains(page, "Score puts solving first: its base is the percentage of runs solved, averaged over the challenges so each counts the same. A task solved on the first try counts 1, solved after the one <a href=\"#repair\">repair</a> counts 0.75, and not solved 0. Efficiency then moves it by at most 10% of its value: the least efficient model keeps 90% of its solve rate") {
		t.Error("/about needs its title and the score formula")
	}
	if !strings.Contains(page, `<a href="/about" aria-current="page">About</a>`) || !strings.Contains(env.get("/"), `<a href="/about" >About</a>`) {
		t.Error("the nav must link /about and mark it current there")
	}
	// After a Turbo visit theme.js re-marks the permanent header from the marks the server put on
	// <body data-nav>, never from rules of its own.
	js, _ := embeddedTheme()
	if strings.Contains(string(js), "location.pathname;") || !strings.Contains(string(js), `document.body.getAttribute("data-nav")`) || !strings.Contains(page, `<body data-nav="about">`) {
		t.Error("theme.js must copy the server's nav marks from <body data-nav>")
	}
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := noRedirect.Get(env.srv.URL + "/leaderboard")
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Location") != "" {
		t.Fatalf("/leaderboard: %d to %q, want the full board page, 200", res.StatusCode, res.Header.Get("Location"))
	}
}

// A run page leads with what happened, shows the ticket the model was given, and its
// record history entry names the model and links the run.
func TestRunPageHeadlineTicketAndRecords(t *testing.T) {
	env := newBenchEnv(t)
	prompt := "You are a coding agent.\n\n# Ticket\nThe total is <wrong>.\n\nFiles:\nsrc/a.js\nsrc/b.js"
	id := env.bench(env.alice, benchOpts{model: "qwen3:8b", patch: []byte(fixPatch), tokens: 900, start: map[string]any{"system_prompt": prompt}, endFields: quietMachine(true)})
	failed := env.bench(env.alice, benchOpts{model: "qwen3:8b", patch: []byte(almostPatch), tokens: 1500, reason: "cap_hit"})

	page := env.get("/r/" + id)
	for _, want := range []string{
		"<title>qwen3:8b · abc-001 · ModelPuddle</title>",
		`<h1><a href="/model/qwen3:8b">qwen3:8b</a> on <a class="cid" href="/c/abc-001">abc-001</a>: passed, 2.0` + "\u00a0" + `s</h1>`,
		`<div class="speaker">❯ SYSTEM PROMPT · THE TICKET</div><pre class="user-message">You are a coding agent.

# Ticket
The total is &lt;wrong&gt;.</pre>`,
		"<summary>File list</summary><pre>src/a.js\nsrc/b.js</pre>",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("run page lacks %q", want)
		}
	}
	if fail := env.get("/r/" + failed); !strings.Contains(fail, `: failed, 2.0`+"\u00a0"+`s</h1>`) || !strings.Contains(fail, `<dd><span class="muted">not ranked: the run did not pass</span></dd>`) {
		t.Error("a failed run needs failed in its headline and a worded rank")
	}
	board := env.get("/c/abc-001?sort=tokens")
	records := board[strings.Index(board, `class="record-history"`):]
	if !strings.Contains(records, `<span><a href="/model/qwen3:8b">qwen3:8b</a><small>by <a href="/u/Alice">Alice</a></small></span><span><a href="/r/`+id+`">900 tokens`) {
		t.Errorf("record history must name the model and link the run: %s", records)
	}
}

// A board collapses a column whose value is the same on every row into one line, and
// brings it back when the rows differ.
func TestBoardCollapsesConstantColumns(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "model-a", patch: []byte(fixPatch), tokens: 900, endFields: quietMachine(true)})
	one := boardTable(t, env.get("/c/abc-001?sort=time"))
	page := env.get("/c/abc-001?sort=time")
	if strings.Contains(one, "<th>By</th>") || strings.Contains(one, "<th>Hardware</th>") || strings.Contains(one, "<th>Prompts</th>") || !strings.Contains(page, `Every run here is by <a href="/u/Alice" target="_top">Alice</a>, on Apple M4 Max.`) {
		t.Errorf("one player on one machine needs one line, not columns: %s", one)
	}
	env.bench(env.bob, benchOpts{model: "model-b", patch: []byte(fixPatch), tokens: 800, endFields: quietMachine(true)})
	two := boardTable(t, env.get("/c/abc-001?sort=time"))
	if !strings.Contains(two, "<th>By</th>") || strings.Contains(env.get("/c/abc-001?sort=time"), "Every run here is by") {
		t.Errorf("two players need the Player column back: %s", two)
	}
}

// The home challenge list runs in challenge order with no Status column, and /bench ranks
// models in the same order as the home page's overall board.
func TestHomeOrderAndOneRankingSiteWide(t *testing.T) {
	env := newBenchEnv(t)
	fix, almost := []byte(fixPatch), []byte(almostPatch)
	for _, challenge := range []string{"abc-002", "abc-001"} {
		for i := 0; i < 3; i++ {
			env.bench(env.alice, benchOpts{challenge: challenge, model: "steady", patch: fix, tokens: 1000 + 100*i, endFields: quietMachine(true)})
			patch := fix
			if i > 0 {
				patch = almost
			}
			env.bench(env.alice, benchOpts{challenge: challenge, model: "shaky", patch: patch, tokens: 500, endFields: quietMachine(true)})
		}
	}
	env.bench(env.alice, benchOpts{challenge: "abc-001", model: "newcomer", patch: fix, tokens: 300, endFields: quietMachine(true)})

	home := env.get("/")
	list := home[strings.Index(home, `id="challenges"`):]
	if strings.Contains(list, "<th>Status</th>") || strings.Index(list, `href="/c/abc-001"`) > strings.Index(list, `href="/c/abc-002"`) {
		t.Error("home challenge list must run in id order with no Status column")
	}
	overall := home[strings.Index(home, `id="overall"`):]
	overall = overall[:strings.Index(overall, "</table>")]
	homeOrder := modelOrder(regexp.MustCompile(`<td class="model-name"><span class="model-line">`+badgeAny+`<a class="model-link" href="/model/([^"]+)">`), overall)
	bench := env.get("/bench")
	bench = bench[strings.Index(bench, "<tbody"):]
	bench = bench[:strings.Index(bench, "</tbody>")]
	benchOrder := modelOrder(regexp.MustCompile(`<a class="model-link" href="/model/([^"]+)"`), bench)
	want := []string{"steady", "shaky", "newcomer"}
	if strings.Join(homeOrder, " ") != strings.Join(want, " ") || strings.Join(benchOrder, " ") != strings.Join(want, " ") {
		t.Fatalf("home ranks %v and /bench ranks %v, want both %v", homeOrder, benchOrder, want)
	}
	if !strings.Contains(bench, `<small class="provisional">provisional: only 1 run on <span class="cid">abc-001</span>, not run on <span class="cid">abc-002</span></small>`) {
		t.Error("/bench must mark the provisional model as home does")
	}
}

func modelOrder(re *regexp.Regexp, s string) []string {
	var out []string
	for _, m := range re.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	return out
}

// The command boxes break long commands at option boundaries with a trailing " \", and the
// "$ " prompts are not part of the copied text, so each box copies as working commands.
func TestCommandBoxesCopyAsCommands(t *testing.T) {
	env := newBenchEnv(t)
	tags := regexp.MustCompile(`<span class="ps">\$ </span>`)
	for path, want := range map[string]string{
		"/about":     "curl -fsSL https://modelpuddle.com/install.sh | sh\npuddle login\npuddle bench --preset minimal --challenges all --submit",
		"/c/abc-001": "puddle login\npuddle bench --preset minimal --challenge abc-001 --submit",
		// The guided board's empty state uses the same box (no inline code wider than a phone).
		"/bench?preset=guided": "puddle bench --preset guided --challenges all --submit",
	} {
		page := env.get(path)
		box := page[strings.Index(page, `<pre class="commands">`)+len(`<pre class="commands">`):]
		box = box[:strings.Index(box, "</pre>")]
		if strings.Count(box, `<span class="ps"`) != strings.Count(want, "\n")+1 {
			t.Errorf("%s: every command needs its own unselectable prompt: %q", path, box)
		}
		copied := tags.ReplaceAllString(box, "")
		for _, line := range strings.Split(copied, "\n") {
			if len(line) > 42 {
				t.Errorf("%s: %q is too long for a phone", path, line)
			}
		}
		if joined := strings.ReplaceAll(copied, " \\\n  ", " "); joined != want {
			t.Errorf("%s copies as %q, want %q", path, joined, want)
		}
	}
}

// A run page says "none sent" for zero nudges, names a development CLI build with the glossary term, and trims
// the blank lines a model leaves after its message.
func TestRunPageNudgesCLIAndTrimmedText(t *testing.T) {
	env := newBenchEnv(t)
	reply := map[string]any{"event": "llm.response", "text": "Looking at the code.\n\n\n\n", "prompt_eval_count": 0, "eval_count": 0, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0}
	quiet := env.get("/r/" + env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch), start: map[string]any{"cli_version": "dev"}, late: []map[string]any{reply}}))
	nudged := env.get("/r/" + env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch), nudges: []string{benchNudge}}))
	if !strings.Contains(quiet, `<dt>Nudges</dt><dd class="big">0</dd><dd>none sent</dd>`) || strings.Contains(quiet, "sent before the tests passed") {
		t.Error("zero nudges must read none sent")
	}
	if !strings.Contains(nudged, `<dt>Nudges</dt><dd class="big">1</dd><dd><a href="/about#nudges">frozen nudges</a>, sent before the tests passed</dd>`) {
		t.Error("a nudged run keeps the explanation")
	}
	if !strings.Contains(quiet, `<dt>CLI</dt><dd><a href="/about#dev-build">unreleased build</a></dd><dd>built from source, no version recorded</dd>`) || !strings.Contains(nudged, `<dt>CLI</dt><dd>0.5.0</dd></div>`) {
		t.Error("the CLI line needs the version, or the glossary's unreleased build for a dev build")
	}
	if !strings.Contains(quiet, `<div class="model-text"><p>Looking at the code.</p></div>`) {
		t.Error("model text must be trimmed")
	}
}
