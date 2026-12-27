package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// A model with fewer than overallMinRuns graded runs on any challenge is provisional, with
// the reason in words, and comes after every ranked model whatever its score.
func TestOverallProvisionalUnderMinRuns(t *testing.T) {
	rows := overallScores(overallInput{
		Challenges: []string{"c1", "c2"},
		Counts: map[string]map[string]overallCount{
			"few":   {"c1": {3, 3, 0}, "c2": {2, 2, 0}},
			"fewer": {"c1": {1, 1, 0}, "c2": {1, 1, 0}},
			"ok":    {"c1": {3, 1, 0}, "c2": {3, 0, 0}},
			"gap":   {"c1": {5, 5, 0}},
		},
		Boards: map[string]map[string][]string{"tokens": {"c1": {"few", "fewer", "gap", "ok"}, "c2": {"few", "fewer"}}},
	})
	want := map[string]string{"ok": "", "few": "under 3 runs on 1 challenge", "fewer": "under 3 runs on 2 challenges", "gap": "not run on 1 of 2 challenges"}
	if len(rows) != 4 || rows[0].Model != "ok" || rows[0].Rank != 1 {
		t.Fatalf("the only model with 3 runs everywhere must rank first: %+v", rows)
	}
	for _, x := range rows {
		if x.Provisional != want[x.Model] || (x.Provisional != "") != (x.Rank == 0) {
			t.Errorf("%s: provisional %q rank %d, want %q", x.Model, x.Provisional, x.Rank, want[x.Model])
		}
	}
}

