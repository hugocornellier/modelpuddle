package main

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A model's profile, /model/<name>: its facts, its place on the overall board, how it does on
// each challenge board, and every graded benchmark run it has. The name is the model tag as
// stored (modelURL builds the link); a name with no graded benchmark run is not found.

// modelHistoryPage is how many runs the run history shows at a time: a sweep can upload
// hundreds of runs per model, so the rest come in pages of this size (?offset=N).
const modelHistoryPage = 25

type modelChallengeRow struct {
	ID, Title, BoardURL                string
	RateText, BestTime, TokensPerSolve string
	LeastCompute                       string
	TokensRank, ComputeRank, TimeRank  string
	Graded, Solved                     int
	Repaired                           int    // of Solved, the runs solved only after the repair round
	Divider                            string // the divider row above this row, "" for none: the v2 challenges' head
	Pending                            string // an extra challenge the Score does not count yet: why, "" otherwise
	Seeds                              []modelSeed
}

// RepairNote is the solved cell's tooltip when some solves needed the repair round.
func (x modelChallengeRow) RepairNote() string { return repairNote(x.Repaired) }

type modelSeed struct {
	RunID, Label, Outcome string // Outcome: the mark's tooltip, "passed", or "failed" with why ("failed, wrong fix")
	Passed                bool
}

