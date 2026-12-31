package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Bench v2 ranks models in two rounds. The qualifying round is the challenges every model runs
// first (PUDDLE_V2_QUALIFYING, a comma list). Only its top PUDDLE_V2_CUT models (default 20) go
// on to the v2 round: every published challenge, or the PUDDLE_V2_CHALLENGES list. The v2 Score
// is the same Score over every v2 challenge, and a model has complete v2 results when it is
// placed there (overallMinRuns graded runs on each v2 challenge). Until a model has complete
// v2 results, the home page and /leaderboard keep ranking the qualifying round; from then on
// they rank v2 and list only the models with complete v2 results (homeBoard), so every model
// there is compared on every challenge. /leaderboard/v2 and /leaderboard/qualifying keep every
// model, those below the cut with their qualifying results. With PUDDLE_V2_QUALIFYING unset
// there are no rounds: every board counts every challenge, as before v2.
var v2Config struct {
	Qualifying, Challenges []string // sorted; Challenges empty: every published challenge
	// Extra (PUDDLE_V2_EXTRA) is new v2 challenges added after the board went live. A model's
	// Score counts one as soon as the model has overallMinRuns graded runs on it (splitExtra),
	// so a model that has not run it yet keeps its Score over Challenges and is neither ranked
	// down nor marked incomplete; fewer runs show in the Solved count only. Completeness stays
	// over Challenges. Once every model on the board has run one, it can move from
	// PUDDLE_V2_EXTRA to PUDDLE_V2_CHALLENGES.
	Extra []string
	Cut   int
	// Running (PUDDLE_V2_RUNNING) is models whose v2 runs are still coming in, by exact name.
	// While one lacks complete v2 results but has a counted graded run on v2, the v2 boards
	// show it at the place its running Score gives it among the placed rows, with no place of
	// its own ("live", runningRow). With complete results it is placed as any other model.
	Running []string
}

const defaultV2Cut = 20

// The words for a model's v2 stage, short and lower case like outcomeOf's results.
const (
	stageComplete   = "v2 complete"
	stageInProgress = "v2 in progress"
	stageOut        = "did not qualify for v2"
)

func v2On() bool { return len(v2Config.Qualifying) > 0 }

// setV2Rounds checks and sets the v2 settings; an empty qualifying list turns the rounds off.
func setV2Rounds(qualifying, challenges, cut string) error {
	q, e := challengeList("PUDDLE_V2_QUALIFYING", qualifying)
	if e != nil {
		return e
	}
	c, e := challengeList("PUDDLE_V2_CHALLENGES", challenges)
	if e != nil {
		return e
	}
	if len(c) > 0 {
		if len(q) == 0 {
			return fmt.Errorf("PUDDLE_V2_CHALLENGES needs PUDDLE_V2_QUALIFYING")
		}
		for _, id := range q {
			if !slices.Contains(c, id) {
				return fmt.Errorf("PUDDLE_V2_CHALLENGES must include the qualifying challenge %s", id)
			}
		}
		if len(c) == len(q) {
			return fmt.Errorf("PUDDLE_V2_CHALLENGES must add challenges to the qualifying ones")
		}
	}
	n, e := positiveSetting("PUDDLE_V2_CUT", cut, defaultV2Cut)
	if e != nil {
		return e
	}
	v2Config.Qualifying, v2Config.Challenges, v2Config.Cut, v2Config.Extra = q, c, n, nil
	return nil
}

// setV2Extra checks and sets PUDDLE_V2_EXTRA (v2Config.Extra), after setV2Rounds.
func setV2Extra(extra string) error {
	x, e := challengeList("PUDDLE_V2_EXTRA", extra)
	if e != nil || len(x) == 0 {
		v2Config.Extra = nil
		return e
	}
	if len(v2Config.Challenges) == 0 {
		return fmt.Errorf("PUDDLE_V2_EXTRA needs PUDDLE_V2_CHALLENGES")
	}
	for _, id := range x {
		if slices.Contains(v2Config.Challenges, id) {
			return fmt.Errorf("PUDDLE_V2_EXTRA: %s is already in PUDDLE_V2_CHALLENGES", id)
		}
	}
	v2Config.Extra = x
	return nil
}

