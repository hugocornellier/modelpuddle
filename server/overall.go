package main

import (
	"database/sql"
	"fmt"
	"net/url"
	"sort"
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
// passed or failed. Beside the score, a two-level bootstrap (bootstrapScores) gives its 95%
// interval and the model's rank range. A model's place is 1 + the number of ranked models
// whose whole interval is above its own (intervalPlaces), so models the runs cannot tell apart
// share a place.
//
// Speed and compute are the efficiency signals, shown beside the score but not part of it:
// time depends on the machine, and compute on a parameter count the model card gives. Both
// come from the model's place on each challenge board, scaled from 1 for the first row to 0 for
// the last (1 when the model is alone on it), and averaged over the challenges; a challenge the
// model never solved counts 0. Speed is the mean of the Fastest places (quiet runs only), and a
// solved challenge with no quiet run is left out, since a busy machine says nothing about the
// model. Compute is the mean of the Least compute places, and a solved challenge with no compute
// figure is left out; a model with no active parameter count has no compute score at all
// (shown as n/a, size unknown) rather than a last place it may not deserve. Tokens are not
// scored on their own: they are not comparable across tokenizers, and compute already counts
// them, weighted by model size.
// Models are ordered by score, then the low end of its interval, then name (boardBefore), the
// same on every page. Only models with at least overallMinRuns graded runs on every challenge
// are ranked; the rest are listed after them as provisional, with their score over the
// challenges they cover.
// The same score ranks /bench (benchBoard), over the runs of the prompt it shows.
const overallMinRuns = 3 // graded runs (seeds) a model needs on each challenge to be ranked

// overallCount is one model's graded and solved board runs on one challenge.
type overallCount struct{ Graded, Solved int }

// overallInput is what the score needs: the challenges, every model's run counts per
// challenge, and each challenge board's ranked models in order, per ranking key
// (rankings: "tokens", "compute", "time"); and for the typical values shown beside the
// scores, each model's solved runs' compute and quiet solved runs' inference times.
type overallInput struct {
	Challenges    []string
	Counts        map[string]map[string]overallCount // model -> challenge -> counts
	Boards        map[string]map[string][]string     // ranking key -> challenge -> models in rank order
	Thinking      map[string]bool                    // model -> a board run showed thinking
	HasParams     map[string]bool                    // model -> a board run has a parameter count
	SolvedCompute map[string][]int64                 // model -> nominal FLOPs of each solved run with a parameter count
	QuietMS       map[string][]int64                 // model -> inference ms of each quiet solved run
}

type overallRow struct {
	Rank                       int // the place, shared by a tie group; 0: provisional, not ranked
	Model, URL                 string
	Think, Current             bool
	Solved, Graded, Covered    int
	Total                      int // challenges in the scope
	SolveRate                  float64
	Compute, Speed, Score      float64 // compute and speed are board scores, 0 to 1
	HasCompute                 bool    // the model's active parameter count is known
	ScoreText, RateText        string
	ComputeText, SpeedText     string      // the board scores out of 100; ComputeText is "" without one
	ComputePerSolve            string      // median nominal compute of a solved run, "" when none
	MedianTime                 string      // median inference of a quiet solved run, "" when none
	Peak                       *peakMemory // nil: not measured at the bench's context
	PercentText, ChallengeText string
	Provisional                string  // why the model is not ranked, "" when it is
	ProvisionalDetail          string  // the same, challenge by challenge: "only 2 runs on webdev-001"
	FirstProvisional           bool    // the first provisional row, under the board's divider
	Color                      int     // the model's dot, as on /bench
	Low, High                  float64 // the score's 95% interval
	RankLow, RankHigh          int     // the 95% rank range; 0 when provisional
	IntervalText               string  // "82 to 94"
	RankRangeText              string  // "rank in redraws #2 to #4", "" when provisional
	Tied                       bool    // another ranked model has the same place
	ScoreLine, ScoreTitle      string  // the line under the score (scoreLine) and its tooltip
}

// AboveText says how many ranked models are clearly above the row (its place less 1), which
// is why a place can be higher than the rank range.
func (x overallRow) AboveText() string {
	switch x.Rank - 1 {
	case 0:
		return "no model clearly above"
	case 1:
		return "1 model clearly above"
	}
	return fmt.Sprintf("%d models clearly above", x.Rank-1)
}

// AboveShort is AboveText for the board's place cell.
func (x overallRow) AboveShort() string { return aboveShort(x.Rank) }

// PlaceTitle is the place cell's tooltip.
func (x overallRow) PlaceTitle() string { return placeTitle(x.Tied, x.RankRangeText) }

// aboveShort says under a place how many models are clearly above it: "2 clearly above".
func aboveShort(place int) string {
	if place <= 1 {
		return "none clearly above"
	}
	return fmt.Sprintf("%d clearly above", place-1)
}

// scoreMeaning says what a score is, in the score's tooltip and on the profile: a solved
// share counts each challenge once, however many runs it had.
const scoreMeaning = "average of per-challenge solve rates, each challenge weighs the same"

// placeTitle explains a place in its tooltip, with the rank range from the redraws.
func placeTitle(tied bool, rankRange string) string {
	title := "place = 1 + the number of models clearly above (their whole interval is higher)"
	if tied {
		title = "shared with another model · " + title
	}
	if rankRange != "" {
		title += " · " + rankRange
	}
	return title
}

// scoreLine is the line under a score and its tooltip: the 95% interval; for a ranked model
// whose interval is one point (every run passed, or none), that in words, since "100 to 100"
// reads like a missing value; and for a provisional model how few runs it stands on, since
// its interval only covers the challenges it has run.
func scoreLine(provisional bool, low, high float64, graded, covered, total int, interval string) (line, title string) {
	switch {
	case provisional:
		return fmt.Sprintf("(%d %s on %d of %d challenges)", graded, plural(graded, "run", "runs"), covered, total), "provisional, so not placed; 95% interval over the challenges it has run: " + interval
	case low == high && high == 100:
		return fmt.Sprintf("all %d runs passed", graded), "95% interval of the score: " + interval
	case low == high && high == 0:
		return "no run passed", "95% interval of the score: " + interval
	}
	return interval, "95% interval of the score"
}

// boardBefore is the one board order every page uses: ranked models first, then by score,
// then by the low end of the score's interval, then by name. decided is false when the two
// rows are the same model, which a caller may order further.
func boardBefore(aRanked, bRanked bool, aScore, bScore, aLow, bLow float64, aModel, bModel string) (before, decided bool) {
	switch {
	case aRanked != bRanked:
		return aRanked, true
	case aScore != bScore:
		return aScore > bScore, true
	case aLow != bLow:
		return aLow > bLow, true
	case aModel != bModel:
		return aModel < bModel, true
	}
	return false, false
}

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

// overallScores computes and orders the overall board: ranked models by score (then the
// interval's low end, then name: boardBefore), then the provisional ones the same way.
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
		if f := in.SolvedCompute[model]; len(f) > 0 {
			x.ComputePerSolve = formatComputeShort(median(f))
		}
		if ms := in.QuietMS[model]; len(ms) > 0 {
			x.MedianTime, _ = formatInference(sql.NullInt64{Int64: median(ms), Valid: true}, sql.NullString{String: "measured", Valid: true})
		}
		x.Score, _ = passRateScore(counts, in.Challenges)
		x.ScoreText = fmt.Sprintf("%.0f", x.Score)
		x.RateText = fmt.Sprintf("%d/%d", x.Solved, x.Graded)
		x.PercentText = fmt.Sprintf("%.0f%%", 100*x.SolveRate)
		x.SpeedText = fmt.Sprintf("%.0f", 100*x.Speed)
		x.ChallengeText = fmt.Sprintf("%d/%d", x.Covered, x.Total)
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
		x.ScoreLine, x.ScoreTitle = scoreLine(!ranked(*x), s.Low, s.High, x.Graded, x.Covered, x.Total, x.IntervalText)
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		before, _ := boardBefore(ranked(a), ranked(b), a.Score, b.Score, a.Low, b.Low, a.Model, b.Model)
		return before
	})
	spans := make([]placeSpan, len(rows))
	for i := range rows {
		spans[i] = placeSpan{Low: rows[i].Low, High: rows[i].High, Ranked: ranked(rows[i])}
		rows[i].FirstProvisional = !ranked(rows[i]) && (i == 0 || ranked(rows[i-1]))
	}
	place, shared := intervalPlaces(spans)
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
	in := overallInput{Counts: map[string]map[string]overallCount{}, Boards: map[string]map[string][]string{}, Thinking: map[string]bool{}, HasParams: map[string]bool{}, SolvedCompute: map[string][]int64{}, QuietMS: map[string][]int64{}}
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
	// The thinking tag follows what the runs showed (thinking_seen), as on the boards.
	rows, e = a.db.Query(`SELECT r.challenge_id,r.model_name,count(*),COALESCE(sum(r.status='passed'),0),max(COALESCE(r.thinking_seen,r.think)),max(r.active_params IS NOT NULL) FROM runs r WHERE r.status IN ('passed','failed') AND `+where+` GROUP BY r.challenge_id,r.model_name`, args...)
	if e != nil {
		return in, e
	}
	for rows.Next() {
		var challenge, model string
		var n overallCount
		var think, params bool
		if e = rows.Scan(&challenge, &model, &n.Graded, &n.Solved, &think, &params); e != nil {
			rows.Close()
			return in, e
		}
		if in.Counts[model] == nil {
			in.Counts[model] = map[string]overallCount{}
		}
		in.Counts[model][challenge] = n
		in.Thinking[model] = in.Thinking[model] || think
		in.HasParams[model] = in.HasParams[model] || params
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return in, e
	}
	// Typical values: every solved run's compute, and the inference time of the quiet ones that
	// the Fastest boards count (quietTime).
	rows, e = a.db.Query(`SELECT r.model_name,r.compute_flops,r.inference_ms,COALESCE(1`+quietTime+`,0) FROM runs r WHERE r.status='passed' AND `+where, args...)
	if e != nil {
		return in, e
	}
	for rows.Next() {
		var model string
		var flops, ms sql.NullInt64
		var quiet bool
		if e = rows.Scan(&model, &flops, &ms, &quiet); e != nil {
			rows.Close()
			return in, e
		}
		if flops.Valid {
			in.SolvedCompute[model] = append(in.SolvedCompute[model], flops.Int64)
		}
		if quiet && ms.Valid {
			in.QuietMS[model] = append(in.QuietMS[model], ms.Int64)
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
	colors, e := a.modelColors()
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
		board[i].Color = colors[board[i].Model]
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
