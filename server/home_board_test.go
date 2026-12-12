package main

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var boardModelRe = regexp.MustCompile(`<td class="model-name"><span class="model-line">` + badgeAny + `<a class="model-link" href="/model/([^"]+)">`)

// overallSection is the overall board's section of a page, "" when the page has none.
func overallSection(page string) string {
	i := strings.Index(page, `<section id="overall"`)
	if i < 0 {
		return ""
	}
	s := page[i:]
	return s[:strings.Index(s, "</section>")]
}

// The home page opens with the overall board, cut to its top 15 rows with a "View more" link to
// /leaderboard, which shows every row in the same order, both under a larger heading; the hero,
// its sign-in button and the install box are gone, the top bar still signs in, and /about has
// the install commands. The overall board and /bench never tag a model thinking; the challenge
// boards do.
func TestHomeTopFifteenAndLeaderboardPage(t *testing.T) {
	env := newBenchEnv(t)
	fix, almost := []byte(fixPatch), []byte(almostPatch)
	for m, solved := range []int{3, 2, 1} {
		for _, challenge := range []string{"abc-001", "abc-002"} {
			for i := 0; i < 3; i++ {
				patch := almost
				if i < solved {
					patch = fix
				}
				env.bench(env.alice, benchOpts{challenge: challenge, model: "ranked-" + strconv.Itoa(m), patch: patch, tokens: 1000, endFields: quietMachine(true)})
			}
		}
	}
	for i := 0; i < 12; i++ {
		o := benchOpts{model: "newcomer-" + strconv.Itoa(i), patch: fix, tokens: 500 + 10*i, endFields: quietMachine(true)}
		if i == 0 {
			o.think, o.late = true, []map[string]any{thoughtReply}
		}
		env.bench(env.alice, o)
	}

	// 15 models: the home board shows them all and has no link.
	home := env.get("/")
	board := overallSection(home)
	if got := len(boardModelRe.FindAllStringSubmatch(board, -1)); got != 15 {
		t.Fatalf("home board with 15 models: %d rows", got)
	}
	if strings.Contains(home, "View more") || strings.Contains(home, `class="board-more"`) {
		t.Error("no View more link while the whole board fits")
	}
	inMain := home[strings.Index(home, "<main>"):]
	if !strings.HasPrefix(inMain, `<main><div class="home-layout"><section id="overall" class="overall"><div class="section-head"><h2 class="section-label table-title">Leaderboard (coding general)</h2></div>`) {
		t.Errorf("the home page must open with the board: %.200s", inMain)
	}
	for _, gone := range []string{`class="hero"`, "Sign in with Google", "<h1>Local models, real coding bugs, server-graded.</h1>", "Get started", "install.sh | sh", "puddle login", "Overall leaderboard", `id="tested-not-ranked"`, "How it works", `class="steps"`, "install the CLI", "every graded run on", "avg per challenge", "at 64K context</small>"} {
		if strings.Contains(home, gone) {
			t.Errorf("home still has %q", gone)
		}
	}
	if strings.Contains(home, `>Sign in</a>`) || !strings.Contains(home, `<form class="site-search" method="get" action="/search" role="search">`) || !strings.Contains(home, `aria-label="Leaderboard (coding general)"`) || !strings.Contains(home, `<h2 class="section-label table-title">Challenges</h2>`) {
		t.Error("home needs the top bar's search (and no Sign in), the board's label and the Challenges table heading")
	}

	env.bench(env.alice, benchOpts{model: "newcomer-12", patch: fix, tokens: 900, endFields: quietMachine(true)})
	env.bench(env.alice, benchOpts{model: "newcomer-13", patch: almost, tokens: 900, endFields: quietMachine(true)})

	full := env.get("/leaderboard")
	fullBoard := overallSection(full)
	fullOrder := boardModelRe.FindAllStringSubmatch(fullBoard, -1)
	if len(fullOrder) != 17 || !strings.Contains(full, "<title>Leaderboard · ModelPuddle</title>") || strings.Contains(full, "View more") {
		t.Fatalf("/leaderboard must show all 17 rows and no View more: %d rows", len(fullOrder))
	}
	for i, want := range []string{"ranked-0", "ranked-1", "ranked-2"} {
		if fullOrder[i][1] != want {
			t.Errorf("/leaderboard row %d is %s, want %s", i+1, fullOrder[i][1], want)
		}
	}
	if !strings.Contains(fullBoard, `<h2 class="section-label table-title">Leaderboard (coding general)</h2></div>`) || !strings.Contains(fullBoard, `<tr class="unranked-head"><td colspan="7"><span class="unranked-note">Provisional (not placed)</span></td></tr>`) || !strings.Contains(fullBoard, "<summary>How scoring works</summary>") || !strings.Contains(full, `<a class="mono" href="/">← back to home</a>`) {
		t.Error("/leaderboard needs the same heading, provisional divider, notes and a way home")
	}

	home = env.get("/")
	board = overallSection(home)
	homeOrder := boardModelRe.FindAllStringSubmatch(board, -1)
	if len(homeOrder) != 15 {
		t.Fatalf("home board with 17 models: %d rows, want 15", len(homeOrder))
	}
	for i := range homeOrder {
		if homeOrder[i][1] != fullOrder[i][1] {
			t.Errorf("home row %d is %s, /leaderboard has %s", i+1, homeOrder[i][1], fullOrder[i][1])
		}
	}
	if !strings.Contains(board, `<p class="board-more"><a class="button" href="/leaderboard">View more</a><span class="muted mono">top 15 of 17 models, 3 placed</span></p>`) {
		t.Error("home needs the View more link under its 15 rows, with how many of the models are placed")
	}
	if strings.Index(board, `class="board-more"`) < strings.Index(board, "</table>") || strings.Index(board, `class="board-more"`) > strings.Index(board, "<summary>How scoring works</summary>") {
		t.Error("View more goes between the table and the scoring notes")
	}

	// The model profile keeps the whole board under the new heading at its usual size, with no
	// link.
	profile := overallSection(env.get("/model/newcomer-13"))
	if got := len(boardModelRe.FindAllStringSubmatch(profile, -1)); got != 17 || strings.Contains(profile, "View more") || !strings.Contains(profile, `<h2 class="section-label table-title">Leaderboard (coding general)</h2></div>`) {
		t.Errorf("profile board: %d rows, want 17 under the new heading with no View more", got)
	}

	about := env.get("/about")
	if !strings.Contains(about, `<h2 id="get-started">Get started</h2>`) || !strings.Contains(about, "https://modelpuddle.com/install.sh | sh\n<span class=\"ps\">$ </span>puddle login\n<span class=\"ps\">$ </span>puddle bench --preset minimal") {
		t.Error("/about must carry the install commands")
	}

	tag := `<span class="tag thinking">thinking</span>`
	for path, board := range map[string]string{"/": board, "/leaderboard": fullBoard, "/model/newcomer-13": profile} {
		if !strings.Contains(board, `href="/model/newcomer-0"`) || strings.Contains(board, tag) || strings.Contains(board, "thinking") {
			t.Errorf("%s: the overall board must list newcomer-0 with no thinking tag", path)
		}
	}
	if page := env.get("/bench"); !strings.Contains(page, `href="/model/newcomer-0"`) || strings.Contains(page, tag) {
		t.Error("/bench must list newcomer-0 with no thinking tag")
	}
	if table := boardTable(t, env.get("/c/abc-001?sort=tokens")); !strings.Contains(table, "<span>newcomer-0</span></a></span> "+tag) {
		t.Error("the challenge board still tags a run that used thinking")
	}
	if page := env.get("/c/abc-001?preset=minimal"); !strings.Contains(page, "<span>newcomer-0</span></a></span> "+tag) {
		t.Error("the challenge page's Benchmark board still tags a run that used thinking")
	}
	if page := env.get("/model/newcomer-0"); !strings.Contains(page, `<div class="model-tags"><span class="tag thinking">thinking</span>`) {
		t.Error("the model profile still tags the model thinking")
	}
}
