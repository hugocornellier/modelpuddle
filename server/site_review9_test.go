package main

import (
	"context"
	"io"
	"math"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Every challenge ID is one nowrap unit, on the profile tables and picks, the home list, run
// pages and player pages, so "decompile-001" never breaks mid-word.
func TestChallengeIDsNeverBreak(t *testing.T) {
	if !strings.Contains(string(mustAsset(t, "static/style.css")), ".cid{white-space:nowrap;overflow-wrap:normal;word-break:normal}") {
		t.Fatal("no nowrap rule for challenge IDs")
	}
	env := newBenchEnv(t)
	run := env.bench(env.alice, benchOpts{challenge: "abc-001", model: "m", patch: []byte(fixPatch)})
	env.bench(env.alice, benchOpts{challenge: "abc-002", model: "m", patch: []byte(almostPatch)})
	runPage := env.get("/r/" + run)
	player := regexp.MustCompile(`by <a href="(/u/[^"]+)"`).FindStringSubmatch(runPage)
	if player == nil {
		t.Fatal("run page names no player")
	}
	for path, want := range map[string][]string{
		"/model/m": {
			`<td><a class="mono cid" href="/c/abc-001">abc-001</a><small>`,
			`<td><a class="mono cid" href="/c/abc-002">abc-002</a></td>`,
		},
		"/":          {`<td class="mono"><a class="cid" href="/c/abc-001">abc-001</a></td>`},
		"/r/" + run:  {` on <a class="cid" href="/c/abc-001">abc-001</a>:`},
		player[1]:    {`<td><a class="cid" href="/c/abc-001">abc-001</a><small>Fix it abc-001</small></td>`},
		"/c/abc-001": {`<p class="eyebrow"><span class="cid">abc-001</span></p>`},
	} {
		page := env.get(path)
		for _, w := range want {
			if !strings.Contains(page, w) {
				t.Errorf("%s lacks %q", path, w)
			}
		}
	}
}

// The preset tabs stay on one row and scroll sideways when they do not fit; the custom list
// does not repeat the tab name as a heading or the "own board" sentence of the intro.
func TestBenchTabsOneRowAndCustomListOnce(t *testing.T) {
	css := string(mustAsset(t, "static/style.css"))
	for _, want := range []string{
		".tabs{display:flex;gap:24px;flex-wrap:nowrap;overflow-x:auto;overflow-y:hidden;scrollbar-width:none;",
		".tabs a{display:inline-block;flex:none;white-space:nowrap;",
		".tabs{gap:12px}.tabs a{font-size:13px;padding:0 2px 10px}}",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("css lacks %q", want)
		}
	}
	env := newBenchEnv(t)
	for _, path := range []string{"/bench/custom", "/bench?preset=custom"} {
		page := env.get(path)
		if strings.Contains(page, `<h2 class="section-label">Custom prompts</h2>`) {
			t.Errorf("%s repeats the Custom prompts heading", path)
		}
		if n := strings.Count(page, "never mixed"); n != 1 {
			t.Errorf("%s says never mixed %d times, want once", path, n)
		}
		if !strings.Contains(page, `<p class="muted">No custom prompts yet.</p>`) {
			t.Errorf("%s lacks the short empty state", path)
		}
	}
}

// No challenge shows a harness line (the facts are the same on every challenge), and /about
// defines the harness and the two run-page terms visitors asked about.
func TestHarnessLineAndGlossary(t *testing.T) {
	env := newBenchEnv(t)
	for _, version := range []string{"TBD", "0.1.3-dev", ""} {
		if _, e := env.db.Exec("UPDATE challenges SET harness_version=? WHERE id='abc-001'", version); e != nil {
			t.Fatal(e)
		}
		for _, id := range []string{"abc-001", "abc-002"} {
			if page := env.get("/c/" + id); strings.Contains(page, "harness</dt>") || strings.Contains(page, ">Harness<") {
				t.Errorf("%s (abc-001 harness %q) shows a harness line", id, version)
			}
		}
	}
	about := env.get("/about")
	for _, want := range []string{
		`<div id="harness"><dt>Harness</dt><dd>The part of the puddle CLI that runs a model on a challenge`,
		`<div id="could-not-run"><dt>Tests could not run</dt><dd>The patch broke the build or the test setup, so the tests never started.`,
		`<div id="dev-build"><dt>Unreleased build</dt><dd>The run was made with a puddle CLI built from source rather than a numbered release`,
	} {
		if !strings.Contains(about, want) {
			t.Errorf("about lacks %q", want)
		}
	}
}

