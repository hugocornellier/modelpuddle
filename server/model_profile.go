package main

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// A model's profile, /model/<name>: its facts, its place on the overall board, how it does on
// each challenge board, and every graded benchmark run it has. The name is the model tag as
// stored (modelURL builds the link); a name with no graded benchmark run is not found.

// modelHistoryLimit caps the run history: a sweep can upload hundreds of runs per model.
const modelHistoryLimit = 500

type modelChallengeRow struct {
	ID, Title, BoardURL                string
	RateText, BestTime, TokensPerSolve string
	LeastCompute                       string
	TokensRank, ComputeRank, TimeRank  string
	Graded, Solved                     int
	Seeds                              []modelSeed
	tokensPlace                        int
	rate                               float64
}

type modelSeed struct {
	RunID, Label string
	Passed       bool
}

type modelRun struct {
	RunID, Date, Challenge, Result, Seed, Prompt string
	CouldNotRun                                  bool // links the result to its glossary entry
	TimeText, Tokens, Machine, EndReason         string
	Nudges                                       int
	Passed, Estimate, Older                      bool
}

type modelFacts struct {
	Family, Params, ParamsDetail, Size, Quant, Digest, Engine, Hardware string
	Context, Capabilities, ThinkSetting                                 string
	Thinking                                                            bool
	Digests, Quants                                                     int
}

// identityFromTrace reads run.start's model_identity from a stored trace: the family,
// capabilities and parameter_size Ollama reported. Only the first lines are read.
func identityFromTrace(dataDir, runID string) (family, capabilities, paramSize string, numCtx int64) {
	if !safeRunID.MatchString(runID) {
		return
	}
	f, e := os.Open(filepath.Join(dataDir, "runs", runID, "trace.jsonl"))
	if e != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for i := 0; i < 8 && sc.Scan(); i++ {
		var v map[string]json.RawMessage
		if json.Unmarshal(sc.Bytes(), &v) != nil || field(v, "event") != "run.start" {
			continue
		}
		var id struct {
			Family       string   `json:"family"`
			Capabilities []string `json:"capabilities"`
			ParamSize    string   `json:"parameter_size"`
		}
		json.Unmarshal(v["model_identity"], &id)
		json.Unmarshal(v["num_ctx"], &numCtx)
		return id.Family, strings.Join(id.Capabilities, ", "), id.ParamSize, numCtx
	}
	return
}

// runNudges caches each run's nudge count: a stored trace never changes.
var runNudges sync.Map // dataDir + "\x00" + run ID -> int

// nudgeCount is the number of frozen nudges (harness.msg kind nudge) in a run's trace.
func nudgeCount(dataDir, runID string) int {
	key := dataDir + "\x00" + runID
	if n, ok := runNudges.Load(key); ok {
		return n.(int)
	}
	if !safeRunID.MatchString(runID) {
		return 0
	}
	b, e := os.ReadFile(filepath.Join(dataDir, "runs", runID, "trace.jsonl"))
	if e != nil {
		return 0
	}
	n := 0
	for _, line := range bytes.Split(b, []byte("\n")) {
		if !bytes.Contains(line, []byte(`"harness.msg"`)) {
			continue
		}
		var v map[string]json.RawMessage
		if json.Unmarshal(line, &v) == nil && field(v, "event") == "harness.msg" && field(v, "kind") == "nudge" {
			n++
		}
	}
	runNudges.Store(key, n)
	return n
}

func contextLabel(n int64) string {
	if n%1024 == 0 {
		return fmt.Sprintf("%dK", n/1024)
	}
	return formatCount(n)
}

func ordinalRank(index, n int) string {
	if index < 0 {
		return "·"
	}
	return fmt.Sprintf("#%d of %d", index+1, n)
}

