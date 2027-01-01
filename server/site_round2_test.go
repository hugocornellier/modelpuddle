package main

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// cssRuleBody is the body of the style.css rule with exactly this selector inside media ("" for
// none); it fails the test without one.
func cssRuleBody(t *testing.T, media, selector string) string {
	t.Helper()
	for _, r := range cssRules(t) {
		if r.media == media && r.selector == selector {
			return r.body
		}
	}
	t.Fatalf("style.css has no rule %s{} in %q", selector, media)
	return ""
}

const phone = "@media(max-width:560px)"

// A challenge board makes every span of its model cells an inline block (the board keeps names
// on one line). An inline block that does not fit is dropped whole for the ellipsis, so on a
// phone a long name showed as only "…": there the name is plain inline text, cut where it ends.
func TestPhoneChallengeBoardCutsLongModelNames(t *testing.T) {
	if body := cssRuleBody(t, "", ".challenge-layout .model-name span"); !strings.Contains(body, "display:inline-block") {
		t.Fatalf("the challenge board rule this one answers changed: %s", body)
	}
	if body := cssRuleBody(t, phone, ".table-scroll td.model-name .model-link span"); body != "display:inline" {
		t.Errorf("a long model name must be inline text on a phone: %s", body)
	}
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "a-model-with-a-very-long-name:30b", patch: []byte(fixPatch)})
	if table := boardTable(t, env.get("/c/abc-001")); !strings.Contains(table, `<a class="model-link" href="/model/a-model-with-a-very-long-name:30b"><span>a-model-with-a-very-long-name:30b</span></a></span>`) {
		t.Errorf("the rule's selector no longer matches the board's markup: %s", table)
	}
}

// Tables on the site collapse their borders, and a table with collapsed borders has no padding:
// the thinking tag must not be laid out as one on phones. The tag on model pages keeps its own
// size, which centres its text.
func TestPhoneThinkingTagKeepsItsPadding(t *testing.T) {
	body := cssRuleBody(t, phone, ".table-scroll .model-name .tag.thinking")
	if strings.Contains(body, "table") || strings.Contains(body, "padding") || !strings.Contains(body, "display:block") || !strings.Contains(body, "width:fit-content") {
		t.Errorf("phone thinking tag: %s", body)
	}
	if body = cssRuleBody(t, "", ".tag.thinking"); !strings.Contains(body, "padding:2px 5px") {
		t.Errorf("thinking tag: %s", body)
	}
	if body = cssRuleBody(t, "", ".model-tags .tag.thinking"); body != "margin-left:0;padding:4px 8px;font-size:.7rem" {
		t.Errorf("model page thinking tag: %s", body)
	}
}

// Beside the board, a challenge's title has a narrow column (255px at 1101px wide, 341px from
// 1440px): its size must leave room for the longest word of a title, SimulationCraft, which is
// about 8 times the font size wide.
func TestChallengeTitleFitsItsColumn(t *testing.T) {
	if body := cssRuleBody(t, "@media(min-width:1101px)", ".challenge-intro h1"); body != "font-size:clamp(1.75rem,2.7vw,2.4rem)" {
		t.Errorf("challenge title size: %s", body)
	}
	for _, x := range []struct{ window, column float64 }{{1101, 255}, {1280, 299}, {1440, 341}, {1920, 341}} {
		if size := min(max(28, .027*x.window), 38.4); 8*size > x.column {
			t.Errorf("at %.0fpx a 15-letter word is about %.0fpx wide in a %.0fpx column", x.window, 8*size, x.column)
		}
	}
}

// recordNote is the sentence a challenge page shows in place of an empty record history.
func recordNote(t *testing.T, page string) string {
	t.Helper()
	_, history, ok := strings.Cut(page, `<div class="record-history">`)
	if !ok {
		t.Fatal("no record history")
	}
	history, _, _ = strings.Cut(history, "</div></section>")
	note, ok := strings.CutPrefix(history, `<p class="muted">`)
	if !ok {
		return ""
	}
	return strings.TrimSuffix(note, "</p>")
}