// A run whose patch broke grading reads "Tests could not run" with a tooltip and a link to
// the glossary on the model profile and the player page; the run page names the exact error.
func TestCouldNotRunExplained(t *testing.T) {
	env := newBenchEnv(t)
	pass := env.g.grade
	env.g.grade = func(context.Context, string, string, []byte) (gradingResult, error) {
		return gradingResult{}, gradeError{"grading_failed", io.EOF}
	}
	run := env.bench(env.alice, benchOpts{model: "m", patch: []byte(almostPatch)})
	env.g.grade = pass
	link := `<a class="result-help" href="/about#could-not-run" title="the test container exited with an error">Tests could not run</a>`
	brokeTests := `<small title="It stopped on its own, but its patch broke the tests, so they could not run.">Wrong fix</small>`
	if page := env.get("/model/m"); !strings.Contains(page, `<td class="bad">`+link+brokeTests+`</td>`) {
		t.Error("model profile history does not explain Tests could not run")
	}
	runPage := env.get("/r/" + run)
	if !strings.Contains(runPage, "Tests could not run<small>"+patchGradeErrorText["grading_failed"]+"</small>") {
		t.Error("run page verdict does not explain Tests could not run with its error")
	}
	player := regexp.MustCompile(`by <a href="(/u/[^"]+)"`).FindStringSubmatch(runPage)
	if player == nil {
		t.Fatal("run page names no player")
	}
	if page := env.get(player[1]); !strings.Contains(page, `<td class="result-cell">`+link+brokeTests+"<small>"+patchGradeErrorText["grading_failed"]+"</small></td>") {
		t.Error("player page does not explain Tests could not run")
	}
	if !strings.Contains(string(mustAsset(t, "static/style.css")), ".result-help{color:inherit;text-decoration:underline dotted;") {
		t.Error("the explained result is not styled as a hint")
	}
}

// The 14 ring colours are clearly apart: every pair is at least 30 apart in CIELAB, where an
// old palette had pairs (two yellows, two purples, two greens) under 16. A family of up to 14 models
// never repeats a colour.
func TestModelPaletteDistinct(t *testing.T) {
	if modelColourCount < 12 {
		t.Fatalf("the palette has %d colours, under 12", modelColourCount)
	}
	css := string(mustAsset(t, "static/style.css"))
	var labs [][3]float64
	for i := 0; i < modelColourCount; i++ {
		m := regexp.MustCompile(`--mc` + strconv.Itoa(i) + `:#([0-9a-f]{6})[;}]`).FindStringSubmatch(css)
		if m == nil {
			t.Fatalf("no colour for c%d", i)
		}
		labs = append(labs, hexLab(m[1]))
	}
	for i := range labs {
		for j := i + 1; j < len(labs); j++ {
			d := math.Sqrt(sq(labs[i][0]-labs[j][0]) + sq(labs[i][1]-labs[j][1]) + sq(labs[i][2]-labs[j][2]))
			if d < 30 {
				t.Errorf("c%d and c%d are only %.1f apart", i, j, d)
			}
		}
	}
}

func sq(x float64) float64 { return x * x }

// hexLab converts an sRGB hex colour to CIELAB (D65).
func hexLab(h string) [3]float64 {
	var c [3]float64
	for i := range c {
		v, _ := strconv.ParseUint(h[2*i:2*i+2], 16, 8)
		x := float64(v) / 255
		if x <= 0.04045 {
			c[i] = x / 12.92
		} else {
			c[i] = math.Pow((x+0.055)/1.055, 2.4)
		}
	}
	f := func(t float64) float64 {
		if t > 0.008856 {
			return math.Cbrt(t)
		}
		return 7.787*t + 16.0/116
	}
	x := f((0.4124*c[0] + 0.3576*c[1] + 0.1805*c[2]) / 0.95047)
	y := f(0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2])
	z := f((0.0193*c[0] + 0.1192*c[1] + 0.9505*c[2]) / 1.08883)
	return [3]float64{116*y - 16, 500 * (x - y), 200 * (y - z)}
}

