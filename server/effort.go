package main

import (
	"cmp"
	"fmt"
	"log"
	"slices"
	"sort"
	"strings"
)

// Reasoning effort levels (migration 030). A bench run may be run at one of a model's reasoning
// effort levels (puddle bench --think-effort, stored in runs.think_effort); NULL or "" is the
// model's own default, which is every run before levels existed. A level is scored as a model
// of its own, and every board shows each model once, at one level: its best on the board's
// round (pickEffort). Place, Score and every figure in the row come from that level's runs
// alone; levels are never pooled.

// effortMargin is how far, in Score points, another level's Score must beat the default
// level's for the boards to show it instead. Picking the best of several levels favours the
// one whose runs happened to go well (the winner's curse), so a level that only matches the
// default, or beats it by noise, does not replace it. A fixed margin, not a bootstrap one: the
// levels run the same challenges, so their Scores are paired and the unpaired intervals the
// boards show (Low, High) do not measure the difference; at 100% solved they are also empty.
// 2.00 is about one solve more in three on one challenge of a 15-challenge round.
const effortMargin = 2.0

// effortSep joins a model's name and its level in effortKey.
const effortSep = "\x1f"

// effortKey is the SQL key over the runs alias that scores each level of a model as a model
// of its own: the name, char(31), and the level ("" for the default).
func effortKey(alias string) string {
	return alias + ".model_name||char(31)||COALESCE(" + alias + ".think_effort,'')"
}

// splitEffortKey splits an effortKey value into the model's name and its level.
func splitEffortKey(key string) (model, level string) {
	model, level, _ = strings.Cut(key, effortSep)
	return model, level
}

// effortPick is the level one model's rows show on a round's boards.
type effortPick struct {
	Level   string // "" the default
	Levels  int    // levels with board runs on the round
	Default string // the model's default level by name, as a run at another level reported it; "" unknown
	Why     string // why this level was picked
}

// Label is the level as a board row shows it under the model's name: "effort: xhigh" for
// another level, "effort: high (default)" for the default when the model has others, and ""
// when the model has only the default.
func (p effortPick) Label() string {
	switch {
	case p.Level != "":
		return "effort: " + p.Level
	case p.Levels > 1 && p.Default != "":
		return "effort: " + p.Default + " (default)"
	case p.Levels > 1:
		return "effort: default"
	}
	return ""
}

// effortBefore orders two levels of one model by the Score the board shows, then the default
// level first, then the faster typical time, then the better compute rating (less compute),
// then the level's name.
func effortBefore(a, b overallRow) bool {
	_, la := splitEffortKey(a.Model)
	_, lb := splitEffortKey(b.Model)
	switch {
	case a.Shown != b.Shown:
		return a.Shown > b.Shown
	case (la == "") != (lb == ""):
		return la == ""
	case a.TimeShown != b.TimeShown: // -1 (none) is after every time
		if a.TimeShown < 0 || b.TimeShown < 0 {
			return b.TimeShown < 0
		}
		return a.TimeShown < b.TimeShown
	case a.Compute != b.Compute:
		return a.Compute > b.Compute
	}
	return la < lb
}