// The overall score on a small hand-worked board: two challenges, two ranked models and one
// provisional model whose higher score must not lift it above the ranked ones. The score is
// the mean pass rate over challenges, times 0.90 + 0.10 × efficiency (typical time, typical
// compute and peak memory on a log scale; a missing one is left out).
func TestOverallScores(t *testing.T) {
	in := overallInput{
		Challenges: []string{"c1", "c2"},
		Counts: map[string]map[string]overallCount{
			"a": {"c1": {3, 3, 0}, "c2": {3, 2, 0}},
			"b": {"c1": {4, 1, 0}, "c2": {3, 0, 0}},
			"c": {"c1": {3, 3, 0}},
		},
		Boards: map[string]map[string][]string{
			"tokens":  {"c1": {"b", "a", "c"}, "c2": {"a"}},
			"compute": {"c1": {"a", "b"}, "c2": {"a"}},
			"time":    {"c1": {"a", "c"}},
		},
		Thinking:      map[string]bool{"b": true},
		SolvedCompute: map[string]map[string][]int64{"a": {"c1": {6e14, 2e13, 9e14}, "c2": {1.5e14}}, "b": {"c1": {1.5e12}}},
		QuietMS:       map[string]map[string][]int64{"a": {"c1": {130000, 8000}}},
	}
	rows := overallScores(in)
	// a: solve 5/6, score (3/3 + 2/3)/2 = 83.3; compute (1 + 1)/2 = 1; speed c1 1, c2 solved
	// without a quiet run so left out: 1. Typical compute sqrt(600 × 150) = 300 TFLOP (c1's
	// median 600, c2's 150), typical time over c1 alone,
	// its median (8,000 + 130,000)/2 = 69 s. The Fewest tokens boards (b first on c1) count for nothing.
	// b: solve 1/7, score (1/4 + 0/3)/2 = 12.5; compute (c1 last 0 + c2 unsolved 0)/2 = 0;
	// speed c1 solved without a quiet run (left out), c2 unsolved 0: 0. No quiet solved run.
	// Efficiency: a's speed (ln 3600 - ln 69)/ln 3600 = 0.483 and compute (ln 1e5 - ln 300)/ln 1e5
	// = 0.505, no peak memory: 0.494, so 83.33 × 0.9494 = 79.11. b has compute alone,
	// (ln 1e5 - ln 1.5)/ln 1e5 = 0.965: 12.5 × 0.9965 = 12.45.
	// Places follow the shown score: a 1, b 2. The intervals (a 50 to 100, b 0 to 50, each times
	// its efficiency factor) are kept for the profile and do not decide places.
	// c: provisional (one of two challenges); solve rate 100 over the challenge it ran, no
	// efficiency figure at all, so 90.00 and an interval of 90.00 to 90.00, no place; it solved c1
	// with no parameter count, so no compute rating at all (size unknown), not 0; speed 0.
	want := []struct {
		model, score, rate, speed, challenges string
		compute, perSolve, median             string
		hasCompute                            bool
		rank                                  int
		think                                 bool
	}{
		{"a", "79.11", "5/6", "100", "2/2", "100", "300 TFLOP", "1 m 09 s", true, 1, false},
		{"b", "12.45", "1/7", "0", "2/2", "0", "1.5 TFLOP", "", true, 2, true},
		{"c", "90.00", "3/3", "0", "1/2", "", "", "", false, 0, false},
	}
	if len(rows) != len(want) {
		t.Fatalf("rows: %+v", rows)
	}
	for i, w := range want {
		x := rows[i]
		if x.Model != w.model || x.ScoreText != w.score || x.RateText != w.rate || x.SpeedText != w.speed || fmt.Sprintf("%d/%d", x.Covered, x.Total) != w.challenges || x.Rank != w.rank || x.Think != w.think || x.ComputeText != w.compute || x.HasCompute != w.hasCompute || x.TypicalCompute != w.perSolve || x.TypicalTime != w.median {
			t.Errorf("row %d: got %+v, want %+v", i, x, w)
		}
	}
	factor := func(e float64) float64 { return 0.90 + 0.10*e }
	ea := ((math.Log(3600)-math.Log(69))/math.Log(3600) + (math.Log(1e5)-math.Log(300))/math.Log(1e5)) / 2
	eb := (math.Log(1e5) - math.Log(1.5)) / math.Log(1e5)
	if d := rows[0].Score - 100*(1+2.0/3)/2*factor(ea); d > 1e-9 || d < -1e-9 || math.Abs(rows[0].Efficiency-ea) > 1e-12 {
		t.Errorf("a score %v", rows[0].Score)
	}
	if d := rows[1].Score - 12.5*factor(eb); d > 1e-9 || d < -1e-9 || math.Abs(rows[1].Efficiency-eb) > 1e-12 {
		t.Errorf("b score %v", rows[1].Score)
	}
	if a, b, c := rows[0], rows[1], rows[2]; a.IntervalText != "47.46 to 94.93" || b.IntervalText != "0.00 to 49.82" || a.Tied || b.Tied || a.RankRangeText != "rank in redraws #1" || b.RankRangeText != "rank in redraws #2" || c.IntervalText != "90.00 to 90.00" || c.RankRangeText != "" || c.Tied {
		t.Errorf("intervals and ties: %+v", rows)
	}
	// Equal scores order by name, and share the place.
	tie := overallScores(overallInput{
		Challenges: []string{"c1"},
		Counts:     map[string]map[string]overallCount{"y": {"c1": {3, 0, 0}}, "x": {"c1": {3, 0, 0}}},
		Boards:     map[string]map[string][]string{},
	})
	if len(tie) != 2 || tie[0].Model != "x" || tie[0].Rank != 1 || tie[1].Rank != 1 || !tie[0].Tied || !tie[1].Tied || tie[0].ScoreText != "0.00" || tie[0].IntervalText != "0.00 to 0.00" {
		t.Errorf("tie: %+v", tie)
	}
	// Score orders the board, and the challenge boards' places count for nothing. s solves every
	// run but is last on every board: 90.00 (no efficiency figure); t misses one run but leads
	// every board: 67.50; u has t's solve rate and the middle place: 67.50, after t by name. s is
	// 1 and t and u share =2, whatever their intervals.
	first := overallScores(overallInput{
		Challenges: []string{"c1"},
		Counts:     map[string]map[string]overallCount{"s": {"c1": {4, 4, 0}}, "t": {"c1": {4, 3, 0}}, "u": {"c1": {4, 3, 0}}},
		Boards: map[string]map[string][]string{
			"tokens":  {"c1": {"t", "u", "s"}},
			"compute": {"c1": {"t", "u", "s"}},
			"time":    {"c1": {"t", "u", "s"}},
		},
	})
	if len(first) != 3 || first[0].Model != "s" || first[0].Rank != 1 || first[0].Tied || first[0].ScoreText != "90.00" || first[1].Model != "t" || first[1].ScoreText != "67.50" || first[1].Rank != 2 || first[2].Model != "u" || first[2].ScoreText != "67.50" || first[2].Rank != 2 || !first[2].Tied {
		t.Errorf("score order: %+v", first)
	}
	// A solved challenge with no compute figure is left out of compute, not counted 0: m has
	// compute (c1 1 + c3 unsolved 0)/2 = 0.5. z has a parameter count but never solved: compute
	// 0, not n/a.
	mixed := overallScores(overallInput{
		Challenges: []string{"c1", "c2", "c3"},
		Counts:     map[string]map[string]overallCount{"m": {"c1": {1, 1, 0}, "c2": {1, 1, 0}, "c3": {1, 0, 0}}, "z": {"c1": {1, 0, 0}, "c2": {1, 0, 0}, "c3": {1, 0, 0}}},
		HasParams:  map[string]bool{"z": true},
		Boards: map[string]map[string][]string{
			"tokens":  {"c1": {"m"}, "c2": {"m"}},
			"compute": {"c1": {"m"}},
		},
	})
	if m := mixed[0]; m.ComputeText != "50" || !m.HasCompute {
		t.Errorf("mixed compute: %+v", m)
	}
	if z := mixed[1]; z.Model != "z" || z.ComputeText != "0" || !z.HasCompute {
		t.Errorf("unsolved with params: %+v", z)
	}
	for n, want := range map[int64]string{850: "850", 8124: "8.1k", 9960: "10k", 31553: "32k", 999499: "999k", 999500: "1.0M", 1234567: "1.2M"} {
		if got := formatTokensShort(n); got != want {
			t.Errorf("formatTokensShort(%d) = %q, want %q", n, got, want)
		}
	}
	if boardPlace(0, 1) != 1 || boardPlace(0, 3) != 1 || boardPlace(1, 3) != 0.5 || boardPlace(2, 3) != 0 {
		t.Error("boardPlace scale wrong")
	}
	for name, want := range map[string]string{"qwen3.5:9b": "/model/qwen3.5:9b", "gemma4:e2b": "/model/gemma4:e2b", "hf.co/org/m:q4": "/model/hf.co/org/m:q4", "a b#c?d": "/model/a%20b%23c%3Fd"} {
		if got := modelURL(name); got != want {
			t.Errorf("modelURL(%q) = %q, want %q", name, got, want)
		}
	}
}

