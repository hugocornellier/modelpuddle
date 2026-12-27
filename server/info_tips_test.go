package main

import (
	"regexp"
	"strings"
	"testing"
)

// infoTip is the body of the page's help dialog titled label, "" when it has none.
func infoTip(page, label string) string {
	i := strings.Index(page, `-title">`+label+`</h2>`)
	if i < 0 {
		return ""
	}
	open := `<div class="info-body">`
	body := page[i:]
	j := strings.Index(body, open)
	if j < 0 {
		return ""
	}
	body = body[j+len(open):]
	return body[:strings.Index(body, "</div></div></dialog>")]
}

// helpTriggerRe is a help dialog trigger: its dialog id and label.
var helpTriggerRe = regexp.MustCompile(`<a class="info-tip" href="/about#[a-z-]+" data-help="(help-[a-z-]+)" aria-haspopup="dialog" aria-controls="help-[a-z-]+" aria-label="([^"]+)" title="[^"]+" data-turbo-prefetch="false"></a>`)

// Every page's explanation sits in a help dialog with a short label; the tables stay as they
// are, no board-explanation paragraph carries the long text any more, and /about keeps its full
// text.
func TestExplanationsFoldedInInfoTips(t *testing.T) {
	env := newBenchEnv(t)
	for _, c := range []string{"abc-001", "abc-002"} {
		for range 3 {
			env.bench(env.alice, benchOpts{challenge: c, model: "solid", patch: []byte(fixPatch)})
		}
	}
	env.bench(env.alice, benchOpts{model: "newcomer", patch: []byte(fixPatch)})
	for _, tc := range []struct{ path, label, want string }{
		{"/", "How scoring works", "<p>Score: the share of runs solved, averaged over the challenges, comes first."},
		{"/bench", "How this board works", "<p>Minimal prompt: the model gets the task and nothing on how to work.</p>"},
		{"/bench?preset=guided", "How this board works", "<p>Guided prompt: the task plus a work plan."},
		{"/c/abc-001", "How this board works", "<p>Fastest ranks by inference time, which depends on the hardware."},
		{"/c/abc-001?sort=compute", "How this board works", "<p>Least compute ranks by "},
		{"/c/abc-001?preset=minimal", "How this board works", "<p>One row per model, ranked by Score"},
		{"/leaderboard", "How scoring works", "So models that solve as much are ordered by how efficient they are."},
		{"/model/solid", "What the columns mean", "<p>Best time: the fastest solved run on a "},
	} {
		page := env.get(tc.path)
		if body := infoTip(page, tc.label); !strings.Contains(body, tc.want) {
			t.Errorf("%s: the %q dialog lacks %q: %q", tc.path, tc.label, tc.want, body)
		}
		for _, long := range []string{"Score is the percentage of runs solved", "The minimal prompt gives the model", "Inference time depends on the hardware", "Benchmark runs with the current minimal prompt"} {
			if strings.Contains(page, long) {
				t.Errorf("%s: still shows the old long note %q", tc.path, long)
			}
		}
	}
	// The challenge board says it once: no intro paragraph above its sort tabs.
	if board := env.get("/c/abc-001"); strings.Count(board, `<dialog class="info-dialog"`) != 1 || strings.Count(board, `data-help="help-board"`) != 1 || strings.Contains(board, `<p class="board-explanation">Benchmark runs`) {
		t.Error("/c/abc-001: one help dialog for the board, no intro paragraph")
	}
	// /bench: the trigger sits beside the title, before the table; the table has no Profile column.
	bench := env.get("/bench")
	tip, table := strings.Index(bench, `data-help="help-board"`), strings.Index(bench, `<table class="fastest-table score-board">`)
	if tip < 0 || table < 0 || tip > table || strings.Index(bench, `aria-label="Preset"`) < tip {
		t.Error("/bench: the help trigger sits beside the title, above the preset tabs and the table")
	}
	head := bench[table:]
	head = head[:strings.Index(head, "</thead>")]
	if strings.Contains(head, "Profile") || strings.Count(head, "</th>") != 8 || strings.Contains(bench, `title="model profile">View</a>`) {
		t.Errorf("/bench: 8 columns, no Profile column: %s", head)
	}
	// The tie order: the higher unrounded Score, then the faster model first, in /about.
	about := env.get("/about")
	for _, want := range []string{"Within a shared place, the higher unrounded Score is listed first. Exactly equal Scores go by the faster model (shorter avg time per challenge), then by how high the model places on the challenges' Fastest boards, then the one whose runs passed more hidden tests, then by name. That order never changes the place.", "With exactly the same Score, the faster model (shorter avg time per challenge) is listed first.</dd>"} {
		if !strings.Contains(about, want) {
			t.Errorf("/about lacks %q", want)
		}
	}
	if strings.Contains(about, `class="info-tip"`) || strings.Contains(about, `class="info-dialog"`) || strings.Contains(about, "listed by the share of hidden tests") {
		t.Error("/about keeps its full text, with the new tie order")
	}
}