func (a *app) modelPage(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" || len(name) > 200 {
		a.notFound(w, r)
		return
	}
	var canonical string
	e := a.db.QueryRow("SELECT model_name FROM runs WHERE model_name=? AND track='benchmark' AND status IN ('passed','failed') LIMIT 1", name).Scan(&canonical)
	if e == sql.ErrNoRows {
		// Another spelling of a known tag goes to its profile.
		if a.db.QueryRow("SELECT model_name FROM runs WHERE model_name=? COLLATE NOCASE AND track='benchmark' AND status IN ('passed','failed') ORDER BY model_name LIMIT 1", name).Scan(&canonical) == nil {
			http.Redirect(w, r, modelURL(canonical), http.StatusFound)
			return
		}
		a.notFound(w, r)
		return
	}
	if e != nil {
		fail(w, 500, "model unavailable")
		return
	}
	overall, in, board, e := a.overallBoard(name)
	if e != nil {
		fail(w, 500, "model unavailable")
		return
	}
	data := map[string]any{"Name": name, "Overall": overall}
	var me *overallRow
	ranked := 0
	for i := range board {
		if board[i].Rank > 0 {
			ranked++
		}
		if board[i].Model == name {
			me = &board[i]
		}
	}
	data["Me"], data["Ranked"] = me, ranked

	facts, e := a.modelFacts(name)
	if e != nil {
		fail(w, 500, "model unavailable")
		return
	}
	data["Facts"] = facts

	titles := map[string]string{}
	rows, e := a.db.Query("SELECT id,title FROM challenges")
	if e != nil {
		fail(w, 500, "model unavailable")
		return
	}
	for rows.Next() {
		var id, title string
		if rows.Scan(&id, &title) == nil {
			titles[id] = title
		}
	}
	rows.Close()

	// The board runs, per challenge: seeds, and over solved runs the best quiet time, the
	// median tokens and the least compute.
	type agg struct {
		tokens         []int64
		bestMS, leanFL sql.NullInt64
		seeds          []modelSeed
	}
	per := map[string]*agg{}
	var nudges, nudged, capHits, timeouts, boardRunsN int
	rows, e = a.db.Query(`SELECT r.id,r.challenge_id,r.status,r.seed,r.tokens_total,r.inference_ms,r.inference_source,r.machine_quiet,r.compute_flops,COALESCE(r.end_reason,'') FROM runs r WHERE r.model_name=? AND r.status IN ('passed','failed') AND `+boardRuns("r")+` ORDER BY r.seed,r.submitted_at,r.id`, name)
	if e != nil {
		fail(w, 500, "model unavailable")
		return
	}
	for rows.Next() {
		var id, challenge, status, end string
		var seed, ms, flops sql.NullInt64
		var source sql.NullString
		var quiet sql.NullBool
		var tokens int64
		if e = rows.Scan(&id, &challenge, &status, &seed, &tokens, &ms, &source, &quiet, &flops, &end); e != nil {
			break
		}
		g := per[challenge]
		if g == nil {
			g = &agg{}
			per[challenge] = g
		}
		label := "run"
		if seed.Valid {
			label = fmt.Sprintf("seed %d", seed.Int64)
		}
		g.seeds = append(g.seeds, modelSeed{RunID: id, Label: label, Passed: status == "passed"})
		if status == "passed" {
			g.tokens = append(g.tokens, tokens)
			if quiet.Valid && quiet.Bool && ms.Valid && source.String == "measured" && (!g.bestMS.Valid || ms.Int64 < g.bestMS.Int64) {
				g.bestMS = ms
			}
			if flops.Valid && (!g.leanFL.Valid || flops.Int64 < g.leanFL.Int64) {
				g.leanFL = flops
			}
		}
		boardRunsN++
		switch end {
		case "cap_hit":
			capHits++
		case "timeout":
			timeouts++
		}
		if n := nudgeCount(a.c.dataDir, id); n > 0 {
			nudges += n
			nudged++
		}
	}
	rows.Close()
	if e != nil || rows.Err() != nil {
		fail(w, 500, "model unavailable")
		return
	}
	var challenges []modelChallengeRow
	for _, id := range in.Challenges {
		n := in.Counts[name][id]
		// Every cell says in words why it has no value.
		x := modelChallengeRow{ID: id, Title: titles[id], BoardURL: "/c/" + id, Graded: n.Graded, Solved: n.Solved, RateText: "not run", BestTime: "not run", TokensPerSolve: "not run", LeastCompute: "not run"}
		if n.Graded > 0 {
			x.RateText = fmt.Sprintf("%d/%d", n.Solved, n.Graded)
			x.rate = float64(n.Solved) / float64(n.Graded)
			x.BestTime, x.TokensPerSolve, x.LeastCompute = "not solved", "not solved", "not solved"
		}
		if g := per[id]; g != nil {
			x.Seeds = g.seeds
			if len(g.tokens) > 0 {
				x.TokensPerSolve, x.BestTime, x.LeastCompute = formatCount(median(g.tokens)), "no quiet run", "n/a: no parameter count"
				if g.bestMS.Valid {
					x.BestTime, _ = formatInference(g.bestMS, sql.NullString{String: "measured", Valid: true})
				}
				if g.leanFL.Valid {
					x.LeastCompute = formatCompute(g.leanFL)
				}
			}
		}
		tokens, compute, fastest := in.Boards["tokens"][id], in.Boards["compute"][id], in.Boards["time"][id]
		x.tokensPlace = placeOn(tokens, name)
		x.TokensRank = ordinalRank(x.tokensPlace, len(tokens))
		x.ComputeRank = ordinalRank(placeOn(compute, name), len(compute))
		x.TimeRank = ordinalRank(placeOn(fastest, name), len(fastest))
		challenges = append(challenges, x)
	}
	data["Challenges"] = challenges
	// Compute needs the model's parameter count: without it the column says n/a, and the
	// note and board ranks say why.
	hasCompute := in.HasParams[name]
	for _, c := range challenges {
		hasCompute = hasCompute || c.ComputeRank != "·"
	}
	data["HasCompute"] = hasCompute
	// Strongest and weakest: the best and worst solve rate, then board place on Fewest tokens.
	// The text says which one decided: when every challenge has the same solve rate, the
	// picks are the best and worst board places instead.
	var played []modelChallengeRow
	for _, c := range challenges {
		if c.Graded > 0 {
			played = append(played, c)
		}
	}
	// Only when they differ: a model that solved all or none of them has no weakest.
	if len(played) > 1 && anySolved(played) {
		better := func(a, b modelChallengeRow) bool {
			if a.rate != b.rate {
				return a.rate > b.rate
			}
			pa, pb := a.tokensPlace, b.tokensPlace
			if pa < 0 {
				pa = 1 << 30
			}
			if pb < 0 {
				pb = 1 << 30
			}
			if pa != pb {
				return pa < pb
			}
			return a.ID < b.ID
		}
		sort.SliceStable(played, func(i, j int) bool { return better(played[i], played[j]) })
		if best, worst := played[0], played[len(played)-1]; best.rate != worst.rate || best.tokensPlace != worst.tokensPlace {
			data["Strongest"], data["Weakest"] = pickText(best, played, true), pickText(worst, played, false)
		}
	}
	data["Nudges"], data["Nudged"], data["CapHits"], data["Timeouts"], data["BoardRuns"] = nudges, nudged, capHits, timeouts, boardRunsN

	history, more, e := a.modelHistory(name)
	if e != nil {
		fail(w, 500, "model unavailable")
		return
	}
	data["History"], data["MoreHistory"], data["HistoryLimit"] = history, more, modelHistoryLimit
	a.renderPage(w, r, name, modelBody, data)
}

