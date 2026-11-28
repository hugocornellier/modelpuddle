package main

import (
	"database/sql"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// The overall leaderboard ranks each model over every challenge, on the same runs as the
// challenge boards (boardRuns: benchmark runs of the minimal preset at its current prompt
// version):
//
//	score = 100 × the mean over challenges of the model's pass rate on each
//
// Each challenge weighs the same, whatever its seed count. Only graded runs count: passed or
// failed, which a benchmark run is only when it ended done, cap_hit or timeout (benchEndReasons);
// a run that ended in an error is never uploaded, and one the grader could not grade is not
// passed or failed. The boards show the score with one decimal, and a model's place is 1 + the
// number of ranked models whose shown score is strictly higher (scorePlaces), so models with
// the same shown score share a place: 1, =2, =2, 4. A two-level bootstrap (bootstrapScores)
// gives the score's 95% interval and the model's rank range, which only the model's profile
// shows; they never decide a place.
//
// Speed and compute are the efficiency signals, shown beside the score but not part of it:
// time depends on the machine, and compute on a parameter count the model card gives. Both
// come from the model's place on each challenge board, scaled from 1 for the first row to 0 for
// the last (1 when the model is alone on it), and averaged over the challenges; a challenge the
// model never solved counts 0. Speed is the mean of the Fastest places (quiet runs only), and a
// solved challenge with no quiet run is left out, since a busy machine says nothing about the
// model. Compute is the mean of the Least compute places, and a solved challenge with no compute
// figure is left out; a model with no active parameter count has no compute rating at all
// (shown as n/a, size unknown) rather than a last place it may not deserve. Tokens are not
// scored on their own: they are not comparable across tokenizers, and compute already counts
// them, weighted by model size.
// Models are ordered by shown score, then within a shared place by shown typical time (shorter
// first, a model with no time after those with one), then shown speed rating (higher first,
// none last), then the share of hidden tests passed (hiddenShare), then name (boardBefore), the
// same on every page; that order never changes a place. Only models with at least overallMinRuns graded runs on every challenge are
// ranked; the rest are listed after them as provisional, with their score over the challenges
// they cover.
// The same score ranks /bench (benchBoard), over the runs of the prompt it shows.
const overallMinRuns = 3 // graded runs (seeds) a model needs on each challenge to be ranked

// overallCount is one model's graded and solved board runs on one challenge.
type overallCount struct{ Graded, Solved int }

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
}

type overallRow struct {
	Rank                    int // the place, shared by a tie group; 0: provisional, not ranked
	Model, URL              string
	Think, Current          bool
	Solved, Graded, Covered int
	Total                   int // challenges in the scope
	SolveRate               float64
	Compute, Speed, Score   float64 // compute and speed are the ratings, 0 to 1
	HasCompute              bool    // the model's active parameter count is known
	ScoreText, RateText     string
	ComputeText, SpeedText  string      // the speed and compute ratings out of 100; ComputeText is "" without one
	TypicalCompute          string      // typicalCompute of the solved runs, "" when none
	ComputeChallenges       int         // challenges with a solved run with compute, which TypicalCompute is over
	TypicalTime             string      // typicalTime of the quiet solved runs, "" when none
	TimeChallenges          int         // challenges with a quiet solved run, which TypicalTime is over
	Peak                    *peakMemory // nil: not measured at the bench's context
	PercentText             string
	Provisional             string     // why the model is not ranked, "" when it is
	ProvisionalDetail       string     // the same, challenge by challenge: "only 2 runs on webdev-001"
	FirstProvisional        bool       // the first provisional row, under the board's divider
	Badge                   modelBadge // the model's badge, as on /bench
	Low, High               float64    // the score's 95% interval
	RankLow, RankHigh       int        // the 95% rank range; 0 when provisional
	IntervalText            string     // "81.0 to 100.0", shown on the profile only
	RankRangeText           string     // "rank in redraws #2 to #4", "" when provisional; profile only
	Tied                    bool       // another ranked model has the same place
	Tenths                  int        // the score as shown (ScoreText, one decimal), in tenths (shownTenths)
	HiddenShare             float64    // hidden tests passed, averaged per challenge (hiddenShare): orders equal scores
	SpeedShown              int        // the speed board score as shown (SpeedText), 0 to 100; -1: no speed value
	TimeShown               int64      // the typical time as shown (shownTime), in ms; -1: no time
}