// The /bench info toggle stays short (the prompt, the rules, the score, the place rule, what is
// not scored, uploads and the scoring link), and the table keeps only the shared machine line.
func TestBenchSmallPrintShort(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch)})
	page := env.get("/bench")
	if !strings.Contains(page, `</table></div><p class="board-explanation board-common">All runs on Apple M4 Max.</p>`) {
		t.Error("the table must name the shared hardware once, under it")
	}
	info := infoTip(page, "How this board works")
	words := len(strings.Fields(regexp.MustCompile(`<[^>]+>`).ReplaceAllString(info, "")))
	if words > 120 || !strings.Contains(info, `<a href="/about#scoring" target="_top">How scoring works</a>`) || !strings.Contains(info, `href="/about#quiet"`) {
		t.Errorf("the info toggle is %d words (want at most 120) or lacks its links: %s", words, info)
	}
}

// Thinking text renders as the same safe Markdown as the answer: fences become code blocks,
// backticks code spans, and HTML stays escaped.
func TestThinkingRendersMarkdown(t *testing.T) {
	env := newBenchEnv(t)
	reply := map[string]any{"event": "llm.response", "text": "Done.", "thinking": "Check `add` first.\n\n```go\nreturn a + b\n```\n\n<b>raw</b>", "prompt_eval_count": 0, "eval_count": 0, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0}
	page := env.get("/r/" + env.bench(env.alice, benchOpts{patch: []byte(fixPatch), think: true, late: []map[string]any{reply}}))
	i := strings.Index(page, `<details><summary>Thinking</summary><div class="model-text thinking-text">`)
	if i < 0 {
		t.Fatal("thinking is not rendered as model text")
	}
	block := page[i:]
	block = block[:strings.Index(block, "</details>")]
	if strings.Contains(block, "```") || strings.Contains(block, "`add`") || strings.Contains(block, "<b>") {
		t.Errorf("thinking shows raw Markdown or HTML: %s", block)
	}
	if !strings.Contains(block, "<code>add</code>") || !strings.Contains(block, "<pre><code>return a + b") || !strings.Contains(block, "&lt;b&gt;raw&lt;/b&gt;") {
		t.Errorf("thinking Markdown not rendered: %s", block)
	}
}

// In a real browser, after theme.js and Turbo have run, the header still marks the section the
// server chose (the script used to clear it on run, profile and player pages), and scrolling
// tables are marked: faded while columns are hidden on a phone, hint dropped where they fit.
func TestBrowserKeepsNavMarksAndMarksTables(t *testing.T) {
	chrome := chromePath(t)
	env := newBenchEnv(t)
	run := env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch)})
	player := regexp.MustCompile(`by <a href="(/u/[^"]+)"`).FindStringSubmatch(env.get("/r/" + run))
	if player == nil {
		t.Fatal("run page names no player")
	}
	marked := regexp.MustCompile(`<nav aria-label="Primary">.*?</nav>`)
	current := regexp.MustCompile(`aria-current="page">([^<]*)</a>`)
	for _, width := range []int{390, 1400} {
		for path, want := range map[string]string{
			"/":           "Home",
			"/challenges": "Challenges",
			"/r/" + run:   "Challenges",
			player[1]:     "",
			"/model/m":    "Leaderboard",
			"/bench":      "Leaderboard",
			"/about":      "About",
		} {
			dom := browserDOM(t, chrome, env.srv.URL+path, width)
			if !strings.Contains(dom, `class="theme-toggle" type="button" aria-label="Switch to`) {
				t.Fatalf("%s at %d: theme.js did not run", path, width)
			}
			var got []string
			for _, m := range current.FindAllStringSubmatch(marked.FindString(dom), -1) {
				got = append(got, m[1])
			}
			if (want == "" && len(got) != 0) || (want != "" && (len(got) != 1 || got[0] != want)) {
				t.Errorf("%s at %d: nav marks %v after scripts, want [%s]", path, width, got, want)
			}
		}
		dom := browserDOM(t, chrome, env.srv.URL+"/bench", width)
		want := map[int]string{390: `class="table-scroll more"`, 1400: `class="table-scroll fits"`}[width]
		if !strings.Contains(dom, want) {
			t.Errorf("/bench at %d: the table is not marked %s", width, want)
		}
	}
}