// An empty record history says why: Fastest keeps records of quiet runs only and Least compute
// of models with a known active parameter count, so a pass they list as not ranked is no record,
// but it is a pass.
func TestEmptyRecordHistoryIsTrueWithUnrankedPasses(t *testing.T) {
	env := newBenchEnv(t)
	want := func(path, note string) {
		t.Helper()
		if got := recordNote(t, env.get(path)); got != note {
			t.Errorf("%s: record history says %q, want %q", path, got, note)
		}
	}
	for _, sort := range []string{"time", "compute", "tokens"} {
		want("/c/abc-001?sort="+sort, "No passing runs yet.")
	}
	env.bench(env.alice, benchOpts{model: "no-such-model:1b", patch: []byte(almostPatch), endFields: quietMachine(true)})
	want("/c/abc-001", "No passing runs yet.")
	env.bench(env.alice, benchOpts{model: "no-such-model:1b", patch: []byte(fixPatch), endFields: quietMachine(false)})
	want("/c/abc-001", "No passing run on a quiet machine yet.")
	want("/c/abc-001?sort=compute", "No passing run with a known active parameter count yet.")
	want("/c/abc-001?sort=tokens", "")
	want("/c/abc-001?sort=time&size=4", "No passing runs yet.")
	env.bench(env.alice, benchOpts{model: "no-such-model:1b", patch: []byte(fixPatch), endFields: quietMachine(true)})
	want("/c/abc-001", "")
}

// attemptedLines is each row of a challenge page's "Attempted, not solved" section as "model |
// best run's tests | attempts | run", and nil when the page has no such section.
func attemptedLines(t *testing.T, page string) []string {
	t.Helper()
	_, section, ok := strings.Cut(page, `<section class="attempted">`)
	if !ok {
		if strings.Contains(page, "Attempted, not solved") {
			t.Fatal("the title is there without its section")
		}
		return nil
	}
	section, _, _ = strings.Cut(section, "</section>")
	var out []string
	for _, row := range strings.Split(section, "<li>")[1:] {
		m := attemptedRe.FindStringSubmatch(row)
		if m == nil {
			t.Fatalf("unexpected row: %s", row)
		}
		out = append(out, strings.Join(m[1:], " | "))
	}
	return out
}

var attemptedRe = regexp.MustCompile(`<a class="model-link" href="/model/([^"]+)"><span>.*<div class="attempted-tests">best run: ([^<]+)</div><div class="attempted-runs muted">([^<]+)</div><a class="attempted-run" href="/r/([^"]+)">View</a>`)