type modelRun struct {
	RunID, Date, Challenge, Result, Seed, Prompt string
	Help                                         resultHelp // the result's glossary link
	TimeText, Tokens, TokenSplit, Machine        string     // TokenSplit: "in X · out Y", as on the run page
	EndReason                                    string
	Nudges                                       int
	EndNote                                      string // passedAtStop for a passed run a cap or the clock ended
	Passed, Estimate, Older                      bool
	Fail                                         failReason // why a failed run failed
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

// runNudges caches each run's nudge count. A stored trace changes only on a repair upload,
// which drops its entry (submitRepair).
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
	offset := historyOffset(r)
	// ?part=runs is the next page of the run history alone, an HTML fragment that the Load
	// more button appends (theme.js); the rest of the profile is not worked out for it.
	if r.URL.Query().Get("part") == "runs" {
		history, e := a.modelHistory(name, offset)
		if e != nil {
			fail(w, 500, "model unavailable")
			return
		}
		renderHistoryFragment(w, history)
		return
	}
	overall, in, board, e := a.overallBoard(name)
	if e != nil {
		fail(w, 500, "model unavailable")
		return
	}
	data := map[string]any{"Name": name, "Badge": modelBadge{Family: familyOf(name), Colour: -1}}
	if badges, e := a.modelBadges(); e == nil {
		data["Badge"] = badges.of(name)
	}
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
	// The place says which round it is on: the home board's, or the qualifying round for a
	// model a v2 board does not place.
	data["PlaceLabel"] = "Leaderboard rank"
	if notes, ok := overall["Rounds"].(map[string]any); ok && notes != nil {
		if notes["Round"] != boardV2 || (me != nil && me.Qualifying) {
			data["PlaceLabel"] = "Qualifying place"
		}
	}
	data["Released"] = releasedText(name)

	facts, e := a.modelFacts(name)
	if e != nil {
		fail(w, 500, "model unavailable")
		return
	}
	data["Facts"] = facts
	if data["Effort"], e = a.modelEffort(name); e != nil {
		fail(w, 500, "model unavailable")
		return
	}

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
	// median tokens and the least compute. With timeAllSeeds on, a quiet solved run above the
	// seed limit (timedRuns) counts for the best time only.
	type agg struct {
		tokens         []int64
		bestMS, leanFL sql.NullInt64
		seeds          []modelSeed
	}
	per := map[string]*agg{}
	rows, e = a.db.Query(`SELECT r.id,r.challenge_id,r.status,r.seed,r.tokens_total,r.inference_ms,r.inference_source,r.machine_quiet,r.compute_flops,COALESCE(r.error_code,''),`+failColumns("r")+` FROM runs r WHERE r.model_name=? AND r.status IN ('passed','failed') AND `+timedRuns(a.boardRuns("r"))+` ORDER BY r.seed,r.submitted_at,r.id`, name)
	if e != nil {
		fail(w, 500, "model unavailable")
		return
	}
	for rows.Next() {
		var id, challenge, status, code string
		var seed, ms, flops sql.NullInt64
		var source sql.NullString
		var quiet sql.NullBool
		var tokens int64
		var facts failFacts
		if e = rows.Scan(append([]any{&id, &challenge, &status, &seed, &tokens, &ms, &source, &quiet, &flops, &code}, facts.scanFail()...)...); e != nil {
			break
		}
		g := per[challenge]
		if g == nil {
			g = &agg{}
			per[challenge] = g
		}
		if aboveSeedLimit(seed) { // passed and quiet, with a measured time
			if !g.bestMS.Valid || ms.Int64 < g.bestMS.Int64 {
				g.bestMS = ms
			}
			continue
		}
		label := "run"
		if seed.Valid {
			label = fmt.Sprintf("seed %d", seed.Int64)
		}
		outcome := status
		facts.runCaps(a.c.dataDir, id)
		if why := failReasonOf(facts); why.Kind != "" {
			outcome += ", " + strings.ToLower(why.Label)
		}
		if status == "failed" && code == "no_patch" {
			outcome += ", no patch: " + editsOf(a.c.dataDir, id).noPatchWhy()
		}
		g.seeds = append(g.seeds, modelSeed{RunID: id, Label: label, Outcome: outcome, Passed: status == "passed"})
		if status == "passed" {
			g.tokens = append(g.tokens, tokens)
			if quiet.Valid && quiet.Bool && ms.Valid && source.String == "measured" && (!g.bestMS.Valid || ms.Int64 < g.bestMS.Int64) {
				g.bestMS = ms
			}
			if flops.Valid && (!g.leanFL.Valid || flops.Int64 < g.leanFL.Int64) {
				g.leanFL = flops
			}
		}
	}
	rows.Close()
	if e != nil || rows.Err() != nil {
		fail(w, 500, "model unavailable")
		return
	}
	var challenges []modelChallengeRow
	row := func(id string, in overallInput) modelChallengeRow {
		n := in.Counts[name][id]
		// Every cell says in words why it has no value.
		x := modelChallengeRow{ID: id, Title: titles[id], BoardURL: "/c/" + id, Graded: n.Graded, Solved: n.Solved, Repaired: n.Repaired, RateText: "not run", BestTime: "not run", TokensPerSolve: "not run", LeastCompute: "not run"}
		if n.Graded > 0 {
			x.RateText = fmt.Sprintf("%d/%d", n.Solved, n.Graded)
			x.BestTime, x.TokensPerSolve, x.LeastCompute = "not solved", "not solved", "not solved"
		}
		if g := per[id]; g != nil {
			x.Seeds = g.seeds
			if len(g.tokens) > 0 {
				x.TokensPerSolve, x.BestTime, x.LeastCompute = formatCount(median(g.tokens)), "no quiet run", "n/a, size unknown"
				if g.bestMS.Valid {
					x.BestTime, _ = formatInference(g.bestMS, sql.NullString{String: "measured", Valid: true})
				}
				if g.leanFL.Valid {
					x.LeastCompute = formatCompute(g.leanFL)
				}
			}
		}
		tokens, compute, fastest := in.Boards["tokens"][id], in.Boards["compute"][id], in.Boards["time"][id]
		x.TokensRank = ordinalRank(placeOn(tokens, name), len(tokens))
		x.ComputeRank = ordinalRank(placeOn(compute, name), len(compute))
		x.TimeRank = ordinalRank(placeOn(fastest, name), len(fastest))
		return x
	}
	for _, id := range in.Challenges {
		challenges = append(challenges, row(id, in))
	}
	// The extra challenges (PUDDLE_V2_EXTRA) the model has graded runs on: the Solved card
	// counts them (splitExtra), so the table lists them too, in id order with the rest. One
	// the Score does not count yet (under overallMinRuns runs) says so.
	if in.Extra != nil {
		for _, id := range v2Config.Extra {
			if in.Counts[name][id].Graded == 0 {
				continue
			}
			x := row(id, in)
			if !slices.Contains(in.Extra[name], id) {
				x.Pending = fmt.Sprintf("not in the Score until %d runs", overallMinRuns)
			}
			challenges = append(challenges, x)
		}
		slices.SortStableFunc(challenges, func(a, b modelChallengeRow) int { return strings.Compare(a.ID, b.ID) })
	}
	// While the home board ranks the qualifying round, a model in its top cut also gets the
	// new v2 challenges, under a divider that says how many it has done; one it has not run
	// yet is "to go".
	home := len(challenges)
	if v2On() && me != nil {
		r, e := a.loadRounds()
		if e != nil {
			fail(w, 500, "model unavailable")
			return
		}
		if !r.Live && r.New > 0 && (r.inCut(name) || r.complete(name)) {
			for _, id := range r.V2 {
				if slices.Contains(r.Qualifying, id) {
					continue
				}
				x := row(id, r.v2In)
				if x.Graded == 0 {
					x.RateText, x.BestTime, x.TokensPerSolve, x.LeastCompute = "to go", "to go", "to go", "to go"
				}
				if len(challenges) == home {
					done := r.newDone(name)
					x.Divider = fmt.Sprintf("v2: %d new %s, only the qualifying round's top %d run them. %d done, %d to go.", r.New, plural(r.New, "challenge", "challenges"), v2Config.Cut, done, r.New-done)
				}
				challenges = append(challenges, x)
			}
		}
	}
	data["Challenges"] = challenges
	// Compute needs the model's active parameter count: without it the column, the board
	// ranks say n/a, and the note under the table says why once (noActiveParams).
	hasCompute := in.HasParams[name]
	for _, c := range challenges {
		hasCompute = hasCompute || c.ComputeRank != "·"
	}
	data["HasCompute"] = hasCompute

	history, e := a.modelHistory(name, offset)
	if e != nil {
		fail(w, 500, "model unavailable")
		return
	}
	data["History"] = history
	a.renderPage(w, r, modelDisplayName(name), modelBody, data)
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
		f.Params, f.ParamsDetail = paramSize, "total, as Ollama reports it; "+noActiveParams
	default:
		f.Params, f.ParamsDetail = "not recorded", "Ollama reported no size; "+noActiveParams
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
	// The context window is the challenge's: the run's harness default unless a challenge sets
	// one (16,384 tokens before 0.3.5-dev, 65,536 from it).
	var lo, hi sql.NullInt64
	window := "CASE WHEN c.context_window>0 THEN c.context_window " + harnessWindowCase() + " ELSE ? END"
	if e = a.db.QueryRow(`SELECT min(`+window+`),max(`+window+`) FROM runs r JOIN challenges c ON c.id=r.challenge_id WHERE r.model_name=? AND r.track='benchmark' AND r.status IN ('passed','failed')`, defaultContextWindow, defaultContextWindow, name).Scan(&lo, &hi); e != nil {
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

// historyPage is one page of a model's run history: the runs from Offset, and the links to the
// next page (Next is 0 when no run is left).
type historyPage struct {
	Runs                           []modelRun
	Offset, Total, Next            int
	Note, LeftText                 string // Note: which runs a page after the first shows
	PageURL, FragmentURL, FirstURL string
}

// historyOffset is the ?offset=N of a run history page: 0 unless it is a whole number.
func historyOffset(r *http.Request) int {
	n, e := strconv.Atoi(r.URL.Query().Get("offset"))
	if e != nil || n < 0 {
		return 0
	}
	return n
}

// renderHistoryFragment writes one page of the run history alone: its rows in a table, for
// theme.js to move into the profile's table, and the Load more line when runs are left.
func renderHistoryFragment(w http.ResponseWriter, page historyPage) {
	t := template.Must(template.New("runs").Funcs(pageFuncs).Parse(`<table><tbody>{{template "historyRows" .Runs}}</tbody></table>{{template "historyMore" .}}` + historyDefs))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Robots-Tag", "noindex")
	t.Execute(w, page)
}

// modelHistory lists one page of the model's graded benchmark runs on every prompt, from
// offset: by challenge in the per-challenge table's order (ID), newest first within one.
func (a *app) modelHistory(name string, offset int) (historyPage, error) {
	page := historyPage{Offset: offset, FirstURL: modelURL(name) + "#runs"}
	if e := a.db.QueryRow(`SELECT count(*) FROM runs r WHERE r.model_name=? AND r.track='benchmark' AND r.status IN ('passed','failed')`, name).Scan(&page.Total); e != nil {
		return page, e
	}
	suites := suiteSizes(a.db)
	rows, e := a.db.Query(`SELECT r.id,r.challenge_id,r.status,r.seed,r.preset_id,r.preset_sha256,r.tokens_in,r.tokens_out,r.tokens_total,r.inference_ms,r.inference_source,r.machine_quiet,COALESCE(r.end_reason,''),COALESCE(r.error_code,''),r.submitted_at,r.public_passed,r.public_total,r.hidden_passed,r.hidden_total,`+failColumns("r")+` FROM runs r WHERE r.model_name=? AND r.track='benchmark' AND r.status IN ('passed','failed') ORDER BY r.challenge_id,r.submitted_at DESC,r.id DESC LIMIT ? OFFSET ?`, name, modelHistoryPage, offset)
	if e != nil {
		return page, e
	}
	defer rows.Close()
	for rows.Next() {
		var x modelRun
		var status, code string
		var seed, ms, pp, pt, hp, ht sql.NullInt64
		var preset, sha, source sql.NullString
		var quiet sql.NullBool
		var in, out, tokens, stamp int64
		var facts failFacts
		if e = rows.Scan(append([]any{&x.RunID, &x.Challenge, &status, &seed, &preset, &sha, &in, &out, &tokens, &ms, &source, &quiet, &x.EndReason, &code, &stamp, &pp, &pt, &hp, &ht}, facts.scanFail()...)...); e != nil {
			return page, e
		}
		x.Passed = status == "passed"
		o := outcomeOf(status, code, pp, pt, hp, ht, suites[x.Challenge], editsOf(a.c.dataDir, x.RunID))
		x.Result, x.Help = o.Result, o.Help
		facts.runCaps(a.c.dataDir, x.RunID)
		x.Fail = failReasonOf(facts)
		x.Seed = "none"
		if seed.Valid {
			x.Seed = fmt.Sprint(seed.Int64)
		}
		x.Prompt = presetLabel(preset.String)
		if preset.String != "custom" && sha.String != currentPresetSHA(preset.String) {
			x.Older = true
		}
		x.Tokens, x.TokenSplit = formatCount(tokens), "in "+formatCount(in)+" · out "+formatCount(out)
		x.TimeText, x.Estimate = formatInference(ms, source)
		x.Machine = "not checked"
		if quiet.Valid {
			x.Machine = map[bool]string{true: "quiet", false: "busy"}[quiet.Bool]
		}
		if x.Passed && x.EndReason != "done" && x.EndReason != "" {
			x.EndNote = passedAtStop
		}
		if words, ok := endReasonShort[x.EndReason]; ok {
			x.EndReason = words
		} else if x.EndReason == "" {
			x.EndReason = "not recorded"
		}
		x.Nudges = nudgeCount(a.c.dataDir, x.RunID)
		x.Date = time.Unix(0, stamp).UTC().Format("2006-01-02")
		page.Runs = append(page.Runs, x)
	}
	if e = rows.Err(); e != nil {
		return page, e
	}
	if end := offset + len(page.Runs); end < page.Total {
		page.Next = end
		left := page.Total - end
		page.LeftText = fmt.Sprintf("%d more %s", left, plural(left, "run", "runs"))
		page.PageURL = fmt.Sprintf("%s?offset=%d#runs", modelURL(name), end)
		page.FragmentURL = fmt.Sprintf("%s?offset=%d&part=runs", modelURL(name), end)
	}
	switch {
	case offset == 0:
	case len(page.Runs) == 0:
		page.Note = fmt.Sprintf("No runs after run %d: the model has %d.", offset, page.Total)
	default:
		page.Note = fmt.Sprintf("Runs %d to %d of %d.", offset+1, offset+len(page.Runs), page.Total)
	}
	return page, nil
}

// historyDefs are the run history's rows and its Load more line, shared by the profile and the
// ?part=runs fragment. Without JavaScript the button is a plain link to the next page.
const historyDefs = `{{define "historyRows"}}{{range .}}<tr data-run="{{.RunID}}"><td class="mono">{{.Date}}</td><td><a class="mono cid" href="/c/{{.Challenge}}">{{.Challenge}}</a></td><td class="{{if .Passed}}good{{else}}bad{{end}}">{{if .Help.Anchor}}<a class="result-help" href="/about#{{.Help.Anchor}}" title="{{.Help.Title}}">{{.Result}}</a>{{else}}{{.Result}}{{end}}{{with .Fail}}{{if .Label}}<small title="{{.Detail}}">{{.Label}}</small>{{end}}{{end}}</td><td class="mono">{{.Seed}}</td><td>{{.Prompt}}{{if .Older}}<small>older version</small>{{end}}</td><td class="mono">{{if .Estimate}}<span title="estimated from wall-clock latency; includes model load">{{.TimeText}}</span>{{else}}{{.TimeText}}{{end}}</td><td class="mono">{{.Tokens}}<small class="token-io">{{.TokenSplit}}</small></td><td class="mono">{{.Machine}}</td><td class="mono">{{.Nudges}}</td><td class="mono">{{.EndReason}}{{with .EndNote}}<small class="end-note">{{.}}</small>{{end}}</td><td><a href="/r/{{.RunID}}">View</a></td></tr>{{end}}{{end}}{{define "historyMore"}}{{if .Next}}<p class="history-more" data-history-more><a class="button load-more" href="{{.PageURL}}" data-fragment="{{.FragmentURL}}">Load more</a><span class="muted">{{.LeftText}}</span></p>{{end}}{{end}}`

// scoreDefs are the Score cells the overall board and /bench share: the place ("=" for a tie
// group); and the score, one plain number. The interval and rank range are on the profile.
const scoreDefs = `{{define "place"}}{{if .Rank}}<span class="place{{if .Tied}} tie-place{{end}}" title="{{.PlaceTitle}}">{{if .Tied}}={{end}}{{.Rank}}</span>{{else}}<span class="muted" title="provisional: {{.ProvisionalDetail}}">prov.</span>{{end}}{{end}}{{define "peak"}}{{with .}}<span title="{{.Title}}">{{.Text}}</span>{{template "peakContext" .}}{{else}}{{template "peakUnknown"}}{{end}}{{end}}{{define "peakValue"}}{{with .}}<span class="token-value" title="{{.Title}}">{{.Text}}</span>{{else}}{{template "peakUnknown"}}{{end}}{{end}}{{define "peakContext"}}<small>at {{.ContextText}} context</small>{{end}}{{define "peakUnknown"}}<a href="/about#peak-memory" target="_top" title="peak memory not measured yet for this model; it is never estimated">n/a</a>{{end}}{{define "score"}}<span class="token-value mono">{{.ScoreText}}</span>{{end}}`

var overallBody = `<section id="overall" class="overall"><div class="section-head help-head"><h2 class="section-label table-title">{{template "boardTitle" .Rounds}}</h2>` + helpTip("scoring", "How scoring works", "scoring") + `</div>{{with .Rounds}}{{template "roundNote" .}}{{end}}{{with .SizeTabs}}<nav class="tabs size-tabs" aria-label="Model size">{{range .}}<a href="{{.URL}}"{{if .Selected}} aria-current="page"{{else}} data-turbo-preload{{end}}>{{.Name}}</a>{{end}}</nav>{{end}}{{with .SizeExplanation}}<p class="board-explanation">{{.}}</p>{{end}}{{with .Empty}}<p class="board-note">{{.}}</p>{{else}}<div class="table-scroll" role="region" aria-label="{{template "boardTitle" .Rounds}}" tabindex="0"><table class="fastest-table overall-table score-board"><thead><tr><th>Place</th><th>Model</th><th title="{{scoreMeaning}}">Score</th><th>Solved</th><th title="{{typicalMeaning}}">Speed</th><th title="{{computeMeaning}}">Compute</th><th title="{{peakMeaning}}">Peak memory</th></tr></thead><tbody>{{with .Rounds}}{{if and (eq .Round "v2") (not .Complete)}}<tr class="unranked-head"><td colspan="7"><span class="unranked-note">No model has finished v2 yet.</span></td></tr>{{end}}{{end}}{{range .Rows}}{{with .Divider}}<tr class="unranked-head"><td colspan="7"><span class="unranked-note">{{.}}</span></td></tr>{{end}}<tr{{if .Current}} class="current-model" aria-current="true"{{end}}><td>{{if .Running}}<span class="muted" title="{{.LiveTitle}}">live</span>{{else if and .Qualifying .QualPlace}}<span class="muted" title="not placed on the v2 board; qualifying place {{.QualPlace}}" aria-label="not placed on the v2 board">-</span>{{else}}{{template "place" .}}{{end}}</td><td class="model-name"><span class="model-line">{{badge .Badge}}<a class="model-link" href="{{.URL}}"><span{{with modelAliasTag .Model}} title="Ollama tag: {{.}}"{{end}}>{{modelName .Model}}</span></a></span>{{with .Effort}}<small class="stage effort-level">{{.}}</small>{{end}}{{if .Provisional}}<small class="provisional">provisional: {{cids .ProvisionalDetail}}</small>{{end}}{{if .StageLine}}<small class="stage"><span class="wide-text">{{.StageLine}}</span><span class="narrow-text">{{.StageLineShort}}</span></small>{{end}}</td><td>{{template "score" .}}{{if .Qualifying}}<small>qualifying</small>{{end}}</td><td{{with .SolvedTitle}} title="{{.}}"{{end}}><span class="token-value mono">{{.RateText}}</span><small class="mono">{{.PercentText}} {{if .Qualifying}}in qualifying{{else}}solved{{end}}</small></td><td class="mono">{{if .TypicalTime}}<span class="token-value" title="{{.TimeTitle}}">{{.TypicalTime}}</span><small title="{{.TimeTitle}}">{{if .Qualifying}}qualifying avg{{else}}avg per solve{{end}}</small>{{else if .Solved}}<span class="muted">no quiet run</span>{{else}}<span class="muted">no solves</span>{{end}}</td><td class="mono">{{if and .Solved .TypicalCompute}}<span class="token-value" title="{{.ComputeTitle}}">{{.TypicalCompute}}</span><small title="{{.ComputeTitle}}">{{if .Qualifying}}qualifying avg{{else}}avg per solve{{end}}</small>{{else if .Solved}}<span class="muted" title="{{noActiveParams}}, so the model's compute cannot be worked out">n/a, size unknown</span>{{else}}<span class="muted">no solves</span>{{end}}</td><td class="mono">{{template "peakValue" .Peak}}</td></tr>{{else}}<tr><td colspan="7">No benchmark runs yet.</td></tr>{{end}}</tbody></table></div>{{end}}{{if .SeeMore}}<p class="board-more"><a class="see-more" href="/leaderboard">See more</a></p>{{end}}{{with .Pager}}<nav class="pager" aria-label="Leaderboard pages">{{if gt .Pages 1}}<span class="pager-pages">{{if .Prev}}<a href="{{.Prev}}" rel="prev" data-turbo-preload>← Previous</a>{{else}}<span class="muted">← Previous</span>{{end}}<span class="mono">Page {{.Page}} of {{.Pages}}</span>{{if .Next}}<a href="{{.Next}}" rel="next" data-turbo-preload>Next →</a>{{else}}<span class="muted">Next →</span>{{end}}</span>{{end}}<span class="pager-per"><span class="muted">Per page</span>{{range .Sizes}}{{if .Current}}<span class="mono" aria-current="true">{{.Label}}</span>{{else}}<a class="mono" href="{{.URL}}" data-turbo-preload>{{.Label}}</a>{{end}}{{end}}</span><span class="muted mono">{{.First}} to {{.Last}} of {{.Total}} models</span></nav>{{end}}` + helpDialog("scoring", "How scoring works", `<p>Score: the share of runs solved, averaged over the challenges, comes first. Each challenge counts the same. A task solved on the first try counts 1, solved after the one repair counts {{repairCredit}}.{{with partialCredit}} A task not solved counts up to {{.}}, by the share of hidden tests it passes beyond those the untouched code passes. It is still a failed run everywhere else.{{end}}</p><p>Then speed, compute and peak memory move it by up to 10%, each counting a third. So models that solve as much are ordered by how efficient they are. The top Score is 99.99.</p><p>Same Score, <a href="/about#tied">same place</a> (=2). The next place skips a number. Each model's profile shows its <a href="/about#interval">margin of error</a>.</p><p>Speed time: the typical time per challenge, averaged so each challenge counts the same. One long challenge does not hide the rest. Only <a href="/about#quiet">quiet-machine</a> runs count.</p><p>Compute: the typical <a href="/about#compute">nominal FLOPs</a> per solve, 2 × active parameters × tokens. It is averaged per challenge the same way.</p><p><a href="/about#peak-memory">Peak memory</a> is what the loaded model uses at the bench's context length. That is more than its file size.</p>{{with .Rounds}}<p>Rounds: models run the <a href="/about#qualifying">qualifying round</a> first, and the top {{.Cut}} go on to <a href="/about#v2">v2</a>. A v2 Score counts every v2 challenge, the qualifying ones included.</p>{{end}}{{if .Provisional}}<p>Provisional models are not yet run on every {{if .Rounds}}qualifying {{end}}challenge, or have fewer than {{.MinRuns}} runs on one. They come after the ranked models.</p>{{end}}{{if .SizeUnknown}}<p>n/a, size unknown: no official active parameter count is known for the model. So it has no compute figure, and its efficiency uses speed and peak memory only.</p>{{end}}{{if .PeakUnknown}}<p>Peak memory n/a: not measured yet for this model. It is never estimated, and the model's efficiency leaves it out.</p>{{end}}{{if .Efforts}}<p>A model run at several <a href="/about#effort">reasoning effort levels</a> has one row, at its best level, named under it. Levels are never pooled.</p>{{end}}<p class="info-more"><a href="/about#scoring">Full details</a></p>`) + `</section>`

// roundNote is the line under the overall board's heading with rounds (v2board.go): which round
// the board ranks and how v2 is going.
const roundNote = `{{define "boardTitle"}}{{with .}}{{if eq .Asked "qualifying"}}Qualifying round{{else if eq .Asked "v2"}}v2 leaderboard{{else}}Leaderboard{{end}}{{else}}Leaderboard{{end}} (coding general){{end}}{{define "roundNote"}}{{if and (eq .Round "v2") .MainBoard}}{{else}}<p class="board-note">{{if eq .Round "v2"}}Ranked on <a href="/about#v2">v2</a>: {{.V2Count}} challenges, the {{.QualifyingCount}} qualifying ones and {{.New}} new. Only the top {{.Cut}} of the <a href="/leaderboard/qualifying{{with .SizeQuery}}{{.}}{{end}}">qualifying round</a> run the new ones.{{if .Extra}} A challenge added later counts in a model's Score once it has {{.MinRuns}} graded runs on it.{{end}}{{if not .Live}} Not on the home page until a model has finished v2.{{end}}{{else}}Ranked on the <a href="/about#qualifying">qualifying round</a>: {{.QualifyingCount}} challenges. The top {{.Cut}} go on to <a href="/about#v2">v2</a>{{if .New}}, which adds {{.New}} new challenges{{end}}.{{if eq .Asked "home"}} This board switches to v2 once a model has finished v2. <a href="/leaderboard/v2{{with .SizeQuery}}{{.}}{{end}}">v2 board so far</a>{{else}} <a href="/leaderboard{{with .SizeQuery}}{{.}}{{end}}">Main leaderboard</a> · <a href="/leaderboard/v2{{with .SizeQuery}}{{.}}{{end}}">v2 board</a>{{end}}{{end}}</p>{{end}}{{end}}`

var modelBody = `<div class="run-page model-page"><div class="model-head">{{badgeSized .Badge "large"}}<div><h1>{{modelName .Name}}</h1><p class="model-maker">{{familyTitle .Badge.Family}}{{with modelAliasTag .Name}}<small>Ollama tag: <span class="mono">{{.}}</span></small>{{end}}</p></div></div><div class="model-tags">{{if .Facts.Thinking}}<span class="tag thinking">thinking</span>{{end}}<span class="tag">{{.Facts.Quant}}</span>{{if ne .Facts.Family "not recorded"}}<span class="tag">{{.Facts.Family}}</span>{{end}}</div><section class="model-overview" aria-label="Overview"><dl class="summary-grid overview-grid"><div><dt>{{.PlaceLabel}}</dt>{{with .Me}}{{if .Rank}}<dd class="big rank-value{{if eq .Rank 1}} rank-first{{end}}" title="{{.PlaceTitle}}"><span class="rank-hash">{{if .Tied}}={{end}}#</span><span class="rank-num">{{.Rank}}</span></dd>{{else if and .Qualifying .QualPlace}}<dd class="big rank-value" title="{{.PlaceTitle}}"><span class="rank-hash">#</span><span class="rank-num">{{.QualPlace}}</span></dd>{{else}}<dd class="big"><a href="/about#provisional">provisional</a></dd>{{end}}{{else}}<dd class="big">not placed</dd>{{end}}</div><div><dt>Solved</dt><dd class="big">{{with .Me}}{{.RateText}}{{else}}no runs{{end}}</dd></div><div><dt>Parameters</dt><dd class="big">{{.Facts.Params}}</dd></div><div><dt>Size on disk</dt><dd class="big">{{.Facts.Size}}</dd></div><div><dt>Context window</dt><dd class="big">{{.Facts.Context}}</dd></div>{{with .Released}}<div><dt>Released</dt><dd class="big">{{.}}</dd></div>{{end}}</dl></section>` + effortBody + `<section><div class="help-head"><h2 class="section-label table-title">Per challenge</h2>` + helpTip("columns", "What the columns mean", "glossary") + `</div><div class="table-scroll" role="region" aria-label="Per challenge" tabindex="0"><table class="fastest-table model-challenges"><thead><tr><th>Challenge</th><th>Solved</th><th title="fastest solved run on a quiet machine">Best time</th><th title="median tokens of a solved run">Median tokens/solve</th><th>Least compute</th><th title="each board ranks the model's best run">Board rank · best run</th><th>Runs</th></tr></thead><tbody>{{range .Challenges}}{{with .Divider}}<tr class="unranked-head"><td colspan="7"><span class="unranked-note">{{.}}</span></td></tr>{{end}}<tr><td><a class="mono cid" href="{{.BoardURL}}">{{.ID}}</a><small>{{.Title}}</small></td><td{{with .RepairNote}} title="{{.}}"{{end}}><span class="token-value mono">{{.RateText}}</span>{{with .Pending}}<small class="muted">{{.}}</small>{{end}}</td><td class="mono">{{.BestTime}}</td><td class="mono">{{.TokensPerSolve}}</td><td class="mono">{{.LeastCompute}}</td><td class="mono board-ranks">{{if ne .TimeRank "·"}}<a href="{{.BoardURL}}?sort=time">{{.TimeRank}}</a> <span class="muted">fastest</span><br>{{end}}{{if ne .ComputeRank "·"}}<a href="{{.BoardURL}}?sort=compute">{{.ComputeRank}}</a> <span class="muted">least compute</span><br>{{else if and (not $.HasCompute) (ne .TokensRank "·")}}<span class="muted">least compute n/a</span><br>{{end}}{{if ne .TokensRank "·"}}<a href="{{.BoardURL}}?sort=tokens">{{.TokensRank}}</a> <span class="muted">fewest tokens</span>{{else if .Seeds}}<span class="muted">not solved</span>{{else}}<span class="muted">not run</span>{{end}}</td><td class="seed-runs">{{range .Seeds}}<a class="mono {{if .Passed}}good{{else}}bad{{end}}" href="/r/{{.RunID}}" title="{{.Label}}: {{.Outcome}}">{{if .Passed}}✓{{else}}✗{{end}}</a>{{else}}<span class="muted">no runs</span>{{end}}</td></tr>{{end}}</tbody></table></div>` + helpDialog("columns", "What the columns mean", `<p>Runs with the current minimal prompt, as on the challenge boards. Each mark is one seeded run.</p><p>Best time: the fastest solved run on a <a href="/about#quiet">quiet machine</a>.</p><p>Median tokens/solve: the median <a href="/about#tokens">tokens</a> of a solved run. Shown for detail: tokens are not scored on their own.</p><p>Least compute: the fewest <a href="/about#compute">nominal FLOPs</a> of a solved run.{{if not .HasCompute}} It needs the model's active parameter count. This model's count is unknown, so it is n/a, size unknown.{{end}}</p>`) + `</section><section id="runs"><h2 class="section-label table-title">Run history</h2>{{with .History.Note}}<p class="board-note">{{.}} <a href="{{$.History.FirstURL}}">From the first run</a></p>{{end}}<div class="table-scroll" role="region" aria-label="Run history" tabindex="0"><table class="fastest-table history-table"><thead><tr><th>Date (UTC)</th><th>Challenge</th><th>Result</th><th>Seed</th><th>Prompt</th><th>Inference</th><th>Tokens</th><th>Machine</th><th>Nudges</th><th>Ended</th><th>Run</th></tr></thead><tbody data-history-rows>{{template "historyRows" .History.Runs}}</tbody></table></div>{{template "historyMore" .History}}</section></div>`

// harnessWindowCase is the SQL "WHEN" branches giving, by r.harness_version, the window of a
// harness whose default num_ctx is not defaultContextWindow (harnessBases).
func harnessWindowCase() string {
	var versions []string
	for v, b := range harnessBases {
		if b.NumCtx != defaultContextWindow {
			versions = append(versions, v)
		}
	}
	slices.Sort(versions)
	var out []string
	for _, v := range versions {
		out = append(out, fmt.Sprintf("WHEN r.harness_version='%s' THEN %d", v, harnessBases[v].NumCtx))
	}
	return strings.Join(out, " ")
}