// /model/<name>: found by its tag with ':' as is or escaped and with '/' in it, 404 for an
// unknown or freestyle-only model, no overall board of its own, and links to the profile from
// the boards, /bench, the home page and the run page.
func TestModelProfilePage(t *testing.T) {
	env := newBenchEnv(t)
	fix, almost := []byte(fixPatch), []byte(almostPatch)
	first := env.bench(env.alice, benchOpts{challenge: "abc-001", model: "qwen3.5:9b", patch: fix, tokens: 1000, nudges: []string{benchNudge, benchNudge}, endFields: quietMachine(true)})
	solved2 := env.bench(env.alice, benchOpts{challenge: "abc-002", model: "qwen3.5:9b", patch: fix, tokens: 1200, endFields: quietMachine(true)})
	failed := env.bench(env.alice, benchOpts{challenge: "abc-002", model: "qwen3.5:9b", patch: almost, tokens: 4000, reason: "cap_hit"})
	other := env.bench(env.alice, benchOpts{challenge: "abc-001", model: "hf.co/org/m:q4", patch: fix, tokens: 3000, endFields: quietMachine(false)})
	env.freestyle("alice", fix, 500, "free-model")

	page := env.get("/model/qwen3.5:9b")
	for _, want := range []string{
		"<h1>qwen3.5:9b</h1>",
		// Under 3 runs on each challenge, so not ranked yet. Solve rate 75, efficiency from 2.0 s
		// and 19.6 TFLOP (no peak memory): 0.828, so 75 × 0.9828 = 73.71.
		// abc-001 1/1 and abc-002 1/2: (1 + 0.5)/2 = 75.
		`<dt>Leaderboard rank</dt><dd class="big"><a href="/about#provisional">provisional</a></dd></div>`,
		`<dd class="big">2/3</dd>`,
		`<a class="mono cid" href="/c/abc-002">abc-002</a><small>Fix it abc-002</small></td><td><span class="token-value mono">1/2</span>`,
		`<dd class="big">16K to 64K tokens</dd>`,
		`href="/r/` + first + `"`, `href="/r/` + failed + `"`,
		`<td class="mono">not checked</td><td class="mono">0</td><td class="mono">cap hit</td>`,
		// qwen3.5:9b is in model_params.json, so its runs carry compute from ingest.
		"<th>Least compute</th>", `<p>Least compute: the fewest <a href="/about#compute">nominal FLOPs</a> of a solved run.</p>`,
		`<br><a href="/c/abc-001?sort=compute">#1 of 1</a> <span class="muted">least compute</span><br><a href="/c/abc-001?sort=tokens">#1 of 2</a> <span class="muted">fewest tokens</span>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("profile lacks %q", want)
		}
	}
	// The overall board is on /leaderboard, not on the profile (Hugo, Dec 13).
	for _, want := range []string{
		`<tr><td><span class="muted" title="provisional: only 1 run on abc-001, only 2 runs on abc-002">prov.</span></td><td class="model-name"><span class="model-line"><span class="model-badge c4" title="Qwen (Alibaba)" aria-hidden="true"><img src="/static/logos/qwen-color.svg" alt=""></span><a class="model-link" href="/model/qwen3.5:9b"><span>qwen3.5:9b</span></a></span><small class="provisional">provisional: only 1 run on <span class="cid">abc-001</span>, only 2 runs on <span class="cid">abc-002</span></small>`,
		`<td class="model-name"><span class="model-line"><span class="model-badge c12 monogram" title="m (maker not listed)" aria-hidden="true">M</span><a class="model-link" href="/model/hf.co/org/m:q4"><span>hf.co/org/m:q4</span></a></span><small class="provisional">provisional: only 1 run on <span class="cid">abc-001</span>, not run on <span class="cid">abc-002</span></small>`,
		"<p>Provisional models are not yet run on every challenge, or have fewer than 3 runs on one. They come after the ranked models.</p>",
		"<p>Score: the share of runs solved, averaged over the challenges, comes first. Each challenge counts the same. A task solved on the first try counts 1, solved after the one repair counts 0.75.</p>",
		"<p>Then speed, compute and peak memory move it by up to 10%, each counting a third. So models that solve as much are ordered by how efficient they are. The top Score is 99.99.</p>",
		`<p class="info-more"><a href="/about#scoring">Full details</a></p>`,
		`<th title="solve rate (per-challenge average, each challenge weighs the same; a solve after the repair round counts 0.75) first; speed, compute and peak memory move it by up to 10%; max 99.99">Score</th><th>Solved</th><th title="typical time: the geometric mean over challenges of each challenge&#39;s median quiet solved run (part of the Score&#39;s efficiency)">Speed</th><th title="typical compute per solve, averaged per challenge: the geometric mean over challenges of each challenge&#39;s median solved run, in nominal compute (2 × active parameters × tokens; part of the Score&#39;s efficiency)">Compute</th><th title="the most memory the loaded model held (weights, context cache and buffers), as the engine reports it at the bench context length; a machine needs some headroom above it">Peak memory</th></tr>`,
		// qwen3.5:9b: 2 × 8.95B active × 1,000 and 1,200 tokens, typical 19.6 TFLOP shown as 20,
		// with no "~" and no rating line. hf.co/org/m:q4 has no parameter count.
		`<td class="mono"><span class="token-value" title="typical time: the geometric mean over challenges of each challenge&#39;s median quiet solved run">2.0 s</span><small title="typical time: the geometric mean over challenges of each challenge&#39;s median quiet solved run">avg per solve</small></td><td class="mono"><span class="token-value" title="typical compute per solve, averaged per challenge: the geometric mean over challenges of each challenge&#39;s median solved run">20 TFLOP</span><small title="typical compute per solve, averaged per challenge: the geometric mean over challenges of each challenge&#39;s median solved run">avg per solve</small></td>`,
		`<td class="mono"><span class="muted">no quiet run</span></td><td class="mono"><span class="muted" title="active parameter count unknown, so the model's compute cannot be worked out">n/a, size unknown</span></td>`,
		"<p>n/a, size unknown: no official active parameter count is known for the model. So it has no compute figure, and its efficiency uses speed and peak memory only.</p>",
	} {
		if !strings.Contains(env.get("/leaderboard"), want) {
			t.Errorf("/leaderboard lacks %q", want)
		}
		if strings.Contains(page, want) {
			t.Errorf("the profile still has the board's %q", want)
		}
	}
	// The overview is six label and value tiles at most (Hugo, Dec 13), with no line under any
	// value. qwen3.5:9b's Released tile comes last.
	overview := page[strings.Index(page, `<dl class="summary-grid overview-grid">`):]
	overview = overview[:strings.Index(overview, "</dl>")]
	for _, gone := range []string{"Peak memory", "Engine", "Thinking", "First try", "Nudges", "v2 place", "Overall place", " of 2", "score-summary", "<small", "<dd>"} {
		if strings.Contains(overview, gone) {
			t.Errorf("the overview still shows %q", gone)
		}
	}
	var labels []string
	for _, part := range strings.Split(overview, "<dt>")[1:] {
		labels = append(labels, part[:strings.Index(part, "</dt>")])
	}
	if got := strings.Join(labels, ","); got != "Leaderboard rank,Solved,Parameters,Size on disk,Context window,Released" {
		t.Errorf("overview tiles: %s", got)
	}
	// Run history groups by challenge, newest first within one.
	if view := func(id string) int { return strings.Index(page, `href="/r/`+id+`">View`) }; !(view(first) < view(failed) && view(failed) < view(solved2)) {
		t.Error("run history must group by challenge, newest first")
	}
	if strings.Contains(page, "/r/"+other) {
		t.Error("another model's run on the profile")
	}
	if escaped := env.get("/model/qwen3.5%3A9b"); !strings.Contains(escaped, "<h1>qwen3.5:9b</h1>") {
		t.Error("an escaped ':' must find the same profile")
	}
	slash := env.get("/model/hf.co/org/m:q4")
	if !strings.Contains(slash, "<h1>hf.co/org/m:q4</h1>") || !strings.Contains(slash, `<dt>Leaderboard rank</dt><dd class="big"><a href="/about#provisional">provisional</a></dd>`) {
		t.Error("a model with '/' in its tag needs its profile, marked provisional")
	}
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for path, want := range map[string]int{"/model/nope:1b": 404, "/model/": 404, "/model/free-model": 404, "/model/QWEN3.5:9B": 302} {
		res, e := noRedirect.Get(env.srv.URL + path)
		if e != nil {
			t.Fatal(e)
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("%s: %d, want %d", path, res.StatusCode, want)
		}
		if want == 302 && res.Header.Get("Location") != "/model/qwen3.5:9b" {
			t.Errorf("%s redirects to %q", path, res.Header.Get("Location"))
		}
	}

	link := `<a class="model-link" href="/model/qwen3.5:9b"`
	for _, path := range []string{"/c/abc-001", "/c/abc-001?sort=tokens", "/c/abc-001?sort=time", "/c/abc-002", "/bench"} {
		if !strings.Contains(env.get(path), link) {
			t.Errorf("%s does not link the model to its profile", path)
		}
	}
	if !strings.Contains(env.get("/c/abc-001"), `<a class="model-link" href="/model/hf.co/org/m:q4"><span>hf.co/org/m:q4</span></a>`) {
		t.Error("board link for a tag with '/'")
	}
	home := env.get("/")
	if !strings.Contains(home, `<section id="overall" class="overall">`) || !strings.Contains(home, `<span class="model-badge c4" title="Qwen (Alibaba)" aria-hidden="true"><img src="/static/logos/qwen-color.svg" alt=""></span><a class="model-link" href="/model/qwen3.5:9b"><span>qwen3.5:9b</span></a>`) || strings.Index(home, `id="overall"`) > strings.Index(home, `id="challenges"`) || strings.Contains(home, `class="current-model"`) {
		t.Error("home must lead with the overall board, no row marked")
	}
	if run := env.get("/r/" + first); !strings.Contains(run, `<h1><a href="/model/qwen3.5:9b">qwen3.5:9b</a> on <a class="cid" href="/c/abc-001">abc-001</a>: passed, 2.0`+"\u00a0"+`s</h1>`) || !strings.Contains(run, "<title>qwen3.5:9b · abc-001 · ModelPuddle</title>") {
		t.Error("run page must lead with the model, the challenge and the outcome")
	}
	// hf.co/org/m:q4 has no parameter count: the cells say n/a, size unknown, and the note
	// says why once.
	perChallenge := slash[strings.Index(slash, `<h2 class="section-label table-title">Per challenge</h2>`):]
	perChallenge = perChallenge[:strings.Index(perChallenge, "</section>")]
	if !strings.Contains(perChallenge, `<td class="mono">n/a, size unknown</td>`) || strings.Count(perChallenge, "count is unknown") != 1 || !strings.Contains(slash, "It needs the model's active parameter count. This model's count is unknown, so it is n/a, size unknown.") {
		t.Error("a model with no parameter count must say so in its Least compute column")
	}
	// A challenge the model never ran says so in every cell.
	if !strings.Contains(slash, `<td><span class="token-value mono">not run</span></td><td class="mono">not run</td><td class="mono">not run</td><td class="mono">not run</td><td class="mono board-ranks"><span class="muted">not run</span></td><td class="seed-runs"><span class="muted">no runs</span></td>`) {
		t.Error("an unrun challenge must say not run")
	}
	if !strings.Contains(slash, `<td class="mono board-ranks"><span class="muted">least compute n/a</span><br><a href="/c/abc-001?sort=tokens">#2 of 2</a> <span class="muted">fewest tokens</span></td>`) {
		t.Error("board ranks must say compute is n/a in the same words")
	}
	// With a parameter count the column is back: 2 × 1B active × 3,000 tokens = 6.0 TFLOP,
	// under qwen3.5:9b's 17.9 TFLOP, so first on Least compute.
	if _, e := env.db.Exec("UPDATE runs SET total_params=1000000000,active_params=1000000000 WHERE id=?", other); e != nil {
		t.Fatal(e)
	}
	known := env.get("/model/hf.co/org/m:q4")
	if !strings.Contains(known, `<dt>Parameters</dt><dd class="big">1.0B</dd></div>`) {
		t.Error("the Parameters card is the total count alone")
	}
	if _, e := env.db.Exec("UPDATE runs SET total_params=2000000000 WHERE id=?", other); e != nil {
		t.Fatal(e)
	}
	if partial := env.get("/model/hf.co/org/m:q4"); !strings.Contains(partial, `<dt>Parameters</dt><dd class="big">2.0B</dd></div>`) {
		t.Error("the Parameters card is the total count alone, with no active count under it")
	}
	if !strings.Contains(known, "<th>Least compute</th>") || !strings.Contains(known, `<td class="mono">6.0 TFLOP</td>`) || strings.Contains(known, "parameter count is unknown") || strings.Contains(known, "no size data") || !strings.Contains(known, `<a href="/c/abc-001?sort=compute">#1 of 2</a> <span class="muted">least compute</span>`) {
		t.Error("a model with a parameter count needs its Least compute column")
	}
}

