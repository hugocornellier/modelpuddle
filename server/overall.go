package main

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// The overall leaderboard ranks each model over every challenge, on the same runs as the
// challenge boards (boardRuns: benchmark runs of the minimal preset at its current prompt
// version):
//
//	score = 70 × solve rate + 15 × efficiency + 15 × speed, out of 100
//
// Solve rate is solved runs over graded runs, every challenge and seed together, as on /bench.
// Efficiency and speed come from the model's place on each challenge board, scaled from 1 for
// the first row to 0 for the last (1 when the model is alone on it): efficiency is the mean
// over every challenge of the Fewest tokens place and, when the model's parameter count is
// known, the Least compute place; a challenge the model never solved counts 0. Speed is the
// mean of the Fastest places (quiet runs only); an unsolved challenge counts 0, and a solved
// challenge with no quiet run is left out, since a busy machine says nothing about the model.
// Models are ordered by solve rate, then by score. Only models with graded runs on every
// challenge are ranked; the rest are listed after them as provisional.
const (
	overallSolveWeight = 70
	overallEffWeight   = 15
	overallSpeedWeight = 15
)

const overallExplanation = `Score = 70% solve rate + 15% efficiency + 15% speed, out of 100. Solve rate is solved runs over graded runs, every challenge and seed together. Efficiency is the model's place on each challenge's Fewest tokens and Least compute boards, scaled from 100 (first) to 0 (last) and averaged over every challenge; an unsolved challenge counts 0. Speed is the same on the Fastest boards, which count quiet runs only; a solved challenge with no quiet run is left out. Models are ranked by solve rate, then by score. Only models with runs on every challenge are ranked; the others are provisional.`

// overallCount is one model's graded and solved board runs on one challenge.
type overallCount struct{ Graded, Solved int }

// overallInput is what the score needs: the challenges, every model's run counts per
// challenge, and each challenge board's ranked models in order, per ranking key
// (rankings: "tokens", "compute", "time").
type overallInput struct {
	Challenges []string
	Counts     map[string]map[string]overallCount // model -> challenge -> counts
	Boards     map[string]map[string][]string     // ranking key -> challenge -> models in rank order
	Thinking   map[string]bool                    // model -> a board run showed thinking
}

type overallRow struct {
	Rank                       int // 0: provisional, not ranked
	Model, URL                 string
	Think, Current             bool
	Solved, Graded, Covered    int
	Total                      int // challenges in the scope
	SolveRate, Efficiency      float64
	Speed, Score               float64
	ScoreText, RateText        string
	EfficiencyText, SpeedText  string
	PercentText, ChallengeText string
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

// overallScores computes and orders the overall board: ranked models by solve rate (then
// score, efficiency, name), so a model that solves more never sits below one that solves
// less, then the provisional ones the same way.
func overallScores(in overallInput) []overallRow {
	var rows []overallRow
	for model, counts := range in.Counts {
		x := overallRow{Model: model, URL: modelURL(model), Think: in.Thinking[model], Total: len(in.Challenges)}
		var eff, speed float64
		speedN := 0
		for _, c := range in.Challenges {
			n, ok := counts[c]
			if ok && n.Graded > 0 {
				x.Covered++
			}
			x.Graded += n.Graded
			x.Solved += n.Solved
			tokens := in.Boards["tokens"][c]
			at := placeOn(tokens, model)
			if at < 0 { // not solved: 0 for efficiency and speed
				speedN++
				continue
			}
			parts, sum := 1, boardPlace(at, len(tokens))
			if compute := in.Boards["compute"][c]; placeOn(compute, model) >= 0 {
				parts++
				sum += boardPlace(placeOn(compute, model), len(compute))
			}
			eff += sum / float64(parts)
			if fastest := in.Boards["time"][c]; placeOn(fastest, model) >= 0 {
				speedN++
				speed += boardPlace(placeOn(fastest, model), len(fastest))
			}
		}
		if x.Graded > 0 {
			x.SolveRate = float64(x.Solved) / float64(x.Graded)
		}
		if len(in.Challenges) > 0 {
			x.Efficiency = eff / float64(len(in.Challenges))
		}
		if speedN > 0 {
			x.Speed = speed / float64(speedN)
		}
		x.Score = overallSolveWeight*x.SolveRate + overallEffWeight*x.Efficiency + overallSpeedWeight*x.Speed
		x.ScoreText = fmt.Sprintf("%.1f", x.Score)
		x.RateText = fmt.Sprintf("%d/%d", x.Solved, x.Graded)
		x.PercentText = fmt.Sprintf("%.0f%%", 100*x.SolveRate)
		x.EfficiencyText = fmt.Sprintf("%.0f", 100*x.Efficiency)
		x.SpeedText = fmt.Sprintf("%.0f", 100*x.Speed)
		x.ChallengeText = fmt.Sprintf("%d/%d", x.Covered, x.Total)
		rows = append(rows, x)
	}
	ranked := func(x overallRow) bool { return x.Total > 0 && x.Covered == x.Total }
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if ranked(a) != ranked(b) {
			return ranked(a)
		}
		if a.SolveRate != b.SolveRate {
			return a.SolveRate > b.SolveRate
		}
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if a.Efficiency != b.Efficiency {
			return a.Efficiency > b.Efficiency
		}
		return a.Model < b.Model
	})
	for i := range rows {
		if ranked(rows[i]) {
			rows[i].Rank = i + 1
		}
	}
	return rows
}