// modelPick is the profile's Strongest or Weakest challenge, with the metric that picked it.
// Links holds more than one challenge when nothing tells them apart (the same solve rate and
// no Fewest tokens place, as with several unsolved ones).
type modelPick struct {
	Label, Detail string
	Links         []pickLink
}

type pickLink struct{ ID, URL string }

// pickText words a pick: by solve rate when that alone picks it, otherwise (a tie on solve
// rate) by its Fewest tokens board place.
func pickText(c modelChallengeRow, played []modelChallengeRow, strongest bool) modelPick {
	tied := 0
	p := modelPick{Label: "Weakest"}
	for _, o := range played {
		if o.rate == c.rate {
			tied++
			if c.TokensRank == "·" && o.TokensRank == "·" {
				p.Links = append(p.Links, pickLink{o.ID, o.BoardURL})
			}
		}
	}
	if len(p.Links) == 0 {
		p.Links = []pickLink{{c.ID, c.BoardURL}}
	}
	if strongest {
		p.Label = "Strongest"
	}
	if tied == 1 {
		p.Detail = c.RateText + " solved, its " + map[bool]string{true: "highest", false: "lowest"}[strongest] + " solve rate"
		return p
	}
	if tied == len(played) {
		p.Label = map[bool]string{true: "Best board place", false: "Worst board place"}[strongest]
	}
	p.Detail = c.RateText + " solved"
	switch {
	case len(p.Links) > 1:
		p.Detail += " each · tied"
	case c.TokensRank != "·":
		p.Detail += " · " + c.TokensRank + " fewest tokens"
	case c.Solved > 0:
		p.Detail += " · no Fewest tokens place"
	}
	return p
}

