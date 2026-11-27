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
// interval and the model's rank range, and rows whose intervals overlap are tied (tieGroups):
// they share a place, the place of the group's first row.
//
// Efficiency and speed are shown beside the score but are not part of it: tokens are not
// comparable across tokenizers and time depends on the machine. Both come from the model's
// place on each challenge board, scaled from 1 for the first row to 0 for the last (1 when the
// model is alone on it). Efficiency has two parts: tokens, the mean over every challenge of the
// Fewest tokens place, and compute, the mean of the Least compute place; a challenge the model
// never solved counts 0 in both. Compute needs the model's parameter count: a solved challenge
// with no compute figure is left out of it, and a model with no parameter count has no compute
// part, so its efficiency is tokens alone; otherwise efficiency is the mean of the two. Speed is
// the mean of the Fastest places (quiet runs only); an unsolved challenge counts 0, and a solved
// challenge with no quiet run is left out, since a busy machine says nothing about the model.
// Models are ordered by score, then solve rate. Only models with at least overallMinRuns
// graded runs on every challenge are ranked; the rest are listed after them as provisional,
// with their score over the challenges they cover.
// The same score ranks /bench (benchBoard), over the runs of the prompt it shows.
const overallMinRuns = 3 // graded runs (seeds) a model needs on each challenge to be ranked

// overallCount is one model's graded and solved board runs on one challenge.
type overallCount struct{ Graded, Solved int }

// overallInput is what the score needs: the challenges, every model's run counts per
// challenge, and each challenge board's ranked models in order, per ranking key
// (rankings: "tokens", "compute", "time"); and for the typical values shown beside the
// scores, each model's solved runs' tokens and quiet solved runs' inference times.
type overallInput struct {
	Challenges   []string
	Counts       map[string]map[string]overallCount // model -> challenge -> counts
	Boards       map[string]map[string][]string     // ranking key -> challenge -> models in rank order
	Thinking     map[string]bool                    // model -> a board run showed thinking
	HasParams    map[string]bool                    // model -> a board run has a parameter count
	SolvedTokens map[string][]int64                 // model -> tokens of each solved run
	QuietMS      map[string][]int64                 // model -> inference ms of each quiet solved run
}

type overallRow struct {
	Rank                       int // the place, shared by a tie group; 0: provisional, not ranked
	Model, URL                 string
	Think, Current             bool
	Solved, Graded, Covered    int
	Total                      int // challenges in the scope
	SolveRate, Efficiency      float64
	Tokens, Compute            float64 // efficiency's parts
	HasCompute                 bool    // the model's parameter count is known
	Speed, Score               float64
	ScoreText, RateText        string
	EfficiencyText, SpeedText  string
	TokensText, ComputeText    string // "n/a" without a compute part
	TokensPerSolve             string // median tokens of a solved run, "" when none
	MedianTime                 string // median inference of a quiet solved run, "" when none
	PercentText, ChallengeText string
	Provisional                string  // why the model is not ranked, "" when it is
	Color                      int     // the model's dot, as on /bench
	Low, High                  float64 // the score's 95% interval
	RankLow, RankHigh          int     // the 95% rank range; 0 when provisional
	IntervalText               string  // "82 to 94"
	RankRangeText              string  // "rank #2 to #4", "" when provisional
	Tied                       bool    // the row shares its place with another
	TieGroup                   int     // the tie group's index on the board
}

// RowClass is the row's classes: the current model, and a tied row's group, which alternates
// between two marks so that two tie groups next to each other stay apart.
func (x overallRow) RowClass() string {
	return rowClass(x.Current, x.Tied, x.TieGroup)
}