// Every "(i) How ... works" explanation is a trigger at the right of its section's title (or
// its tab row), which opens a native <dialog> with the same label as its title, the same
// explanation and a close button; without JS it is a link to the /about section. No page keeps
// an in-place disclosure, and none sits under a table.
func TestHelpTipsInSectionHeadsOpenDialogs(t *testing.T) {
	env := newRoundsEnv(t, "c-001", "c-002")
	both := []string{"c-001", "c-002"}
	env.levelEach("alpha", "", "", 2, 3, both...)
	env.levelEach("alpha", "xhigh", "high", 3, 3, both...)
	env.levelEach("beta", "", "", 3, 3, both...)
	for _, tc := range []struct {
		path, head, id, label, about, want string
	}{
		{"/", `<div class="section-head help-head"><h2 class="section-label table-title">`, "scoring", "How scoring works", "scoring", "<p>Score: the share of runs solved"},
		{"/leaderboard", `<div class="section-head help-head"><h2 class="section-label table-title">`, "scoring", "How scoring works", "scoring", "So models that solve as much are ordered by how efficient they are."},
		{"/bench", `<div class="help-head page-head"><h1>`, "board", "How this board works", "scoring", "<p>Minimal prompt: the model gets the task"},
		{"/bench/custom", `<div class="help-head page-head"><h1>`, "board", "How this board works", "scoring", "<p>Custom prompts: a person wrote each one."},
		{"/c/c-001", `<div class="tabs-head"><nav class="tabs sort-tabs" aria-label="Ranking">`, "board", "How this board works", "glossary", "<p>Fastest ranks by inference time"},
		{"/c/c-001?preset=minimal", `<div class="tabs-head"><nav class="tabs" aria-label="Preset">`, "board", "How this board works", "scoring", "<p>One row per model, ranked by Score"},
		{"/model/alpha", `<section id="effort"><div class="help-head"><h2 class="section-label table-title">Reasoning effort</h2>`, "effort", "How the level is chosen", "effort", "Levels are never pooled.</p><p>The default level stays unless"},
		{"/model/alpha", `<div class="help-head"><h2 class="section-label table-title">Per challenge</h2>`, "columns", "What the columns mean", "glossary", "<p>Best time: the fastest solved run on a "},
	} {
		page := env.get(tc.path)
		name := tc.path + " " + tc.label
		if strings.Contains(page, "<details class=\"info-tip\"") || strings.Contains(page, "<summary>"+tc.label) {
			t.Errorf("%s: an in-place disclosure is left", name)
		}
		h := strings.Index(page, tc.head)
		if h < 0 {
			t.Errorf("%s: no head %q", name, tc.head)
			continue
		}
		// The trigger is the head's last child, before the head closes and before any table.
		head := page[h:]
		head = head[:strings.Index(head, `</a></div>`)+len(`</a></div>`)]
		trigger := helpTip(tc.id, tc.label, tc.about)
		if !strings.HasSuffix(head, trigger+`</div>`) || strings.Contains(head, "<table") {
			t.Errorf("%s: the head lacks the trigger as its last child: %s", name, head)
		}
		if strings.Count(page, `data-help="help-`+tc.id+`"`) != 1 || strings.Count(page, `<dialog class="info-dialog" id="help-`+tc.id+`"`) != 1 {
			t.Errorf("%s: want one trigger and one dialog help-%s", name, tc.id)
		}
		open := `<dialog class="info-dialog" id="help-` + tc.id + `" aria-labelledby="help-` + tc.id + `-title"><div class="info-dialog-box"><div class="info-dialog-head"><h2 id="help-` + tc.id + `-title">` + tc.label + `</h2><button type="button" class="info-dialog-close" data-help-close aria-label="Close">×</button></div><div class="info-body">`
		if d := strings.Index(page, open); d < h {
			t.Errorf("%s: the dialog (titled, with a close button) must follow its trigger", name)
		}
		if body := infoTip(page, tc.label); !strings.Contains(body, tc.want) {
			t.Errorf("%s: the dialog lacks %q: %q", name, tc.want, body)
		}
		// Every trigger on the page has its dialog, and every dialog its trigger, with the same label.
		for _, m := range helpTriggerRe.FindAllStringSubmatch(page, -1) {
			if !strings.Contains(page, `<h2 id="`+m[1]+`-title">`+m[2]+`</h2>`) {
				t.Errorf("%s: trigger %s (%q) has no dialog titled the same", name, m[1], m[2])
			}
		}
		if n, d := len(helpTriggerRe.FindAllString(page, -1)), strings.Count(page, `<dialog class="info-dialog"`); n != d {
			t.Errorf("%s: %d triggers but %d dialogs", name, n, d)
		}
	}
	// "Why no score?" on /leaderboard and /bench: beside "Tested, not ranked" and its count.
	if e := importUnranked(env.db, writeUnranked(t, unrankedTSV), true, new(strings.Builder)); e != nil {
		t.Fatal(e)
	}
	for _, path := range []string{"/leaderboard", "/bench"} {
		page := env.get(path)
		want := `models · not on the board</span>` + helpTip("unranked", "Why no score?", "tested-not-ranked") + `</div><dialog class="info-dialog" id="help-unranked"`
		if !strings.Contains(page, want) || !strings.Contains(infoTip(page, "Why no score?"), "<strong>Retrying</strong>: another try is queued.") {
			t.Errorf("%s: the Tested, not ranked head lacks its help trigger and dialog", path)
		}
		if len(helpTriggerRe.FindAllString(page, -1)) != strings.Count(page, `<dialog class="info-dialog"`) {
			t.Errorf("%s: triggers and dialogs do not pair up", path)
		}
	}
}