// A challenge page lists, under its board, each model with runs there and no solve: its best run
// by hidden tests, how many runs it had, and a link to that run. The section follows the board's
// scope and size filter, not its ranking, and is left out when it has no rows.
func TestAttemptedNotSolved(t *testing.T) {
	env := newBenchEnv(t)
	fix, almost := []byte(fixPatch), []byte(almostPatch)
	check := func(path string, want ...string) {
		t.Helper()
		if got := attemptedLines(t, env.get(path)); strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("%s:\n%s\nwant:\n%s", path, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	check("/c/abc-001")

	// Solved once, on a quiet machine or a busy one: not in the section, whatever else it did.
	env.bench(env.alice, benchOpts{model: "solver", patch: almost})
	env.bench(env.alice, benchOpts{model: "solver", patch: fix, endFields: quietMachine(true)})
	env.bench(env.alice, benchOpts{model: "busy-solver", patch: almost})
	env.bench(env.alice, benchOpts{model: "busy-solver", patch: fix, endFields: quietMachine(false)})
	check("/c/abc-001")

	low := env.bench(env.alice, benchOpts{model: "close", patch: almost})
	best := env.bench(env.alice, benchOpts{model: "close", patch: almost})
	none := env.bench(env.alice, benchOpts{model: "close", patch: almost})
	env.hidden(low, 2, 6)
	env.hidden(none, nil, nil)
	far := env.bench(env.alice, benchOpts{model: "far", patch: almost})
	env.hidden(far, 0, 6)
	broken := env.bench(env.alice, benchOpts{model: "broken", patch: almost})
	env.hidden(broken, nil, nil)
	empty := env.bench(env.alice, benchOpts{model: "empty", patch: almost})
	env.hidden(empty, 0, 0)
	// Another challenge's runs do not count here.
	env.bench(env.alice, benchOpts{challenge: "abc-002", model: "far", patch: almost})
	other := env.bench(env.alice, benchOpts{challenge: "abc-002", model: "elsewhere", patch: almost})

	rows := []string{
		"close | 5 of 6 hidden tests | 3 attempts | " + best,
		"far | 0 of 6 hidden tests | 1 attempt | " + far,
		"broken | no test result | 1 attempt | " + broken,
		"empty | no test result | 1 attempt | " + empty,
	}
	for _, path := range []string{"/c/abc-001", "/c/abc-001?sort=compute", "/c/abc-001?sort=tokens"} {
		check(path, rows...)
	}
	if got := attemptedLines(t, env.get("/c/abc-002")); len(got) != 2 || !strings.HasSuffix(got[0], " | 1 attempt | "+other) {
		t.Errorf("/c/abc-002: %v", got)
	}

	// The size filter keeps runs of models up to the size, as in the board; a model of unknown
	// size is only under Any size.
	for model, size := range map[string]int64{"close": 30e9, "far": 3e9} {
		if _, e := env.db.Exec("UPDATE runs SET model_bytes=? WHERE model_name=?", size, model); e != nil {
			t.Fatal(e)
		}
	}
	check("/c/abc-001?size=4", rows[1])
	check("/c/abc-001?size=32", rows[0], rows[1])

	// Runs the board does not count (here: another prompt) are not attempts.
	if _, e := env.db.Exec("UPDATE runs SET preset_sha256='0' WHERE model_name IN ('close','broken','empty') OR id=?", far); e != nil {
		t.Fatal(e)
	}
	check("/c/abc-001")
}

// Turbo writes its progress bar's CSS into the page as a <style> element, which the CSP refuses
// unless it names the CSS's hash. The hash is worked out here from the Turbo file the site
// serves: the ProgressBar.defaultCSS template with its two durations filled in and its indent
// taken off, as Turbo's unindent does.
func TestCSPAllowsTurboProgressBar(t *testing.T) {
	js := string(mustAsset(t, "static/turbo-8.0.23.js"))
	_, css, ok := strings.Cut(js, "static get defaultCSS() {\n      return unindent`\n")
	if !ok || strings.Count(js, "static animationDuration = 300 /*ms*/") != 1 {
		t.Fatal("the progress bar's CSS is not where it was in the Turbo file")
	}
	css, _, _ = strings.Cut(css, "`")
	css = strings.NewReplacer("${ProgressBar.animationDuration}", "300", "${ProgressBar.animationDuration / 2}", "150").Replace(css)
	lines := strings.Split(css, "\n")
	indent := len(lines[0]) - len(strings.TrimLeft(lines[0], " "))
	for i, line := range lines {
		lines[i] = line[min(indent, len(line)):]
	}
	css = strings.Join(lines, "\n")
	if strings.Contains(css, "${") || !strings.HasPrefix(css, ".turbo-progress-bar {\n  position: fixed;") || !strings.HasSuffix(css, "}\n") {
		t.Fatalf("progress bar CSS: %q", css)
	}
	if got := styleDigest([]byte(css)); got != turboStyleHash {
		t.Fatalf("turboStyleHash is %s, but Turbo's CSS hashes to %s", turboStyleHash, got)
	}
	env := newBenchEnv(t)
	res, e := http.Get(env.srv.URL + "/")
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "; style-src 'self' 'sha256-"+styleHash+"' 'sha256-"+turboStyleHash+"'; ") {
		t.Errorf("CSP: %s", csp)
	}
}
