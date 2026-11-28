package main

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"regexp"
	"strings"
	"testing"
)

// cssRules splits the stylesheet into its rules, each with the media query it sits in ("" at
// the top level), so a test can check what a selector's declarations are wherever they are.
type cssRule struct{ media, selector, body string }

func cssRules(t *testing.T) []cssRule {
	t.Helper()
	css := string(mustAsset(t, "static/style.css"))
	var rules []cssRule
	media := ""
	depth := 0
	for i := 0; i < len(css); {
		open := strings.IndexByte(css[i:], '{')
		shut := strings.IndexByte(css[i:], '}')
		if open < 0 && shut < 0 {
			break
		}
		if open < 0 || (shut >= 0 && shut < open) {
			depth--
			if depth == 0 {
				media = ""
			}
			i += shut + 1
			continue
		}
		head := strings.TrimSpace(css[i : i+open])
		if strings.HasPrefix(head, "@media") {
			media, depth = head, depth+1
			i += open + 1
			continue
		}
		end := strings.IndexByte(css[i+open:], '}')
		rules = append(rules, cssRule{media, head, css[i+open+1 : i+open+end]})
		i += open + end + 1
	}
	return rules
}

// hasRule is whether the stylesheet has a rule for selector inside media with every one of
// the declarations.
func hasRule(rules []cssRule, media, selector string, declarations ...string) bool {
	for _, r := range rules {
		if r.media != media || r.selector != selector {
			continue
		}
		ok := true
		for _, d := range declarations {
			ok = ok && strings.Contains(r.body, d)
		}
		if ok {
			return true
		}
	}
	return false
}

const phoneMedia, wideMedia = "@media(max-width:560px)", "@media(min-width:561px)"

// On a phone the board's "not ranked" label wraps inside its narrow rank cell ("not / ranked")
// and is never cut: no rule that reaches the label or its cell may clip it with overflow:hidden
// or an ellipsis, and the label is not nowrap.
func TestNotRankedLabelWrapsNeverClips(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "busy-model", patch: []byte(fixPatch), ms: 2000, endFields: quietMachine(false)})
	page := env.get("/c/abc-001?sort=time")
	if !strings.Contains(page, `<tr class="unranked"><td><span class="muted rank-label" title="not ranked: no passing run on a quiet machine">not ranked</span></td>`) {
		t.Fatal("the time board must list the busy-only model as not ranked, with the wrapping label")
	}
	rules := cssRules(t)
	if !hasRule(rules, "", ".rank-label", "white-space:normal", "overflow-wrap:normal", "word-break:normal") || !hasRule(rules, phoneMedia, ".table-scroll tbody tr.unranked>td:first-child", "white-space:normal") {
		t.Error("the label and its phone cell must wrap between words")
	}
	for _, r := range rules {
		reaches := strings.Contains(r.selector, "rank-label") || strings.Contains(r.selector, "unranked") || strings.Contains(r.selector, ":first-child") || strings.Contains(r.selector, "nth-child(1)")
		if reaches && (strings.Contains(r.body, "text-overflow") || strings.Contains(r.body, "overflow:hidden") || strings.Contains(r.body, "overflow-x:hidden")) {
			t.Errorf("%s %s clips the rank cell: %s", r.media, r.selector, r.body)
		}
		if strings.Contains(r.selector, "rank-label") && strings.Contains(r.body, "nowrap") {
			t.Errorf("%s %s keeps the label on one line: %s", r.media, r.selector, r.body)
		}
	}
}

