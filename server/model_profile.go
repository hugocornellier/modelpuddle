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
	"slices"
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
	Repaired                           int    // of Solved, the runs solved only after the repair round
	Divider                            string // the divider row above this row, "" for none: the v2 challenges' head
	Seeds                              []modelSeed
	rate                               float64
}

// RepairNote is the solved cell's tooltip when some solves needed the repair round.
func (x modelChallengeRow) RepairNote() string { return repairNote(x.Repaired) }

type modelSeed struct {
	RunID, Label, Outcome string // Outcome: the mark's tooltip, "passed", "failed" or "failed, no patch"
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
	overall, in, board, e := a.overallBoard(name)
	if e != nil {
		fail(w, 500, "model unavailable")
		return
	}
	data := map[string]any{"Name": name, "Overall": overall, "Badge": modelBadge{Family: familyOf(name), Colour: -1}}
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
	data["PlaceLabel"] = "Overall place"
	if notes, ok := overall["Rounds"].(map[string]any); ok && notes != nil {
		data["PlaceLabel"] = "Qualifying place"
		if notes["Round"] == boardV2 && (me == nil || !me.Qualifying) {
			data["PlaceLabel"] = "v2 place"
		}
	}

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
	peaks, _, e := peakMemories(a.db)
	if e != nil {
		fail(w, 500, "model unavailable")
		return
	}
	if p, ok := peaks[peakKey(name)]; ok {
		data["Peak"] = &p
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
	// median tokens and the least compute.
	type agg struct {
		tokens         []int64
		bestMS, leanFL sql.NullInt64
		seeds          []modelSeed
	}
	per := map[string]*agg{}
	var nudges, nudged, capHits, timeouts, boardRunsN int
	var first firstTry // the first-try record, and the solves that needed the repair round
	rows, e = a.db.Query(`SELECT r.id,r.challenge_id,r.status,r.seed,r.tokens_total,r.inference_ms,r.inference_source,r.machine_quiet,r.compute_flops,COALESCE(r.end_reason,''),COALESCE(r.error_code,''),COALESCE(r.attempt1_status,r.status),COALESCE(r.repair_state,'') FROM runs r WHERE r.model_name=? AND r.status IN ('passed','failed') AND `+a.boardRuns("r")+` ORDER BY r.seed,r.submitted_at,r.id`, name)
	if e != nil {
		fail(w, 500, "model unavailable")
		return
	}
	for rows.Next() {
		var id, challenge, status, end, code, firstStatus, repairState string
		var seed, ms, flops sql.NullInt64
		var source sql.NullString
		var quiet sql.NullBool
		var tokens int64
		if e = rows.Scan(&id, &challenge, &status, &seed, &tokens, &ms, &source, &quiet, &flops, &end, &code, &firstStatus, &repairState); e != nil {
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
		outcome := status
		if status == "failed" && code == "no_patch" {
			outcome = "failed, no patch: " + editsOf(a.c.dataDir, id).noPatchWhy()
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
		boardRunsN++
		first.Graded++
		if firstStatus == "passed" {
			first.Solved++
		}
		if repairState == "graded" {
			first.Repaired++
			if status == "passed" && firstStatus != "passed" {
				first.RepairedSolved++
			}
		}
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
	row := func(id string, in overallInput) modelChallengeRow {
		n := in.Counts[name][id]
		// Every cell says in words why it has no value.
		x := modelChallengeRow{ID: id, Title: titles[id], BoardURL: "/c/" + id, Graded: n.Graded, Solved: n.Solved, Repaired: n.Repaired, RateText: "not run", BestTime: "not run", TokensPerSolve: "not run", LeastCompute: "not run"}
		if n.Graded > 0 {
			x.RateText = fmt.Sprintf("%d/%d", n.Solved, n.Graded)
			x.rate = float64(n.Solved) / float64(n.Graded)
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
	// While the home board ranks the qualifying round, a model in its top cut also gets the
	// new v2 challenges, under a divider that says how many it has done; one it has not run
	// yet is "to go". They stay out of the Strongest and Weakest picks, which cover the home
	// board's challenges.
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
	// Strongest and weakest: the highest and lowest solve rate. Challenges that share it are
	// named as tied, never split by a hidden tie-break. When every challenge has the same rate
	// (or only one was run) the two would be the same card, so one card says so instead.
	var played []modelChallengeRow
	for _, c := range challenges[:home] {
		if c.Graded > 0 {
			played = append(played, c)
		}
	}
	if len(played) > 0 {
		strongest := ratePick(played, true)
		data["Strongest"] = strongest
		if strongest.Label == "Strongest" {
			data["Weakest"] = ratePick(played, false)
		}
	}
	data["FirstTry"] = first
	data["Nudges"], data["Nudged"], data["CapHits"], data["Timeouts"], data["BoardRuns"] = nudges, nudged, capHits, timeouts, boardRunsN

	history, more, e := a.modelHistory(name)
	if e != nil {
		fail(w, 500, "model unavailable")
		return
	}
	data["History"], data["MoreHistory"], data["HistoryLimit"] = history, more, modelHistoryLimit
	a.renderPage(w, r, modelDisplayName(name), modelBody, data)
}

// modelPick is the profile's Strongest or Weakest challenge: the one with the highest or
// lowest solve rate (Links), or, when that rate is shared, the first of them with the others
// it is tied with; or, labelled Every challenge, Big alone when every challenge has the same
// rate, and labelled Only challenge run when just one was run.
type modelPick struct {
	Label, Big, Detail string
	Links, Others      []pickLink
}

type pickLink struct{ ID, URL string }

// ratePick picks the strongest or weakest of the played challenges (in table order) by solve
// rate alone.
func ratePick(played []modelChallengeRow, strongest bool) modelPick {
	p := modelPick{Label: "Weakest"}
	if strongest {
		p.Label = "Strongest"
	}
	pick := played[0]
	for _, c := range played[1:] {
		if (strongest && c.rate > pick.rate) || (!strongest && c.rate < pick.rate) {
			pick = c
		}
	}
	// When every challenge ties, the card shows solved/runs: the pick's own fraction, or, with
	// different run counts, the summed runs (the same rate as each).
	var tied []modelChallengeRow
	var solved, graded int
	sameText := true
	for _, c := range played {
		if c.rate == pick.rate {
			tied = append(tied, c)
			solved, graded = solved+c.Solved, graded+c.Graded
			sameText = sameText && c.RateText == pick.RateText
		}
	}
	at := pick.RateText
	if len(tied) == len(played) && !sameText {
		at = fmt.Sprintf("%d/%d", solved, graded)
	}
	switch {
	case len(played) == 1:
		p.Label, p.Links, p.Detail = "Only challenge run", []pickLink{{pick.ID, pick.BoardURL}}, pick.RateText+" solved"
	case len(tied) == len(played):
		p.Label, p.Big, p.Detail = "Every challenge", at+" solved", fmt.Sprintf("the same solve rate on all %d challenges run", len(played))
	case len(tied) == 1:
		p.Links = []pickLink{{pick.ID, pick.BoardURL}}
		p.Detail = pick.RateText + " solved, its " + map[bool]string{true: "highest", false: "lowest"}[strongest] + " solve rate"
	default:
		p.Links = []pickLink{{pick.ID, pick.BoardURL}}
		// A tie is a shared rate, not a shared count: 3/3 and 2/2 both tie at 100% solved
		// (each challenge's own count is in the Per challenge table).
		p.Detail = fmt.Sprintf("tied at %.0f%% solved with %d other %s", 100*pick.rate, len(tied)-1, plural(len(tied)-1, "challenge", "challenges"))
		for _, c := range tied[1:] {
			p.Others = append(p.Others, pickLink{c.ID, c.BoardURL})
		}
	}
	return p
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
	rows, e := a.db.Query(`SELECT r.id,r.challenge_id,r.status,r.seed,r.preset_id,r.preset_sha256,r.tokens_in,r.tokens_out,r.tokens_total,r.inference_ms,r.inference_source,r.machine_quiet,COALESCE(r.end_reason,''),COALESCE(r.error_code,''),r.submitted_at,r.public_passed,r.public_total,r.hidden_passed,r.hidden_total FROM runs r WHERE r.model_name=? AND r.track='benchmark' AND r.status IN ('passed','failed') ORDER BY r.submitted_at DESC,r.id DESC LIMIT ?`, name, modelHistoryLimit+1)
	if e != nil {
		return nil, false, e
	}
	defer rows.Close()
	var runs []modelRun
	more := false
	for rows.Next() {
		var x modelRun
		var status, code string
		var seed, ms, pp, pt, hp, ht sql.NullInt64
		var preset, sha, source sql.NullString
		var quiet sql.NullBool
		var in, out, tokens, stamp int64
		if e = rows.Scan(&x.RunID, &x.Challenge, &status, &seed, &preset, &sha, &in, &out, &tokens, &ms, &source, &quiet, &x.EndReason, &code, &stamp, &pp, &pt, &hp, &ht); e != nil {
			return nil, false, e
		}
		if len(runs) == modelHistoryLimit {
			more = true
			break
		}
		x.Passed = status == "passed"
		o := outcomeOf(status, code, pp, pt, hp, ht, suites[x.Challenge], editsOf(a.c.dataDir, x.RunID))
		x.Result, x.Help = o.Result, o.Help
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
		runs = append(runs, x)
	}
	if e = rows.Err(); e != nil {
		return nil, false, e
	}
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].Challenge < runs[j].Challenge })
	return runs, more, nil
}

// scoreDefs are the Score cells the overall board and /bench share: the place ("=" for a tie
// group); and the score, one plain number. The interval and rank range are on the profile.
const scoreDefs = `{{define "place"}}{{if .Rank}}<span class="place{{if .Tied}} tie-place{{end}}" title="{{.PlaceTitle}}">{{if .Tied}}={{end}}{{.Rank}}</span>{{else}}<span class="muted" title="provisional: {{.ProvisionalDetail}}">prov.</span>{{end}}{{end}}{{define "peak"}}{{with .}}<span title="{{.Title}}">{{.Text}}</span>{{template "peakContext" .}}{{else}}{{template "peakUnknown"}}{{end}}{{end}}{{define "peakValue"}}{{with .}}<span class="token-value" title="{{.Title}}">{{.Text}}</span>{{else}}{{template "peakUnknown"}}{{end}}{{end}}{{define "peakContext"}}<small>at {{.ContextText}} context</small>{{end}}{{define "peakUnknown"}}<a href="/about#peak-memory" target="_top" title="peak memory not measured yet for this model; it is never estimated">n/a</a>{{end}}{{define "score"}}<span class="token-value mono">{{.ScoreText}}</span>{{end}}`

// pickBody shows a Strongest or Weakest pick: one challenge large, and the ones tied with it.
const pickBody = `<dt>{{.Label}}</dt><dd class="big">{{range .Links}}<a class="cid" href="{{.URL}}">{{.ID}}</a>{{else}}{{.Big}}{{end}}</dd><dd>{{.Detail}}{{range $i, $l := .Others}}{{if $i}}, {{else}}: {{end}}<a class="cid" href="{{$l.URL}}">{{$l.ID}}</a>{{end}}</dd>`

const overallBody = `<section id="overall" class="overall"><div class="section-head"><h2 class="section-label table-title">{{template "boardTitle" .Rounds}}</h2></div>{{with .Rounds}}{{template "roundNote" .}}{{end}}<div class="table-scroll" role="region" aria-label="{{template "boardTitle" .Rounds}}" tabindex="0"><table class="fastest-table overall-table score-board"><thead><tr><th>Place</th><th>Model</th><th title="{{scoreMeaning}}">Score</th><th>Solved</th><th title="{{typicalMeaning}}">Speed</th><th title="{{computeMeaning}}">Compute</th><th title="{{peakMeaning}}">Peak memory</th></tr></thead><tbody>{{with .Rounds}}{{if and (eq .Round "v2") (not .Complete)}}<tr class="unranked-head"><td colspan="7"><span class="unranked-note">No model has finished v2 yet.</span></td></tr>{{end}}{{end}}{{range .Rows}}{{with .Divider}}<tr class="unranked-head"><td colspan="7"><span class="unranked-note">{{.}}</span></td></tr>{{end}}<tr{{if .Current}} class="current-model" aria-current="true"{{end}}><td>{{if and .Qualifying .QualPlace}}<span class="muted" title="not placed on the v2 board; qualifying place {{.QualPlace}}" aria-label="not placed on the v2 board">-</span>{{else}}{{template "place" .}}{{end}}</td><td class="model-name"><span class="model-line">{{badge .Badge}}<a class="model-link" href="{{.URL}}"><span{{with modelAliasTag .Model}} title="Ollama tag: {{.}}"{{end}}>{{modelName .Model}}</span></a></span>{{with .Effort}}<small class="stage effort-level">{{.}}</small>{{end}}{{if .Provisional}}<small class="provisional">provisional: {{cids .ProvisionalDetail}}</small>{{end}}{{if .StageLine}}<small class="stage"><span class="wide-text">{{.StageLine}}</span><span class="narrow-text">{{.StageLineShort}}</span></small>{{end}}</td><td>{{template "score" .}}{{if .Qualifying}}<small>qualifying</small>{{end}}</td><td{{with .SolvedTitle}} title="{{.}}"{{end}}><span class="token-value mono">{{.RateText}}</span><small class="mono">{{.PercentText}} {{if .Qualifying}}in qualifying{{else}}solved{{end}}</small></td><td class="mono">{{if .TypicalTime}}<span class="token-value" title="{{.TimeTitle}}">{{.TypicalTime}}</span><small title="{{.TimeTitle}}">{{if .Qualifying}}qualifying avg{{else}}avg per solve{{end}}</small>{{else if .Solved}}<span class="muted">no quiet run</span>{{else}}<span class="muted">no solves</span>{{end}}</td><td class="mono">{{if and .Solved .TypicalCompute}}<span class="token-value" title="{{.ComputeTitle}}">{{.TypicalCompute}}</span><small title="{{.ComputeTitle}}">{{if .Qualifying}}qualifying avg{{else}}avg per solve{{end}}</small>{{else if .Solved}}<span class="muted" title="{{noActiveParams}}, so the model's compute cannot be worked out">n/a, size unknown</span>{{else}}<span class="muted">no solves</span>{{end}}</td><td class="mono">{{template "peakValue" .Peak}}</td></tr>{{else}}<tr><td colspan="7">No benchmark runs yet.</td></tr>{{end}}</tbody></table></div>{{with .Rounds}}{{if and .Others (not .HomePage)}}<p class="board-note">Only models with results on every v2 challenge are listed. {{.Others}} more {{if eq .Others 1}}model is{{else}}models are{{end}} partway through v2 or only on the qualifying round: see the <a href="/leaderboard/v2">full v2 board</a> and the <a href="/leaderboard/qualifying">qualifying round</a>.</p>{{end}}{{end}}{{if .SeeMore}}<p class="board-more"><a class="see-more" href="/leaderboard">See more</a></p>{{end}}{{with .Pager}}<nav class="pager" aria-label="Leaderboard pages">{{if gt .Pages 1}}<span class="pager-pages">{{if .Prev}}<a href="{{.Prev}}" rel="prev">← Previous</a>{{else}}<span class="muted">← Previous</span>{{end}}<span class="mono">Page {{.Page}} of {{.Pages}}</span>{{if .Next}}<a href="{{.Next}}" rel="next">Next →</a>{{else}}<span class="muted">Next →</span>{{end}}</span>{{end}}<span class="pager-per"><span class="muted">Per page</span>{{range .Sizes}}{{if .Current}}<span class="mono" aria-current="true">{{.Label}}</span>{{else}}<a class="mono" href="{{.URL}}">{{.Label}}</a>{{end}}{{end}}</span><span class="muted mono">{{.First}} to {{.Last}} of {{.Total}} models</span></nav>{{end}}<details class="info-tip"><summary>How scoring works</summary><div class="info-body"><p>Score: the share of runs solved, averaged over the challenges, comes first. Each challenge counts the same. A task solved on the first try counts 1, solved after the one repair counts {{repairCredit}}.</p><p>Then speed, compute and peak memory move it by up to 10%, each counting a third. So models that solve as much are ordered by how efficient they are. The top Score is 99.99.</p><p>Same Score, <a href="/about#tied">same place</a> (=2). The next place skips a number. Each model's profile shows its <a href="/about#interval">margin of error</a>.</p><p>Speed time: the typical time per challenge, averaged so each challenge counts the same. One long challenge does not hide the rest. Only <a href="/about#quiet">quiet-machine</a> runs count.</p><p>Compute: the typical <a href="/about#compute">nominal FLOPs</a> per solve, 2 × active parameters × tokens. It is averaged per challenge the same way.</p><p><a href="/about#peak-memory">Peak memory</a> is what the loaded model uses at the bench's context length. That is more than its file size.</p>{{with .Rounds}}<p>Rounds: models run the <a href="/about#qualifying">qualifying round</a> first, and the top {{.Cut}} go on to <a href="/about#v2">v2</a>. A v2 Score counts every v2 challenge, the qualifying ones included.</p>{{end}}{{if .Provisional}}<p>Provisional models are not yet run on every {{if .Rounds}}qualifying {{end}}challenge, or have fewer than {{.MinRuns}} runs on one. They come after the ranked models.</p>{{end}}{{if .SizeUnknown}}<p>n/a, size unknown: no official active parameter count is known for the model. So it has no compute figure, and its efficiency uses speed and peak memory only.</p>{{end}}{{if .PeakUnknown}}<p>Peak memory n/a: not measured yet for this model. It is never estimated, and the model's efficiency leaves it out.</p>{{end}}{{if .Efforts}}<p>A model run at several <a href="/about#effort">reasoning effort levels</a> has one row, at its best level, named under it. Levels are never pooled.</p>{{end}}<p class="info-more"><a href="/about#scoring">Full details</a></p></div></details></section>`

// roundNote is the line under the overall board's heading with rounds (v2board.go): which round
// the board ranks and how v2 is going.
const roundNote = `{{define "boardTitle"}}{{with .}}{{if eq .Asked "qualifying"}}Qualifying round{{else if eq .Asked "v2"}}v2 leaderboard{{else}}Leaderboard{{end}}{{else}}Leaderboard{{end}} (coding general){{end}}{{define "roundNote"}}{{if and (eq .Round "v2") .HomePage}}{{else}}<p class="board-note">{{if eq .Round "v2"}}Ranked on <a href="/about#v2">v2</a>: {{.V2Count}} challenges, the {{.QualifyingCount}} qualifying ones and {{.New}} new. Only the top {{.Cut}} of the <a href="/leaderboard/qualifying">qualifying round</a> run the new ones.{{if not .Live}} Not on the home page until a model has finished v2.{{end}}{{else}}Ranked on the <a href="/about#qualifying">qualifying round</a>: {{.QualifyingCount}} challenges. The top {{.Cut}} go on to <a href="/about#v2">v2</a>{{if .New}}, which adds {{.New}} new challenges{{end}}.{{if eq .Asked "home"}} This board switches to v2 once a model has finished v2. <a href="/leaderboard/v2">v2 board so far</a>{{else}} <a href="/leaderboard">Main leaderboard</a> · <a href="/leaderboard/v2">v2 board</a>{{end}}{{end}}</p>{{end}}{{end}}`

const modelBody = `<div class="run-page model-page"><a class="mono" href="/leaderboard">← back to leaderboard</a><div class="model-head">{{badgeSized .Badge "large"}}<div><p class="eyebrow">model profile</p><h1>{{modelName .Name}}</h1><p class="model-maker">{{familyTitle .Badge.Family}}{{with modelAliasTag .Name}}<small>Ollama tag: <span class="mono">{{.}}</span></small>{{end}}</p></div></div><div class="model-tags">{{if .Facts.Thinking}}<span class="tag thinking">thinking</span>{{end}}<span class="tag">{{.Facts.Quant}}</span>{{if ne .Facts.Family "not recorded"}}<span class="tag">{{.Facts.Family}}</span>{{end}}</div><section><h2 class="section-label">Overview</h2><dl class="summary-grid"><div><dt>{{.PlaceLabel}}</dt>{{with .Me}}{{if .Rank}}<dd class="big" title="{{.PlaceTitle}}">{{if .Tied}}={{end}}{{.Rank}} of {{$.Ranked}}</dd>{{with .Stage}}<dd>{{.}}</dd>{{end}}{{else if and .Qualifying .QualPlace}}<dd class="big">{{.QualPlace}} <small>in <a href="/leaderboard/qualifying">qualifying</a></small></dd><dd>{{.Stage}}</dd>{{else}}<dd><a href="/about#provisional">provisional</a>: {{cids .ProvisionalDetail}}</dd>{{end}}<dd class="score-summary">{{.ScoreSummary}}{{with .RankSummary}} {{.}}{{end}}</dd><dd><a href="/about#interval">what the range means</a> · <a href="/about#scoring" title="{{scoreMeaning}}">how the score works</a></dd>{{else}}<dd class="big">not placed</dd><dd>no runs on the current minimal prompt</dd>{{end}}</div><div><dt>Solved</dt><dd class="big">{{with .Me}}{{.RateText}}{{else}}no runs{{end}}</dd><dd>{{with .Me}}{{.PercentText}} of runs · {{.Covered}} of {{.Total}} {{if .Qualifying}}qualifying {{end}}challenges run{{end}}</dd>{{with .Me}}{{with .RepairNote}}<dd>{{.}}</dd>{{end}}{{end}}{{with .Me}}{{with .ExtraNote}}<dd>{{.}}</dd>{{end}}{{end}}</div>{{if .FirstTry.Graded}}<div><dt><a href="/about#repair">First try</a></dt><dd class="big">{{.FirstTry.Text}}</dd><dd>{{printf "%.0f" .FirstTry.Percent}}% solved before any repair round · {{.FirstTry.Repaired}} {{if eq .FirstTry.Repaired 1}}run{{else}}runs{{end}} repaired{{if .FirstTry.RepairedSolved}}, {{.FirstTry.RepairedSolved}} solved that way (each counts {{repairCredit}}){{end}}</dd></div>{{end}}<div><dt>Parameters</dt><dd class="big">{{.Facts.Params}}</dd><dd>{{.Facts.ParamsDetail}}</dd></div><div><dt>Size on disk</dt><dd class="big">{{.Facts.Size}}</dd><dd>{{.Facts.Quant}} · digest {{.Facts.Digest}}{{if gt .Facts.Digests 1}} · {{.Facts.Digests}} digests{{end}}</dd></div><div><dt><a href="/about#peak-memory">Peak memory</a></dt>{{with .Peak}}<dd class="big" title="{{.Title}}">{{.Text}}</dd><dd>loaded at {{.ContextText}} context{{with .Quant}} · {{.}}{{end}} · leave some headroom above it</dd>{{else}}<dd class="big">n/a</dd><dd>not measured yet at the bench's context length; never estimated</dd>{{end}}</div><div><dt>Thinking</dt><dd class="big">{{if .Facts.Thinking}}yes{{else}}no{{end}}</dd><dd>{{if .Facts.Thinking}}a run showed thinking text{{else}}no run showed thinking text{{end}} · setting {{.Facts.ThinkSetting}}</dd></div><div><dt>Engine</dt><dd class="big">{{.Facts.Engine}}</dd><dd>{{.Facts.Hardware}}</dd></div><div><dt>Context window</dt><dd class="big">{{.Facts.Context}}</dd><dd>set by each challenge</dd></div><div><dt>Family</dt><dd class="big">{{.Facts.Family}}</dd><dd>{{.Facts.Capabilities}}</dd></div><div><dt><a href="/about#nudges">Nudges</a></dt><dd class="big">{{.Nudges}}</dd><dd>in {{.Nudged}} of {{.BoardRuns}} runs · {{.CapHits}} <a href="/about#cap-hit">cap {{if eq .CapHits 1}}hit{{else}}hits{{end}}</a> · {{.Timeouts}} {{if eq .Timeouts 1}}timeout{{else}}timeouts{{end}}</dd></div>{{with .Strongest}}<div>{{template "pick" .}}</div>{{end}}{{with .Weakest}}<div>{{template "pick" .}}</div>{{end}}</dl></section>` + effortBody + `<section><h2 class="section-label table-title">Per challenge</h2><div class="table-scroll" role="region" aria-label="Per challenge" tabindex="0"><table class="fastest-table model-challenges"><thead><tr><th>Challenge</th><th>Solved</th><th title="fastest solved run on a quiet machine">Best time</th><th title="median tokens of a solved run">Median tokens/solve</th><th>Least compute</th><th title="each board ranks the model's best run">Board rank · best run</th><th>Runs</th></tr></thead><tbody>{{range .Challenges}}{{with .Divider}}<tr class="unranked-head"><td colspan="7"><span class="unranked-note">{{.}}</span></td></tr>{{end}}<tr><td><a class="mono cid" href="{{.BoardURL}}">{{.ID}}</a><small>{{.Title}}</small></td><td{{with .RepairNote}} title="{{.}}"{{end}}><span class="token-value mono">{{.RateText}}</span></td><td class="mono">{{.BestTime}}</td><td class="mono">{{.TokensPerSolve}}</td><td class="mono">{{.LeastCompute}}</td><td class="mono board-ranks">{{if ne .TimeRank "·"}}<a href="{{.BoardURL}}?sort=time">{{.TimeRank}}</a> <span class="muted">fastest</span><br>{{end}}{{if ne .ComputeRank "·"}}<a href="{{.BoardURL}}?sort=compute">{{.ComputeRank}}</a> <span class="muted">least compute</span><br>{{else if and (not $.HasCompute) (ne .TokensRank "·")}}<span class="muted">least compute n/a</span><br>{{end}}{{if ne .TokensRank "·"}}<a href="{{.BoardURL}}?sort=tokens">{{.TokensRank}}</a> <span class="muted">fewest tokens</span>{{else if .Seeds}}<span class="muted">not solved</span>{{else}}<span class="muted">not run</span>{{end}}</td><td class="seed-runs">{{range .Seeds}}<a class="mono {{if .Passed}}good{{else}}bad{{end}}" href="/r/{{.RunID}}" title="{{.Label}}: {{.Outcome}}">{{if .Passed}}✓{{else}}✗{{end}}</a>{{else}}<span class="muted">no runs</span>{{end}}</td></tr>{{end}}</tbody></table></div><details class="info-tip"><summary>What the columns mean</summary><div class="info-body"><p>Runs with the current minimal prompt, as on the challenge boards. Each mark is one seeded run.</p><p>Best time: the fastest solved run on a <a href="/about#quiet">quiet machine</a>.</p><p>Median tokens/solve: the median <a href="/about#tokens">tokens</a> of a solved run. Shown for detail: tokens are not scored on their own.</p><p>Least compute: the fewest <a href="/about#compute">nominal FLOPs</a> of a solved run.{{if not .HasCompute}} It needs the model's active parameter count. This model's count is unknown, so it is n/a, size unknown.{{end}}</p></div></details></section>{{template "overall" .Overall}}<section><h2 class="section-label table-title">Run history</h2><div class="table-scroll" role="region" aria-label="Run history" tabindex="0"><table class="fastest-table history-table"><thead><tr><th>Date (UTC)</th><th>Challenge</th><th>Result</th><th>Seed</th><th>Prompt</th><th>Inference</th><th>Tokens</th><th>Machine</th><th>Nudges</th><th>Ended</th><th>Run</th></tr></thead><tbody>{{range .History}}<tr><td class="mono">{{.Date}}</td><td><a class="mono cid" href="/c/{{.Challenge}}">{{.Challenge}}</a></td><td class="{{if .Passed}}good{{else}}bad{{end}}">{{if .Help.Anchor}}<a class="result-help" href="/about#{{.Help.Anchor}}" title="{{.Help.Title}}">{{.Result}}</a>{{else}}{{.Result}}{{end}}</td><td class="mono">{{.Seed}}</td><td>{{.Prompt}}{{if .Older}}<small>older version</small>{{end}}</td><td class="mono">{{if .Estimate}}<span title="estimated from wall-clock latency; includes model load">{{.TimeText}}</span>{{else}}{{.TimeText}}{{end}}</td><td class="mono">{{.Tokens}}<small class="token-io">{{.TokenSplit}}</small></td><td class="mono">{{.Machine}}</td><td class="mono">{{.Nudges}}</td><td class="mono">{{.EndReason}}{{with .EndNote}}<small class="end-note">{{.}}</small>{{end}}</td><td><a href="/r/{{.RunID}}">View</a></td></tr>{{end}}</tbody></table></div>{{if .MoreHistory}}<p class="muted">The {{.HistoryLimit}} most recent runs.</p>{{end}}</section></div>`