// setV2Running sets PUDDLE_V2_RUNNING (v2Config.Running): model names, comma separated. A name
// with no runs is not an error: the model may not have started yet.
func setV2Running(names string) {
	v2Config.Running = nil
	for _, f := range strings.Split(names, ",") {
		if name := strings.TrimSpace(f); name != "" && !slices.Contains(v2Config.Running, name) {
			v2Config.Running = append(v2Config.Running, name)
		}
	}
}

// challengeList reads a comma list of challenge ids, sorted as the boards list challenges.
func challengeList(name, s string) ([]string, error) {
	var ids []string
	for _, f := range strings.Split(s, ",") {
		id := strings.TrimSpace(f)
		if id == "" {
			continue
		}
		if !safeID.MatchString(id) {
			return nil, fmt.Errorf("%s: %q is not a challenge id", name, id)
		}
		if slices.Contains(ids, id) {
			return nil, fmt.Errorf("%s lists %s twice", name, id)
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids, nil
}

func positiveSetting(name, s string, fallback int) (int, error) {
	if s == "" {
		return fallback, nil
	}
	n, e := strconv.Atoi(s)
	if e != nil || n < 1 {
		return 0, fmt.Errorf("%s must be a whole number of at least 1, not %q", name, s)
	}
	return n, nil
}

// challengeIn is the SQL condition (with a leading AND) and its args that keep the runs alias
// on the challenges ids.
func challengeIn(alias string, ids []string) (string, []any) {
	if len(ids) == 0 {
		return " AND 0", nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return " AND " + alias + ".challenge_id IN (" + strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") + ")", args
}

// loadOverallSet is loadOverallWhere over the published challenges among ids, and only the
// runs on them.
func (a *app) loadOverallSet(where string, args []any, ids []string) (overallInput, error) {
	return a.loadOverallSetKeyed("r.model_name", where, args, ids)
}

// loadOverallSetKeyed is loadOverallSet with the rows keyed as loadOverallKeyed keys them.
func (a *app) loadOverallSetKeyed(key, where string, args []any, ids []string) (overallInput, error) {
	cond, more := challengeIn("r", ids)
	in, e := a.loadOverallKeyed(key, where+cond, append(append([]any(nil), args...), more...), false)
	var keep []string
	for _, id := range in.Challenges {
		if slices.Contains(ids, id) {
			keep = append(keep, id)
		}
	}
	in.Challenges = keep
	return in, e
}

// rounds is both rounds' boards over the board runs (boardRuns).
type rounds struct {
	Qualifying, V2 []string // each round's published challenges
	New            int      // v2 challenges outside the qualifying round; 0: v2 not started
	qualIn, v2In   overallInput
	Extra          []string     // the published PUDDLE_V2_EXTRA challenges
	extraIn        overallInput // the board runs on Extra, at each model's v2 level
	qual, v2       []overallRow // each round's board as overallScores orders it
	qualBy, v2By   map[string]int
	Complete       int  // models with complete v2 results
	Live           bool // a model has complete v2 results: home and /leaderboard rank v2
	// runRows is each PUDDLE_V2_RUNNING model still running v2, by name: its live row
	// (runningRow). Empty with the setting unset.
	runRows map[string]overallRow
}

// v2Challenges is the v2 round's challenges: PUDDLE_V2_CHALLENGES, or every challenge.
func (a *app) v2Challenges() ([]string, error) {
	ids := v2Config.Challenges
	if len(ids) > 0 {
		return ids, nil
	}
	rows, e := a.db.Query("SELECT id FROM challenges ORDER BY id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			return nil, e
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// loadRounds reads both rounds' boards, each over its own picked reasoning effort levels
// (boardRunsIn): a model may show one level on the qualifying round and another on v2.
func (a *app) loadRounds() (*rounds, error) {
	ids, e := a.v2Challenges()
	if e != nil {
		return nil, e
	}
	r := &rounds{}
	if r.qualIn, e = a.loadOverallSet(a.boardRunsIn("r", boardQualifying), nil, v2Config.Qualifying); e != nil {
		return nil, e
	}
	if r.v2In, e = a.loadOverallSet(a.boardRunsIn("r", boardV2), nil, append(slices.Clone(ids), v2Config.Extra...)); e != nil {
		return nil, e
	}
	var runIn map[string]overallInput
	if len(v2Config.Running) > 0 {
		runIn = r.v2In.runningInputs(v2Config.Running, v2Config.Extra) // before splitExtra drops the extras' figures
	}
	r.v2In.splitExtra(v2Config.Extra)
	r.Qualifying, r.V2 = r.qualIn.Challenges, r.v2In.Challenges
	if len(v2Config.Extra) > 0 {
		if r.extraIn, e = a.loadOverallSet(a.boardRunsIn("r", boardV2), nil, v2Config.Extra); e != nil {
			return nil, e
		}
		r.Extra = r.extraIn.Challenges
	}
	for _, id := range r.V2 {
		if !slices.Contains(v2Config.Qualifying, id) {
			r.New++
		}
	}
	// v2 starts once all its challenges are published (with PUDDLE_V2_CHALLENGES set) and
	// it adds at least one to the qualifying round; until then nothing is complete.
	if len(r.V2) < len(ids) {
		r.New = 0
	}
	r.qual, r.v2 = overallScores(r.qualIn), overallScores(r.v2In)
	label := a.effortLabels()
	for i := range r.qual {
		r.qual[i].Effort = label(boardQualifying, "", r.qual[i].Model)
	}
	for i := range r.v2 {
		r.v2[i].Effort = label(boardV2, "", r.v2[i].Model)
	}
	r.qualBy, r.v2By = map[string]int{}, map[string]int{}
	for i, x := range r.qual {
		r.qualBy[x.Model] = i
	}
	for i, x := range r.v2 {
		r.v2By[x.Model] = i
		if r.New > 0 && x.Rank > 0 {
			r.Complete++
		}
	}
	r.Live = r.Complete > 0
	r.runRows = map[string]overallRow{}
	for model, in := range runIn {
		if x, ok := r.runningRow(model, in); ok {
			r.runRows[model] = x
		}
	}
	return r, nil
}

// runningInputs is, for each named model with counted runs, an input of that model alone
// for its running Score: the v2 challenges, and as extras every PUDDLE_V2_EXTRA challenge it
// has at least one graded run on (not overallMinRuns, as splitExtra asks of a placed model),
// with their time, compute and hidden-test figures.
func (in overallInput) runningInputs(names, extra []string) map[string]overallInput {
	out := map[string]overallInput{}
	core := slices.DeleteFunc(slices.Clone(in.Challenges), func(id string) bool { return slices.Contains(extra, id) })
	for _, model := range names {
		counts, ok := in.Counts[model]
		if !ok {
			continue
		}
		var x []string
		for _, id := range in.Challenges {
			if slices.Contains(extra, id) && counts[id].Graded > 0 {
				x = append(x, id)
			}
		}
		one := overallInput{Challenges: core, Counts: map[string]map[string]overallCount{model: counts}, Boards: in.Boards, Thinking: in.Thinking, HasParams: in.HasParams,
			SolvedCompute: map[string]map[string][]int64{model: maps.Clone(in.SolvedCompute[model])}, QuietMS: map[string]map[string][]int64{model: maps.Clone(in.QuietMS[model])},
			Hidden: map[string]map[string]float64{model: maps.Clone(in.Hidden[model])}, Peaks: in.Peaks, Extra: map[string][]string{model: x}}
		if in.Partials != nil {
			one.Partials = map[string]map[string][]float64{model: in.Partials[model]}
		}
		out[model] = one
	}
	return out
}

// runningRow is a PUDDLE_V2_RUNNING model's live row while it lacks complete v2 results: its
// Score by overallScores over the challenges it has graded runs on (in, runningInputs), no
// place, and "in progress: N of M runs" under its name. ok is false once the model is
// complete, or with no counted graded run on the v2 or extra challenges.
func (r *rounds) runningRow(model string, in overallInput) (overallRow, bool) {
	if r.complete(model) {
		return overallRow{}, false
	}
	n := 0
	for _, id := range slices.Concat(r.V2, r.Extra) {
		n += r.v2In.Counts[model][id].Graded
	}
	rows := overallScores(in)
	if n == 0 || len(rows) != 1 {
		return overallRow{}, false
	}
	x := rows[0]
	x.Rank, x.Tied, x.Provisional, x.ProvisionalDetail, x.FirstProvisional, x.Divider = 0, false, "", "", false, ""
	x.RankLow, x.RankHigh, x.RankRangeText = 0, 0, ""
	if i, ok := r.v2By[model]; ok {
		x.Effort = r.v2[i].Effort
	}
	x.Running, x.RunningRuns, x.RunningOf = true, n, overallMinRuns*(len(r.V2)+len(r.Extra))
	x.Stage = fmt.Sprintf("in progress: %d of %d runs", x.RunningRuns, x.RunningOf)
	x.StageShort = x.Stage
	x.ExtraNote = extraNote(len(in.Extra[model]), overallCount{}, 0)
	return x, true
}

// withRunning puts the live rows among the placed ones (in v2 order) where their running
// Score sorts them, as if each were placed; the placed rows keep their places.
func (r *rounds) withRunning(placed []overallRow) []overallRow {
	names := slices.Sorted(maps.Keys(r.runRows))
	for _, model := range names {
		x := r.runRows[model]
		i := 0
		for i < len(placed) {
			if before, _ := boardBefore(x.key(true), placed[i].key(true)); before {
				break
			}
			i++
		}
		placed = slices.Insert(placed, i, x)
	}
	return placed
}

// withExtra adds the model's runs on the extra challenges its Score does not count yet to a
// v2 row's Solved count (RateText, PercentText); the counted ones are in the row already.
func (r *rounds) withExtra(x *overallRow) {
	n, run := r.v2In.pendingExtra(x.Model, r.Extra)
	x.ExtraNote = extraNote(len(r.v2In.Extra[x.Model]), n, run)
	if n.Graded == 0 {
		return
	}
	s, g := x.Solved+n.Solved, x.Graded+n.Graded
	x.RateText, x.PercentText = fmt.Sprintf("%d/%d", s, g), fmt.Sprintf("%.0f%%", 100*float64(s)/float64(g))
}

// extraNote is the Solved cell's tooltip line for the extra challenges: how many the Score
// counts, and the runs on those it does not count yet. "" for none.
func extraNote(counted int, pending overallCount, run int) string {
	var parts []string
	if counted > 0 {
		parts = append(parts, fmt.Sprintf("Score includes %d new %s", counted, plural(counted, "challenge", "challenges")))
	}
	if pending.Graded > 0 {
		parts = append(parts, fmt.Sprintf("includes %d/%d on %d new %s not in the Score until %d runs", pending.Solved, pending.Graded, run, plural(run, "challenge", "challenges"), overallMinRuns))
	}
	return strings.Join(parts, "; ")
}

// complete says whether the model has complete v2 results: it is placed on the v2 board.
func (r *rounds) complete(model string) bool {
	i, ok := r.v2By[model]
	return ok && r.New > 0 && r.v2[i].Rank > 0
}

// inCut says whether the model is in the qualifying round's top PUDDLE_V2_CUT, ties at the
// cut included.
func (r *rounds) inCut(model string) bool {
	i, ok := r.qualBy[model]
	return ok && r.qual[i].Rank > 0 && r.qual[i].Rank <= v2Config.Cut
}

// newDone counts the new v2 challenges the model has enough graded runs on.
func (r *rounds) newDone(model string) int {
	n := 0
	for _, id := range r.V2 {
		if !slices.Contains(r.Qualifying, id) && r.v2In.Counts[model][id].Graded >= overallMinRuns {
			n++
		}
	}
	return n
}

// stage is the model's v2 stage, "" while its qualifying results are not complete.
func (r *rounds) stage(model string) string {
	switch {
	case r.complete(model):
		return stageComplete
	case r.inCut(model):
		return stageInProgress
	case r.qualRanked(model):
		return stageOut
	}
	return ""
}

func (r *rounds) qualRanked(model string) bool {
	i, ok := r.qualBy[model]
	return ok && r.qual[i].Rank > 0
}

// stageText is the stage as a board row shows it, with the new challenges done while in
// progress: "v2 in progress, 5 of 8 new challenges done".
func (r *rounds) stageText(model string) string {
	s := r.stage(model)
	if s == stageInProgress && r.New > 0 {
		s += fmt.Sprintf(", %d of %d new challenges done", r.newDone(model), r.New)
	}
	return s
}

// stageShort is stageText for a phone's narrow name column: "v2: 5 of 8 new done".
func (r *rounds) stageShort(model string) string {
	s := r.stage(model)
	if s == stageInProgress && r.New > 0 {
		return fmt.Sprintf("v2: %d of %d new done", r.newDone(model), r.New)
	}
	return s
}

// qualifyingBoard is the qualifying round's board: its places, each placed model's v2 stage
// under its name, and a divider at the cut.
func (r *rounds) qualifyingBoard() []overallRow {
	rows := slices.Clone(r.qual)
	cut := false
	for i := range rows {
		x := &rows[i]
		x.Stage, x.StageShort = r.stageText(x.Model), r.stageShort(x.Model)
		if x.Rank > v2Config.Cut && !cut {
			x.Divider, cut = fmt.Sprintf("Below the top %d: did not qualify for v2", v2Config.Cut), true
		}
	}
	return rows
}

// v2Board is the v2 round's board: the models with complete v2 results in v2 places, then
// the qualifying round's top PUDDLE_V2_CUT still running v2, then the models below the cut,
// then the provisional ones, each group in qualifying order with its qualifying results.
// With live, each PUDDLE_V2_RUNNING model still running v2 shows once, among the placed rows
// (withRunning), and in no later group.
func (r *rounds) v2Board(live bool) []overallRow {
	var placed, running, out, provisional []overallRow
	for _, x := range r.v2 {
		if r.complete(x.Model) {
			r.withExtra(&x)
			placed = append(placed, x)
		}
	}
	shown := func(model string) bool {
		_, ok := r.runRows[model]
		return r.complete(model) || (live && ok)
	}
	if live {
		placed = r.withRunning(placed)
	}
	for _, x := range r.qual {
		if shown(x.Model) {
			continue
		}
		x.Divider, x.FirstProvisional, x.Qualifying, x.QualPlace = "", false, true, x.Rank
		x.Stage, x.StageShort = r.stageText(x.Model), r.stageShort(x.Model)
		x.Rank, x.Tied = 0, false
		switch {
		case r.inCut(x.Model):
			running = append(running, x)
		case x.QualPlace > 0:
			out = append(out, x)
		default:
			provisional = append(provisional, x)
		}
	}
	// A model that has v2 runs but none counted on the qualifying round.
	for _, x := range r.v2 {
		if _, ok := r.qualBy[x.Model]; !ok && !shown(x.Model) {
			x.Divider, x.FirstProvisional, x.Rank = "", false, 0
			provisional = append(provisional, x)
		}
	}
	if len(running) > 0 {
		running[0].Divider = fmt.Sprintf("v2 in progress: in the top %d of the qualifying round, shown with their qualifying results", v2Config.Cut)
	}
	if len(out) > 0 {
		out[0].Divider = fmt.Sprintf("Did not qualify for v2: below the top %d of the qualifying round, shown with their qualifying results", v2Config.Cut)
	}
	if len(provisional) > 0 {
		provisional[0].Divider, provisional[0].FirstProvisional = provisionalDivider, true
	}
	return slices.Concat(placed, running, out, provisional)
}

// The board each page shows.
const (
	boardHome       = "home" // what the home page and /leaderboard show
	boardQualifying = "qualifying"
	boardV2         = "v2"
)

// roundBoard is the overall board's rows, input and notes for one of the boards above; live
// shows the PUDDLE_V2_RUNNING models' live rows on a v2 board (v2Board).
func (a *app) roundBoard(which string, live bool) ([]overallRow, overallInput, map[string]any, error) {
	if !v2On() {
		in, e := a.loadOverall()
		board, label := overallScores(in), a.effortLabels()
		for i := range board {
			board[i].Effort = label(effortAll, "", board[i].Model)
		}
		return board, in, nil, e
	}
	r, e := a.loadRounds()
	if e != nil {
		return nil, overallInput{}, nil, e
	}
	notes := r.notes(which)
	if notes["Round"] == boardV2 {
		return r.v2Board(live), r.v2In, notes, nil
	}
	return r.qualifyingBoard(), r.qualIn, notes, nil
}

// homeBoard is the board the home page and /leaderboard show: the home board (overallBoard),
// but while it ranks v2 only the models with complete v2 results, placed by their v2 Score,
// with no note on the round (MainBoard: Hugo, 2026-12-13, the board speaks for itself). A model
// profile keeps the whole board, so a model still in v2, or below the cut, finds its row there.
func (a *app) homeBoard() (map[string]any, overallInput, []overallRow, error) {
	view, in, board, e := a.overallBoard("")
	notes, _ := view["Rounds"].(map[string]any)
	if e != nil || notes == nil || notes["Round"] != boardV2 {
		return view, in, board, e
	}
	var placed []overallRow
	for _, x := range board {
		if (x.Rank > 0 && !x.Qualifying) || x.Running {
			placed = append(placed, x)
		}
	}
	notes["MainBoard"] = true
	view = overallView(placed, len(in.Challenges))
	view["Rounds"] = notes
	return view, in, placed, nil
}

// notes is what the pages say about the rounds for one of the boards above: the round it
// ranks (Round; the home board's is the qualifying round until v2 is live), the board asked
// for, and how v2 is going.
func (r *rounds) notes(asked string) map[string]any {
	which := asked
	if which == boardHome {
		which = boardQualifying
		if r.Live {
			which = boardV2
		}
	}
	// The extra challenges count in the Score too, so they are v2 challenges and new ones here;
	// a model's Score counts each only from overallMinRuns runs, which the note says.
	extra := 0
	if r.New > 0 {
		extra = len(r.Extra)
	}
	qualRank := make(map[string]int, len(r.qual)) // the qualifying places, for a size view of the v2 board
	for _, x := range r.qual {
		qualRank[x.Model] = x.Rank
	}
	return map[string]any{"QualRank": qualRank, "Round": which, "Asked": asked, "Cut": v2Config.Cut, "Complete": r.Complete, "Live": r.Live, "New": r.New + extra, "Extra": extra, "MinRuns": overallMinRuns, "QualifyingCount": len(r.Qualifying), "V2Count": len(r.V2) + extra}
}

// roundOf is the round a challenge belongs to, as the challenge lists mark it: boardQualifying,
// boardV2 for a challenge only v2 runs, or "" with no rounds (or outside both).
func roundOf(id string) string {
	switch {
	case !v2On():
		return ""
	case slices.Contains(v2Config.Qualifying, id):
		return boardQualifying
	case len(v2Config.Challenges) == 0 || slices.Contains(v2Config.Challenges, id) || slices.Contains(v2Config.Extra, id):
		return boardV2
	}
	return ""
}

// homeRound is the challenge set the home board ranks, nil with no rounds (every challenge),
// and which round it is (effortAll with no rounds). /bench's minimal-prompt board follows it,
// so the two agree.
func (a *app) homeRound() ([]string, string, error) {
	if !v2On() {
		return nil, effortAll, nil
	}
	r, e := a.loadRounds()
	if e != nil {
		return nil, "", e
	}
	if r.Live {
		return r.V2, boardV2, nil
	}
	return r.Qualifying, boardQualifying, nil
}

// roundsModel is one model in GET /api/rounds.
type roundsModel struct {
	Model              string   `json:"model"`
	QualifyingComplete bool     `json:"qualifying_complete"`
	QualifyingScore    float64  `json:"qualifying_score"`
	QualifyingPlace    int      `json:"qualifying_place"`
	InTopN             bool     `json:"in_top_n"`
	Stage              string   `json:"stage"`
	V2Done             int      `json:"v2_challenges_done"`
	V2Complete         bool     `json:"v2_complete"`
	V2Score            *float64 `json:"v2_score,omitempty"`
	V2Place            int      `json:"v2_place,omitempty"`
	// The first-try record over the model's board runs (every round). On harnesses without a
	// repair round attempt 1 is the result. RepairedSolves are the runs solved only after the
	// repair round; each counts RepairCredit in the Score (a first-try solve counts 1).
	FirstTrySolved int     `json:"first_try_solved"`
	FirstTryRuns   int     `json:"first_try_runs"`
	FirstTryRate   float64 `json:"first_try_solve_rate"`
	RepairedRuns   int     `json:"repaired_runs"`
	RepairedSolves int     `json:"repaired_solves"`
	RepairCredit   float64 `json:"repair_credit"`
	// The reasoning effort level each round's boards show the model at (effort.go), left out
	// for the model's default level.
	QualifyingEffort string `json:"qualifying_effort,omitempty"`
	V2Effort         string `json:"v2_effort,omitempty"`
	// Runs on the PUDDLE_V2_EXTRA challenges (shown, not in the Score): challenges with
	// overallMinRuns graded runs, and the solved and graded runs over them.
	ExtraDone   int `json:"v2_extra_done,omitempty"`
	ExtraSolved int `json:"v2_extra_solved,omitempty"`
	ExtraGraded int `json:"v2_extra_graded,omitempty"`
	// A PUDDLE_V2_RUNNING model still running v2 (runningRow): its running Score, rounded as
	// V2Score, and its counted graded runs out of all it will have. Left out for every other model.
	V2Running      bool     `json:"v2_running,omitempty"`
	V2RunningScore *float64 `json:"v2_running_score,omitempty"`
	V2RunningRuns  int      `json:"v2_running_runs,omitempty"`
	V2RunningOf    int      `json:"v2_running_of,omitempty"`
}

// setEffort sets the levels from the picks.
func (m *roundsModel) setEffort(p *effortPicks) {
	if p == nil || !p.Levels {
		return
	}
	m.QualifyingEffort, m.V2Effort = p.Rounds[boardQualifying][m.Model].Level, p.Rounds[boardV2][m.Model].Level
}

func (m *roundsModel) setFirstTry(f firstTry) {
	m.FirstTrySolved, m.FirstTryRuns, m.FirstTryRate, m.RepairedRuns = f.Solved, f.Graded, f.Percent()/100, f.Repaired
	m.RepairedSolves, m.RepairCredit = f.RepairedSolved, repairCredit
}

func (r *rounds) model(name string) (roundsModel, bool) {
	m := roundsModel{Model: name, Stage: r.stage(name), InTopN: r.inCut(name), V2Complete: r.complete(name)}
	qi, qok := r.qualBy[name]
	vi, vok := r.v2By[name]
	if !qok && !vok {
		return m, false
	}
	if qok {
		q := r.qual[qi]
		m.QualifyingComplete, m.QualifyingScore, m.QualifyingPlace = q.Rank > 0, float64(q.Shown)/100, q.Rank
	}
	for _, id := range r.V2 {
		if r.v2In.Counts[name][id].Graded >= overallMinRuns {
			m.V2Done++
		}
	}
	for _, id := range r.Extra {
		if n := r.extraIn.Counts[name][id]; n.Graded > 0 {
			m.ExtraSolved, m.ExtraGraded = m.ExtraSolved+n.Solved, m.ExtraGraded+n.Graded
			if n.Graded >= overallMinRuns {
				m.ExtraDone++
			}
		}
	}
	if vok && m.V2Complete {
		score := float64(r.v2[vi].Shown) / 100
		m.V2Score, m.V2Place = &score, r.v2[vi].Rank
	}
	if x, ok := r.runRows[name]; ok {
		score := float64(x.Shown) / 100
		m.V2Running, m.V2RunningScore, m.V2RunningRuns, m.V2RunningOf = true, &score, x.RunningRuns, x.RunningOf
	}
	return m, true
}

// roundsAPI is GET /api/rounds: the v2 settings and each model's standing, in qualifying
// order; ?model=<name> gives that model alone (404 when it has no counted runs on either
// round). With no rounds it says only {"enabled":false}.
func (a *app) roundsAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	// Which harnesses POST /api/runs takes as bench runs, and the oldest the boards count: a sweep
	// driver checks these before it starts, with the rounds on or off.
	harnesses := make([]string, 0, len(benchHarnesses))
	for version := range benchHarnesses {
		harnesses = append(harnesses, version)
	}
	sort.Slice(harnesses, func(i, j int) bool { return versionLess(harnesses[i], harnesses[j]) })
	if !v2On() {
		w.Header().Set("Content-Type", "application/json")
		reply := map[string]any{"enabled": false, "bench_harnesses": harnesses, "harness_floor": benchFloor, "harness_ceiling": benchCeiling, "max_seed": benchMaxSeed, "time_all_seeds": benchTimeAllSeeds}
		addPartialCredit(reply)
		json.NewEncoder(w).Encode(reply)
		return
	}
	x, e := a.loadRounds()
	if e != nil {
		challengeListError(w, 500, "server_error")
		return
	}
	first, e := a.firstTryCounts()
	if e != nil {
		challengeListError(w, 500, "server_error")
		return
	}
	picks, e := a.loadEffortPicks()
	if e != nil {
		challengeListError(w, 500, "server_error")
		return
	}
	if name := r.URL.Query().Get("model"); name != "" {
		m, ok := x.model(name)
		if !ok {
			challengeListError(w, 404, "model_not_found")
			return
		}
		m.setFirstTry(first[name])
		m.setEffort(picks)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"cut": v2Config.Cut, "model": m})
		return
	}
	models := []roundsModel{}
	for _, q := range x.qual {
		m, _ := x.model(q.Model)
		m.setFirstTry(first[q.Model])
		m.setEffort(picks)
		models = append(models, m)
	}
	for _, v := range x.v2 {
		if _, ok := x.qualBy[v.Model]; !ok {
			m, _ := x.model(v.Model)
			m.setFirstTry(first[v.Model])
			m.setEffort(picks)
			models = append(models, m)
		}
	}
	home := boardQualifying
	if x.Live {
		home = boardV2
	}
	// min_models is kept for older clients: the home page ranks v2 once one model has complete
	// v2 results.
	w.Header().Set("Content-Type", "application/json")
	reply := map[string]any{
		"enabled": true, "bench_harnesses": harnesses, "harness_floor": benchFloor, "harness_ceiling": benchCeiling, "max_seed": benchMaxSeed, "time_all_seeds": benchTimeAllSeeds, "v2_min_harness": v2Floor, "cut": v2Config.Cut, "min_models": 1,
		"qualifying_challenges": nonNil(x.Qualifying), "v2_challenges": nonNil(x.V2), "v2_started": x.New > 0,
		"v2_extra_challenges": nonNil(x.Extra), "v2_complete_models": x.Complete, "home_board": home, "models": models,
	}
	addPartialCredit(reply)
	json.NewEncoder(w).Encode(reply)
}

func nonNil(ids []string) []string {
	if ids == nil {
		return []string{}
	}
	return ids
}