func anySolved(rows []modelChallengeRow) bool {
	for _, c := range rows {
		if c.Solved > 0 {
			return true
		}
	}
	return false
}

// modelFacts are the profile's header facts, from the model's newest graded benchmark run
// and its trace's model identity, with the thinking tag and context windows over its runs.
func (a *app) modelFacts(name string) (modelFacts, error) {
	var f modelFacts
	var id, digest, quant string
	var size, total, active sql.NullInt64
	var engine, hardware, setting sql.NullString
	e := a.db.QueryRow(`SELECT id,model_digest,model_quant,model_bytes,total_params,active_params,engine_version,hardware,think_setting FROM runs WHERE model_name=? AND track='benchmark' AND status IN ('passed','failed') ORDER BY submitted_at DESC,id DESC LIMIT 1`, name).Scan(&id, &digest, &quant, &size, &total, &active, &engine, &hardware, &setting)
	if e != nil {
		return f, e
	}
	var paramSize string
	var numCtx int64
	f.Family, f.Capabilities, paramSize, numCtx = identityFromTrace(a.c.dataDir, id)
	f.Quant, f.Size, f.Engine, f.Hardware, f.ThinkSetting = quant, formatModelBytes(size), orDot(engine), orDot(hardware), orDot(setting)
	if engine.Valid && engine.String != "" {
		f.Engine = "Ollama " + engine.String
	}
	f.Digest = strings.TrimPrefix(digest, "sha256:")
	if len(f.Digest) > 12 {
		f.Digest = f.Digest[:12]
	}
	switch {
	// Fewer active than total is not always experts: vision tensors and gemma's per-layer
	// embedding tables are counted in total but not run per token.
	case active.Valid && total.Valid && total.Int64 != active.Int64:
		f.Params, f.ParamsDetail = formatParams(total.Int64), formatParams(active.Int64)+" active per token"
	case active.Valid:
		f.Params, f.ParamsDetail = formatParams(active.Int64), "dense"
	case paramSize != "":
		f.Params, f.ParamsDetail = paramSize, "as Ollama reports it"
	default:
		f.Params, f.ParamsDetail = "not recorded", "parameter count not recorded"
	}
	if f.Family == "" {
		f.Family = "not recorded"
	}
	if f.Capabilities == "" {
		f.Capabilities = "capabilities not recorded"
	}
	if e = a.db.QueryRow(`SELECT count(DISTINCT model_digest),count(DISTINCT model_quant),COALESCE(max(COALESCE(thinking_seen,think)),0) FROM runs WHERE model_name=? AND track='benchmark' AND status IN ('passed','failed')`, name).Scan(&f.Digests, &f.Quants, &f.Thinking); e != nil {
		return f, e
	}
	// The context window is the challenge's: the harness default unless a challenge sets one.
	var lo, hi sql.NullInt64
	if e = a.db.QueryRow(`SELECT min(CASE WHEN c.context_window>0 THEN c.context_window ELSE ? END),max(CASE WHEN c.context_window>0 THEN c.context_window ELSE ? END) FROM runs r JOIN challenges c ON c.id=r.challenge_id WHERE r.model_name=? AND r.track='benchmark' AND r.status IN ('passed','failed')`, defaultContextWindow, defaultContextWindow, name).Scan(&lo, &hi); e != nil {
		return f, e
	}
	switch {
	case lo.Valid && lo.Int64 != hi.Int64:
		f.Context = contextLabel(lo.Int64) + " to " + contextLabel(hi.Int64) + " tokens"
	case lo.Valid:
		f.Context = contextLabel(lo.Int64) + " tokens"
	case numCtx > 0:
		f.Context = contextLabel(numCtx) + " tokens"
	default:
		f.Context = "not recorded"
	}
	return f, nil
}