// The top nav's Challenges and Benchmark links need space between them, on desktop and phone.
func TestNavGap(t *testing.T) {
	css, e := os.ReadFile("static/style.css")
	if e != nil {
		t.Fatal(e)
	}
	s := string(css)
	if !strings.Contains(s, ".status-bar nav{display:flex;align-items:center;gap:18px}") || !strings.Contains(s, "@media(max-width:560px){") || !strings.Contains(s[strings.Index(s, "@media(max-width:560px){"):], ".status-bar nav{gap:12px}") {
		t.Fatal("nav links need a gap")
	}
	if !strings.Contains(s, ".status-bar nav a[aria-current=page]{color:var(--text);border-bottom:2px solid var(--teal)") {
		t.Fatal("the active link keeps its underline")
	}
	env := newBenchEnv(t)
	for path, current := range map[string]string{"/": "Home", "/bench": "Leaderboard", "/challenges": "Challenges", "/leaderboard": "Leaderboard"} {
		page := env.get(path)
		nav := page[strings.Index(page, `<nav aria-label="Primary">`):]
		nav = nav[:strings.Index(nav, "</nav>")]
		if !strings.Contains(nav, ">Home</a><a href=\"/leaderboard\"") || !strings.Contains(nav, ">Leaderboard</a><a href=\"/challenges\"") || !strings.Contains(nav, ">Challenges</a><a href=\"/about\"") || !strings.Contains(nav, `aria-current="page">`+current+`</a>`) {
			t.Errorf("%s nav: %s", path, nav)
		}
	}
}