// chromePath finds Chrome for the browser checks; they skip on a machine without it.
func chromePath(t *testing.T) string {
	for _, p := range []string{os.Getenv("CHROME"), "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "google-chrome", "chromium"} {
		if p == "" {
			continue
		}
		if path, e := exec.LookPath(p); e == nil {
			return path
		}
	}
	t.Skip("no Chrome for the browser check")
	return ""
}

// browserDOM loads url in headless Chrome at the given width and returns the DOM once the
// page's scripts have run. Chrome's profile and temp files go in a short directory under /tmp:
// its sockets live there, and a socket path over the Unix limit (104 bytes on macOS) breaks
// Chrome when TMPDIR is long.
func browserDOM(t *testing.T, chrome, url string, width int) string {
	t.Helper()
	dir, e := os.MkdirTemp("/tmp", "mpb")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, chrome, "--headless=new", "--disable-gpu", "--no-first-run", "--no-default-browser-check", "--hide-scrollbars", "--user-data-dir="+dir+"/u", "--crash-dumps-dir="+dir, "--window-size="+strconv.Itoa(width)+",900", "--virtual-time-budget=3000", "--dump-dom", url)
	cmd.Env = append(os.Environ(), "TMPDIR="+dir)
	log, e := os.Create(dir + "/chrome.log") // a file, not a pipe a Chrome helper could hold open
	if e != nil {
		t.Fatal(e)
	}
	defer log.Close()
	cmd.Stderr = log
	out, e := cmd.Output()
	if e != nil {
		text, _ := os.ReadFile(dir + "/chrome.log")
		t.Fatalf("chrome %s: %v: %s", url, e, text)
	}
	return string(out)
}

// Every page names its current sections on <body data-nav> for theme.js, carries a Turbo-tracked
// asset version that changes with the inline CSS or script, and theme.js marks the page as soon
// as it is parsed rather than waiting for the deferred Turbo download.
func TestAssetVersionAndBodyNav(t *testing.T) {
	env := newBenchEnv(t)
	run := env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch)})
	runPage := env.get("/r/" + run)
	player := regexp.MustCompile(`by <a href="(/u/[^"]+)"`).FindStringSubmatch(runPage)
	if player == nil {
		t.Fatal("run page names no player")
	}
	for path, want := range map[string]string{
		"/":           "home",
		"/challenges": "challenges",
		"/c/abc-001":  "challenges",
		"/r/" + run:   "challenges",
		player[1]:     "profile",
		"/bench":      "bench",
		"/model/m":    "bench",
		"/about":      "about",
		"/privacy":    "",
	} {
		page := env.get(path)
		if !strings.Contains(page, `</head><body data-nav="`+want+`">`) {
			t.Errorf("%s: body lacks data-nav=%q", path, want)
		}
		if !strings.Contains(page, `<meta name="asset-version" content="`+assetVersion+`" data-turbo-track="reload">`) {
			t.Errorf("%s: no tracked asset version", path)
		}
	}
	if len(assetVersion) != 12 || assetDigest(styleBytes, themeBytes) != assetVersion || assetDigest(append([]byte("x"), styleBytes...), themeBytes) == assetVersion || assetDigest(styleBytes, append([]byte("x"), themeBytes...)) == assetVersion {
		t.Error("the asset version must follow both the CSS and the script")
	}
	js := string(mustAsset(t, "static/theme.js"))
	if !strings.Contains(js, `if (document.readyState === "interactive") updateShell();`) || strings.Contains(js, `addEventListener("DOMContentLoaded"`) {
		t.Error("theme.js must mark the page once it is parsed, not after the deferred scripts")
	}
}
