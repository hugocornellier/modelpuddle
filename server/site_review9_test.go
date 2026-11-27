package main

import (
	"context"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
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
			`<dt>Weakest</dt><dd class="big"><a class="cid" href="/c/abc-002">abc-002</a>`,
			`<td><a class="mono cid" href="/c/abc-002">abc-002</a></td>`,
		},
		"/":          {`<td class="mono"><a class="cid" href="/c/abc-001">abc-001</a></td>`},
		"/r/" + run:  {` on <a class="cid" href="/c/abc-001">abc-001</a>:`},
		player[1]:    {`<td><a class="cid" href="/c/abc-001">abc-001</a></td>`},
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
		`<div id="dev-build"><dt>Unreleased CLI build</dt><dd>The run was made with a puddle CLI built from source rather than a numbered release`,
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
	link := `<a class="result-help" href="/about#could-not-run" title="the patch broke the build or the test setup">Tests could not run</a>`
	if page := env.get("/model/m"); !strings.Contains(page, `<td class="bad">`+link+`</td>`) {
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
	if page := env.get(player[1]); !strings.Contains(page, "<td>"+link+"<small>The patch broke the build or the test setup.</small></td>") {
		t.Error("player page does not explain Tests could not run")
	}
	if !strings.Contains(string(mustAsset(t, "static/style.css")), ".result-help{color:inherit;text-decoration:underline dotted;") {
		t.Error("the explained result is not styled as a hint")
	}
}

// The 12 model colours are clearly apart: every pair is at least 30 apart in CIELAB, where the
// old palette had pairs (two yellows, two purples, two greens) under 16.
func TestModelPaletteDistinct(t *testing.T) {
	css := string(mustAsset(t, "static/style.css"))
	var labs [][3]float64
	for i := 0; i < modelColorCount; i++ {
		m := regexp.MustCompile(`\.model-dot\.c` + strconv.Itoa(i) + `\{background:#([0-9a-f]{6})\}`).FindStringSubmatch(css)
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

// The small print under the /bench table is one short sentence and the scoring link.
func TestBenchSmallPrintShort(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch)})
	page := env.get("/bench")
	m := regexp.MustCompile(`</table></div><p class="board-explanation">(.*?)</p>`).FindStringSubmatch(page)
	if m == nil {
		t.Fatal("no small print under the bench table")
	}
	words := len(strings.Fields(regexp.MustCompile(`<[^>]+>`).ReplaceAllString(m[1], "")))
	if words > 30 || !strings.Contains(m[1], `<a href="/about#scoring" target="_top">How scoring works</a>`) || !strings.Contains(m[1], `href="/about#quiet"`) {
		t.Errorf("small print is %d words (want at most 30) or lacks its links: %s", words, m[1])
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