func rowClass(current, tied bool, group int) string {
	var c []string
	if current {
		c = append(c, "current-model")
	}
	if tied {
		c = append(c, "tied", []string{"tie-a", "tie-b"}[group%2])
	}
	return strings.Join(c, " ")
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

// overallScores computes and orders the overall board: ranked models by score (then solve
// rate, efficiency, name), then the provisional ones the same way.
func overallScores(in overallInput) []overallRow {
	var rows []overallRow
	for model, counts := range in.Counts {
		x := overallRow{Model: model, URL: modelURL(model), Think: in.Thinking[model], HasCompute: in.HasParams[model], Total: len(in.Challenges)}
		var tokenSum, computeSum, speed float64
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
			tokens := in.Boards["tokens"][c]
			at := placeOn(tokens, model)
			if at < 0 { // not solved: 0 for every part
				computeN++
				speedN++
				continue
			}
			tokenSum += boardPlace(at, len(tokens))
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
		if len(in.Challenges) > 0 {
			x.Tokens = tokenSum / float64(len(in.Challenges))
		}
		x.Efficiency, x.ComputeText = x.Tokens, "n/a"
		if x.HasCompute {
			if computeN > 0 {
				x.Compute = computeSum / float64(computeN)
			}
			x.Efficiency = (x.Tokens + x.Compute) / 2
			x.ComputeText = fmt.Sprintf("%.0f", 100*x.Compute)
		}
		x.TokensText = fmt.Sprintf("%.0f", 100*x.Tokens)
		if speedN > 0 {
			x.Speed = speed / float64(speedN)
		}
		if t := in.SolvedTokens[model]; len(t) > 0 {
			x.TokensPerSolve = formatTokensShort(median(t))
		}
		if ms := in.QuietMS[model]; len(ms) > 0 {
			x.MedianTime, _ = formatInference(sql.NullInt64{Int64: median(ms), Valid: true}, sql.NullString{String: "measured", Valid: true})
		}
		x.Score, _ = passRateScore(counts, in.Challenges)
		x.ScoreText = fmt.Sprintf("%.0f", x.Score)
		x.RateText = fmt.Sprintf("%d/%d", x.Solved, x.Graded)
		x.PercentText = fmt.Sprintf("%.0f%%", 100*x.SolveRate)
		x.EfficiencyText = fmt.Sprintf("%.0f", 100*x.Efficiency)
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
		rows = append(rows, x)
	}
	ranked := func(x overallRow) bool { return x.Provisional == "" }
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if ranked(a) != ranked(b) {
			return ranked(a)
		}
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if a.SolveRate != b.SolveRate {
			return a.SolveRate > b.SolveRate
		}
		if a.Efficiency != b.Efficiency {
			return a.Efficiency > b.Efficiency
		}
		return a.Model < b.Model
	})
	isRanked := map[string]bool{}
	for _, x := range rows {
		isRanked[x.Model] = ranked(x)
	}
	stats := cachedBootstrapScores(in.Challenges, in.Counts, isRanked)
	spans := make([]tieSpan, len(rows))
	for i := range rows {
		s := stats[rows[i].Model]
		rows[i].Low, rows[i].High, rows[i].RankLow, rows[i].RankHigh = s.Low, s.High, s.RankLow, s.RankHigh
		rows[i].IntervalText, rows[i].RankRangeText = intervalText(s.Low, s.High), rankRangeText(s.RankLow, s.RankHigh)
		spans[i] = tieSpan{Low: s.Low, High: s.High, Ranked: ranked(rows[i])}
	}
	place, group, size := tieGroups(spans)
	for i := range rows {
		rows[i].Rank, rows[i].TieGroup, rows[i].Tied = place[i], group[i], size[i] > 1
	}
	return rows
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
	in := overallInput{Counts: map[string]map[string]overallCount{}, Boards: map[string]map[string][]string{}, Thinking: map[string]bool{}, HasParams: map[string]bool{}, SolvedTokens: map[string][]int64{}, QuietMS: map[string][]int64{}}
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
	// Typical values: every solved run's tokens, and the inference time of the quiet ones that
	// the Fastest boards count (quietTime).
	rows, e = a.db.Query(`SELECT r.model_name,r.tokens_total,r.inference_ms,COALESCE(1`+quietTime+`,0) FROM runs r WHERE r.status='passed' AND `+where, args...)
	if e != nil {
		return in, e
	}
	for rows.Next() {
		var model string
		var tokens int64
		var ms sql.NullInt64
		var quiet bool
		if e = rows.Scan(&model, &tokens, &ms, &quiet); e != nil {
			rows.Close()
			return in, e
		}
		in.SolvedTokens[model] = append(in.SolvedTokens[model], tokens)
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
	colors, e := a.modelColors("")
	if e != nil {
		return nil, in, nil, e
	}
	board := overallScores(in)
	provisional := 0
	for i := range board {
		board[i].Current = board[i].Model == current
		board[i].Color = colors[board[i].Model]
		if board[i].Rank == 0 {
			provisional++
		}
	}
	return map[string]any{"Rows": board, "Challenges": len(in.Challenges), "Provisional": provisional, "MinRuns": overallMinRuns}, in, board, nil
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
