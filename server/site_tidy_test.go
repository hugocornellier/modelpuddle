package main

import (
	"strings"
	"testing"
)

// leadTitleRule sizes the two lead headings, "Leaderboard (coding general)" and "Challenges",
// on every page they head (Hugo, Dec 14): 1.4 times the 1.25rem section title, a little smaller
// on phones so the long one keeps one line beside its help tip at 390 px.
const (
	leadTitleSelectors = `#overall>.section-head>.table-title,#challenges>.section-head>.table-title,#challenges>.section-head>.page-title`
	leadTitleRule      = leadTitleSelectors + `{font-size:1.75rem;line-height:1.25}`
	leadTitlePhoneRule = `@media(max-width:560px){` + leadTitleSelectors + `{font-size:1.4rem}}`
	challengesGapRule  = `.overall+#challenges{margin-top:4rem}`
)

func siteCSS(t *testing.T) string {
	t.Helper()
	b, err := assets.ReadFile("static/style.css")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The two lead headings are larger than the other section titles, the same size on the home
// page, /leaderboard and /challenges; other section titles such as "Tested, not ranked" keep
// the 1.25rem size.
func TestLeadHeadingsLarger(t *testing.T) {
	css := siteCSS(t)
	if !strings.Contains(css, leadTitleRule) || !strings.Contains(css, leadTitlePhoneRule) {
		t.Fatal("style.css lacks the lead heading size rules")
	}
	if strings.Index(css, leadTitlePhoneRule) < strings.Index(css, leadTitleRule) {
		t.Error("the phone size comes before the full size, so it never applies")
	}
	if !strings.Contains(css, `.section-label.table-title{font-size:1.25rem;`) {
		t.Error("the other section titles no longer keep 1.25rem")
	}
	env := newBenchEnv(t)
	for path, want := range map[string]string{
		"/":            `<section id="overall" class="overall"><div class="section-head help-head"><h2 class="section-label table-title">Leaderboard (coding general)</h2>`,
		"/leaderboard": `<section id="overall" class="overall"><div class="section-head help-head"><h2 class="section-label table-title">Leaderboard (coding general)</h2>`,
		"/challenges":  `<section id="challenges"><div class="section-head"><h1 class="page-title">Challenges</h1></div>`,
	} {
		if page := env.get(path); !strings.Contains(page, want) {
			t.Errorf("%s: the lead heading is not where the size rule finds it", path)
		}
	}
	if home := env.get("/"); !strings.Contains(home, `<section id="challenges"><div class="section-head"><h2 class="section-label table-title">Challenges</h2></div>`) {
		t.Error("/: the Challenges heading is not where the size rule finds it")
	}
}

// On the home page the Challenges heading sits well clear of the board's "See more" line: the
// gap rule needs the Challenges section right after the overall board, which only the home page
// has.
func TestHomeChallengesGap(t *testing.T) {
	if !strings.Contains(siteCSS(t), challengesGapRule) {
		t.Fatal("style.css lacks the gap above the home page's Challenges heading")
	}
	env := newBenchEnv(t)
	home := env.get("/")
	board := strings.Index(home, `<section id="overall"`)
	more := strings.Index(home, `<p class="board-more"><a class="see-more" href="/leaderboard">See more</a></p>`)
	next := strings.Index(home, `</section><section id="challenges">`)
	if board < 0 || more < board || next < more {
		t.Fatal("home: the Challenges section does not follow the board and its See more line")
	}
	if strings.Contains(home[board+1:next], "<section") {
		t.Error("home: another section sits between the board and Challenges")
	}
	for _, path := range []string{"/challenges", "/leaderboard"} {
		page := env.get(path)
		if strings.Contains(page, `id="overall"`) && strings.Contains(page, `id="challenges"`) {
			t.Errorf("%s has both sections, so the home page gap would apply there too", path)
		}
	}
}

// The model page starts with the model's name: no "back to leaderboard" line and no "model
// profile" label above it (the top bar links the leaderboard).
func TestModelPageStartsWithName(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "qwen3.5:9b", patch: []byte(fixPatch)})
	page := env.get("/model/qwen3.5:9b")
	for _, gone := range []string{"back to leaderboard", "model profile<", `class="eyebrow"`} {
		if strings.Contains(page, gone) {
			t.Errorf("the model page still has %q", gone)
		}
	}
	if !strings.Contains(page, `<main><div class="run-page model-page"><div class="model-head">`) || !strings.Contains(page, `</span><div><h1>qwen3.5:9b</h1><p class="model-maker">`) {
		t.Error("the model page does not open with the model's badge and name")
	}
}