// The run page's Machine card says quiet or busy, never "not quiet"; it leads with the quiet rule
// (other programs' cores against the limit), and a timed-out gate's reason names the busiest
// other program by its CPU, never by a process id.
func TestMachineCardSaysBusyAndTheRule(t *testing.T) {
	env := newBenchEnv(t)
	busy := map[string]any{"machine": map[string]any{"load_max": 40.0, "load_median": 22.0, "other_cpu_max": 410.0, "other_cpu_median": 310.0, "samples": 12, "foreign_gpu_procs": 0, "foreign_idle_procs": 1, "quiet": false}, "quiet_gate": map[string]any{"waited_ms": 1800000, "timed_out": true, "reason": "other programs use 3.1 cores, needs below 2.0 (busiest pid 4242: cpu 130.0%); 1 other busy model runner(s) (pid 77: cpu 90.0%, rss 2 GB)"}}
	gotBusy := map[string]any{"machine": map[string]any{"load_max": 4.0, "load_median": 2.0, "other_cpu_max": 300.0, "other_cpu_median": 250.0, "samples": 9, "foreign_gpu_procs": 0, "foreign_idle_procs": 0, "quiet": false}, "quiet_gate": map[string]any{"waited_ms": 0, "timed_out": false}}
	quiet := map[string]any{"machine": map[string]any{"load_max": 147.0, "load_median": 60.5, "other_cpu_max": 150.25, "other_cpu_median": 40, "samples": 30, "foreign_gpu_procs": 0, "foreign_idle_procs": 1, "quiet": true}, "quiet_gate": map[string]any{"waited_ms": 0, "timed_out": false}}
	// "~" is a no-break space.
	for fields, want := range map[*map[string]any]string{
		&busy:    `<dt><a href="/about#quiet">Machine</a></dt><dd class="big">busy</dd><dd class="machine-why">the machine never stayed quiet for a full minute before the run: when the 30~min wait ran out, other programs were using 3.1 cores (limit 2.0); busiest other program: 1.3 cores; 1 other model app was busy</dd><dd>during the run: other programs used 3.1 cores (median of 12 samples, limit 2.0), peak 4.1 cores · other model apps: 0 busy, 1 idle · waited~30~min for a quiet minute, then ran anyway</dd>`,
		&gotBusy: `<dt><a href="/about#quiet">Machine</a></dt><dd class="big">busy</dd><dd class="machine-why">it got busy during the run: other programs used 2.5 cores (median, limit 2.0)</dd><dd>during the run: other programs used 2.5 cores (median of 9 samples, limit 2.0), peak 3.0 cores · other model apps: 0 busy, 0 idle · no wait: the machine had already been quiet for a minute</dd>`,
		&quiet:   `<dt><a href="/about#quiet">Machine</a></dt><dd class="big">quiet</dd><dd class="machine-why">the machine was quiet for a full minute before the run, and other programs stayed under 2.0 cores during it (peak 1.5)</dd><dd>during the run: other programs used 0.4 cores (median of 30 samples, limit 2.0), peak 1.5 cores · other model apps: 0 busy, 1 idle · no wait: the machine had already been quiet for a minute</dd>`,
	} {
		page := env.get("/r/" + env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch), endFields: *fields}))
		if want = strings.ReplaceAll(want, "~", " "); !strings.Contains(page, want) {
			t.Errorf("run page lacks %q", want)
		}
		if text := visibleText(page); strings.Contains(text, "not quiet") || strings.Contains(text, "pid") {
			t.Error("the run page must say busy and name no process id")
		}
	}
	if !strings.Contains(env.get("/about"), "A run that was not quiet is marked busy.") {
		t.Error("the glossary must name the busy label")
	}
}

// Every page names a run's outcome through outcomeOf: the run page's detail is the profile
// link's tooltip, and a report the tests never wrote has its own glossary entry.
func TestOutcomeWordsShareOneFunction(t *testing.T) {
	for code, detail := range patchGradeErrorText {
		o := outcomeOf("failed", code, sql.NullInt64{}, sql.NullInt64{}, sql.NullInt64{}, sql.NullInt64{}, 0, editTally{})
		if o.Result != couldNotRunResult || o.Detail != detail || o.Help.Title != strings.ToLower(detail[:1])+strings.TrimSuffix(detail[1:], ".") {
			t.Errorf("%s: %+v", code, o)
		}
	}
	env := newBenchEnv(t)
	pass := env.g.grade
	env.g.grade = func(context.Context, string, string, []byte) (gradingResult, error) {
		return gradingResult{}, gradeError{"invalid_test_report", io.EOF}
	}
	run := env.bench(env.alice, benchOpts{model: "nr", patch: []byte(almostPatch)})
	env.g.grade = pass
	const detail = "The patch broke the build or the test setup, so the tests wrote no usable report."
	link := `<a class="result-help" href="/about#no-usable-report" title="the patch broke the build or the test setup, so the tests wrote no usable report">Tests could not run</a>`
	runPage := env.get("/r/" + run)
	if !strings.Contains(runPage, "FAILED · Tests could not run<small>"+detail+"</small>") {
		t.Error("the run page verdict must give the shared detail")
	}
	if !strings.Contains(env.get("/model/nr"), `<td class="bad">`+link+`</td>`) {
		t.Error("the model profile must link the same words")
	}
	player := regexp.MustCompile(`by <a href="(/u/[^"]+)"`).FindStringSubmatch(runPage)
	if player == nil || !strings.Contains(env.get(player[1]), `<td class="result-cell">`+link+"<small>"+detail+"</small></td>") {
		t.Error("the player page must give the same words")
	}
	if !strings.Contains(env.get("/about"), `<div id="no-usable-report"><dt>No usable report</dt><dd>The patch broke the build or the test setup, so the tests wrote no usable report`) {
		t.Error("the glossary must explain a missing report")
	}
}