// pickEffort chooses each model's level from rows that overallScores scored per level (keyed
// by effortKey) over one round. A level is complete when the round would place it (no
// Provisional). With the default level complete the boards keep it, unless a complete level's
// shown Score beats the default's by more than effortMargin: then the best such level
// (effortBefore). With the default not complete (or not run), the best complete level. With
// none complete, the level in prefer (the qualifying pick, for the v2 round) when it has runs,
// else the default when it has runs, else the level with runs on the most challenges.
func pickEffort(rows []overallRow, prefer map[string]string) map[string]effortPick {
	byModel := map[string][]overallRow{}
	for _, x := range rows {
		model, _ := splitEffortKey(x.Model)
		byModel[model] = append(byModel[model], x)
	}
	picks := map[string]effortPick{}
	for model, levels := range byModel {
		sort.Slice(levels, func(i, j int) bool { return effortBefore(levels[i], levels[j]) })
		var def *overallRow
		var complete []overallRow
		for i, x := range levels {
			if _, level := splitEffortKey(x.Model); level == "" {
				def = &levels[i]
			}
			if x.Provisional == "" {
				complete = append(complete, x)
			}
		}
		p := effortPick{Levels: len(levels)}
		level := func(x overallRow) string { _, l := splitEffortKey(x.Model); return l }
		switch {
		case def != nil && def.Provisional == "":
			p.Why = "the default level is complete"
			for _, x := range complete { // best first
				if level(x) != "" && x.Shown > def.Shown+int(effortMargin*100) {
					p.Level = level(x)
					p.Why = fmt.Sprintf("its Score %s beats the default level's %s by more than %.2f", x.ScoreText, def.ScoreText, effortMargin)
					break
				}
			}
			if p.Level == "" && len(complete) > 1 {
				p.Why = fmt.Sprintf("no other complete level beats its Score %s by more than %.2f", def.ScoreText, effortMargin)
			}
		case len(complete) > 0:
			p.Level = level(complete[0])
			p.Why = "the default level is not complete on this round"
			if len(complete) > 1 {
				p.Why = "the default level is not complete on this round, and its Score is the highest of the complete levels"
			}
		default:
			want, ok := prefer[model]
			found := false
			for _, x := range levels {
				found = found || (ok && level(x) == want)
			}
			switch {
			case found:
				p.Level, p.Why = want, "no level is complete on this round yet; the level the qualifying round shows"
			case def != nil:
				p.Why = "no level is complete on this round yet"
			default:
				most := slices.MaxFunc(levels, func(a, b overallRow) int {
					return cmp.Or(cmp.Compare(a.Covered, b.Covered), cmp.Compare(a.Graded, b.Graded), boolCompare(effortBefore(a, b)))
				})
				p.Level, p.Why = level(most), "no level is complete on this round yet; the level with the most runs"
			}
		}
		picks[model] = p
	}
	return picks
}

func boolCompare(b bool) int {
	if b {
		return 1
	}
	return -1
}

// effortCase is the SQL expression, over the runs alias, for the level picks shows of its
// model: a CASE on the model's name for the models shown at another level, ” (the default)
// for every other model.
func effortCase(alias string, picks map[string]effortPick) string {
	var models []string
	for model, p := range picks {
		if p.Level != "" {
			models = append(models, model)
		}
	}
	if len(models) == 0 {
		return "''"
	}
	sort.Strings(models)
	var b strings.Builder
	b.WriteString("CASE " + alias + ".model_name")
	for _, model := range models {
		fmt.Fprintf(&b, " WHEN %s THEN %s", sqlQuote(model), sqlQuote(picks[model].Level))
	}
	b.WriteString(" ELSE '' END")
	return b.String()
}

// sqlQuote is s as an SQL string literal.
func sqlQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// effortRounds are the rounds a model's level is picked on: effortAll with no v2 rounds (every
// challenge), else boardQualifying and boardV2 (v2board.go).
const effortAll = ""

// effortByChallenge asks effortCond for each run's level by its challenge's round: the
// qualifying round's pick on a qualifying challenge, the v2 round's on any other. It is what a
// challenge's own boards, the challenge cards and the model page count.
const effortByChallenge = "challenge"

// effortPicks is every round's picks, from the board runs (boardRunsAll).
type effortPicks struct {
	Levels bool                             // a board run has a level other than the default
	Rounds map[string]map[string]effortPick // round -> model -> pick
	Scored map[string][]overallRow          // round -> each level's row, keyed by effortKey
}

// effortCache keeps the picks until the runs they come from change.
type effortCache struct {
	state boardState // the database and settings key was last read from
	key   string
	picks *effortPicks
}

