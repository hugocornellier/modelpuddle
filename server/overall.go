package main

import (
	"database/sql"
	"fmt"
	"math"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// The overall leaderboard ranks each model over every challenge, on the same runs as the
// challenge boards (boardRuns: benchmark runs of the minimal preset at its current prompt
// version). The score puts solving first and lets efficiency order the models that solve as
// much:
//
//	score = 100 × S × (1 - efficiencyShare + efficiencyShare × E)
//
// S is the solve rate, the mean over challenges of the model's mean credit per run on each
// (passRateScore / 100): a run solved on the first try counts 1, a run solved only after the
// repair round (harness 0.3.0 on) repairCredit, an unsolved run 0; on an older harness that is
// the pass rate. Each challenge weighs the same, whatever its seed count. Only graded
// runs count: passed or failed, which a benchmark run is only when it ended done, cap_hit,
// timeout or repeat_abort (benchEndReasons); a run that ended in an error is never uploaded, and one the grader
// could not grade is not passed or failed. E is the efficiency, 0 to 1 (efficiency): the
// weighted mean of the model's typical time, typical compute and peak memory, the values its
// row shows, each placed on a log scale between fixed anchors. So efficiency moves a score by at
// most efficiencyShare of its value, and a model that solves more stays ahead unless the gap is
// under that share. The boards show the score with two decimals, floored and never above 99.99
// (shownHundredths), so 100.00 is never shown; a model that solves nothing shows 0.00. Rows go
// by the unrounded score, and a model's place is 1 + the number of ranked models whose shown
// score is strictly higher (scorePlaces), so models with the same shown score share a place:
// 1, =2, =2, 4. A two-level bootstrap (bootstrapScores) gives the score's 95% interval and the
// model's rank range, which only the model's profile shows; it redraws S and keeps the
// model's efficiency, and it never decides a place.
//
// One challenge's benchmark board (the challenge page's Benchmark tab) uses the same score over
// that one challenge: S is the model's pass rate there, and E comes from that challenge's median
// quiet solved time, median solved compute and the model's peak memory.
//
// The speed and compute ratings, shown on one challenge's bench board only, come from the
// model's place on each challenge board, scaled from 1 for the first row to 0 for the last (1
// when the model is alone on it), and averaged over the challenges; a challenge the model never
// solved counts 0. Speed is the mean of the Fastest places (quiet runs only), and a solved
// challenge with no quiet run is left out, since a busy machine says nothing about the model.
// Compute is the mean of the Least compute places, and a solved challenge with no compute
// figure is left out; a model with no active parameter count has no compute rating at all
// (shown as n/a, size unknown) rather than a last place it may not deserve. Tokens are not
// scored on their own: they are not comparable across tokenizers, and compute already counts
// them, weighted by model size.
// Rows with exactly the same score are ordered by shown typical time (shorter first, a model
// with no time after those with one), then shown speed rating (higher first, none last), then
// the share of hidden tests passed (hiddenShare), then name (boardBefore), the same on every
// page; that order never changes a place. Only models with at least overallMinRuns graded runs
// on every challenge are ranked; the rest are listed after them as provisional, with their
// score over the challenges they cover.
// The same score ranks /bench (benchBoard), over the runs of the prompt it shows.
// provisionalDivider heads a board's provisional rows.
const provisionalDivider = "Provisional (not placed)"

const overallMinRuns = 3 // graded runs (seeds) a model needs on each challenge to be ranked

// The efficiency in the score: how much it can weigh, and each metric's weight and log-scale
// anchors. A value at lo or better scores 1, at hi or worse 0 (logScale).
const (
	efficiencyShare = 0.10 // the most efficiency moves a score, as a share of its value

	speedWeight, speedLo, speedHi       = 1.0 / 3, 1.0, 3600.0 // typical time, in seconds
	computeWeight, computeLo, computeHi = 1.0 / 3, 1.0, 1e5    // typical compute, in TFLOP
	peakWeight, peakLo, peakHi          = 1.0 / 3, 1.0, 256.0  // peak memory, in GB
	maxShownHundredths                  = 9999                 // 99.99: a score never shows 100.00
)

// overallCount is one model's graded and solved board runs on one challenge, and how many of
// the solved ones were solved only after the repair round (Repaired, part of Solved).
type overallCount struct{ Graded, Solved, Repaired int }

// repairCredit is what a run solved only after the repair round counts in the Score, where a
// run solved on the first try counts 1 and an unsolved run 0. A harness without a repair round
// has no repaired runs, so its runs count 1 or 0 as before.
const repairCredit = 0.75

// repairedSolve is the SQL test for a board run solved only after the repair round: it passed,
// its repair was graded, and its first try had not passed (a repair is only offered on a
// failed first try, so the last part only guards the data).
const repairedSolve = `(r.status='passed' AND r.repair_state='graded' AND COALESCE(r.attempt1_status,'')<>'passed')`

// runCredit is one graded run's credit: 1 solved on the first try, repairCredit solved after
// the repair round, 0 not solved.
func runCredit(passed, repaired bool) float64 {
	switch {
	case !passed:
		return 0
	case repaired:
		return repairCredit
	}
	return 1
}

// Credit is the summed credit of the runs: each first-try solve 1, each repaired solve
// repairCredit.
func (x overallCount) Credit() float64 {
	return float64(x.Solved-x.Repaired) + repairCredit*float64(x.Repaired)
}

// CreditRate is the mean credit per graded run, 0 to 1 (0 with none): the challenge's share of
// the Score's base.
func (x overallCount) CreditRate() float64 {
	if x.Graded == 0 {
		return 0
	}
	return x.Credit() / float64(x.Graded)
}

// overallInput is what the score needs: the challenges, every model's run counts per
// challenge, and each challenge board's ranked models in order, per ranking key
// (rankings: "tokens", "compute", "time"); and for the typical values shown beside the
// scores, per challenge, each model's solved runs' compute (typicalCompute) and its quiet
// solved runs' inference times (typicalTime).
type overallInput struct {
	Challenges    []string
	Counts        map[string]map[string]overallCount // model -> challenge -> counts
	Boards        map[string]map[string][]string     // ranking key -> challenge -> models in rank order
	Thinking      map[string]bool                    // model -> a board run showed thinking
	HasParams     map[string]bool                    // model -> a board run has a parameter count
	SolvedCompute map[string]map[string][]int64      // model -> challenge -> nominal FLOPs of each solved run with a parameter count
	QuietMS       map[string]map[string][]int64      // model -> challenge -> inference ms of each quiet solved run
	Hidden        map[string]map[string]float64      // model -> challenge -> hidden tests passed over its graded runs, 0 to 1 (hiddenCredit)
	Partials      map[string]map[string][]float64    // model -> challenge -> each failed run's partial credit above 0, in order (loadPartials); nil when off
	Peaks         map[string]peakMemory              // peakKey(model) -> its shown peak memory (peakMemories)
	// Extra is model -> the PUDDLE_V2_EXTRA challenges its Score counts on top of Challenges:
	// those it has overallMinRuns graded runs on (splitExtra).
	Extra map[string][]string
}

// scope is the challenges the model's row is scored over: Challenges plus its counted extras.
func (in overallInput) scope(model string) []string {
	if x := in.Extra[model]; len(x) > 0 {
		return append(slices.Clone(in.Challenges), x...)
	}
	return in.Challenges
}

// splitExtra takes the extra challenges out of Challenges (the input was loaded over both)
// and counts each in a model's Score once the model has overallMinRuns graded runs on it, so
// a new challenge moves the Score as soon as the model has run it, and a model that has not
// run it yet is not ranked down. Runs on an extra still under that stay in Counts (the Solved
// count shows them) but leave the model's time, compute and hidden-test figures.
func (in *overallInput) splitExtra(extra []string) {
	if len(extra) == 0 {
		return
	}
	var published []string
	in.Challenges = slices.DeleteFunc(in.Challenges, func(id string) bool {
		if slices.Contains(extra, id) {
			published = append(published, id)
			return true
		}
		return false
	})
	in.Extra = map[string][]string{}
	for model, counts := range in.Counts {
		for _, id := range published {
			if counts[id].Graded >= overallMinRuns {
				in.Extra[model] = append(in.Extra[model], id)
				continue
			}
			delete(in.SolvedCompute[model], id)
			delete(in.QuietMS[model], id)
			delete(in.Hidden[model], id)
		}
	}
}

// pendingExtra is the model's graded runs on extra challenges its Score does not count yet
// (under overallMinRuns), and on how many.
func (in overallInput) pendingExtra(model string, extra []string) (sum overallCount, run int) {
	for _, id := range extra {
		if n := in.Counts[model][id]; n.Graded > 0 && !slices.Contains(in.Extra[model], id) {
			sum.Graded, sum.Solved, sum.Repaired = sum.Graded+n.Graded, sum.Solved+n.Solved, sum.Repaired+n.Repaired
			run++
		}
	}
	return sum, run
}

type overallRow struct {
	Rank                    int // the place, shared by a tie group; 0: provisional, not ranked
	Model, URL              string
	Think, Current          bool
	Solved, Graded, Covered int
	Repaired                int // of Solved, the runs solved only after the repair round (each counts repairCredit)
	Total                   int // challenges in the scope
	SolveRate               float64
	Compute, Speed, Score   float64 // compute and speed are the ratings, 0 to 1
	Efficiency              float64 // E in the score, 0 to 1 (efficiency)
	HasCompute              bool    // the model's active parameter count is known
	ScoreText, RateText     string
	ComputeText, SpeedText  string      // the speed and compute ratings out of 100, shown only on one challenge's bench board; ComputeText is "" without one
	TypicalCompute          string      // typicalCompute of the solved runs, "" when none
	ComputeChallenges       int         // challenges with a solved run with compute, which TypicalCompute is over
	TypicalTime             string      // typicalTime of the quiet solved runs, "" when none
	TimeChallenges          int         // challenges with a quiet solved run, which TypicalTime is over
	Peak                    *peakMemory // nil: not measured at the bench's context
	PercentText             string
	ExtraNote               string     // with PUDDLE_V2_EXTRA, what of RateText is on the extra challenges (withExtra), "" for none
	Provisional             string     // why the model is not ranked, "" when it is
	ProvisionalDetail       string     // the same, challenge by challenge: "only 2 runs on webdev-001"
	FirstProvisional        bool       // the first provisional row, under the board's divider
	Divider                 string     // the divider row above this row, "" for none: provisionalDivider, or a v2 board's section
	Stage                   string     // the model's v2 stage (v2board.go) under its name, "" with no rounds
	StageShort              string     // Stage for a narrow screen
	Qualifying              bool       // a v2 board row that shows the model's qualifying results: not placed on that board
	QualPlace               int        // with Qualifying, the model's qualifying place; 0: provisional there
	Badge                   modelBadge // the model's badge, as on /bench
	Effort                  string     // the reasoning effort level the row shows (effortPick.Label), "" when the model has only its default
	Low, High               float64    // the score's 95% interval
	RankLow, RankHigh       int        // the 95% rank range; 0 when provisional
	IntervalText            string     // "81.04 to 97.91", shown on the profile only
	RankRangeText           string     // "rank in redraws #2 to #4", "" when provisional; profile only
	Tied                    bool       // another ranked model has the same place
	Shown                   int        // the score as shown (ScoreText), in hundredths (shownHundredths)
	order                   float64    // what the board orders by: the unrounded score
	HiddenShare             float64    // hidden tests passed, averaged per challenge (hiddenShare): orders equal scores
	SpeedShown              int        // the speed rating rounded as SpeedText, 0 to 100, a tie-break in boardBefore; -1: no speed value
	TimeShown               int64      // the typical time as shown (shownTime), in ms; -1: no time
	Running                 bool       // a PUDDLE_V2_RUNNING model's live row on a v2 board (runningRow): no place
	RunningRuns, RunningOf  int        // with Running, its counted graded runs on v2 and the extras, and all it will have
}

// LiveTitle is a live row's place cell tooltip.
func (x overallRow) LiveTitle() string {
	return fmt.Sprintf("Still running: %d of %d runs in. Not placed until all of them are.", x.RunningRuns, x.RunningOf)
}

// key is the row as boardBefore orders it.
func (x overallRow) key(ranked bool) boardKey {
	return boardKey{Ranked: ranked, Score: x.order, Time: x.TimeShown, Speed: x.SpeedShown, Hidden: x.HiddenShare, Model: x.Model}
}

// StageLine is the v2 stage under the model's name on a board, with the qualifying place on a
// v2 board row that is not placed there: "did not qualify for v2 · qualifying place 27".
func (x overallRow) StageLine() string {
	if x.Qualifying && x.QualPlace > 0 {
		return fmt.Sprintf("%s · qualifying place %d", x.Stage, x.QualPlace)
	}
	return x.Stage
}

// StageLineShort is StageLine for a phone's narrow name column: "v2: 0 of 8 new done · qualifying #3".
func (x overallRow) StageLineShort() string {
	if x.Qualifying && x.QualPlace > 0 {
		return fmt.Sprintf("%s · qualifying #%d", x.StageShort, x.QualPlace)
	}
	return x.StageShort
}

// PlaceTitle is the place cell's tooltip.
func (x overallRow) PlaceTitle() string { return placeTitle(x.Tied) }

// ScoreSummary is the profile's plain account of the score, with what the boards leave out:
// "Score 95.23. 95% range 81.04 to 97.91 over 21 runs." A provisional model's range covers only
// the challenges it has run, so it says how many.
func (x overallRow) ScoreSummary() string {
	runs := fmt.Sprintf("%d %s", x.Graded, plural(x.Graded, "run", "runs"))
	if x.Provisional != "" {
		runs += fmt.Sprintf(" on %d of %d challenges", x.Covered, x.Total)
	}
	score := "Score"
	if x.Qualifying {
		score = "Qualifying Score"
	}
	summary := fmt.Sprintf("%s %s. 95%% range %s over %s.", score, x.ScoreText, x.IntervalText, runs)
	if benchPartialCredit {
		summary += " An unsolved run counts up to " + partialCreditShown() + ", " + partialCreditWords + "."
	}
	return summary
}

// RankSummary says where the model ranked in the redraws behind its range, for the profile:
// "Rerun with other seeds, it would likely place #2 to #4." It is "" for a provisional model, which has
// no rank.
func (x overallRow) RankSummary() string {
	switch {
	case x.RankLow == 0 || x.Qualifying:
		return ""
	case x.RankLow == x.RankHigh:
		return fmt.Sprintf("Rerun with other seeds, it would likely place #%d.", x.RankLow)
	}
	return fmt.Sprintf("Rerun with other seeds, it would likely place #%d to #%d.", x.RankLow, x.RankHigh)
}

// shownHundredths is a score as the overall boards show it, in hundredths: floored, so 97.839
// is 9783 ("97.83"), and never above maxShownHundredths, so no score shows 100.00. The small
// nudge keeps a score that is exactly on a hundredth from flooring down on float error. Places
// compare these, so models share a place only when their shown scores are equal.
func shownHundredths(score float64) int {
	return min(int(math.Floor(score*100+1e-9)), maxShownHundredths)
}

// scoreText shows an overall score with exactly two decimals: "97.83", "99.99", "0.00".
func scoreText(score float64) string {
	h := shownHundredths(score)
	return fmt.Sprintf("%d.%02d", h/100, h%100)
}

// logScale places v on a log scale from hi (0) to lo (1), clamped to 0 to 1: with lo 1 and hi
// 3600, 1 s and less is 1, 60 s is 0.5 and an hour or more is 0.
func logScale(v, lo, hi float64) float64 {
	return min(max((math.Log(hi)-math.Log(v))/(math.Log(hi)-math.Log(lo)), 0), 1)
}

// efficiency is E in the score, 0 to 1: the weighted mean of logScale over the model's typical
// time (seconds), typical compute (TFLOP) and peak memory (GB). A value of 0 or less is
// missing (no quiet solve, no compute figure, peak memory not measured): it is left out and
// the other weights count in full. With none, E is 0.
func efficiency(seconds, tflop, gb float64) float64 {
	sum, weights := 0.0, 0.0
	for _, m := range [...]struct{ v, weight, lo, hi float64 }{
		{seconds, speedWeight, speedLo, speedHi},
		{tflop, computeWeight, computeLo, computeHi},
		{gb, peakWeight, peakLo, peakHi},
	} {
		if m.v > 0 {
			sum += m.weight * logScale(m.v, m.lo, m.hi)
			weights += m.weight
		}
	}
	if weights == 0 {
		return 0
	}
	return sum / weights
}

// efficiencyFactor is what the solve rate is multiplied by in the score: 1 - efficiencyShare
// at E 0, up to 1 at E 1.
func efficiencyFactor(e float64) float64 { return 1 - efficiencyShare + efficiencyShare*e }

// scoreMeaning says what an overall score is, in the score's tooltip and on the profile.
var scoreMeaning = "solve rate (per-challenge average, each challenge weighs the same; a solve after the repair round counts " + creditText(repairCredit) + ") first; speed, compute and peak memory move it by up to 10%; max 99.99"

// challengeScoreMeaning says what the score is on one challenge's bench board.
var challengeScoreMeaning = "solve rate on this challenge (a solve after the repair round counts " + creditText(repairCredit) + ") first; its speed, compute and peak memory there move it by up to 10%; max 99.99"

// placeTitle explains a place in its tooltip.
func placeTitle(tied bool) string {
	title := "place = 1 + the number of models with a higher score"
	if tied {
		title = "shared: another model has the same score · " + title
	}
	return title
}

// boardKey is what boardBefore orders a board row by.
type boardKey struct {
	Ranked bool
	Score  float64 // the unrounded score
	Time   int64   // the shown typical time in ms (shownTime), shorter is faster; -1: no time
	Speed  int     // the shown speed rating, 0 to 100 (higher is faster); -1: no speed value
	Hidden float64 // the hidden share (hiddenShare)
	Model  string
}

// boardBefore is the one board order every page uses: ranked models first, then by score
// (Score: unrounded on the overall boards), then by shown typical time (shorter first; no time goes after any), then by
// shown speed rating (higher first; none goes after any), then by the share of hidden tests
// passed, then by name. Times and ratings compare as shown, so the visitor sees the faster
// model first, and two rows showing "19.4 s" fall through to the rating. Only the order within
// a place, among exactly equal scores, depends on speed and the hidden share. decided is false when the two rows are the same
// model, which a caller may order further.
func boardBefore(a, b boardKey) (before, decided bool) {
	switch {
	case a.Ranked != b.Ranked:
		return a.Ranked, true
	case a.Score != b.Score:
		return a.Score > b.Score, true
	case a.Time != b.Time: // -1 (none) is after every time
		if a.Time < 0 || b.Time < 0 {
			return b.Time < 0, true
		}
		return a.Time < b.Time, true
	case a.Speed != b.Speed: // -1 (none) is below every rating
		return a.Speed > b.Speed, true
	case a.Hidden != b.Hidden:
		return a.Hidden > b.Hidden, true
	case a.Model != b.Model:
		return a.Model < b.Model, true
	}
	return false, false
}

// placeRow is one board row as scorePlaces sees it.
type placeRow struct {
	Model  string
	Shown  int // the score as shown, in its last digit (overallRow.Shown)
	Ranked bool
}

// scorePlaces gives each ranked row its place, standard competition ranking on the shown
// score: 1 + the number of ranked models whose shown score is strictly higher, so equal
// scores share a place and the next place skips (1, =2, =2, 4). A model with several rows
// (/bench) counts once. shared is true when a row of another model has the same place;
// provisional rows get place 0.
func scorePlaces(rows []placeRow) (place []int, shared []bool) {
	place, shared = make([]int, len(rows)), make([]bool, len(rows))
	for i, s := range rows {
		if !s.Ranked {
			continue
		}
		above := map[string]bool{}
		for _, o := range rows {
			if o.Ranked && o.Shown > s.Shown {
				above[o.Model] = true
			}
		}
		place[i] = 1 + len(above)
	}
	for i := range rows {
		for j := range rows {
			if place[i] > 0 && place[i] == place[j] && rows[i].Model != rows[j].Model {
				shared[i] = true
			}
		}
	}
	return place, shared
}

// hiddenShare is the tie order's measure: the share of hidden tests a model's runs passed,
// averaged over the challenges it has graded runs on, each weighing the same, as the score
// does (hidden holds each challenge's share, hiddenCredit).
func hiddenShare(counts map[string]overallCount, hidden map[string]float64, challenges []string) float64 {
	sum, n := 0.0, 0
	for _, c := range challenges {
		if counts[c].Graded > 0 {
			sum += hidden[c]
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}

// typicalTime is a model's typical time, shown in the Speed column: on each challenge the
// median inference of its quiet solved runs, then the geometric mean of those medians over the
// challenges with at least one, so each challenge weighs the same and one long challenge does
// not swamp the short ones. A pooled median over every run would hide that a model is faster on
// most challenges. n is the number of challenges it is over; 0 when there are none.
func typicalTime(byChallenge map[string][]int64) (ms int64, n int) {
	return meanOfMedians(byChallenge)
}

// typicalCompute is a model's typical compute, shown in the Compute column, the same way:
// on each challenge the median nominal compute of its solved runs, then the geometric mean of
// those medians over the challenges with at least one. n is the number of challenges it is
// over; 0 when there are none (no solve, or no active parameter count).
func typicalCompute(byChallenge map[string][]int64) (flops int64, n int) {
	return meanOfMedians(byChallenge)
}

// meanOfMedians is the geometric mean of each challenge's median, over the challenges with at
// least one value, and how many challenges that is; a value under 1 counts as 1.
func meanOfMedians(byChallenge map[string][]int64) (typical int64, n int) {
	logs := 0.0
	for _, values := range byChallenge {
		if len(values) == 0 {
			continue
		}
		logs += math.Log(float64(max(median(values), 1)))
		n++
	}
	if n == 0 {
		return 0, 0
	}
	return int64(math.Round(math.Exp(logs / float64(n)))), n
}

// formatTypical shows a typical time as a measured inference time is shown ("19.1 s").
func formatTypical(ms int64) string {
	text, _ := formatInference(sql.NullInt64{Int64: ms, Valid: true}, sql.NullString{String: "measured", Valid: true})
	return text
}

// shownTime is a typical time as formatTypical shows it, in ms: 19437 ms shows "19.4 s" and is
// 19400; 61500 ms shows "1 m 02 s" and is 62000. The tie order compares these, so what is shown
// is what orders.
func shownTime(ms int64) int64 {
	if ms < 60000 { // the same %.1f as formatInference, so a half rounds as the text does
		seconds, _ := strconv.ParseFloat(fmt.Sprintf("%.1f", float64(ms)/1000), 64)
		return int64(math.Round(seconds*10)) * 100
	}
	return (ms + 500) / 1000 * 1000
}

// typicalMeaning is the Speed column's header tooltip.
const typicalMeaning = "typical time: the geometric mean over challenges of each challenge's median quiet solved run (part of the Score's efficiency)"

// typicalTitle is a typical time's tooltip; it says how many challenges the time is over when
// that is not all of them.
func typicalTitle(n, total int) string {
	title := "typical time: the geometric mean over challenges of each challenge's median quiet solved run"
	if n < total {
		title += fmt.Sprintf(", over %d of %d challenges", n, total)
	}
	return title
}

// TimeTitle is the typical time's tooltip.
func (x overallRow) TimeTitle() string { return typicalTitle(x.TimeChallenges, x.Total) }

// RepairNote is the Solved cell's tooltip when some solves needed the repair round, "" when
// none did.
func (x overallRow) RepairNote() string { return repairNote(x.Repaired) }

// SolvedTitle is the Solved cell's tooltip: RepairNote and ExtraNote.
func (x overallRow) SolvedTitle() string {
	return strings.TrimPrefix(strings.TrimSuffix(x.RepairNote()+"; "+x.ExtraNote, "; "), "; ")
}

// repairNote says how many of a count's solves came after the repair round and what they
// count: "2 solved after the repair round, each counting 0.75 in the Score".
func repairNote(repaired int) string {
	if repaired == 0 {
		return ""
	}
	return fmt.Sprintf("%d solved after the repair round, each counting %s in the Score", repaired, creditText(repairCredit))
}

// creditText shows a credit without trailing zeros: 1, 0.75, 0.
func creditText(c float64) string { return strconv.FormatFloat(c, 'f', -1, 64) }

// computeMeaning is the Compute column's header tooltip on the overall boards.
const computeMeaning = "typical compute per solve, averaged per challenge: the geometric mean over challenges of each challenge's median solved run, in nominal compute (2 × active parameters × tokens; part of the Score's efficiency)"

// computeTitle is a typical compute's tooltip; it says how many challenges the value is over
// when that is not all of them.
func computeTitle(n, total int) string {
	title := "typical compute per solve, averaged per challenge: the geometric mean over challenges of each challenge's median solved run"
	if n < total {
		title += fmt.Sprintf(", over %d of %d challenges", n, total)
	}
	return title
}

// ComputeTitle is the typical compute's tooltip.
func (x overallRow) ComputeTitle() string { return computeTitle(x.ComputeChallenges, x.Total) }

// hiddenCredit is the SQL sum of the hidden tests a challenge's graded runs passed, out of the
// challenge's full suite (s.size: the most hidden tests any run reported, as suiteSizes): a
// solved run passes them all; a blank or collapsed total (a patch that broke the build reports
// "0 of 1") counts as none passed.
const hiddenCredit = `COALESCE(sum(CASE WHEN r.status='passed' THEN s.size WHEN r.hidden_total=s.size THEN min(COALESCE(r.hidden_passed,0),s.size) ELSE 0 END),0)`

// boardPlace scales a 0-based place on a board of n rows from 1 (first) to 0 (last).
func boardPlace(index, n int) float64 {
	if n <= 1 {
		return 1
	}
	return float64(n-1-index) / float64(n-1)
}

// placeOn finds a model's 0-based place on a board, or -1.
func placeOn(board []string, model string) int {
	for i, m := range board {
		if m == model {
			return i
		}
	}
	return -1
}

// overallScores computes and orders the overall board: ranked models by score (then, for
// exactly equal scores, the typical time, the speed rating, the hidden share and name:
// boardBefore), then the provisional ones the same way.
func overallScores(in overallInput) []overallRow {
	var rows []overallRow
	for model, counts := range in.Counts {
		scope := in.scope(model)
		x := overallRow{Model: model, URL: modelURL(model), Think: in.Thinking[model], HasCompute: in.HasParams[model], Total: len(scope)}
		var computeSum, speed float64
		computeN, speedN, few := 0, 0, 0
		for _, c := range scope {
			n, ok := counts[c]
			if ok && n.Graded > 0 {
				x.Covered++
				if n.Graded < overallMinRuns {
					few++
				}
			}
			x.Graded += n.Graded
			x.Solved += n.Solved
			x.Repaired += n.Repaired
			if n.Solved == 0 { // not solved: 0 for both
				computeN++
				speedN++
				continue
			}
			if compute := in.Boards["compute"][c]; placeOn(compute, model) >= 0 {
				x.HasCompute = true
				computeN++
				computeSum += boardPlace(placeOn(compute, model), len(compute))
			}
			if fastest := in.Boards["time"][c]; placeOn(fastest, model) >= 0 {
				speedN++
				speed += boardPlace(placeOn(fastest, model), len(fastest))
			}
		}
		if x.Graded > 0 {
			x.SolveRate = float64(x.Solved) / float64(x.Graded)
		}
		if x.HasCompute || x.Solved == 0 { // solving nothing is last on compute, whatever the size
			if computeN > 0 {
				x.Compute = computeSum / float64(computeN)
			}
			x.ComputeText = fmt.Sprintf("%.0f", 100*x.Compute)
		}
		if speedN > 0 {
			x.Speed = speed / float64(speedN)
		}
		var seconds, tflop, gb float64 // the efficiency's metrics, 0 when missing
		if flops, n := typicalCompute(in.SolvedCompute[model]); n > 0 {
			x.TypicalCompute, x.ComputeChallenges = formatComputeShort(flops), n
			tflop = float64(flops) / 1e12
		}
		x.TimeShown = -1
		if ms, n := typicalTime(in.QuietMS[model]); n > 0 {
			x.TypicalTime, x.TimeChallenges, x.TimeShown = formatTypical(ms), n, shownTime(ms)
			seconds = float64(ms) / 1000
		}
		if p, ok := in.Peaks[peakKey(model)]; ok {
			gb = float64(p.Bytes) / 1e9
		}
		x.Score, _ = creditScore(counts, in.Partials[model], scope)
		x.Efficiency = efficiency(seconds, tflop, gb)
		x.Score *= efficiencyFactor(x.Efficiency)
		x.Shown, x.ScoreText, x.order = shownHundredths(x.Score), scoreText(x.Score), x.Score
		x.HiddenShare = hiddenShare(counts, in.Hidden[model], scope)
		x.RateText = fmt.Sprintf("%d/%d", x.Solved, x.Graded)
		x.PercentText = fmt.Sprintf("%.0f%%", 100*x.SolveRate)
		x.SpeedText = fmt.Sprintf("%.0f", 100*x.Speed)
		x.SpeedShown = -1
		if speedN > 0 {
			x.SpeedShown = int(math.RoundToEven(100 * x.Speed)) // as %.0f rounds it in SpeedText
		}
		switch {
		case x.Total == 0:
			x.Provisional = "no challenges"
		case x.Covered < x.Total:
			x.Provisional = fmt.Sprintf("not run on %d of %d challenges", x.Total-x.Covered, x.Total)
		case few > 0:
			x.Provisional = fmt.Sprintf("under %d runs on %d %s", overallMinRuns, few, plural(few, "challenge", "challenges"))
		}
		if x.Provisional != "" {
			x.ProvisionalDetail = provisionalDetail(counts, scope, x.Provisional)
		}
		rows = append(rows, x)
	}
	ranked := func(x overallRow) bool { return x.Provisional == "" }
	isRanked := map[string]bool{}
	for _, x := range rows {
		isRanked[x.Model] = ranked(x)
	}
	factors := map[string]float64{}
	for _, x := range rows {
		factors[x.Model] = efficiencyFactor(x.Efficiency)
	}
	stats := cachedBootstrapCredits(in.Challenges, in.Counts, isRanked, factors, in.Extra, in.Partials)
	for i := range rows {
		x, s := &rows[i], stats[rows[i].Model]
		x.Low, x.High, x.RankLow, x.RankHigh = s.Low, s.High, s.RankLow, s.RankHigh
		x.IntervalText, x.RankRangeText = intervalText(s.Low, s.High), rankRangeText(s.RankLow, s.RankHigh)
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		before, _ := boardBefore(a.key(ranked(a)), b.key(ranked(b)))
		return before
	})
	keys := make([]placeRow, len(rows))
	for i := range rows {
		keys[i] = placeRow{Model: rows[i].Model, Shown: rows[i].Shown, Ranked: ranked(rows[i])}
		rows[i].FirstProvisional = !ranked(rows[i]) && (i == 0 || ranked(rows[i-1]))
		if rows[i].FirstProvisional {
			rows[i].Divider = provisionalDivider
		}
	}
	place, shared := scorePlaces(keys)
	for i := range rows {
		rows[i].Rank, rows[i].Tied = place[i], shared[i]
	}
	return rows
}

// provisionalDetail says challenge by challenge why a model is provisional: "only 2 runs on
// webdev-001", "not run on go-001". Past a few challenges it falls back to the summary.
func provisionalDetail(counts map[string]overallCount, challenges []string, summary string) string {
	var parts []string
	missing, few := 0, 0
	for _, c := range challenges {
		switch n := counts[c].Graded; {
		case n == 0:
			parts = append(parts, "not run on "+c)
			missing++
		case n < overallMinRuns:
			parts = append(parts, fmt.Sprintf("only %d %s on %s", n, plural(n, "run", "runs"), c))
			few++
		}
	}
	if len(parts) == 0 {
		return summary
	}
	if len(parts) > 3 {
		// Too many to list: count both reasons, which the board's short text may not.
		parts = nil
		if missing > 0 {
			parts = append(parts, fmt.Sprintf("not run on %d of %d challenges", missing, len(challenges)))
		}
		if few > 0 {
			parts = append(parts, fmt.Sprintf("under %d runs on %d %s", overallMinRuns, few, plural(few, "challenge", "challenges")))
		}
	}
	return strings.Join(parts, ", ")
}

// loadOverall reads the overall board's input from the database: the board runs
// (boardRuns) over every challenge.
func (a *app) loadOverall() (overallInput, error) {
	return a.loadOverallWhere(a.boardRunsIn("r", effortAll), nil, false)
}

// loadOverallWhere reads the input of an overall board over the runs r that where (with its
// args) keeps: every challenge, or with played only the challenges those runs cover, and every
// model's shown peak memory.
// Challenges are in ID order, as on the home page.
func (a *app) loadOverallWhere(where string, args []any, played bool) (overallInput, error) {
	return a.loadOverallKeyed("r.model_name", where, args, played)
}

// loadOverallKeyed is loadOverallWhere with the rows keyed by the SQL expression key over the
// runs r instead of the model's name: effortKey scores each reasoning effort level of a model
// as a model of its own (effort.go). Peak memory stays the model's.
func (a *app) loadOverallKeyed(key, where string, args []any, played bool) (overallInput, error) {
	in := overallInput{Counts: map[string]map[string]overallCount{}, Boards: map[string]map[string][]string{}, Thinking: map[string]bool{}, HasParams: map[string]bool{}, SolvedCompute: map[string]map[string][]int64{}, QuietMS: map[string]map[string][]int64{}, Hidden: map[string]map[string]float64{}}
	query, queryArgs := "SELECT id FROM challenges ORDER BY id", []any(nil)
	if played {
		query, queryArgs = "SELECT DISTINCT r.challenge_id FROM runs r WHERE r.status IN ('passed','failed') AND "+where+" ORDER BY r.challenge_id", args
	}
	rows, e := a.db.Query(query, queryArgs...)
	if e != nil {
		return in, e
	}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return in, e
		}
		in.Challenges = append(in.Challenges, id)
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return in, e
	}
	// The thinking tag follows what the runs showed (thinking_seen), as on the boards. The hidden
	// tests passed (hiddenCredit) order equal scores.
	rows, e = a.db.Query(`SELECT r.challenge_id,`+key+`,count(*),COALESCE(sum(r.status='passed'),0),COALESCE(sum(`+repairedSolve+`),0),max(COALESCE(r.thinking_seen,r.think)),max(r.active_params IS NOT NULL),`+hiddenCredit+`,COALESCE(max(s.size),0) FROM runs r LEFT JOIN (SELECT challenge_id,max(hidden_total) AS size FROM runs WHERE hidden_total>0 GROUP BY challenge_id) s ON s.challenge_id=r.challenge_id WHERE r.status IN ('passed','failed') AND `+where+` GROUP BY r.challenge_id,`+key, args...)
	if e != nil {
		return in, e
	}
	for rows.Next() {
		var challenge, model string
		var n overallCount
		var think, params bool
		var credit, suite int64
		if e = rows.Scan(&challenge, &model, &n.Graded, &n.Solved, &n.Repaired, &think, &params, &credit, &suite); e != nil {
			rows.Close()
			return in, e
		}
		if in.Counts[model] == nil {
			in.Counts[model], in.Hidden[model] = map[string]overallCount{}, map[string]float64{}
		}
		in.Counts[model][challenge] = n
		if suite > 0 && n.Graded > 0 {
			in.Hidden[model][challenge] = float64(credit) / float64(int64(n.Graded)*suite)
		}
		in.Thinking[model] = in.Thinking[model] || think
		in.HasParams[model] = in.HasParams[model] || params
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return in, e
	}
	// With partial credit on, the failed runs among the same graded runs that earned some.
	if in.Partials, e = a.loadPartials(key, where, args); e != nil {
		return in, e
	}
	// Typical values, per challenge: every solved run's compute, and the inference time of the
	// quiet ones that the Fastest boards count (quietTime). With timeAllSeeds on, a quiet solved
	// run above the seed limit (timedRuns) adds its time but not its compute.
	counted := "1"
	if timeAllSeeds() {
		counted = "COALESCE(" + seedCond("r") + ",0)"
	}
	rows, e = a.db.Query(`SELECT `+key+`,r.challenge_id,r.compute_flops,r.inference_ms,COALESCE(1`+quietTime+`,0),`+counted+` FROM runs r WHERE r.status='passed' AND `+timedRuns(where), args...)
	if e != nil {
		return in, e
	}
	for rows.Next() {
		var model, challenge string
		var flops, ms sql.NullInt64
		var quiet, inLimit bool
		if e = rows.Scan(&model, &challenge, &flops, &ms, &quiet, &inLimit); e != nil {
			rows.Close()
			return in, e
		}
		if flops.Valid && inLimit {
			if in.SolvedCompute[model] == nil {
				in.SolvedCompute[model] = map[string][]int64{}
			}
			in.SolvedCompute[model][challenge] = append(in.SolvedCompute[model][challenge], flops.Int64)
		}
		if quiet && ms.Valid {
			if in.QuietMS[model] == nil {
				in.QuietMS[model] = map[string][]int64{}
			}
			in.QuietMS[model][challenge] = append(in.QuietMS[model][challenge], ms.Int64)
		}
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return in, e
	}
	for _, category := range rankings {
		boards, e := a.boardOrdersKeyed(key, category, where, args)
		if e != nil {
			return in, e
		}
		in.Boards[category.Key] = boards
	}
	in.Peaks, _, e = peakMemories(a.db)
	if key != "r.model_name" {
		for k := range in.Counts {
			model, _ := splitEffortKey(k)
			if p, ok := in.Peaks[peakKey(model)]; ok {
				in.Peaks[peakKey(k)] = p
			}
		}
	}
	return in, e
}

