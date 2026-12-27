package main

import (
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// roundsBeforeSwitch is the rounds of TestV2BoardsSwitchOnceAModelCompletes before the switch:
// no model has finished v2 (alpha is one run short on n-002, finishV2 adds it), beta is in
// progress (1 of 2 new done), gamma is below the cut, delta is provisional, and every run is a
// quiet measured one.
func roundsBeforeSwitch(t *testing.T) *roundsEnv {
	env := newRoundsEnv(t, "q-001", "q-002", "n-001", "n-002")
	v2Rounds(t, "q-001,q-002", "", "2")
	qualifying, fresh := []string{"q-001", "q-002"}, []string{"n-001", "n-002"}
	env.each("alpha", 3, 3, qualifying...)
	env.each("beta", 2, 3, qualifying...)
	env.each("gamma", 1, 3, qualifying...)
	env.runs("delta", "q-001", 3, 3)
	env.runs("alpha", fresh[0], 3, 3)
	env.runs("alpha", fresh[1], 2, 2)
	env.runs("beta", "n-001", 3, 3)
	env.quiet()
	return env
}

// quiet makes every run a quiet measured one.
func (env *roundsEnv) quiet() {
	env.t.Helper()
	if _, e := env.db.Exec("UPDATE runs SET inference_ms=2000,inference_source='measured',machine_quiet=1"); e != nil {
		env.t.Fatal(e)
	}
}

// finishV2 gives alpha its last n-002 run: alpha has finished v2, and home ranks v2.
func (env *roundsEnv) finishV2() {
	env.t.Helper()
	env.runs("alpha", "n-002", 1, 1)
	env.quiet()
}

// Each board says which round it ranks: /bench's minimal board names the home page's round
// with the same note, the round pages have their own heading and link to each other, and a v2
// board row that shows qualifying results labels them in every column. The stage line has a
// short form for phones.
func TestV2PagesNameTheirRound(t *testing.T) {
	env := roundsBeforeSwitch(t)
	heading := regexp.MustCompile(`<h2 class="section-label table-title">([^<]+)</h2><a class="info-tip"`)
	for path, want := range map[string]string{"/": "Leaderboard (coding general)", "/leaderboard": "Leaderboard (coding general)", "/leaderboard/qualifying": "Qualifying round (coding general)", "/leaderboard/v2": "v2 leaderboard (coding general)"} {
		section := overallSection(env.get(path))
		if m := heading.FindStringSubmatch(section); m == nil || m[1] != want || !strings.Contains(section, `aria-label="`+want+`"`) {
			t.Errorf("%s: heading %v, want %q", path, m, want)
		}
	}
	if note := boardNote(env.get("/leaderboard/qualifying")); !strings.HasSuffix(note, "Main leaderboard · v2 board") {
		t.Errorf("the qualifying page links /leaderboard and the v2 board: %q", note)
	}

	bench := env.get("/bench")
	if !strings.Contains(bench, "<h1>Qualifying round</h1>") || strings.Contains(bench, "<h1>All challenges</h1>") || !strings.Contains(bench, `<p class="board-note">Ranked on the <a href="/about#qualifying">qualifying round</a>: 2 challenges.`) || !strings.Contains(bench, `<a href="/leaderboard/v2">v2 board so far</a>`) {
		t.Errorf("/bench must say it ranks the qualifying round and point to v2: %.600s", bench[strings.Index(bench, "<h1>"):])
	}
	if guided := env.get("/bench?preset=guided"); !strings.Contains(guided, "<h1>All challenges</h1>") || strings.Contains(guided, `class="board-note"`) {
		t.Error("the guided board counts every challenge, with no rounds note")
	}

	env.finishV2()
	v2 := overallSection(env.get("/leaderboard/v2"))
	beta := v2[strings.Index(v2, "<span>beta</span>"):]
	beta = beta[:strings.Index(beta, "</tr>")]
	for _, want := range []string{`<small class="stage"><span class="wide-text">v2 in progress, 1 of 2 new challenges done · qualifying place 2</span><span class="narrow-text">v2: 1 of 2 new done · qualifying #2</span></small>`, "<small>qualifying</small>", `<small class="mono">67% in qualifying</small>`, `">qualifying avg</small>`} {
		if !strings.Contains(beta, want) {
			t.Errorf("beta's v2 row lacks %q: %s", want, beta)
		}
	}
	if strings.Contains(beta, "avg per solve") || strings.Contains(beta, "% solved") || strings.Contains(beta, ">·<") {
		t.Errorf("beta's v2 row must not look like v2 results: %s", beta)
	}
	alpha := v2[strings.Index(v2, "<span>alpha</span>"):]
	alpha = alpha[:strings.Index(alpha, "</tr>")]
	if !strings.Contains(alpha, `<small class="mono">100% solved</small>`) || !strings.Contains(alpha, `">avg per solve</small>`) || strings.Contains(alpha, "qualifying") {
		t.Errorf("alpha's v2 row shows its v2 results: %s", alpha)
	}
	if strings.Contains(v2, "No model has finished v2 yet.") {
		t.Error("alpha has finished v2")
	}
	css, e := os.ReadFile("static/style.css")
	if e != nil || !strings.Contains(string(css), ".narrow-text{display:none}@media(max-width:560px){.wide-text{display:none}.narrow-text{display:inline}}") {
		t.Error("the short stage line must replace the long one on narrow screens")
	}
}

// Until a model finishes v2, the v2 board says so above its rows.
func TestV2BoardSaysWhenNoModelFinished(t *testing.T) {
	env := newRoundsEnv(t, "q-001", "n-001")
	v2Rounds(t, "q-001", "", "2")
	env.each("alpha", 3, 3, "q-001")
	sameLines(t, "no one finished", boardLines(t, env.get("/leaderboard/v2")), "-- No model has finished v2 yet.", "-- v2 in progress: in the top 2 of the qualifying round, shown with their qualifying results", "- alpha [v2 in progress, 0 of 1 new challenges done · qualifying place 1] (q)")
	if note := boardNote(env.get("/leaderboard/v2")); !strings.HasSuffix(note, "Not on the home page until a model has finished v2.") {
		t.Errorf("v2 note: %q", note)
	}
	sameLines(t, "home before alpha finishes", boardLines(t, env.get("/")), "1 alpha [v2 in progress, 0 of 1 new challenges done]")
	env.runs("alpha", "n-001", 3, 3)
	if board := overallSection(env.get("/leaderboard/v2")); strings.Contains(board, "No model has finished v2 yet.") {
		t.Error("alpha has finished v2")
	}
	sameLines(t, "home ranks v2 once alpha finished", boardLines(t, env.get("/")), "1 alpha")
}

// Each challenge page says who runs it. The home challenge list has no "v2 only" chip
// (Hugo, 2026-12-13): the challenge page itself says so.
func TestV2ChallengesMarkTheirRound(t *testing.T) {
	env := roundsBeforeSwitch(t)
	home := env.get("/")
	if strings.Contains(home, "Marked v2 only") || strings.Contains(home, " total</span>") {
		t.Error("home no longer explains the marks or counts the challenges")
	}
	for id, v2only := range map[string]bool{"q-001": false, "q-002": false, "n-001": true, "n-002": true} {
		row := home[strings.Index(home, `<a class="strong-link" href="/c/`+id+`">`):]
		row = row[:strings.Index(row, "</td>")]
		if strings.Contains(row, "round-mark") || strings.Contains(row, "v2 only") {
			t.Errorf("home's %s row: %s", id, row)
		}
		page := env.get("/c/" + id)
		want := `<p class="board-note">Qualifying round: every model runs this challenge first. <a href="/about#rounds">How rounds work</a></p>`
		if v2only {
			want = `<p class="board-note">v2 only: just the top 2 of the <a href="/leaderboard/qualifying">qualifying round</a> run this challenge. <a href="/about#rounds">How rounds work</a></p>`
		}
		if !strings.Contains(page, want) {
			t.Errorf("/c/%s lacks %q", id, want)
		}
	}
	setV2Rounds("", "", "")
	if home, page := env.get("/"), env.get("/c/n-001"); strings.Contains(home, `<span class="round-mark">`) || strings.Contains(home, "Marked v2 only") || strings.Contains(page, "How rounds work") {
		t.Error("no round marks with no rounds")
	}
}

// A challenge description is plain text with Markdown code spans: the spans show as code, and
// every other character as it was, escaped, line breaks included.
func TestDescriptionCodeSpans(t *testing.T) {
	for in, want := range map[string]string{
		"plain <b>text</b> & \"quotes\"\n\nnext": "plain &lt;b&gt;text&lt;/b&gt; &amp; &#34;quotes&#34;\n\nnext",
		"the share `\\\\fs01\\new-hires` here":   `the share <code>\\fs01\new-hires</code> here`,
		"`<script>` and `a & b`":                 "<code>&lt;script&gt;</code> and <code>a &amp; b</code>",
		"one ` lone backtick":                    "one ` lone backtick",
		"empty `` pair":                          "empty `` pair",
	} {
		if got := string(codeSpans(in)); got != want {
			t.Errorf("codeSpans(%q) = %q, want %q", in, got, want)
		}
	}
	// Every published description that the page shows as plain text (descriptionHTML; the ones
	// with headings, lists or bold go through ticketMarkdown instead): only dart-002 has code
	// spans, and the rest show the same text as before.
	paths, e := filepath.Glob("../challenges/*/description.md")
	if e != nil || len(paths) < 15 {
		t.Fatalf("descriptions: %v %d", e, len(paths))
	}
	tags := regexp.MustCompile(`</?code>`)
	for _, p := range paths {
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		if hasTicketMarks(string(b)) {
			continue
		}
		d := normalizeDescription(string(b))
		got := string(codeSpans(d))
		spans := strings.Count(got, "<code>")
		if id := filepath.Base(filepath.Dir(p)); (id == "dart-002") != (spans > 0) {
			t.Errorf("%s: %d code spans", id, spans)
		}
		if html.UnescapeString(tags.ReplaceAllString(got, "")) != strings.ReplaceAll(d, "`", "") {
			t.Errorf("%s: the text changed", p)
		}
	}

	env := newRoundsEnv(t, "dart-002")
	b, e := os.ReadFile("../challenges/dart-002/description.md")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = env.db.Exec("UPDATE challenges SET description=? WHERE id='dart-002'", string(b)); e != nil {
		t.Fatal(e)
	}
	page := env.get("/c/dart-002")
	for _, want := range []string{`links to the share <code>\\fs01\new-hires</code>, which`, `(<code>\\\\fs01\\new-hires</code>)`, `<code>CATEGORIES:Lee\, Sam,Planning</code> should`} {
		if !strings.Contains(page, want) {
			t.Errorf("/c/dart-002 lacks %q", want)
		}
	}
	description := page[strings.Index(page, `<p class="description">`):]
	if description = description[:strings.Index(description, "</p>")]; strings.Contains(description, "`") {
		t.Errorf("raw backticks in the description: %s", description)
	}
}

// While the home page ranks the qualifying round, a model's place says so, and a model in the
// top cut lists the new v2 challenges under the home round's ones, the ones it has not run as
// "to go", outside its Strongest and Weakest picks.
func TestV2ProfileShowsNewChallengesToGo(t *testing.T) {
	env := roundsBeforeSwitch(t)
	beta := env.get("/model/beta")
	if !strings.Contains(beta, `<dt>Qualifying place</dt><dd class="big rank-value`) || strings.Contains(beta, "Overall place") || strings.Contains(beta, "Leaderboard rank") {
		t.Errorf("beta's place card: %.300s", beta[strings.Index(beta, "<dt>"):])
	}
	table := beta[strings.Index(beta, `aria-label="Per challenge"`):]
	table = table[:strings.Index(table, "</table>")]
	var ids []string
	for _, m := range regexp.MustCompile(`<a class="mono cid" href="/c/([^"]+)">`).FindAllStringSubmatch(table, -1) {
		ids = append(ids, m[1])
	}
	if strings.Join(ids, ",") != "q-001,q-002,n-001,n-002" {
		t.Fatalf("beta's challenges: %v", ids)
	}
	if !strings.Contains(table, `<tr class="unranked-head"><td colspan="7"><span class="unranked-note">v2: 2 new challenges, only the qualifying round&#39;s top 2 run them. 1 done, 1 to go.</span></td></tr><tr><td><a class="mono cid" href="/c/n-001">`) {
		t.Errorf("beta's v2 divider: %s", table)
	}
	n2 := table[strings.Index(table, `href="/c/n-002"`):]
	if !strings.Contains(n2, `<span class="token-value mono">to go</span>`) || strings.Count(n2, ">to go<") != 4 {
		t.Errorf("n-002 is to go: %s", n2)
	}
	if picks := beta[strings.Index(beta, "<dt>Qualifying place</dt>"):strings.Index(beta, "Per challenge")]; strings.Contains(picks, "n-001") || strings.Contains(picks, "n-002") {
		t.Error("the picks cover the qualifying challenges only")
	}
	gamma := env.get("/model/gamma")
	if strings.Contains(gamma, "n-001") || !strings.Contains(gamma, "<dt>Qualifying place</dt>") {
		t.Error("gamma did not qualify: no v2 rows")
	}

	env.runs("beta", "n-002", 3, 3) // beta finishes: home ranks v2
	if beta = env.get("/model/beta"); !strings.Contains(beta, "<dt>Leaderboard rank</dt>") || strings.Contains(beta, "to go") || strings.Contains(beta, "unranked-note\">v2:") {
		t.Error("after the switch beta's card is its Leaderboard rank, and every challenge is in the home round")
	}
	if gamma = env.get("/model/gamma"); !strings.Contains(gamma, "<dt>Qualifying place</dt>") {
		t.Error("after the switch gamma's place is still its qualifying place")
	}
}

// /about says a new model runs the qualifying round first, with the command for it, and every
// "every challenge" is the challenges of a round.
func TestV2AboutGetStartedRunsQualifying(t *testing.T) {
	env := roundsBeforeSwitch(t)
	about := env.get("/about")
	for _, want := range []string{
		`run the benchmark on the <a href="#qualifying">qualifying round</a>, which every new model runs first:</p>`,
		"puddle bench --preset minimal \\\n  --challenges <span class=\"nowrap\">q-001</span>,<wbr><span class=\"nowrap\">q-002</span> \\\n  --submit</pre>",
		`<p>If the model places in the top 2, run the rest of <a href="#v2">v2</a> with <code class="nowrap">--challenges all</code> <code class="nowrap">--resume</code> <code class="nowrap">--submit</code>`,
		"at least 3 graded runs on every challenge of the board's round (the qualifying round, or v2);",
		`on any challenge of a round stays <a href="#provisional">provisional</a> on that round's board`,
		"fewer than 3 graded runs on some challenge of the board's round, or none at all.",
		`the 2 original challenges, the ones the benchmark started with.`,
	} {
		if !strings.Contains(about, want) {
			t.Errorf("/about lacks %q", want)
		}
	}
	if strings.Contains(about, "the first 2 challenges") || strings.Contains(about, "--challenges all --submit</pre>") {
		t.Error("/about keeps the old wording")
	}
	if board := overallSection(env.get("/")); !strings.Contains(board, "Provisional models are not yet run on every qualifying challenge") {
		t.Error("How scoring works: provisional means short of the qualifying challenges")
	}
}