// A run with no patch says so in its Final patch box instead of showing an empty one.
func TestNoPatchFinalPatchBox(t *testing.T) {
	env := newBenchEnv(t)
	empty := env.get("/r/" + env.bench(env.alice, benchOpts{model: "np"}))
	fixed := env.get("/r/" + env.bench(env.alice, benchOpts{model: "np", patch: []byte(fixPatch)}))
	if !strings.Contains(empty, `<h2 class="section-label">Final patch</h2><pre class="diff empty">No patch: the model never edited a file.</pre>`) {
		t.Error("an empty patch must say there is none")
	}
	if strings.Contains(fixed, "No patch:") || !strings.Contains(fixed, `<h2 class="section-label">Final patch</h2><pre class="diff">`) {
		t.Error("a real patch keeps its diff box")
	}
	if !hasRule(cssRules(t), "", "pre.diff.empty", "color:var(--muted)") {
		t.Error("the no-patch box is muted")
	}
}

// The record history marks a busy-machine run "(busy)" as home does, linked to the glossary,
// with the link beside the run's link rather than inside it.
func TestRecordHistoryMarksBusy(t *testing.T) {
	env := newBenchEnv(t)
	busy := env.bench(env.alice, benchOpts{model: "a", patch: []byte(fixPatch), tokens: 4000, ms: 3000, endFields: quietMachine(false)})
	quiet := env.bench(env.alice, benchOpts{model: "b", patch: []byte(fixPatch), tokens: 2000, ms: 5000, endFields: quietMachine(true)})
	page := env.get("/c/abc-001?sort=tokens")
	marker := ` (<a href="/about#quiet" title="run on a busy machine, so the Fastest board leaves it out">busy</a>)`
	if !regexp.MustCompile(`<a href="/r/` + regexp.QuoteMeta(busy) + `">[^<]*(?:<span[^>]*>[^<]*</span>)?[^<]*</a>` + regexp.QuoteMeta(marker)).MatchString(page) {
		t.Error("the busy record must carry the busy marker after its link")
	}
	if regexp.MustCompile(`<a href="/r/` + regexp.QuoteMeta(quiet) + `">[^<]*(?:<span[^>]*>[^<]*</span>)?[^<]*</a>` + regexp.QuoteMeta(marker)).MatchString(page) {
		t.Error("a quiet record has no busy marker")
	}
}

// On a phone the home Challenges table stacks each row: the title on its own full-width line
// that breaks only between words, then the stats, each under its own label, with no sideways
// scroll.
func TestHomeChallengesStackOnPhone(t *testing.T) {
	env := newBenchEnv(t)
	if !strings.Contains(env.get("/"), `<div class="table-scroll stacks" role="region" aria-label="Challenges" tabindex="0"><table class="challenge-table">`) {
		t.Fatal("the home table must opt into stacking")
	}
	rules := cssRules(t)
	for _, want := range []struct {
		selector string
		decls    []string
	}{
		{".stacks .challenge-table", []string{"display:block", "min-width:0"}},
		{".stacks .challenge-table thead", []string{"display:none"}},
		{".stacks .challenge-table tr", []string{"display:grid"}},
		{".stacks .challenge-table td", []string{"position:static", "white-space:normal"}},
		{".stacks .challenge-table td:nth-child(2)", []string{"grid-column:1/-1", "order:-1", "white-space:normal", "overflow-wrap:normal", "word-break:normal"}},
		{".table-scroll.stacks::before", []string{"display:none"}},
		{".stacks .challenge-table td:nth-child(4)::before", []string{`content:"Acceptance"`}},
		{".stacks .challenge-table td:nth-child(7)::before", []string{`content:"Fewest tokens"`}},
	} {
		if !hasRule(rules, phoneMedia, want.selector, want.decls...) {
			t.Errorf("phone rule %s %v missing", want.selector, want.decls)
		}
	}
}