// key is the row as boardBefore orders it.
func (x overallRow) key(ranked bool) boardKey {
	return boardKey{Ranked: ranked, Tenths: x.Tenths, Time: x.TimeShown, Speed: x.SpeedShown, Hidden: x.HiddenShare, Model: x.Model}
}

// PlaceTitle is the place cell's tooltip.
func (x overallRow) PlaceTitle() string { return placeTitle(x.Tied) }

// ScoreSummary is the profile's plain account of the score, with what the boards leave out:
// "Score 95.2. 95% range 81.0 to 100.0 over 21 runs." A provisional model's range covers only
// the challenges it has run, so it says how many.
func (x overallRow) ScoreSummary() string {
	runs := fmt.Sprintf("%d %s", x.Graded, plural(x.Graded, "run", "runs"))
	if x.Provisional != "" {
		runs += fmt.Sprintf(" on %d of %d challenges", x.Covered, x.Total)
	}
	return fmt.Sprintf("Score %s. 95%% range %s over %s.", x.ScoreText, x.IntervalText, runs)
}

// RankSummary says where the model ranked in the redraws behind its range, for the profile:
// "Rerun with other seeds, it would likely place #2 to #4." It is "" for a provisional model, which has
// no rank.
func (x overallRow) RankSummary() string {
	switch {
	case x.RankLow == 0:
		return ""
	case x.RankLow == x.RankHigh:
		return fmt.Sprintf("Rerun with other seeds, it would likely place #%d.", x.RankLow)
	}
	return fmt.Sprintf("Rerun with other seeds, it would likely place #%d to #%d.", x.RankLow, x.RankHigh)
}

// shownTenths is a score as the boards show it, in tenths: 95.238 is 952 ("95.2"). A half
// rounds up; the small nudge keeps a score that is exactly a half from rounding down on float
// error. Places and the board order compare these, so what is shown is what is ranked.
func shownTenths(score float64) int { return int(math.Floor(score*10 + 0.5 + 1e-9)) }

// scoreText shows a score with exactly one decimal: "95.2", "100.0", "0.0".
func scoreText(score float64) string {
	t := shownTenths(score)
	return fmt.Sprintf("%d.%d", t/10, t%10)
}

// scoreMeaning says what a score is, in the score's tooltip and on the profile: a solved
// share counts each challenge once, however many runs it had.
const scoreMeaning = "average of per-challenge solve rates, each challenge weighs the same"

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
	Tenths int     // the shown score in tenths (shownTenths)
	Time   int64   // the shown typical time in ms (shownTime), shorter is faster; -1: no time
	Speed  int     // the shown speed rating, 0 to 100 (higher is faster); -1: no speed value
	Hidden float64 // the hidden share (hiddenShare)
	Model  string
}