// modelHistory lists the model's graded benchmark runs on every prompt, by challenge in the
// per-challenge table's order (ID), newest first within one. The cap keeps the newest runs.
func (a *app) modelHistory(name string) ([]modelRun, bool, error) {
	suites := suiteSizes(a.db)
	rows, e := a.db.Query(`SELECT r.id,r.challenge_id,r.status,r.seed,r.preset_id,r.preset_sha256,r.tokens_total,r.inference_ms,r.inference_source,r.machine_quiet,COALESCE(r.end_reason,''),r.submitted_at,r.public_passed,r.public_total,r.hidden_passed,r.hidden_total FROM runs r WHERE r.model_name=? AND r.track='benchmark' AND r.status IN ('passed','failed') ORDER BY r.submitted_at DESC,r.id DESC LIMIT ?`, name, modelHistoryLimit+1)
	if e != nil {
		return nil, false, e
	}
	defer rows.Close()
	var runs []modelRun
	more := false
	for rows.Next() {
		var x modelRun
		var status string
		var seed, ms, pp, pt, hp, ht sql.NullInt64
		var preset, sha, source sql.NullString
		var quiet sql.NullBool
		var tokens, stamp int64
		if e = rows.Scan(&x.RunID, &x.Challenge, &status, &seed, &preset, &sha, &tokens, &ms, &source, &quiet, &x.EndReason, &stamp, &pp, &pt, &hp, &ht); e != nil {
			return nil, false, e
		}
		if len(runs) == modelHistoryLimit {
			more = true
			break
		}
		x.Passed = status == "passed"
		var detail string
		x.Result, detail = displayResult(status, pp, pt, hp, ht, suites[x.Challenge])
		x.CouldNotRun = detail == couldNotRunDetail
		x.Seed = "none"
		if seed.Valid {
			x.Seed = fmt.Sprint(seed.Int64)
		}
		x.Prompt = presetLabel(preset.String)
		if preset.String != "custom" && sha.String != currentPresetSHA(preset.String) {
			x.Older = true
		}
		x.Tokens = formatCount(tokens)
		x.TimeText, x.Estimate = formatInference(ms, source)
		x.Machine = "not checked"
		if quiet.Valid {
			x.Machine = map[bool]string{true: "quiet", false: "busy"}[quiet.Bool]
		}
		if words, ok := endReasonShort[x.EndReason]; ok {
			x.EndReason = words
		} else if x.EndReason == "" {
			x.EndReason = "not recorded"
		}
		x.Nudges = nudgeCount(a.c.dataDir, x.RunID)
		x.Date = time.Unix(0, stamp).UTC().Format("2006-01-02")
		runs = append(runs, x)
	}
	if e = rows.Err(); e != nil {
		return nil, false, e
	}
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].Challenge < runs[j].Challenge })
	return runs, more, nil
}

