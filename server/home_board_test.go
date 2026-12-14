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

// The home page opens with the overall board, cut to its top 8 rows with a grey "See more" link
// to /leaderboard, which shows every row in the same order (10 a page by default, Hugo Dec 12),
// both under a larger heading; the hero,
// its sign-in button and the install box are gone, the top bar still signs in, and /about has
// the install commands. The overall board and /bench never tag a model thinking; the challenge
// boards do.
func TestHomeTopEightAndLeaderboardPage(t *testing.T) {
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
	for i := 0; i < 5; i++ {
		o := benchOpts{model: "newcomer-" + strconv.Itoa(i), patch: fix, tokens: 500 + 10*i, endFields: quietMachine(true)}
		if i == 0 {
			o.think, o.late = true, []map[string]any{thoughtReply}
		}
		env.bench(env.alice, o)
	}

	// 8 models: the home board shows them all, still with the See more link.
	home := env.get("/")
	board := overallSection(home)
	if got := len(boardModelRe.FindAllStringSubmatch(board, -1)); got != 8 {
		t.Fatalf("home board with 8 models: %d rows", got)
	}
	if !strings.Contains(board, `<p class="board-more"><a class="see-more" href="/leaderboard">See more</a></p>`) || strings.Contains(home, "View more") {
		t.Error("home: a See more link under the board")
	}
	inMain := home[strings.Index(home, "<main>"):]
	if !strings.HasPrefix(inMain, `<main><div class="home-layout"><section id="overall" class="overall"><div class="section-head help-head"><h2 class="section-label table-title">Leaderboard (coding general)</h2>`+helpTip("scoring", "How scoring works", "scoring")+`</div>`) {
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

	for i := 5; i < 13; i++ {
		env.bench(env.alice, benchOpts{model: "newcomer-" + strconv.Itoa(i), patch: fix, tokens: 900 + i, endFields: quietMachine(true)})
	}
	env.bench(env.alice, benchOpts{model: "newcomer-13", patch: almost, tokens: 900, endFields: quietMachine(true)})

	// 17 models: /leaderboard pages them, 10 a page by default; per=all shows every row.
	page1 := overallSection(env.get("/leaderboard"))
	if got := len(boardModelRe.FindAllStringSubmatch(page1, -1)); got != 10 || !strings.Contains(page1, `<span class="mono">Page 1 of 2</span><a href="/leaderboard?page=2" rel="next">Next →</a>`) || !strings.Contains(page1, `1 to 10 of 17 models`) || !strings.Contains(page1, `<a class="mono" href="/leaderboard?per=25">25</a>`) || !strings.Contains(page1, `<span class="mono" aria-current="true">10</span>`) || strings.Contains(page1, "See more") {
		t.Errorf("/leaderboard page 1: 10 rows and a pager: %d rows", got)
	}
	page2 := env.get("/leaderboard?page=2")
	if got := len(boardModelRe.FindAllStringSubmatch(overallSection(page2), -1)); got != 7 || !strings.Contains(page2, `<a href="/leaderboard" rel="prev">← Previous</a>`) || !strings.Contains(overallSection(page2), `<span class="unranked-note">Provisional (not placed)</span>`) {
		t.Errorf("/leaderboard page 2: the last 7 rows, a way back, and the provisional divider carried over: %d rows", got)
	}
	if strings.Contains(env.get("/leaderboard?page=9"), "Page 9") || !strings.Contains(env.get("/leaderboard?page=9"), "Page 2 of 2") {
		t.Error("a page past the end shows the last page")
	}
	full := env.get("/leaderboard?per=all")
	fullBoard := overallSection(full)
	fullOrder := boardModelRe.FindAllStringSubmatch(fullBoard, -1)
	if len(fullOrder) != 17 || !strings.Contains(full, "<title>Leaderboard · ModelPuddle</title>") || strings.Contains(full, "See more") || strings.Contains(fullBoard, "Page 1 of") || !strings.Contains(fullBoard, `<span class="mono" aria-current="true">All</span>`) {
		t.Fatalf("/leaderboard?per=all must show all 17 rows: %d rows", len(fullOrder))
	}
	for i, want := range []string{"ranked-0", "ranked-1", "ranked-2"} {
		if fullOrder[i][1] != want {
			t.Errorf("/leaderboard row %d is %s, want %s", i+1, fullOrder[i][1], want)
		}
	}
	if !strings.Contains(fullBoard, `<h2 class="section-label table-title">Leaderboard (coding general)</h2>`+helpTip("scoring", "How scoring works", "scoring")+`</div>`) || !strings.Contains(fullBoard, `<tr class="unranked-head"><td colspan="7"><span class="unranked-note">Provisional (not placed)</span></td></tr>`) || infoTip(fullBoard, "How scoring works") == "" || !strings.Contains(full, `<a class="mono" href="/">← back to home</a>`) {
		t.Error("/leaderboard needs the same heading, provisional divider, notes and a way home")
	}

	home = env.get("/")
	board = overallSection(home)
	homeOrder := boardModelRe.FindAllStringSubmatch(board, -1)
	if len(homeOrder) != 8 {
		t.Fatalf("home board with 17 models: %d rows, want 8", len(homeOrder))
	}
	for i := range homeOrder {
		if homeOrder[i][1] != fullOrder[i][1] {
			t.Errorf("home row %d is %s, /leaderboard has %s", i+1, homeOrder[i][1], fullOrder[i][1])
		}
	}
	if !strings.Contains(board, `<p class="board-more"><a class="see-more" href="/leaderboard">See more</a></p>`) || strings.Contains(board, `class="pager"`) {
		t.Error("home needs the See more link under its 8 rows, and no pager")
	}
	if strings.Index(board, `class="board-more"`) < strings.Index(board, "</table>") || strings.Index(board, `class="board-more"`) > strings.Index(board, `<dialog class="info-dialog" id="help-scoring"`) {
		t.Error("See more goes between the table and the scoring notes")
	}
	if rules := cssRules(t); !hasRule(rules, "", "a.see-more", "color:var(--muted)") {
		t.Error("See more is grey")
	}

	// The model profile keeps the whole board under the new heading at its usual size, with no
	// link.
	profile := overallSection(env.get("/model/newcomer-13"))
	if got := len(boardModelRe.FindAllStringSubmatch(profile, -1)); got != 17 || strings.Contains(profile, "See more") || strings.Contains(profile, `class="pager"`) || !strings.Contains(profile, `<h2 class="section-label table-title">Leaderboard (coding general)</h2>`+helpTip("scoring", "How scoring works", "scoring")+`</div>`) {
		t.Errorf("profile board: %d rows, want 17 under the new heading with no See more or pager", got)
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

// The score boards' one grey column divider sits between Score and Solved (Hugo, Dec 12), the
// Score column hugs its numbers so the line sits evenly between the two columns' data, and
// the sticky model column draws no line of its own there.
func TestScoreBoardDividerAfterScore(t *testing.T) {
	rules := cssRules(t)
	if !hasRule(rules, "", ".score-board th:nth-child(3),.score-board td:nth-child(3)", "border-right:1px solid var(--border)", "padding-right:24px", "width:1%") || !hasRule(rules, "", ".score-board th:nth-child(4),.score-board td:nth-child(4)", "padding-left:24px") || hasRule(rules, "", ".score-board th:nth-child(2),.score-board td:nth-child(2)", "border-right:1px solid var(--border)") {
		t.Error("the divider goes after the Score column")
	}
	if !hasRule(rules, "", ".table-scroll table.score-board:not(.challenge-table):not(.model-challenges):not(.history-table):not(.player-table) tr>:nth-child(2)", "box-shadow:none") {
		t.Error("no second line after the model column on score boards")
	}
}
