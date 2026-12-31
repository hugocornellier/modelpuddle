package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func formatCount(n int64) string {
	s := strconv.FormatInt(n, 10)
	start := 0
	if strings.HasPrefix(s, "-") {
		start = 1
	}
	var b strings.Builder
	for i := range s {
		if i > start && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func normalizeDescription(description string) string {
	description = strings.ReplaceAll(description, "\r\n", "\n")
	var paragraphs []string
	var lines []string
	flush := func() {
		if len(lines) > 0 {
			paragraphs = append(paragraphs, strings.Join(strings.Fields(strings.Join(lines, " ")), " "))
			lines = nil
		}
	}
	for _, line := range strings.Split(description, "\n") {
		if strings.TrimSpace(line) == "" {
			flush()
		} else {
			lines = append(lines, line)
		}
	}
	flush()
	return strings.Join(paragraphs, "\n\n")
}

type challengeCard struct {
	Tags                                                                             []challengeTag
	ID, Title, Difficulty, DifficultyClass, Acceptance, BestShort, BestTime, Fastest string
	LeastCompute                                                                     string // the board's least nominal compute, "·" when none
	Passed, Submitted                                                                int
	Best                                                                             string
	BestDemo, BestEstimate, FastestDemo, LeastComputeDemo                            bool
	BestBusy                                                                         bool   // the Fewest tokens run was on a busy machine, so Fastest leaves it out
	Round                                                                            string // roundOf the challenge
	Facets                                                                           string // the filter values the card has, "key:value" separated by spaces (challenge_filters.go)
	Hidden                                                                           bool   // the selected filters leave the card out
}

// boardRunsAll is the SQL condition for the runs the home table and the challenge boards count,
// at every reasoning effort level: benchmark runs of the minimal preset at its current prompt
// version (the default Benchmark board of /bench) that the harness floor counts
// (harnessCounted). The boards keep one level of each model (boardRuns, effort.go). The hash
// is hex, so it is safe to inline.
func boardRunsAll(alias string) string {
	return fmt.Sprintf("%[1]s.track='benchmark' AND %[1]s.preset_id='minimal' AND %[1]s.preset_sha256='%[2]s'", alias, currentPresetSHA("minimal")) + harnessCounted(alias)
}

// measuredTime keeps the runs with a measured inference time. quietTime is the Fastest
// filter: only such a time from a run on a quiet machine counts, since a busy machine slows
// the model down. Tokens and compute do not depend on how busy the machine was, so the
// other rankings take every passing run, and Fastest still shows a model whose passing runs
// were all on a busy machine, below the ranked rows with its time but no rank.
const (
	measuredTime = " AND r.inference_source='measured' AND r.inference_ms IS NOT NULL"
	quietTime    = " AND r.machine_quiet=1" + measuredTime
)

// challengeCardsQuery reads the home page's cards: acceptance is passed of graded board runs,
// and the best, fastest and least-compute runs come from the board's passing runs.
func (a *app) challengeCardsQuery() string {
	scope := a.boardRuns("r")
	pick := func(category ranking) string {
		return `(SELECT r.id FROM runs r WHERE r.challenge_id=c.id AND r.status='passed' AND ` + category.runs(scope) + category.Filter + ` ORDER BY ` + prefixed(category.Order, "r") + ` LIMIT 1)`
	}
	fastest, _ := rankingByKey("time")
	compute, _ := rankingByKey("compute")
	tokens, _ := rankingByKey("tokens")
	return `SELECT c.id,c.title,c.difficulty,(SELECT count(*) FROM runs r WHERE r.challenge_id=c.id AND r.status='passed' AND ` + scope + `),(SELECT count(*) FROM runs r WHERE r.challenge_id=c.id AND r.status IN ('passed','failed') AND ` + scope + `),best.tokens_total,best.inference_ms,best.inference_source,COALESCE(best.machine_quiet=0,0),COALESCE(bu.demo,0),fast.inference_ms,COALESCE(fu.demo,0),lean.compute_flops,COALESCE(lu.demo,0) FROM challenges c LEFT JOIN runs best ON best.id=` + pick(tokens) + ` LEFT JOIN users bu ON bu.id=best.user_id LEFT JOIN runs fast ON fast.id=` + pick(fastest) + ` LEFT JOIN users fu ON fu.id=fast.user_id LEFT JOIN runs lean ON lean.id=` + pick(compute) + ` LEFT JOIN users lu ON lu.id=lean.user_id ORDER BY c.id`
}

func (a *app) challengeCards() ([]challengeCard, error) {
	tags, e := loadChallengeTags(context.Background(), a.db, "")
	if e != nil {
		return nil, e
	}
	rows, e := a.db.Query(a.challengeCardsQuery())
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var cards []challengeCard
	for rows.Next() {
		var x challengeCard
		var best, bestMS, fastestMS, leanFLOPs sql.NullInt64
		var bestSource sql.NullString
		if e = rows.Scan(&x.ID, &x.Title, &x.Difficulty, &x.Passed, &x.Submitted, &best, &bestMS, &bestSource, &x.BestBusy, &x.BestDemo, &fastestMS, &x.FastestDemo, &leanFLOPs, &x.LeastComputeDemo); e != nil {
			return nil, e
		}
		x.DifficultyClass = difficultyClass(x.Difficulty)
		x.Tags = tags[x.ID]
		x.Acceptance = "no runs"
		if x.Submitted > 0 {
			x.Acceptance = fmt.Sprintf("%.1f%%", 100*float64(x.Passed)/float64(x.Submitted))
		}
		if best.Valid {
			x.Best = formatCount(best.Int64) + " tokens"
			x.BestShort = formatCount(best.Int64)
			x.BestTime, x.BestEstimate = formatInference(bestMS, bestSource)
			if !bestMS.Valid {
				x.BestTime = "" // no time to show under the tokens
			}
		} else {
			x.Best = "no solves yet"
			x.BestShort = "none yet"
		}
		x.Fastest, _ = formatInference(fastestMS, sql.NullString{String: "measured", Valid: true})
		if !fastestMS.Valid {
			x.Fastest = "none yet"
		}
		x.LeastCompute = formatCompute(leanFLOPs)
		if !leanFLOPs.Valid {
			x.LeastCompute = "none yet"
		}
		x.Round = roundOf(x.ID)
		cards = append(cards, x)
	}
	return cards, rows.Err()
}

type boardRow struct {
	Rank                           int  // 0: shown but not ranked (Fastest, a busy machine)
	FirstUnranked                  bool // the first unranked row: the board's unranked section starts here
	ID, Player, Model, Quant, Date string
	SizeText                       string
	In, Out, Total, Turns          int64
	InText, OutText, TotalText     string
	Badge                          modelBadge // the model's family logo and ring colour (see modelBadges)
	Demo                           bool
	TimeText, Hardware             string
	TimeEstimate                   bool
	Think                          bool   // the run used thinking
	Effort                         string // the reasoning effort level the row shows (effortPick.Label), "" when the model has only its default
	ComputeText, ActiveText        string // nominal compute and the active parameter count, "·" when unknown
}

type recordEntry struct {
	Date, Player, Tokens, TimeText, Improvement string
	Model, RunID                                string
	ComputeText                                 string
	Demo                                        bool
	TimeEstimate                                bool
	Busy                                        bool // machine_quiet 0, marked as home marks it
}

// Ranking categories, in the order the board offers them. Each ranks a model's best passing
// run; the filter keeps only runs the category can measure. A board with a Ranked test also
// shows, unranked, the models whose runs pass Shown but not Filter, under UnrankedHead.
type ranking struct {
	Key, Name, Filter, Order string
	Shown, Ranked            string // a wider filter ("" for every passing run), and the SQL test for a ranked run
	UnrankedHead             string // the divider over the unranked rows
	UnrankedTitle            string // the tooltip of an unranked row's "not ranked"
}

// runs is where (a condition over the runs r) for the category's board: Fastest reads quiet
// solved times, so it lifts the seed limit as timedRuns does; the others keep where.
func (c ranking) runs(where string) string {
	if c.Key == "time" {
		return timedRuns(where)
	}
	return where
}

// board is the filter of the rows the board shows, and the SQL test that ranks a row.
func (c ranking) board() (filter, ranked string) {
	if c.Ranked == "" {
		return c.Filter, "1"
	}
	return c.Shown, c.Ranked
}

var rankings = []ranking{
	{Key: "time", Name: "Fastest", Filter: quietTime, Order: "inference_ms,tokens_total,submitted_at,id", Shown: measuredTime, Ranked: "r.machine_quiet IS 1", UnrankedHead: "Not ranked: no quiet run. These models passed only on a busy machine, so their times are not compared.", UnrankedTitle: "not ranked: no passing run on a quiet machine"},
	{Key: "compute", Name: "Least compute", Filter: " AND r.active_params IS NOT NULL", Order: "compute_flops,tokens_total,human_turns,submitted_at,id", Ranked: "r.active_params IS NOT NULL", UnrankedHead: "Not ranked: " + noActiveParams + ". These models passed, but their compute cannot be worked out; their tokens are shown.", UnrankedTitle: "not ranked: " + noActiveParams},
	{Key: "tokens", Name: "Fewest tokens", Filter: "", Order: "tokens_total,human_turns,submitted_at,id"},
}

const defaultRanking = "time"

func rankingByKey(key string) (ranking, bool) {
	for _, r := range rankings {
		if r.Key == key {
			return r, true
		}
	}
	return ranking{}, false
}

// prefixed qualifies an ORDER BY list's columns with a table alias.
func prefixed(order, alias string) string {
	parts := strings.Split(order, ",")
	for i := range parts {
		parts[i] = alias + "." + parts[i]
	}
	return strings.Join(parts, ",")
}

func (a *app) recordHistory(id string) ([]recordEntry, error) {
	return a.recordHistorySorted(id, "tokens")
}
func (a *app) recordHistorySorted(id, order string) ([]recordEntry, error) {
	return a.recordHistorySized(id, order, 0)
}

// recordHistorySized is the board's record history: each passing run, of the runs the board
// ranks (category.Filter), that beat every earlier one.
func (a *app) recordHistorySized(id, order string, size int64) ([]recordEntry, error) {
	category, ok := rankingByKey(order)
	if !ok {
		return nil, fmt.Errorf("unknown ranking %q", order)
	}
	rows, err := a.db.Query(`SELECT r.id,r.model_name,u.name,u.demo,r.tokens_total,r.inference_ms,r.inference_source,r.compute_flops,COALESCE(r.completed_at,r.submitted_at),COALESCE(r.machine_quiet=0,0) FROM runs r JOIN users u ON u.id=r.user_id WHERE r.challenge_id=? AND r.status='passed' AND `+category.runs(a.boardRuns("r"))+category.Filter+modelSizeFilter(size)+` ORDER BY COALESCE(r.completed_at,r.submitted_at),r.id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []recordEntry
	var best int64
	for rows.Next() {
		var runID, model, name string
		var demo, busy bool
		var tokens, submitted int64
		var ms, flops sql.NullInt64
		var source sql.NullString
		if err := rows.Scan(&runID, &model, &name, &demo, &tokens, &ms, &source, &flops, &submitted, &busy); err != nil {
			return nil, err
		}
		value, byTokens := tokens, true
		switch {
		case order == "time":
			value, byTokens = ms.Int64, false
		case order == "compute" && flops.Valid:
			value, byTokens = flops.Int64, false
		}
		if len(records) > 0 && value >= best {
			continue
		}
		timeText, estimate := formatInference(ms, source)
		record := recordEntry{RunID: runID, Model: model, Date: time.Unix(0, submitted).UTC().Format("2006-01-02"), Player: name, Tokens: formatCount(tokens), TimeText: timeText, TimeEstimate: estimate, Demo: demo, ComputeText: formatCompute(flops), Busy: busy}
		if !flops.Valid {
			record.ComputeText = "compute n/a"
		}
		if len(records) > 0 {
			switch {
			case order == "time":
				record.Improvement, _ = formatInference(sql.NullInt64{Int64: best - value, Valid: true}, sql.NullString{String: "measured", Valid: true})
			case !byTokens:
				record.Improvement = formatCompute(sql.NullInt64{Int64: best - value, Valid: true})
			case order == "compute":
				record.Improvement = formatCount(best-value) + " tokens"
			default:
				record.Improvement = formatCount(best - value)
			}
		}
		records = append(records, record)
		best = value
	}
	return records, rows.Err()
}

// attemptedRow is a model that has runs on the challenge and solved none of them.
type attemptedRow struct {
	Model, RunID string // RunID: its best run
	Badge        modelBadge
	Effort       string // as boardRow.Effort
	Tests        string // the best run's hidden tests, "5 of 6 hidden tests"
	Attempts     int
}

// attemptedNotSolved lists the models with graded board runs on the challenge (boardRuns, at the
// board's size filter) and no solve among them, by the share of hidden tests their best run
// passed. A run without test counts (its patch did not build, or there was none) comes after any
// run with them. picks and colors are the board's.
func (a *app) attemptedNotSolved(id string, size int64, colors modelBadges, picks *effortPicks) ([]attemptedRow, error) {
	rows, e := a.db.Query(`WITH tried AS (SELECT r.id,r.model_name,r.status,r.submitted_at,r.hidden_passed,r.hidden_total,CASE WHEN r.hidden_total>0 THEN 1.0*r.hidden_passed/r.hidden_total END AS share FROM runs r WHERE r.challenge_id=? AND r.status IN ('passed','failed') AND `+a.boardRuns("r")+modelSizeFilter(size)+`),
		ranked AS (SELECT *,count(*) OVER (PARTITION BY model_name) AS attempts,sum(status='passed') OVER (PARTITION BY model_name) AS solves,ROW_NUMBER() OVER (PARTITION BY model_name ORDER BY share DESC,submitted_at,id) AS n FROM tried)
		SELECT id,model_name,hidden_passed,hidden_total,share IS NOT NULL,attempts FROM ranked WHERE n=1 AND solves=0 ORDER BY share DESC,model_name`, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []attemptedRow
	for rows.Next() {
		var x attemptedRow
		var passed, total sql.NullInt64
		var counted bool
		if e = rows.Scan(&x.RunID, &x.Model, &passed, &total, &counted, &x.Attempts); e != nil {
			return nil, e
		}
		x.Tests = "no test result"
		if counted {
			x.Tests = fmt.Sprintf("%d of %d hidden tests", passed.Int64, total.Int64)
		}
		x.Badge = colors.of(x.Model)
		x.Effort = picks.pick(effortByChallenge, id, x.Model).Label()
		out = append(out, x)
	}
	return out, rows.Err()
}

func (a *app) challengePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Add("Vary", "Turbo-Frame")
	id := r.PathValue("id")
	var title, description, difficulty, harness string
	var contextWindow int
	e := a.db.QueryRow("SELECT title,description,difficulty,harness_version,context_window FROM challenges WHERE id=?", id).Scan(&title, &description, &difficulty, &harness, &contextWindow)
	if e == sql.ErrNoRows {
		var target string
		if a.db.QueryRow("SELECT new_id FROM challenge_aliases WHERE old_id=?", id).Scan(&target) == nil && safeID.MatchString(target) {
			u := "/c/" + target
			if r.URL.RawQuery != "" {
				u += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, u, http.StatusMovedPermanently)
			return
		}
		a.notFound(w, r)
		return
	}
	if e != nil {
		fail(w, 500, "challenge unavailable")
		return
	}
	ticket := description
	description = normalizeDescription(description)
	tags, e := loadChallengeTags(r.Context(), a.db, id)
	if e != nil {
		fail(w, 500, "challenge unavailable")
		return
	}
	var publicTests sql.NullInt64
	a.db.QueryRow("SELECT max(public_total) FROM runs WHERE challenge_id=?", id).Scan(&publicTests)
	var passed, submitted int
	if e = a.db.QueryRow("SELECT count(*),COALESCE(sum(CASE WHEN r.status='passed' THEN 1 ELSE 0 END),0) FROM runs r WHERE r.challenge_id=? AND r.status IN ('passed','failed') AND "+a.boardRuns("r"), id).Scan(&submitted, &passed); e != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	acceptance := "No benchmark runs"
	if submitted > 0 {
		acceptance = fmt.Sprintf("%d of %d benchmark runs solved (%.1f%%)", passed, submitted, 100*float64(passed)/float64(submitted))
	}
	// Why the failed runs among those failed, from the same runs.
	split, e := a.failSplitOf("r.challenge_id=? AND r.status='failed' AND "+a.boardRuns("r"), id)
	if e != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	data := map[string]any{"Tags": tags[id], "ID": id, "Title": title, "Description": description, "DescriptionHTML": descriptionHTML(ticket), "Difficulty": difficulty, "DifficultyClass": difficultyClass(difficulty), "IncludedTests": publicTests.Int64, "ContextWindow": contextWindowLabel(contextWindow), "Frame": true, "Acceptance": acceptance, "FailSplit": split.String(), "Round": roundOf(id), "Cut": v2Config.Cut, "Ticket": ticket}
	// The "View Codebase and Details" dialog (challenge_code.go); the board's own frame
	// requests do not need it.
	if r.Header.Get("Turbo-Frame") != "leaderboard" {
		found, e := a.codeDialogState(r, id, data)
		if e != nil {
			fail(w, 500, "challenge unavailable")
			return
		}
		if !found {
			a.notFound(w, r)
			return
		}
		if data["View"] == "code" {
			w.Header().Set("X-Robots-Tag", "noindex")
		}
	}
	// ?preset= or ?prompt= (the links from /bench and from a run's prompt) opens the challenge's
	// Benchmark board for that preset and prompt version.
	if r.URL.Query().Has("preset") || r.URL.Query().Has("prompt") {
		if e = a.challengeBenchBoard(r, id, data); e == errBadBenchQuery {
			fail(w, 400, "invalid preset")
			return
		} else if e != nil {
			fail(w, 500, "leaderboard unavailable")
			return
		}
		if r.Header.Get("Turbo-Frame") == "leaderboard" {
			renderLeaderboardFrame(w, data)
			return
		}
		a.renderPage(w, r, title, challengeBody, data)
		return
	}
	// The board ranks benchmark runs (boardRuns). Every benchmark run is blind, so there is no
	// Blind or Informed board any more; old links' ?track= and ?board= are ignored.
	order := r.URL.Query().Get("sort")
	if order == "" {
		order = defaultRanking
	}
	category, ok := rankingByKey(order)
	if !ok {
		fail(w, 400, "invalid sort")
		return
	}
	size := modelSizeClass(r.URL.Query().Get("size"))
	sizeParam := ""
	if size != 0 {
		sizeParam = "&size=" + strconv.FormatInt(size, 10)
	}
	colors, e := a.modelBadges()
	if e != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	shown, ranked := category.board()
	filter := shown + modelSizeFilter(size)
	modelOrder, boardOrder := prefixed(category.Order, "r"), category.Order
	// One row per model: its best passing run in the category, with that run's player. (The
	// freestyle boards kept one row per player; the benchmark runs mostly share one uploader.)
	// A model's ranked run beats its unranked ones, and unranked rows come last. The thinking
	// tag follows what the run showed (thinking_seen); runs from before that was recorded
	// fall back to the thinking setting.
	boardQuery := `WITH ranked AS (SELECT r.id,r.user_id,u.name,u.demo,r.model_name,r.model_quant,r.tokens_in,r.tokens_out,r.tokens_total,r.human_turns,r.submitted_at,r.inference_ms,r.inference_source,r.hardware,COALESCE(r.thinking_seen,r.think) AS thinking,r.active_params,r.compute_flops,r.model_bytes,(` + ranked + `) AS ranked,ROW_NUMBER() OVER (PARTITION BY r.model_name ORDER BY (` + ranked + `) DESC,` + modelOrder + `) AS model_rank FROM runs r JOIN users u ON u.id=r.user_id WHERE r.challenge_id=? AND r.status='passed' AND ` + category.runs(a.boardRuns("r")) + filter + `) SELECT id,user_id,name,demo,model_name,model_quant,tokens_in,tokens_out,tokens_total,human_turns,submitted_at,inference_ms,inference_source,hardware,thinking,active_params,compute_flops,model_bytes,ranked FROM ranked WHERE model_rank=1 ORDER BY ranked DESC,` + boardOrder
	picks, e := a.loadEffortPicks() // read before the query: the database has one connection
	if e != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	rows, e := a.db.Query(boardQuery, id)
	if e != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	defer rows.Close()
	var board []boardRow
	rankedRows := 0
	for rows.Next() {
		var x boardRow
		var uid string
		var ts int64
		var ms, active, flops, modelBytes sql.NullInt64
		var source, hardware sql.NullString
		var isRanked bool
		if e = rows.Scan(&x.ID, &uid, &x.Player, &x.Demo, &x.Model, &x.Quant, &x.In, &x.Out, &x.Total, &x.Turns, &ts, &ms, &source, &hardware, &x.Think, &active, &flops, &modelBytes, &isRanked); e != nil {
			fail(w, 500, "leaderboard unavailable")
			return
		}
		x.SizeText = formatModelBytes(modelBytes)
		if !modelBytes.Valid {
			x.SizeText = "not recorded"
		}
		if isRanked {
			rankedRows++
			x.Rank = rankedRows
		} else if len(board) == rankedRows {
			x.FirstUnranked = true
		}
		x.InText, x.OutText, x.TotalText = formatCount(x.In), formatCount(x.Out), formatCount(x.Total)
		x.Badge = colors.of(x.Model)
		x.Effort = picks.pick(effortByChallenge, id, x.Model).Label()
		x.Date = time.Unix(0, ts).UTC().Format("2006-01-02")
		x.TimeText, x.TimeEstimate = formatInference(ms, source)
		x.ComputeText, x.ActiveText = formatCompute(flops), "·"
		if active.Valid {
			x.ActiveText = formatParams(active.Int64)
		} else if !flops.Valid {
			x.ComputeText = "n/a"
		}
		if hardware.Valid {
			x.Hardware = hardware.String
		} else {
			x.Hardware = "·"
		}
		board = append(board, x)
	}
	if rows.Err() != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	// A column with the same value in every row says nothing, so the board leaves it out.
	samePlayer, sameHardware := "", ""
	if len(board) > 0 {
		samePlayer, sameHardware = board[0].Player, board[0].Hardware
		for _, x := range board {
			if x.Player != samePlayer {
				samePlayer = ""
			}
			if x.Hardware != sameHardware {
				sameHardware = ""
			}
		}
	}
	columns := 7 // Rank, Model, value, Quant, Size, Player, Run
	if samePlayer != "" {
		columns--
	}
	if order == "time" && sameHardware == "" {
		columns++
	}
	// An old ?model= link (the board had a chip per model) still loads: the board ignores it.
	type tab struct {
		Name, URL string
		Selected  bool
	}
	var sortTabs []tab
	for _, c := range rankings {
		sortTabs = append(sortTabs, tab{Name: c.Name, URL: "/c/" + id + "?sort=" + c.Key + sizeParam, Selected: order == c.Key})
	}
	sizeTabs := []tab{{Name: "Any size", URL: "/c/" + id + "?sort=" + order, Selected: size == 0}}
	for _, limit := range modelSizeClasses {
		sizeTabs = append(sizeTabs, tab{Name: fmt.Sprintf("≤ %d GB", limit), URL: "/c/" + id + "?sort=" + order + "&size=" + strconv.FormatInt(limit, 10), Selected: size == limit})
	}
	sizeExplanation := ""
	if size != 0 {
		sizeExplanation = fmt.Sprintf("Models up to %d GB, the model files as Ollama stores them. The context cache is not included.", size)
	}
	records, e := a.recordHistorySized(id, order, size)
	if e != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	attempted, e := a.attemptedNotSolved(id, size, colors, picks)
	if e != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	for key, value := range map[string]any{"Attempted": attempted, "SortTabs": sortTabs, "SizeTabs": sizeTabs, "SizeExplanation": sizeExplanation, "Fastest": order == "time", "Compute": order == "compute", "FewestTokens": order == "tokens", "Board": board, "Unranked": len(board) - rankedRows, "UnrankedHead": category.UnrankedHead, "UnrankedTitle": category.UnrankedTitle, "Records": records, "SamePlayer": samePlayer, "SameHardware": sameHardware, "Columns": columns} {
		data[key] = value
	}
	if r.Header.Get("Turbo-Frame") == "leaderboard" {
		renderLeaderboardFrame(w, data)
		return
	}
	a.renderPage(w, r, title, challengeBody, data)
}

// contextWindowLabel is the challenge page's "Context window" fact, in the K = 1024 tokens
// the CLI shows: 65536 is "64K tokens"; 0 means the newest bench harness's base window
// (challengeWindow).
func contextWindowLabel(n int) string {
	n = challengeWindow(n)
	if n%1024 == 0 {
		return fmt.Sprintf("%dK tokens", n/1024)
	}
	return fmt.Sprintf("%d tokens", n)
}