// One shared style and script: the trigger keeps the (i) icon and mono label; the dialog has a
// backdrop and a phone layout; theme.js opens it as a modal, closes it on the close button and a
// backdrop click, gives focus back to the trigger, and keeps open dialogs out of Turbo's cache.
func TestHelpDialogStyleAndScript(t *testing.T) {
	rules := cssRules(t)
	for _, r := range []struct {
		media, selector string
		decl            []string
	}{
		{"", ".info-tip", []string{"display:inline-flex", "font:12px/1.2 var(--font-mono)", "cursor:pointer"}},
		{"", ".info-tip", []string{"min-width:32px", "justify-content:center"}},
		{"", ".info-tip::before", []string{`content:"i"`, "border-radius:50%"}},
		{"", ".help-head", []string{"display:flex", "flex-wrap:wrap"}},
		{"", ".help-head>h1,.help-head>h2", []string{"flex:1 1 auto"}},
		{"", ".tabs-head", []string{"display:flex", "flex-wrap:wrap"}},
		{"", ".info-dialog", []string{"padding:0", "background:var(--bg)", "color:var(--text)"}},
		{"", ".info-dialog::backdrop", nil},
		{phoneMedia, ".section-head.help-head", []string{"flex-direction:row"}},
	} {
		if !hasRule(rules, r.media, r.selector, r.decl...) {
			t.Errorf("style lacks %s { %v } (media %q)", r.selector, r.decl, r.media)
		}
	}
	for _, r := range rules {
		if strings.Contains(r.selector, "info-tip>summary") || strings.Contains(r.selector, "details.info-tip") {
			t.Errorf("style keeps the old disclosure rule %s", r.selector)
		}
	}
	js := string(mustAsset(t, "static/theme.js"))
	for _, want := range []string{`closest("a[data-help]")`, "dialog.showModal()", "event.preventDefault()", `closest("[data-help-close]")`, `matches("dialog.info-dialog[open]")`, `document.addEventListener("close"`, "trigger.focus()", `"turbo:before-cache"`, "event.metaKey"} {
		if !strings.Contains(js, want) {
			t.Errorf("theme.js lacks %q", want)
		}
	}
}