// The Released tile (Hugo, 2026-12-13): the official public release date from
// model_params.json, shown last in the overview; a model with no verified date has no tile, and
// every date carries its source.
func TestProfileReleasedTile(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{challenge: "abc-001", model: "qwen3:8b", patch: []byte(fixPatch)})
	if page := env.get("/model/qwen3:8b"); !strings.Contains(page, `<div><dt>Released</dt><dd class="big">Apr 29, 2025</dd></div></dl>`) {
		t.Error("qwen3:8b's profile lacks its Released tile")
	}
	for tag, want := range map[string]string{"qwen4:35b-a3b": "Dec 4, 2026", "inkling-2-mini": "Nov 20, 2026", "inkling-2-mini:latest": "Nov 20, 2026", "qwen3.5:9b": "Mar 2, 2026", "nope:1b": ""} {
		if got := releasedText(tag); got != want {
			t.Errorf("releasedText(%q) = %q, want %q", tag, got, want)
		}
	}
	var models []knownModel
	if e := json.Unmarshal(modelParamsJSON, &models); e != nil {
		t.Fatal(e)
	}
	for _, m := range models {
		if m.Released == "" && m.ReleasedSource == "" {
			continue
		}
		if _, e := time.Parse(time.DateOnly, m.Released); e != nil || !strings.HasPrefix(m.ReleasedSource, "https://") {
			t.Errorf("%s: release date %q needs a YYYY-MM-DD date and a source URL, has %q", m.Name, m.Released, m.ReleasedSource)
		}
	}
}