// loadOverall reads the overall board's input from the database.
func (a *app) loadOverall() (overallInput, error) {
	in := overallInput{Counts: map[string]map[string]overallCount{}, Boards: map[string]map[string][]string{}, Thinking: map[string]bool{}}
	rows, e := a.db.Query("SELECT id FROM challenges ORDER BY created_at,id")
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
	rows, e = a.db.Query(`SELECT r.challenge_id,r.model_name,count(*),COALESCE(sum(r.status='passed'),0),max(COALESCE(r.thinking_seen,r.think)) FROM runs r WHERE r.status IN ('passed','failed') AND ` + boardRuns("r") + ` GROUP BY r.challenge_id,r.model_name`)
	if e != nil {
		return in, e
	}
	for rows.Next() {
		var challenge, model string
		var n overallCount
		var think bool
		if e = rows.Scan(&challenge, &model, &n.Graded, &n.Solved, &think); e != nil {
			rows.Close()
			return in, e
		}
		if in.Counts[model] == nil {
			in.Counts[model] = map[string]overallCount{}
		}
		in.Counts[model][challenge] = n
		in.Thinking[model] = in.Thinking[model] || think
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return in, e
	}
	for _, category := range rankings {
		boards, e := a.boardOrders(category)
		if e != nil {
			return in, e
		}
		in.Boards[category.Key] = boards
	}
	return in, nil
}

// boardOrders lists every challenge board's ranked models in one category, in rank order:
// each model's best passing run, ordered and filtered exactly as runRank does.
func (a *app) boardOrders(category ranking) (map[string][]string, error) {
	rows, e := a.db.Query(`WITH best AS (SELECT r.id,r.challenge_id,r.model_name,r.tokens_total,r.human_turns,r.submitted_at,r.inference_ms,r.compute_flops,ROW_NUMBER() OVER (PARTITION BY r.challenge_id,r.model_name ORDER BY ` + prefixed(category.Order, "r") + `) AS model_rank FROM runs r WHERE r.status='passed' AND ` + boardRuns("r") + category.Filter + `) SELECT challenge_id,model_name FROM best WHERE model_rank=1 ORDER BY challenge_id,` + category.Order)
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
	board := overallScores(in)
	provisional := 0
	for i := range board {
		board[i].Current = board[i].Model == current
		if board[i].Rank == 0 {
			provisional++
		}
	}
	return map[string]any{"Rows": board, "Challenges": len(in.Challenges), "Provisional": provisional, "Explanation": overallExplanation}, in, board, nil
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