// effortFingerprint changes whenever anything the picks depend on changes: the bench runs'
// grades, levels, times, compute, quiet flags, hidden tests and harnesses, the challenges,
// the peak memory figures, the server's floor, seed and round settings, and with partial
// credit on, the challenge baselines.
func (a *app) effortFingerprint() (string, bool, error) {
	var runs string
	var levels int64
	e := a.db.QueryRow(`SELECT count(*)||':'||COALESCE(max(rowid),0)||':'||COALESCE(sum((status='passed')*rowid),0)||':'||COALESCE(sum((status='failed')*rowid),0)||':'||total(inference_ms*rowid)||':'||total(compute_flops)||':'||COALESCE(sum(COALESCE(machine_quiet,0)*rowid),0)||':'||total(COALESCE(hidden_passed,0)*rowid)||':'||total(length(COALESCE(think_effort,''))*rowid)||':'||total(length(model_name)*rowid)||':'||total(length(COALESCE(harness_version,''))*rowid)||':'||total(length(COALESCE(preset_sha256,''))*rowid)||':'||total(COALESCE(peak_mem_bytes,0))||':'||total(COALESCE(thinking_seen,think)*rowid)||':'||total((active_params IS NOT NULL)*rowid)||':'||total(length(COALESCE(inference_source,''))*rowid)||':'||total(COALESCE(hidden_total,0)*rowid),
		COALESCE(sum(think_effort IS NOT NULL AND think_effort!=''),0)
		FROM runs WHERE track='benchmark'`).Scan(&runs, &levels)
	if e != nil {
		return "", false, e
	}
	var other string
	e = a.db.QueryRow(`SELECT (SELECT count(*)||':'||COALESCE(max(rowid),0)||':'||total(COALESCE(context_window,0)) FROM challenges)||'|'||(SELECT count(*)||':'||total(size_bytes)||':'||total(num_ctx) FROM model_peak_memory)||'|'||(SELECT count(*)||':'||total(length(user_id)) FROM peak_memory_uploaders)`).Scan(&other)
	if e != nil {
		return "", false, e
	}
	settings := fmt.Sprintf("%s|%s|%s|%s|%q|%q|%q|%d|%d|%t", benchFloor, benchFloorMode, benchCeiling, v2Floor, v2Config.Qualifying, v2Config.Challenges, v2Config.Extra, v2Config.Cut, benchMaxSeed, benchTimeAllSeeds)
	partial, e := a.partialFingerprint()
	if e != nil {
		return "", false, e
	}
	if partial != "" {
		settings += "|" + partial
	}
	return runs + "|" + other + "|" + settings, levels > 0, nil
}

// loadEffortPicks is the picks of every round, from the cache when the runs are unchanged. The
// fingerprint scans every run, so it is only read when the database changed since the last time.
func (a *app) loadEffortPicks() (*effortPicks, error) {
	state, e := a.boardState()
	if e != nil {
		return nil, e
	}
	a.mu.Lock()
	hit := a.effort
	a.mu.Unlock()
	if hit.picks != nil && hit.state == state {
		return hit.picks, nil
	}
	key, levels, e := a.effortFingerprint()
	if e != nil {
		return nil, e
	}
	if hit.picks != nil && hit.key == key {
		a.mu.Lock()
		a.effort = effortCache{state: state, key: key, picks: hit.picks}
		a.mu.Unlock()
		return hit.picks, nil
	}
	p := &effortPicks{Levels: levels, Rounds: map[string]map[string]effortPick{}, Scored: map[string][]overallRow{}}
	if levels {
		if e = a.scoreEfforts(p); e != nil {
			return nil, e
		}
	}
	a.mu.Lock()
	a.effort = effortCache{state: state, key: key, picks: p}
	a.mu.Unlock()
	return p, nil
}

// scoreEfforts scores every level of every model over each round's board runs and picks.
// It counts boardRunsAll, never boardRuns, which needs the picks.
func (a *app) scoreEfforts(p *effortPicks) error {
	defaults, e := a.effortDefaults()
	if e != nil {
		return e
	}
	round := func(name string, ids []string, prefer map[string]string) error {
		var in overallInput
		var e error
		if ids == nil {
			in, e = a.loadOverallKeyed(effortKey("r"), boardRunsAll("r"), nil, false)
		} else {
			in, e = a.loadOverallSetKeyed(effortKey("r"), boardRunsAll("r"), nil, ids)
		}
		if e != nil {
			return e
		}
		scored := overallScores(in)
		picks := pickEffort(scored, prefer)
		for model, x := range picks {
			x.Default = defaults[model]
			picks[model] = x
		}
		p.Rounds[name], p.Scored[name] = picks, scored
		return nil
	}
	if !v2On() {
		return round(effortAll, nil, nil)
	}
	if e = round(boardQualifying, v2Config.Qualifying, nil); e != nil {
		return e
	}
	ids, e := a.v2Challenges()
	if e != nil {
		return e
	}
	prefer := map[string]string{}
	for model, x := range p.Rounds[boardQualifying] {
		prefer[model] = x.Level
	}
	return round(boardV2, ids, prefer)
}

// cond is the SQL condition (with a leading AND) that keeps the runs alias at their model's
// picked level on round (effortAll, boardQualifying, boardV2 or effortByChallenge). It is
// empty when no board run has a level, so the boards' queries are as before levels.
func (p *effortPicks) cond(alias, round string) string {
	if p == nil || !p.Levels {
		return ""
	}
	level := " AND COALESCE(" + alias + ".think_effort,'')="
	switch {
	case !v2On():
		return level + effortCase(alias, p.Rounds[effortAll])
	case round != effortByChallenge:
		return level + effortCase(alias, p.Rounds[round])
	}
	qual, v2 := effortCase(alias, p.Rounds[boardQualifying]), effortCase(alias, p.Rounds[boardV2])
	if qual == v2 {
		return level + qual
	}
	ids := make([]string, len(v2Config.Qualifying))
	for i, id := range v2Config.Qualifying {
		ids[i] = sqlQuote(id)
	}
	return level + "(CASE WHEN " + alias + ".challenge_id IN (" + strings.Join(ids, ",") + ") THEN " + qual + " ELSE " + v2 + " END)"
}