// Every model page has its Released tile (Hugo, 2026-12-18): releasedText gives a date for each
// name in model_params.json (minus releaseDateExceptions), and a tag not in the file gives none.
func TestEveryProfileHasReleasedTile(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{challenge: "abc-001", model: "gemma4:31b", patch: []byte(fixPatch)})
	if page := env.get("/model/gemma4:31b"); !strings.Contains(page, `<div><dt>Released</dt><dd class="big">Mar 31, 2026</dd></div></dl>`) {
		t.Error("gemma4:31b's profile lacks its Released tile")
	}
	var models []knownModel
	if e := json.Unmarshal(modelParamsJSON, &models); e != nil {
		t.Fatal(e)
	}
	seen := map[string]bool{}
	for _, m := range models {
		if seen[m.Name] {
			continue
		}
		seen[m.Name] = true
		if _, ok := releaseDateExceptions[m.Name]; ok {
			continue
		}
		if releasedText(m.Name) == "" {
			t.Errorf("%s has no Released tile: add the official release date before the model is benched", m.Name)
		}
	}
	if len(seen) < 50 {
		t.Errorf("only %d distinct models read from model_params.json", len(seen))
	}
	for _, tag := range []string{"nope:1b", "hf.co/nobody/none-GGUF:Q4_K_M", "gemma4:999b"} {
		if got := releasedText(tag); got != "" {
			t.Errorf("releasedText(%q) = %q for a tag not in the file, want none", tag, got)
		}
	}
	// A model with runs but no entry in the file gets a page with no Released tile.
	env.bench(env.alice, benchOpts{challenge: "abc-001", model: "nope:1b", patch: []byte(fixPatch)})
	if page := env.get("/model/nope:1b"); !strings.Contains(page, "<dt>Context window</dt>") || strings.Contains(page, "<dt>Released</dt>") {
		t.Error("nope:1b's profile must render with no Released tile")
	}
}
