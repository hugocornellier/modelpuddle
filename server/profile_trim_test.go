package main

import (
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The model page trim (Hugo, Dec 13): six overview tiles and no Overview heading, no level
// notes under the Reasoning effort table, no leaderboard section, and a run history shown 25
// runs at a time.

var historyRowRe = regexp.MustCompile(`<tr data-run="([A-Za-z0-9_-]+)">`)

// overviewLabels are the overview's tile labels, in order.
func overviewLabels(t *testing.T, page string) []string {
	t.Helper()
	start := strings.Index(page, `<dl class="summary-grid overview-grid">`)
	if start < 0 {
		t.Fatal("no overview")
	}
	overview := page[start:]
	overview = overview[:strings.Index(overview, "</dl>")]
	var labels []string
	for _, part := range strings.Split(overview, "<dt>")[1:] {
		labels = append(labels, part[:strings.Index(part, "</dt>")])
	}
	return labels
}

func TestProfileOverviewSixTiles(t *testing.T) {
	env := newBenchEnv(t)
	fix, almost := []byte(fixPatch), []byte(almostPatch)
	// qwen3:8b has a verified release date; mixed results would once have given it Strongest
	// and Weakest tiles.
	env.bench(env.alice, benchOpts{challenge: "abc-001", model: "qwen3:8b", patch: fix})
	env.bench(env.alice, benchOpts{challenge: "abc-002", model: "qwen3:8b", patch: almost})
	page := env.get("/model/qwen3:8b")
	if got := strings.Join(overviewLabels(t, page), ","); got != "Leaderboard rank,Solved,Parameters,Size on disk,Context window,Released" {
		t.Errorf("overview tiles: %s", got)
	}
	for _, gone := range []string{`<h2 class="section-label">Overview</h2>`, ">Overview</h2>", "<dt>Family</dt>", "<dt>Strongest</dt>", "<dt>Weakest</dt>"} {
		if strings.Contains(page, gone) {
			t.Errorf("profile still has %q", gone)
		}
	}
	if !strings.Contains(page, `<section class="model-overview" aria-label="Overview"><dl class="summary-grid overview-grid">`) {
		t.Error("the overview section keeps its accessible name")
	}
	// The family is still a tag under the name.
	if !strings.Contains(page, `<div class="model-tags">`) {
		t.Error("the model tags are gone")
	}
	rules := cssRules(t)
	if !hasRule(rules, "", ".model-page .overview-grid dd.big:not(.rank-value)", "font-size:1.25rem") {
		t.Error("the model page's overview values are a couple of px larger")
	}
	if !hasRule(rules, "", ".summary-grid .big", "font-size:1.1rem") {
		t.Error("other summary grids keep their value size")
	}
	if !hasRule(rules, "", ".overview-grid dd.rank-value", "font-size:3.6rem") || !hasRule(rules, "@media(max-width:560px)", ".overview-grid dd.rank-value", "font-size:3rem") {
		t.Error("the rank number keeps its large size")
	}
	// Released is the only tile that can be missing: five tiles leave an odd last tile on a
	// phone, which still spans the row.
	if !hasRule(rules, "@media(max-width:560px)", ".model-page .overview-grid>div:last-child:nth-child(odd)", "grid-column:1/-1") {
		t.Error("the odd last tile spans the row on a phone")
	}
}

func TestProfileHasNoBoardSection(t *testing.T) {
	env := newRoundsEnv(t, "q-001", "q-002", "n-001", "n-002")
	v2Rounds(t, "q-001,q-002", "", "2")
	qualifying := []string{"q-001", "q-002"}
	env.each("alpha", 3, 3, qualifying...)
	env.each("beta", 2, 3, qualifying...)
	env.runs("alpha", "n-001", 3, 3)
	for _, model := range []string{"alpha", "beta"} {
		page := env.get("/model/" + model)
		for _, gone := range []string{`id="overall"`, "(coding general)", "How scoring works", `<p class="board-note">Ranked on`, "No model has finished v2 yet.", "v2 in progress: in the top", `<table class="fastest-table overall-table`} {
			if strings.Contains(page, gone) {
				t.Errorf("/model/%s still has the board's %q", model, gone)
			}
		}
		if !strings.Contains(page, ">Per challenge</h2>") || !strings.Contains(page, ">Run history</h2>") {
			t.Errorf("/model/%s lost its other sections", model)
		}
	}
	for _, path := range []string{"/", "/leaderboard"} {
		if page := env.get(path); !strings.Contains(page, `<section id="overall" class="overall">`) || !strings.Contains(page, "How scoring works") || !strings.Contains(page, "(coding general)</h2>") {
			t.Errorf("%s must keep its board", path)
		}
	}
}

func TestProfileEffortHasNoLevelNotes(t *testing.T) {
	env := newRoundsEnv(t, "c-001", "c-002")
	both := []string{"c-001", "c-002"}
	env.levelEach("alpha", "", "", 2, 3, both...)
	env.levelEach("alpha", "xhigh", "high", 3, 3, both...)
	page := env.get("/model/alpha")
	start := strings.Index(page, `<section id="effort">`)
	if start < 0 {
		t.Fatal("no Reasoning effort section")
	}
	section := page[start : start+strings.Index(page[start:], "</section>")]
	for _, gone := range []string{"<ul", "<li>", "effort-uses", "Qualifying boards show", "v2 boards show", "no other complete level beats", "beats the default level's"} {
		if strings.Contains(section, gone) {
			t.Errorf("the effort section still has the level notes: %q", gone)
		}
	}
	for _, want := range []string{`<table class="fastest-table model-effort">`, "xhigh<small>on the boards</small>", `<h2 id="help-effort-title">How the level is chosen</h2>`} {
		if !strings.Contains(section, want) {
			t.Errorf("the effort section lacks %q", want)
		}
	}
}

// status fetches path and returns its status code and body.
func status(t *testing.T, env *benchEnv, path string) (int, string) {
	t.Helper()
	res, e := http.Get(env.srv.URL + path)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// historyRuns are the run IDs of the run history's rows on a page or fragment.
func historyRuns(page string) []string {
	var ids []string
	for _, m := range historyRowRe.FindAllStringSubmatch(page, -1) {
		ids = append(ids, m[1])
	}
	return ids
}

func TestProfileRunHistoryPages(t *testing.T) {
	env := newBenchEnv(t)
	fix, almost := []byte(fixPatch), []byte(almostPatch)
	var want []string // the history's order: by challenge, newest first within one
	var one, two []string
	for range 30 {
		one = append(one, env.bench(env.alice, benchOpts{challenge: "abc-001", model: "pager", patch: fix}))
	}
	for range 25 {
		two = append(two, env.bench(env.alice, benchOpts{challenge: "abc-002", model: "pager", patch: almost}))
	}
	env.bench(env.alice, benchOpts{challenge: "abc-001", model: "other", patch: fix})
	slices.Reverse(one)
	slices.Reverse(two)
	want = append(one, two...)

	page := env.get("/model/pager")
	first := historyRuns(page)
	if len(first) != 25 || !slices.Equal(first, want[:25]) {
		t.Fatalf("first page: %d runs, want the first 25 in order", len(first))
	}
	if !strings.Contains(page, `<section id="runs">`) || !strings.Contains(page, `<tbody data-history-rows>`) {
		t.Error("the run history needs its anchor and row container")
	}
	more := `<p class="history-more" data-history-more><a class="button load-more" href="/model/pager?offset=25#runs" data-fragment="/model/pager?offset=25&amp;part=runs">Load more</a><span class="muted">30 more runs</span></p>`
	if !strings.Contains(page, more) || strings.Contains(page, "most recent runs") {
		t.Errorf("first page: the Load more line is missing or wrong")
	}

	code, frag := status(t, env, "/model/pager?offset=25&part=runs")
	if code != 200 || strings.Contains(frag, "<html") || strings.Contains(frag, "<h1>") || !strings.HasPrefix(frag, "<table><tbody>") {
		t.Fatalf("fragment: %d, want a bare table of rows: %.200s", code, frag)
	}
	second := historyRuns(frag)
	if !slices.Equal(second, want[25:50]) || !strings.Contains(frag, `href="/model/pager?offset=50#runs" data-fragment="/model/pager?offset=50&amp;part=runs">Load more</a><span class="muted">5 more runs</span>`) {
		t.Errorf("second page: %d runs, or a wrong Load more", len(second))
	}
	_, last := status(t, env, "/model/pager?offset=50&part=runs")
	if got := historyRuns(last); !slices.Equal(got, want[50:]) || strings.Contains(last, "data-history-more") || strings.Contains(last, "Load more") {
		t.Errorf("last page: %d runs, and it must have no Load more", len(got))
	}
	for _, offset := range []string{"55", "56", "1000"} {
		code, past := status(t, env, "/model/pager?offset="+offset+"&part=runs")
		if code != 200 || len(historyRuns(past)) != 0 || strings.Contains(past, "Load more") {
			t.Errorf("offset %s past the end: %d, %q", offset, code, past)
		}
	}
	// Without JavaScript, the link is the profile from that run on.
	paged := env.get("/model/pager?offset=25")
	if got := historyRuns(paged); !slices.Equal(got, want[25:50]) || !strings.Contains(paged, `<p class="board-note">Runs 26 to 50 of 55. <a href="/model/pager#runs">From the first run</a></p>`) || !strings.Contains(paged, `href="/model/pager?offset=50#runs"`) {
		t.Error("the no-JavaScript page from offset 25")
	}
	if past := env.get("/model/pager?offset=1000"); len(historyRuns(past)) != 0 || !strings.Contains(past, "No runs after run 1000: the model has 55.") || strings.Contains(past, `class="history-more"`) {
		t.Error("a page past the end says so and has no Load more")
	}
	for _, bad := range []string{"-5", "abc", "1e3", ""} {
		if got := historyRuns(env.get("/model/pager?offset=" + bad)); !slices.Equal(got, want[:25]) {
			t.Errorf("offset %q is the first page", bad)
		}
	}
	// A model with fewer runs than a page has no Load more at all.
	if small := env.get("/model/other"); len(historyRuns(small)) != 1 || strings.Contains(small, `class="history-more"`) {
		t.Error("one run, no Load more")
	}
	if code, _ := status(t, env, "/model/nope:1b?offset=25&part=runs"); code != 404 {
		t.Errorf("fragment for an unknown model: %d", code)
	}
	// The script appends the fragment's rows and loads the next page near the end.
	js := string(themeBytes)
	for _, want := range []string{"[data-history-more] a[data-fragment]", "IntersectionObserver", "[data-history-rows]", `tr[data-run="`} {
		if !strings.Contains(js, want) {
			t.Errorf("theme.js lacks %q", want)
		}
	}
}
