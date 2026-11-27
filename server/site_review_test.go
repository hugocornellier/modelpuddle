package main

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// /about explains the score and every board word, the nav links it, and the old
// /leaderboard address sends visitors to the home page's overall board.
func TestAboutPageAndLeaderboardRedirect(t *testing.T) {
	env := newBenchEnv(t)
	page := env.get("/about")
	for _, id := range []string{"scoring", "glossary", "quiet", "provisional", "unranked", "seed", "minimal", "nudges", "cap-hit", "compute", "digest", "quant", "thinking", "agentic"} {
		if !strings.Contains(page, `id="`+id+`"`) {
			t.Errorf("/about lacks #%s", id)
		}
	}
	if !strings.Contains(page, "<title>About · ModelPuddle</title>") || !strings.Contains(page, "Score = 90% solve rate + 5% efficiency + 5% speed, out of 100.") {
		t.Error("/about needs its title and the score formula")
	}
	if !strings.Contains(page, `<a href="/about" aria-current="page">About</a>`) || !strings.Contains(env.get("/"), `<a href="/about" >About</a>`) {
		t.Error("the nav must link /about and mark it current there")
	}
	// After a Turbo visit theme.js re-marks the header, so it must follow the server's rules.
	js, _ := embeddedTheme()
	if strings.Contains(string(js), `path.startsWith("/r/")`) || !strings.Contains(string(js), `href === "/bench" ? path === "/bench"`) || !strings.Contains(string(js), `href === "/about" ? path === "/about"`) {
		t.Error("theme.js must mark Challenges, Benchmark and About current on the same pages as the server")
	}
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := noRedirect.Get(env.srv.URL + "/leaderboard")
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusMovedPermanently || res.Header.Get("Location") != "/#overall" {
		t.Fatalf("/leaderboard: %d to %q, want 301 to /#overall", res.StatusCode, res.Header.Get("Location"))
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
		`<h1><a href="/model/qwen3:8b">qwen3:8b</a> on <a href="/c/abc-001">abc-001</a>: passed, 2.0 s</h1>`,
		`<div class="speaker">❯ SYSTEM PROMPT · THE TICKET</div><pre class="user-message">You are a coding agent.

# Ticket
The total is &lt;wrong&gt;.</pre>`,
		"<summary>File list</summary><pre>src/a.js\nsrc/b.js</pre>",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("run page lacks %q", want)
		}
	}
	if fail := env.get("/r/" + failed); !strings.Contains(fail, `: failed, 2.0 s</h1>`) || !strings.Contains(fail, `<dd><span class="muted">not ranked: the run did not pass</span></dd>`) {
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
	if strings.Contains(one, "<th>Player</th>") || strings.Contains(one, "<th>Hardware</th>") || strings.Contains(one, "<th>Prompts</th>") || !strings.Contains(page, `Every run here is by <a href="/u/Alice" target="_top">Alice</a>, on Apple M4 Max.`) {
		t.Errorf("one player on one machine needs one line, not columns: %s", one)
	}
	env.bench(env.bob, benchOpts{model: "model-b", patch: []byte(fixPatch), tokens: 800, endFields: quietMachine(true)})
	two := boardTable(t, env.get("/c/abc-001?sort=time"))
	if !strings.Contains(two, "<th>Player</th>") || strings.Contains(env.get("/c/abc-001?sort=time"), "Every run here is by") {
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
	homeOrder := modelOrder(regexp.MustCompile(`<td class="model-name"><a href="/model/([^"]+)">`), overall)
	bench := env.get("/bench")
	bench = bench[strings.Index(bench, "<tbody"):]
	bench = bench[:strings.Index(bench, "</tbody>")]
	benchOrder := modelOrder(regexp.MustCompile(`<a class="model-link" href="/model/([^"]+)"`), bench)
	want := []string{"steady", "shaky", "newcomer"}
	if strings.Join(homeOrder, " ") != strings.Join(want, " ") || strings.Join(benchOrder, " ") != strings.Join(want, " ") {
		t.Fatalf("home ranks %v and /bench ranks %v, want both %v", homeOrder, benchOrder, want)
	}
	if !strings.Contains(bench, `<small class="provisional">provisional: not run on 1 of 2 challenges</small>`) {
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