// boardOrdersKeyed lists every challenge board's ranked models in one category, in rank
// order, over the runs r that where (with its args) keeps: each model's best passing run,
// ordered and filtered exactly as runRank does. Rows are keyed by the SQL expression key, as
// loadOverallKeyed keys them.
func (a *app) boardOrdersKeyed(key string, category ranking, where string, args []any) (map[string][]string, error) {
	rows, e := a.db.Query(`WITH best AS (SELECT r.id,r.challenge_id,`+key+` AS board_key,r.tokens_total,r.human_turns,r.submitted_at,r.inference_ms,r.compute_flops,ROW_NUMBER() OVER (PARTITION BY r.challenge_id,`+key+` ORDER BY `+prefixed(category.Order, "r")+`) AS model_rank FROM runs r WHERE r.status='passed' AND `+category.runs(where)+category.Filter+`) SELECT challenge_id,board_key FROM best WHERE model_rank=1 ORDER BY challenge_id,`+category.Order, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	boards := map[string][]string{}
	for rows.Next() {
		var challenge, model string
		if e = rows.Scan(&challenge, &model); e != nil {
			return nil, e
		}
		boards[challenge] = append(boards[challenge], model)
	}
	return boards, rows.Err()
}

// overallBoard is the home page's overall board (roundBoard) for a page; current marks one
// model's row.
func (a *app) overallBoard(current string) (map[string]any, overallInput, []overallRow, error) {
	return a.overallBoardOf(boardHome, current)
}

// overallBoardOf is one of roundBoard's boards, its template data with the round's notes.
func (a *app) overallBoardOf(which, current string) (map[string]any, overallInput, []overallRow, error) {
	board, in, notes, e := a.roundBoard(which, current == "") // a profile (current) keeps the board without live rows
	if e != nil {
		return nil, in, nil, e
	}
	colors, e := a.modelBadges()
	if e != nil {
		return nil, in, nil, e
	}
	for i := range board {
		board[i].Current = board[i].Model == current
		board[i].Badge = colors.of(board[i].Model)
		if p, ok := in.Peaks[peakKey(board[i].Model)]; ok {
			board[i].Peak = &p
		}
	}
	view := overallView(board, len(in.Challenges))
	view["Rounds"] = notes
	return view, in, board, nil
}

// overallView is the overall board's template data for the rows shown; the notes under the
// board ("How scoring works") cover only those rows.
func overallView(rows []overallRow, challenges int) map[string]any {
	provisional, sizeUnknown, peakUnknown, efforts := 0, false, false, false
	for _, row := range rows {
		efforts = efforts || row.Effort != ""
		if row.Rank == 0 && !row.Running {
			provisional++
		}
		sizeUnknown = sizeUnknown || (row.Solved > 0 && !row.HasCompute)
		peakUnknown = peakUnknown || row.Peak == nil
	}
	return map[string]any{"Rows": rows, "Challenges": challenges, "Provisional": provisional, "SizeUnknown": sizeUnknown, "PeakUnknown": peakUnknown, "MinRuns": overallMinRuns, "Efforts": efforts}
}

// homeBoardRows is how many rows of the overall board the home page shows; /leaderboard shows
// them all.
const homeBoardRows = 8

// topOverall cuts an overall board to its first n rows (ranked models come first), with Total,
// the full board's row count, set when rows were cut, and
// Placed, how many of them have a place.
func topOverall(board []overallRow, challenges, n int) map[string]any {
	if len(board) <= n {
		return overallView(board, challenges)
	}
	view := overallView(board[:n], challenges)
	placed := 0
	for _, row := range board {
		if row.Rank > 0 {
			placed++
		}
	}
	view["Total"], view["Placed"] = len(board), placed
	return view
}

// plural picks the singular or plural word for n.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// formatTokensShort shows a token count compactly for a narrow cell: 850, 8.1k, 31k, 1.2M.
func formatTokensShort(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d", n)
	case n < 9950:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	case n < 999500:
		return fmt.Sprintf("%.0fk", float64(n)/1e3)
	}
	return fmt.Sprintf("%.1fM", float64(n)/1e6)
}

// modelURL is a model's profile link: /model/ and the name as it is, each path segment
// escaped, so "qwen3.5:9b" stays /model/qwen3.5:9b and "hf.co/org/m:q4" keeps its slashes.
func modelURL(name string) string {
	parts := strings.Split(name, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return "/model/" + strings.Join(parts, "/")
}