// pickBody shows a Strongest or Weakest pick: one challenge large, or every tied one.
// scoreDefs are the Score cells the overall board and /bench share: the place, "=" and "tied"
// for a tie group, and the score with its 95% interval and rank range.
const scoreDefs = `{{define "place"}}{{if .Rank}}{{if .Tied}}<span class="tie-place" title="shares this place with another model">={{.Rank}}</span><small class="tie-note">tied</small>{{else}}{{.Rank}}{{end}}{{else}}<span class="muted" title="provisional: {{.Provisional}}">prov.</span>{{end}}{{end}}{{define "score"}}<span class="token-value mono">{{.ScoreText}}</span>{{with .IntervalText}}<small class="mono score-interval" title="95% interval of the score">{{.}}</small>{{end}}{{with .RankRangeText}}<small class="mono rank-range" title="95% range of the rank">{{.}}</small>{{end}}{{end}}`

const pickBody = `<dt>{{.Label}}</dt><dd{{if eq (len .Links) 1}} class="big"{{end}}>{{range $i, $l := .Links}}{{if $i}}, {{end}}<a class="cid" href="{{$l.URL}}">{{$l.ID}}</a>{{end}}</dd><dd>{{.Detail}}</dd>`

const overallBody = `<section id="overall" class="overall"><div class="section-head"><h2 class="section-label">Overall leaderboard</h2><span class="muted mono section-meta">current best · {{.Challenges}} challenges</span></div><div class="table-scroll" role="region" aria-label="Overall leaderboard" tabindex="0"><table class="fastest-table overall-table"><thead><tr><th>Rank</th><th>Model</th><th>Score /100</th><th>Solved</th><th title="fewest tokens and least compute, as a place on the boards">Efficiency</th><th title="median time, and the place on the Fastest boards">Speed</th><th>Challenges</th></tr></thead><tbody>{{range .Rows}}<tr{{if .Current}} class="current-model" aria-current="true"{{end}}><td>{{template "place" .}}</td><td class="model-name"><span class="model-line"><span class="model-dot c{{.Color}}" aria-hidden="true"></span><a class="model-link" href="{{.URL}}"><span>{{.Model}}</span></a></span>{{if .Think}} <span class="tag thinking">thinking</span>{{end}}{{if .Provisional}}<small class="provisional">provisional: {{.Provisional}}</small>{{end}}</td><td>{{template "score" .}}</td><td><span class="token-value mono">{{.RateText}}</span><small class="mono">{{.PercentText}} solved</small></td><td class="mono">{{if and .Solved .TokensPerSolve}}<span class="token-value">~{{.TokensPerSolve}}</span><small>tokens/solve</small>{{else if .Solved}}<span class="muted">solved</span>{{else}}<span class="muted">no solves</span>{{end}}<small class="board-place" title="100 is first on every Fewest tokens and Least compute board, 0 is last{{if .Solved}}; tokens {{.TokensText}}, compute {{.ComputeText}}{{end}}">board place {{.EfficiencyText}}/100</small></td><td class="mono">{{if .MedianTime}}<span class="token-value">{{.MedianTime}}</span><small>median</small>{{else if .Solved}}<span class="muted">no quiet run</span>{{else}}<span class="muted">no solves</span>{{end}}<small class="board-place" title="100 is first on every Fastest board, 0 is last">board place {{.SpeedText}}/100</small></td><td class="mono">{{.ChallengeText}}</td></tr>{{else}}<tr><td colspan="7">No benchmark runs yet.</td></tr>{{end}}</tbody></table></div><p class="board-explanation">Score is the pass rate on each challenge, averaged so every challenge weighs the same, out of 100. Under it are its <a href="/about#interval">95% interval</a> and the ranks the model could hold. A model is placed below another only when its whole 95% range is below that model's range, so models the runs cannot tell apart are <a href="/about#tied">tied</a> and share a place (=2). Efficiency and speed are board places (100 for first on a challenge board, 0 for last), shown but not scored. <a href="/about#scoring">How scoring works</a>{{if .Provisional}}<small>Provisional models are not yet run on every challenge, or have under {{.MinRuns}} runs on one; they are listed after the ranked ones.</small>{{end}}</p></section>`