// pick is the model's pick on round; effortByChallenge takes the challenge's round.
func (p *effortPicks) pick(round, challenge, model string) effortPick {
	if p == nil || !p.Levels {
		return effortPick{}
	}
	switch {
	case !v2On():
		round = effortAll
	case round == effortByChallenge && slices.Contains(v2Config.Qualifying, challenge):
		round = boardQualifying
	case round == effortByChallenge:
		round = boardV2
	}
	return p.Rounds[round][model]
}

// effortCond is effortPicks.cond from the current picks. When the picks cannot be read the
// boards count the default level only, as a server without levels would, and the error is
// logged.
func (a *app) effortCond(alias, round string) string {
	p, e := a.loadEffortPicks()
	if e != nil {
		log.Printf("reasoning effort picks: %v", e)
		return " AND COALESCE(" + alias + ".think_effort,'')=''"
	}
	return p.cond(alias, round)
}

// effortLabels gives a model's label on a round (effortPick.Label), "" when unknown. The picks
// are read once, here: a board calls the function it returns for every row.
func (a *app) effortLabels() func(round, challenge, model string) string {
	p, _ := a.loadEffortPicks() // nil on an error, which picks nothing
	return func(round, challenge, model string) string { return p.pick(round, challenge, model).Label() }
}

// boardRuns is the SQL condition for the runs the home table and the challenge boards count:
// boardRunsAll at each model's picked reasoning effort level, by the challenge's round.
func (a *app) boardRuns(alias string) string {
	return boardRunsAll(alias) + a.effortCond(alias, effortByChallenge)
}

// boardRunsIn is boardRuns at the levels picked on one round (effortAll, boardQualifying or
// boardV2), for a board over every challenge of that round.
func (a *app) boardRunsIn(alias, round string) string {
	return boardRunsAll(alias) + a.effortCond(alias, round)
}

// scopeEffort is, for a board over the runs r that where keeps (a prompt other than the
// current minimal one, which has no rounds), the condition that keeps each model's best level
// over those runs, and the picks. Both are empty when those runs have no level.
func (a *app) scopeEffort(where string, args []any, played bool) (string, map[string]effortPick, error) {
	var levels bool
	if e := a.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM runs r WHERE r.status IN ('passed','failed') AND COALESCE(r.think_effort,'')!='' AND `+where+`)`, args...).Scan(&levels); e != nil || !levels {
		return "", nil, e
	}
	in, e := a.loadOverallKeyed(effortKey("r"), where, args, played)
	if e != nil {
		return "", nil, e
	}
	picks := pickEffort(overallScores(in), nil)
	defaults, e := a.effortDefaults()
	if e != nil {
		return "", nil, e
	}
	for model, x := range picks {
		x.Default = defaults[model]
		picks[model] = x
	}
	return " AND COALESCE(r.think_effort,'')=" + effortCase("r", picks), picks, nil
}

// effortDefaults is each model's default level by name, as its newest run at another level
// reported it, leaving out the runs the harness ceiling holds back.
func (a *app) effortDefaults() (map[string]string, error) {
	rows, e := a.db.Query(`SELECT r.model_name,r.think_default FROM runs r WHERE r.track='benchmark' AND r.think_default IS NOT NULL AND r.think_default!=''` + andCond(ceilingCond("r")) + ` ORDER BY r.submitted_at,r.id`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var model, level string
		if e = rows.Scan(&model, &level); e != nil {
			return nil, e
		}
		out[model] = level
	}
	return out, rows.Err()
}

// effortShown is the level the boards of the challenge's round show the model at, "" for the
// default.
func (a *app) effortShown(challenge, model string) string {
	p, e := a.loadEffortPicks()
	if e != nil {
		return ""
	}
	return p.pick(effortByChallenge, challenge, model).Level
}

// effortName is a level in words: "reasoning effort xhigh", or "its default reasoning effort".
func effortName(level string) string {
	if level == "" {
		return "its default reasoning effort"
	}
	return "reasoning effort " + level
}