// boardBefore is the one board order every page uses: ranked models first, then by shown
// score (tenths), then by shown typical time (shorter first; no time goes after any), then by
// shown speed rating (higher first; none goes after any), then by the share of hidden tests
// passed, then by name. Times and ratings compare as shown, so the visitor sees the faster
// model first, and two rows showing "19.4 s" fall through to the rating. Only the order within
// a place depends on speed and the hidden share. decided is false when the two rows are the same
// model, which a caller may order further.
func boardBefore(a, b boardKey) (before, decided bool) {
	switch {
	case a.Ranked != b.Ranked:
		return a.Ranked, true
	case a.Tenths != b.Tenths:
		return a.Tenths > b.Tenths, true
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
	Tenths int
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
			if o.Ranked && o.Tenths > s.Tenths {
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

// typicalTime is a model's typical time, shown beside its speed rating: on each challenge the
// median inference of its quiet solved runs, then the geometric mean of those medians over the
// challenges with at least one, so each challenge weighs the same and one long challenge does
// not swamp the short ones. A pooled median over every run would hide that a model is faster on
// most challenges. n is the number of challenges it is over; 0 when there are none.
func typicalTime(byChallenge map[string][]int64) (ms int64, n int) {
	return meanOfMedians(byChallenge)
}

// typicalCompute is a model's typical compute, shown beside its compute rating, the same way:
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
const typicalMeaning = "typical time: the geometric mean over challenges of each challenge's median quiet solved run, and the speed rating out of 100 from the Fastest boards (100 is best, not part of the Score)"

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

// computeMeaning is the Compute column's header tooltip on the overall boards.
const computeMeaning = "typical compute: the geometric mean over challenges of each challenge's median solved run, in nominal compute (2 × active parameters × tokens), and the compute rating out of 100 from the Least compute boards (100 is best, not part of the Score)"

// computeTitle is a typical compute's tooltip; it says how many challenges the value is over
// when that is not all of them.
func computeTitle(n, total int) string {
	title := "typical compute: the geometric mean over challenges of each challenge's median solved run"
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

// overallScores computes and orders the overall board: ranked models by shown score (then the
// typical time, the speed rating, the hidden share and name: boardBefore), then the provisional ones the same way.
func overallScores(in overallInput) []overallRow {
	var rows []overallRow
	for model, counts := range in.Counts {
		x := overallRow{Model: model, URL: modelURL(model), Think: in.Thinking[model], HasCompute: in.HasParams[model], Total: len(in.Challenges)}
		var computeSum, speed float64
		computeN, speedN, few := 0, 0, 0
		for _, c := range in.Challenges {
			n, ok := counts[c]
			if ok && n.Graded > 0 {
				x.Covered++
				if n.Graded < overallMinRuns {
					few++
				}
			}
			x.Graded += n.Graded
			x.Solved += n.Solved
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
		if flops, n := typicalCompute(in.SolvedCompute[model]); n > 0 {
			x.TypicalCompute, x.ComputeChallenges = formatComputeShort(flops), n
		}
		x.TimeShown = -1
		if ms, n := typicalTime(in.QuietMS[model]); n > 0 {
			x.TypicalTime, x.TimeChallenges, x.TimeShown = formatTypical(ms), n, shownTime(ms)
		}
		x.Score, _ = passRateScore(counts, in.Challenges)
		x.Tenths, x.ScoreText = shownTenths(x.Score), scoreText(x.Score)
		x.HiddenShare = hiddenShare(counts, in.Hidden[model], in.Challenges)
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
			x.ProvisionalDetail = provisionalDetail(counts, in.Challenges, x.Provisional)
		}
		rows = append(rows, x)
	}
	ranked := func(x overallRow) bool { return x.Provisional == "" }
	isRanked := map[string]bool{}
	for _, x := range rows {
		isRanked[x.Model] = ranked(x)
	}
	stats := cachedBootstrapScores(in.Challenges, in.Counts, isRanked)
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
		keys[i] = placeRow{Model: rows[i].Model, Tenths: rows[i].Tenths, Ranked: ranked(rows[i])}
		rows[i].FirstProvisional = !ranked(rows[i]) && (i == 0 || ranked(rows[i-1]))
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
	return a.loadOverallWhere(boardRuns("r"), nil, false)
}

// loadOverallWhere reads the input of an overall board over the runs r that where (with its
// args) keeps: every challenge, or with played only the challenges those runs cover.
// Challenges are in ID order, as on the home page.
func (a *app) loadOverallWhere(where string, args []any, played bool) (overallInput, error) {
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
	rows, e = a.db.Query(`SELECT r.challenge_id,r.model_name,count(*),COALESCE(sum(r.status='passed'),0),max(COALESCE(r.thinking_seen,r.think)),max(r.active_params IS NOT NULL),`+hiddenCredit+`,COALESCE(max(s.size),0) FROM runs r LEFT JOIN (SELECT challenge_id,max(hidden_total) AS size FROM runs WHERE hidden_total>0 GROUP BY challenge_id) s ON s.challenge_id=r.challenge_id WHERE r.status IN ('passed','failed') AND `+where+` GROUP BY r.challenge_id,r.model_name`, args...)
	if e != nil {
		return in, e
	}
	for rows.Next() {
		var challenge, model string
		var n overallCount
		var think, params bool
		var credit, suite int64
		if e = rows.Scan(&challenge, &model, &n.Graded, &n.Solved, &think, &params, &credit, &suite); e != nil {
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
	// Typical values, per challenge: every solved run's compute, and the inference time of the
	// quiet ones that the Fastest boards count (quietTime).
	rows, e = a.db.Query(`SELECT r.model_name,r.challenge_id,r.compute_flops,r.inference_ms,COALESCE(1`+quietTime+`,0) FROM runs r WHERE r.status='passed' AND `+where, args...)
	if e != nil {
		return in, e
	}
	for rows.Next() {
		var model, challenge string
		var flops, ms sql.NullInt64
		var quiet bool
		if e = rows.Scan(&model, &challenge, &flops, &ms, &quiet); e != nil {
			rows.Close()
			return in, e
		}
		if flops.Valid {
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
		boards, e := a.boardOrdersWhere(category, where, args)
		if e != nil {
			return in, e
		}
		in.Boards[category.Key] = boards
	}
	return in, nil
}

// boardOrdersWhere lists every challenge board's ranked models in one category, in rank
// order, over the runs r that where (with its args) keeps: each model's best passing run,
// ordered and filtered exactly as runRank does.
func (a *app) boardOrdersWhere(category ranking, where string, args []any) (map[string][]string, error) {
	rows, e := a.db.Query(`WITH best AS (SELECT r.id,r.challenge_id,r.model_name,r.tokens_total,r.human_turns,r.submitted_at,r.inference_ms,r.compute_flops,ROW_NUMBER() OVER (PARTITION BY r.challenge_id,r.model_name ORDER BY `+prefixed(category.Order, "r")+`) AS model_rank FROM runs r WHERE r.status='passed' AND `+where+category.Filter+`) SELECT challenge_id,model_name FROM best WHERE model_rank=1 ORDER BY challenge_id,`+category.Order, args...)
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

// overallBoard is the overall board for a page; current marks one model's row.
func (a *app) overallBoard(current string) (map[string]any, overallInput, []overallRow, error) {
	in, e := a.loadOverall()
	if e != nil {
		return nil, in, nil, e
	}
	colors, e := a.modelBadges()
	if e != nil {
		return nil, in, nil, e
	}
	peaks, _, e := peakMemories(a.db)
	if e != nil {
		return nil, in, nil, e
	}
	board := overallScores(in)
	provisional, sizeUnknown, peakUnknown := 0, false, false
	for i := range board {
		board[i].Current = board[i].Model == current
		board[i].Badge = colors.of(board[i].Model)
		if board[i].Rank == 0 {
			provisional++
		}
		sizeUnknown = sizeUnknown || (board[i].Solved > 0 && !board[i].HasCompute)
		if p, ok := peaks[peakKey(board[i].Model)]; ok {
			board[i].Peak = &p
		}
		peakUnknown = peakUnknown || board[i].Peak == nil
	}
	return map[string]any{"Rows": board, "Challenges": len(in.Challenges), "Provisional": provisional, "SizeUnknown": sizeUnknown, "PeakUnknown": peakUnknown, "MinRuns": overallMinRuns}, in, board, nil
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