// Challenge IDs inside running text never break across lines: cids wraps each in the nowrap
// cid class, after escaping the text.
func TestChallengeIDsStayWhole(t *testing.T) {
	if got := string(cids("only 2 runs on sql-001, not run on webdev-001 <b>")); got != `only 2 runs on <span class="cid">sql-001</span>, not run on <span class="cid">webdev-001</span> &lt;b&gt;` {
		t.Errorf("cids: %s", got)
	}
	if !hasRule(cssRules(t), "", ".cid", "white-space:nowrap") {
		t.Error("the cid class must not wrap")
	}
	env := newBenchEnv(t)
	run := env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch)})
	if !strings.Contains(env.get("/r/"+run), `<a class="mono" href="/c/abc-001">← back to <span class="cid">abc-001</span></a>`) {
		t.Error("the run page's back link keeps the ID whole")
	}
	page := env.get("/bench")
	if !regexp.MustCompile(`<small class="provisional">provisional: [^<]*<span class="cid">abc-00\d</span>`).MatchString(page) {
		t.Error("the provisional reason keeps its IDs whole")
	}
}

// Trivia: the thinking tag and the ledger's running total never wrap, ties read as solved/runs,
// and the CLI is one form on both the card and the summary.
func TestTriviaOneForm(t *testing.T) {
	rules := cssRules(t)
	if !hasRule(rules, "", ".transcript .ledger strong", "white-space:nowrap") || !hasRule(rules, "", ".tag", "white-space:nowrap") || !hasRule(rules, wideMedia, ".fastest-table td.model-name", "white-space:nowrap") || !hasRule(rules, wideMedia, ".fastest-table td.model-name small", "white-space:normal") {
		t.Error("the ledger total and the thinking tag must stay on one line")
	}
	row := func(id string, solved, graded int) modelChallengeRow {
		return modelChallengeRow{ID: id, BoardURL: "/c/" + id, RateText: fmt.Sprintf("%d/%d", solved, graded), Solved: solved, Graded: graded, rate: float64(solved) / float64(graded)}
	}
	if p := ratePick([]modelChallengeRow{row("a-001", 3, 3), row("b-001", 2, 2), row("c-001", 0, 2)}, true); p.Detail != "tied at 100% solved with 1 other challenge" {
		t.Errorf("a tie with different run counts: %+v", p)
	}
	if p := ratePick([]modelChallengeRow{row("a-001", 1, 2), row("b-001", 2, 4)}, true); p.Big != "3/6 solved" || strings.Contains(p.Big+p.Detail, "%") {
		t.Errorf("every challenge tied: %+v", p)
	}
	for version, want := range map[string]struct {
		text      string
		dev, none bool
	}{"": {"not recorded", false, false}, "dev": {"unreleased build", true, true}, "0.4.2-dev": {"0.4.2-dev", true, false}, "0.5.0": {"0.5.0", false, false}} {
		text, dev, none := cliBuild(sql.NullString{String: version, Valid: version != ""})
		if text != want.text || dev != want.dev || none != want.none {
			t.Errorf("cliBuild(%q) = %q %v %v", version, text, dev, none)
		}
	}
	env := newBenchEnv(t)
	for version, want := range map[string][]string{
		"0.4.2-dev": {`<dt>CLI</dt><dd><a href="/about#dev-version">0.4.2-dev</a></dd><dd>a development build, not a numbered release</dd>`, `, in CLI <span class="nowrap">0.4.2-dev</span></dd>`},
		"dev":       {`<dt>CLI</dt><dd><a href="/about#dev-build">unreleased build</a></dd><dd>built from source, no version recorded</dd>`, `, in an <a href="/about#dev-build">unreleased build</a> of the CLI</dd>`},
		"0.5.0":     {`<dt>CLI</dt><dd>0.5.0</dd></div>`, `, in CLI <span class="nowrap">0.5.0</span></dd>`},
	} {
		page := env.get("/r/" + env.bench(env.alice, benchOpts{model: "m", patch: []byte(fixPatch), start: map[string]any{"cli_version": version}}))
		for _, w := range want {
			if !strings.Contains(page, w) {
				t.Errorf("CLI %s: run page lacks %q", version, w)
			}
		}
		if strings.Contains(page, "Unreleased CLI build") {
			t.Errorf("CLI %s: the old label is gone", version)
		}
	}
}