const modelBody = `<div class="run-page model-page"><a class="mono" href="/bench">← back to benchmark</a><p class="eyebrow">model profile</p><h1>{{.Name}}</h1><div class="model-tags">{{if .Facts.Thinking}}<span class="tag thinking">thinking</span>{{end}}<span class="tag">{{.Facts.Quant}}</span>{{if ne .Facts.Family "not recorded"}}<span class="tag">{{.Facts.Family}}</span>{{end}}</div><section><h2 class="section-label">Overview</h2><dl class="summary-grid"><div><dt>Overall rank</dt><dd class="big">{{with .Me}}{{if .Rank}}{{if .Tied}}tied {{end}}#{{.Rank}} of {{$.Ranked}}{{else}}provisional{{end}}{{else}}unranked{{end}}</dd><dd>{{with .Me}}score {{.ScoreText}}, <a href="/about#interval">95% interval</a> {{.IntervalText}}{{if .Rank}} · <a href="/about#tied">{{.AboveText}}</a>{{end}}{{with .RankRangeText}} · {{.}}{{end}} · <a href="/#overall">overall board</a>{{else}}no runs on the current minimal prompt{{end}}</dd></div><div><dt>Solved</dt><dd class="big">{{with .Me}}{{.RateText}}{{else}}no runs{{end}}</dd><dd>{{with .Me}}{{.PercentText}} of runs · {{.Covered}} of {{.Total}} challenges run{{end}}</dd></div><div><dt>Parameters</dt><dd class="big">{{.Facts.Params}}</dd><dd>{{.Facts.ParamsDetail}}</dd></div><div><dt>Size on disk</dt><dd class="big">{{.Facts.Size}}</dd><dd>{{.Facts.Quant}} · digest {{.Facts.Digest}}{{if gt .Facts.Digests 1}} · {{.Facts.Digests}} digests{{end}}</dd></div><div><dt>Thinking</dt><dd class="big">{{if .Facts.Thinking}}yes{{else}}no{{end}}</dd><dd>{{if .Facts.Thinking}}a run showed thinking text{{else}}no run showed thinking text{{end}} · setting {{.Facts.ThinkSetting}}</dd></div><div><dt>Engine</dt><dd class="big">{{.Facts.Engine}}</dd><dd>{{.Facts.Hardware}}</dd></div><div><dt>Context window</dt><dd class="big">{{.Facts.Context}}</dd><dd>set by each challenge</dd></div><div><dt>Family</dt><dd class="big">{{.Facts.Family}}</dd><dd>{{.Facts.Capabilities}}</dd></div><div><dt><a href="/about#nudges">Nudges</a></dt><dd class="big">{{.Nudges}}</dd><dd>in {{.Nudged}} of {{.BoardRuns}} runs · {{.CapHits}} <a href="/about#cap-hit">cap {{if eq .CapHits 1}}hit{{else}}hits{{end}}</a> · {{.Timeouts}} {{if eq .Timeouts 1}}timeout{{else}}timeouts{{end}}</dd></div>{{with .Strongest}}<div>{{template "pick" .}}</div>{{end}}{{with .Weakest}}<div>{{template "pick" .}}</div>{{end}}</dl></section><section><h2 class="section-label">Per challenge</h2><div class="table-scroll" role="region" aria-label="Per challenge" tabindex="0"><table class="fastest-table model-challenges"><thead><tr><th>Challenge</th><th>Solved</th><th title="fastest solved run on a quiet machine">Best time</th><th title="median tokens of a solved run">Median tokens/solve</th><th>Least compute</th><th title="each board ranks the model's best run">Board rank · best run</th><th>Runs</th></tr></thead><tbody>{{range .Challenges}}<tr><td><a class="mono cid" href="{{.BoardURL}}">{{.ID}}</a><small>{{.Title}}</small></td><td><span class="token-value mono">{{.RateText}}</span></td><td class="mono">{{.BestTime}}</td><td class="mono">{{.TokensPerSolve}}</td><td class="mono">{{.LeastCompute}}</td><td class="mono board-ranks">{{if ne .TimeRank "·"}}<a href="{{.BoardURL}}?sort=time">{{.TimeRank}}</a> <span class="muted">fastest</span><br>{{end}}{{if ne .ComputeRank "·"}}<a href="{{.BoardURL}}?sort=compute">{{.ComputeRank}}</a> <span class="muted">least compute</span><br>{{else if and (not $.HasCompute) (ne .TokensRank "·")}}<span class="muted">compute: no size data</span><br>{{end}}{{if ne .TokensRank "·"}}<a href="{{.BoardURL}}?sort=tokens">{{.TokensRank}}</a> <span class="muted">fewest tokens</span>{{else if .Seeds}}<span class="muted">not solved</span>{{else}}<span class="muted">not run</span>{{end}}</td><td class="seed-runs">{{range .Seeds}}<a class="mono {{if .Passed}}good{{else}}bad{{end}}" href="/r/{{.RunID}}" title="{{.Label}}: {{if .Passed}}passed{{else}}failed{{end}}">{{if .Passed}}✓{{else}}✗{{end}}</a>{{else}}<span class="muted">no runs</span>{{end}}</td></tr>{{end}}</tbody></table></div><p class="board-explanation">Benchmark runs with the current minimal prompt, as on the challenge boards. Best time is the fastest solved run on a <a href="/about#quiet">quiet machine</a>; tokens/solve is the median tokens of a solved run, as on the home page. Least compute is the fewest nominal FLOPs of a solved run{{if not .HasCompute}}; it needs the model's parameter count, which is not recorded for this model{{end}}. Each mark is one seeded run.</p></section>{{template "overall" .Overall}}<section><h2 class="section-label">Run history</h2><div class="table-scroll" role="region" aria-label="Run history" tabindex="0"><table class="fastest-table history-table"><thead><tr><th>Date</th><th>Challenge</th><th>Result</th><th>Seed</th><th>Prompt</th><th>Inference</th><th>Tokens</th><th>Machine</th><th>Nudges</th><th>Ended</th><th>Run</th></tr></thead><tbody>{{range .History}}<tr><td class="mono">{{.Date}}</td><td><a class="mono cid" href="/c/{{.Challenge}}">{{.Challenge}}</a></td><td class="{{if .Passed}}good{{else}}bad{{end}}">{{if .CouldNotRun}}<a class="result-help" href="/about#could-not-run" title="the patch broke the build or the test setup">{{.Result}}</a>{{else}}{{.Result}}{{end}}</td><td class="mono">{{.Seed}}</td><td>{{.Prompt}}{{if .Older}}<small>older version</small>{{end}}</td><td class="mono">{{if .Estimate}}<span title="estimated from wall-clock latency; includes model load">{{.TimeText}}</span>{{else}}{{.TimeText}}{{end}}</td><td class="mono">{{.Tokens}}</td><td class="mono">{{.Machine}}</td><td class="mono">{{.Nudges}}</td><td class="mono">{{.EndReason}}</td><td><a href="/r/{{.RunID}}">View</a></td></tr>{{end}}</tbody></table></div>{{if .MoreHistory}}<p class="muted">The {{.HistoryLimit}} most recent runs.</p>{{end}}</section></div>`
