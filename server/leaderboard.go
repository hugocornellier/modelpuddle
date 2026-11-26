package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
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
	LeastCompute                                                                     string // best Blind nominal compute, "·" when none
	Passed, Submitted                                                                int
	Best                                                                             string
	BestDemo, BestEstimate, FastestDemo, LeastComputeDemo                            bool
}

// challengeCardsQuery reads the home page's cards. Its best and fastest subqueries use the
// freestyle-only indexes of migration 019, so benchmark rows do not slow the page down.
const challengeCardsQuery = `SELECT c.id,c.title,c.difficulty,(SELECT count(*) FROM runs r WHERE r.challenge_id=c.id AND r.status='passed' AND r.track='freestyle'),(SELECT count(*) FROM runs r WHERE r.challenge_id=c.id AND r.track='freestyle'),best.tokens_total,best.inference_ms,best.inference_source,COALESCE(bu.demo,0),fast.inference_ms,COALESCE(fu.demo,0),lean.compute_flops,COALESCE(lu.demo,0) FROM challenges c LEFT JOIN runs best ON best.id=(SELECT id FROM runs WHERE challenge_id=c.id AND status='passed' AND mode='blind' AND track='freestyle' ORDER BY tokens_total,human_turns,submitted_at,id LIMIT 1) LEFT JOIN users bu ON bu.id=best.user_id LEFT JOIN runs fast ON fast.id=(SELECT id FROM runs WHERE challenge_id=c.id AND status='passed' AND mode='blind' AND track='freestyle' AND inference_source='measured' AND inference_ms IS NOT NULL ORDER BY inference_ms,tokens_total,submitted_at,id LIMIT 1) LEFT JOIN users fu ON fu.id=fast.user_id LEFT JOIN runs lean ON lean.id=(SELECT id FROM runs WHERE challenge_id=c.id AND status='passed' AND mode='blind' AND track='freestyle' AND active_params IS NOT NULL ORDER BY compute_flops,tokens_total,human_turns,submitted_at,id LIMIT 1) LEFT JOIN users lu ON lu.id=lean.user_id ORDER BY c.created_at,c.id`

func (a *app) challengeCards() ([]challengeCard, error) {
	tags, e := loadChallengeTags(context.Background(), a.db, "")
	if e != nil {
		return nil, e
	}
	rows, e := a.db.Query(challengeCardsQuery)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var cards []challengeCard
	for rows.Next() {
		var x challengeCard
		var best, bestMS, fastestMS, leanFLOPs sql.NullInt64
		var bestSource sql.NullString
		if e = rows.Scan(&x.ID, &x.Title, &x.Difficulty, &x.Passed, &x.Submitted, &best, &bestMS, &bestSource, &x.BestDemo, &fastestMS, &x.FastestDemo, &leanFLOPs, &x.LeastComputeDemo); e != nil {
			return nil, e
		}
		x.DifficultyClass = strings.ToLower(x.Difficulty)
		x.Tags = tags[x.ID]
		if x.DifficultyClass != "easy" && x.DifficultyClass != "medium" && x.DifficultyClass != "hard" {
			x.DifficultyClass = "other"
		}
		x.Acceptance = "·"
		if x.Submitted > 0 {
			x.Acceptance = fmt.Sprintf("%.1f%%", 100*float64(x.Passed)/float64(x.Submitted))
		}
		if best.Valid {
			x.Best = formatCount(best.Int64) + " tokens"
			x.BestShort = formatCount(best.Int64)
			x.BestTime, x.BestEstimate = formatInference(bestMS, bestSource)
		} else {
			x.Best = "no blind solves yet"
			x.BestShort = "·"
		}
		x.Fastest, _ = formatInference(fastestMS, sql.NullString{String: "measured", Valid: true})
		x.LeastCompute = formatCompute(leanFLOPs)
		cards = append(cards, x)
	}
	return cards, rows.Err()
}

type boardRow struct {
	Rank                           int
	ID, Player, Model, Quant, Date string
	SizeText                       string
	In, Out, Total, Turns          int64
	InText, OutText, TotalText     string
	Color                          int // palette index of the model's dot (see modelColors)
	Demo                           bool
	TimeText, Hardware             string
	TimeEstimate                   bool
	Think                          bool   // the run used thinking
	ComputeText, ActiveText        string // nominal compute and the active parameter count, "·" when unknown
}

type recordEntry struct {
	Date, Player, Tokens, TimeText, Improvement string
	ComputeText                                 string
	Demo                                        bool
	TimeEstimate                                bool
}

// Ranking categories, in the order the board offers them. Each ranks a player's best passing
// run; the filter keeps only runs the category can measure.
type ranking struct {
	Key, Name, Filter, Order string
}

var rankings = []ranking{
	{Key: "time", Name: "Fastest", Filter: " AND r.inference_source='measured' AND r.inference_ms IS NOT NULL", Order: "inference_ms,tokens_total,submitted_at,id"},
	{Key: "compute", Name: "Least compute", Filter: " AND r.active_params IS NOT NULL", Order: "compute_flops,tokens_total,human_turns,submitted_at,id"},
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

func (a *app) recordHistory(id, mode, model string) ([]recordEntry, error) {
	return a.recordHistorySorted(id, mode, model, "tokens")
}
func (a *app) recordHistorySorted(id, mode, model, order string) ([]recordEntry, error) {
	return a.recordHistorySized(id, mode, model, order, 0)
}
func (a *app) recordHistorySized(id, mode, model, order string, size int64) ([]recordEntry, error) {
	filter := ""
	args := []any{id, mode}
	if model != "" {
		filter = " AND r.model_name=?"
		args = append(args, model)
	}
	category, ok := rankingByKey(order)
	if !ok {
		return nil, fmt.Errorf("unknown ranking %q", order)
	}
	filter += category.Filter + modelSizeFilter(size)
	rows, err := a.db.Query(`SELECT u.name,u.demo,r.tokens_total,r.inference_ms,r.inference_source,r.compute_flops,COALESCE(r.completed_at,r.submitted_at) FROM runs r JOIN users u ON u.id=r.user_id WHERE r.challenge_id=? AND r.mode=? AND r.status='passed' AND r.track='freestyle'`+filter+` ORDER BY COALESCE(r.completed_at,r.submitted_at),r.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []recordEntry
	var best int64
	for rows.Next() {
		var name string
		var demo bool
		var tokens, submitted int64
		var ms, flops sql.NullInt64
		var source sql.NullString
		if err := rows.Scan(&name, &demo, &tokens, &ms, &source, &flops, &submitted); err != nil {
			return nil, err
		}
		value := tokens
		switch order {
		case "time":
			value = ms.Int64
		case "compute":
			value = flops.Int64
		}
		if len(records) > 0 && value >= best {
			continue
		}
		timeText, estimate := formatInference(ms, source)
		record := recordEntry{Date: time.Unix(0, submitted).UTC().Format("2006-01-02"), Player: name, Tokens: formatCount(tokens), TimeText: timeText, TimeEstimate: estimate, Demo: demo, ComputeText: formatCompute(flops)}
		if len(records) > 0 {
			switch order {
			case "time":
				record.Improvement, _ = formatInference(sql.NullInt64{Int64: best - value, Valid: true}, sql.NullString{String: "measured", Valid: true})
			case "compute":
				record.Improvement = formatCompute(sql.NullInt64{Int64: best - value, Valid: true})
			default:
				record.Improvement = formatCount(best - value)
			}
		}
		records = append(records, record)
		best = value
	}
	return records, rows.Err()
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
	description = normalizeDescription(description)
	tags, e := loadChallengeTags(r.Context(), a.db, id)
	if e != nil {
		fail(w, 500, "challenge unavailable")
		return
	}
	showHarness := strings.TrimSpace(harness) != "" && !strings.EqualFold(strings.TrimSpace(harness), "TBD")
	var publicTests sql.NullInt64
	a.db.QueryRow("SELECT max(public_total) FROM runs WHERE challenge_id=?", id).Scan(&publicTests)
	difficultyClass := strings.ToLower(difficulty)
	if difficultyClass != "easy" && difficultyClass != "medium" && difficultyClass != "hard" {
		difficultyClass = "other"
	}
	// The Benchmark board is the default. The Freestyle board (the archive of runs with human
	// prompts) is ?track=freestyle; its old links (?board=, ?sort=, ?size=, ?model=) still
	// open it.
	query := r.URL.Query()
	track := query.Get("track")
	if track == "" {
		track = "benchmark"
		for _, key := range []string{"board", "sort", "size", "model"} {
			if query.Has(key) {
				track = "freestyle"
			}
		}
	}
	if track != "benchmark" && track != "freestyle" {
		fail(w, 400, "invalid track")
		return
	}
	data := map[string]any{"Tags": tags[id], "ID": id, "Title": title, "Description": description, "Difficulty": difficulty, "DifficultyClass": difficultyClass, "Harness": harness, "ShowHarness": showHarness, "IncludedTests": publicTests.Int64, "ContextWindow": contextWindowLabel(contextWindow), "Frame": true, "TrackTabs": []benchTab{{Name: "Benchmark", URL: "/c/" + id, Selected: track == "benchmark"}, {Name: "Freestyle (archived, early harness)", URL: "/c/" + id + "?track=freestyle", Selected: track == "freestyle"}}}
	if track == "benchmark" {
		if e = a.challengeBenchBoard(r, id, data); e == errBadBenchQuery {
			fail(w, 400, "invalid preset")
			return
		} else if e != nil {
			fail(w, 500, "leaderboard unavailable")
			return
		}
		var solved, graded int
		if e = a.db.QueryRow("SELECT count(*),COALESCE(sum(CASE WHEN status='passed' THEN 1 ELSE 0 END),0) FROM runs WHERE challenge_id=? AND track='benchmark' AND status IN ('passed','failed')", id).Scan(&graded, &solved); e != nil {
			fail(w, 500, "leaderboard unavailable")
			return
		}
		data["Acceptance"] = "No benchmark runs"
		if graded > 0 {
			data["Acceptance"] = fmt.Sprintf("%d of %d benchmark runs solved (%.1f%%)", solved, graded, 100*float64(solved)/float64(graded))
		}
		if r.Header.Get("Turbo-Frame") == "leaderboard" {
			renderLeaderboardFrame(w, data)
			return
		}
		a.renderPage(w, r, title, challengeBody, data)
		return
	}
	mode := r.URL.Query().Get("board")
	if mode == "" {
		mode = "blind"
	}
	if mode != "blind" && mode != "informed" {
		fail(w, 400, "invalid board")
		return
	}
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
	model := r.URL.Query().Get("model")
	if len(model) > 200 {
		fail(w, 400, "invalid model")
		return
	}
	colors, e := a.modelColors(id)
	if e != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	filter := category.Filter + modelSizeFilter(size)
	userOrder, boardOrder := prefixed(category.Order, "r"), category.Order
	args := []any{id, mode}
	if model != "" {
		filter += " AND r.model_name=?"
		args = append(args, model)
	}
	boardQuery := `WITH ranked AS (SELECT r.id,r.user_id,u.name,u.demo,r.model_name,r.model_quant,r.tokens_in,r.tokens_out,r.tokens_total,r.human_turns,r.submitted_at,r.inference_ms,r.inference_source,r.hardware,r.think,r.active_params,r.compute_flops,r.model_bytes,ROW_NUMBER() OVER (PARTITION BY r.user_id ORDER BY ` + userOrder + `) AS user_rank FROM runs r JOIN users u ON u.id=r.user_id WHERE r.challenge_id=? AND r.mode=? AND r.status='passed' AND r.track='freestyle'` + filter + `) SELECT id,user_id,name,demo,model_name,model_quant,tokens_in,tokens_out,tokens_total,human_turns,submitted_at,inference_ms,inference_source,hardware,think,active_params,compute_flops,model_bytes FROM ranked WHERE user_rank=1 ORDER BY ` + boardOrder
	rows, e := a.db.Query(boardQuery, args...)
	if e != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	defer rows.Close()
	var board []boardRow
	for rows.Next() {
		var x boardRow
		var uid string
		var ts int64
		var ms, active, flops, modelBytes sql.NullInt64
		var source, hardware sql.NullString
		if e = rows.Scan(&x.ID, &uid, &x.Player, &x.Demo, &x.Model, &x.Quant, &x.In, &x.Out, &x.Total, &x.Turns, &ts, &ms, &source, &hardware, &x.Think, &active, &flops, &modelBytes); e != nil {
			fail(w, 500, "leaderboard unavailable")
			return
		}
		x.SizeText = formatModelBytes(modelBytes)
		x.Rank = len(board) + 1
		x.InText, x.OutText, x.TotalText = formatCount(x.In), formatCount(x.Out), formatCount(x.Total)
		x.Color = colors[x.Model]
		x.Date = time.Unix(0, ts).UTC().Format("2006-01-02")
		x.TimeText, x.TimeEstimate = formatInference(ms, source)
		x.ComputeText, x.ActiveText = formatCompute(flops), "·"
		if active.Valid {
			x.ActiveText = formatParams(active.Int64)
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
	models, e := a.db.Query("SELECT DISTINCT r.model_name FROM runs r WHERE r.challenge_id=? AND r.mode=? AND r.status='passed' AND r.track='freestyle'"+category.Filter+modelSizeFilter(size)+" ORDER BY r.model_name", id, mode)
	if e != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	defer models.Close()
	type tab struct {
		Name, URL string
		Selected  bool
		Dot       bool // a model tag: show its colour dot
		Color     int
	}
	modelParam := ""
	if model != "" {
		modelParam = "&model=" + url.QueryEscape(model)
	}
	tabs := []tab{{Name: "All models", URL: "/c/" + id + "?board=" + mode + "&sort=" + order + sizeParam, Selected: model == ""}}
	for models.Next() {
		var name string
		if models.Scan(&name) != nil {
			continue
		}
		tabs = append(tabs, tab{Name: name, URL: "/c/" + id + "?board=" + mode + "&sort=" + order + sizeParam + "&model=" + url.QueryEscape(name), Selected: model == name, Dot: true, Color: colors[name]})
	}
	var passed, submitted int
	if e = a.db.QueryRow("SELECT count(*),COALESCE(sum(CASE WHEN status='passed' THEN 1 ELSE 0 END),0) FROM runs WHERE challenge_id=? AND track='freestyle'", id).Scan(&submitted, &passed); e != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	acceptance := "No submissions"
	if submitted > 0 {
		acceptance = fmt.Sprintf("%d of %d submissions passed (%.1f%%)", passed, submitted, 100*float64(passed)/float64(submitted))
	}
	explanation := "Blind: prompts used no knowledge of the challenge code or other players' solutions."
	if mode == "informed" {
		explanation = "Informed: prompts used knowledge of the challenge code or other players' solutions."
	}
	boardTabs := []tab{{Name: "Blind", URL: "/c/" + id + "?board=blind&sort=" + order + modelParam + sizeParam, Selected: mode == "blind"}, {Name: "Informed", URL: "/c/" + id + "?board=informed&sort=" + order + modelParam + sizeParam, Selected: mode == "informed"}}
	var sortTabs []tab
	for _, c := range rankings {
		sortTabs = append(sortTabs, tab{Name: c.Name, URL: "/c/" + id + "?board=" + mode + "&sort=" + c.Key + modelParam + sizeParam, Selected: order == c.Key})
	}
	sizeTabs := []tab{{Name: "Any size", URL: "/c/" + id + "?board=" + mode + "&sort=" + order + modelParam, Selected: size == 0}}
	for _, limit := range modelSizeClasses {
		sizeTabs = append(sizeTabs, tab{Name: fmt.Sprintf("≤ %d GB", limit), URL: "/c/" + id + "?board=" + mode + "&sort=" + order + modelParam + "&size=" + strconv.FormatInt(limit, 10), Selected: size == limit})
	}
	sizeExplanation := ""
	if size != 0 {
		sizeExplanation = fmt.Sprintf("Models up to %d GB, the model files as Ollama stores them. The context cache is not included.", size)
	}
	records, e := a.recordHistorySized(id, mode, model, order, size)
	if e != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	for key, value := range map[string]any{"Acceptance": acceptance, "BoardTabs": boardTabs, "SortTabs": sortTabs, "SizeTabs": sizeTabs, "SizeExplanation": sizeExplanation, "Fastest": order == "time", "Compute": order == "compute", "Explanation": explanation, "Tabs": tabs, "Board": board, "Records": records} {
		data[key] = value
	}
	if r.Header.Get("Turbo-Frame") == "leaderboard" {
		renderLeaderboardFrame(w, data)
		return
	}
	a.renderPage(w, r, title, challengeBody, data)
}

// contextWindowLabel is the challenge page's "Context window" fact, in the K = 1024 tokens
// the CLI shows: 65536 is "64K tokens"; 0 means the harness default.
func contextWindowLabel(n int) string {
	if n <= 0 {
		n = defaultContextWindow
	}
	if n%1024 == 0 {
		return fmt.Sprintf("%dK tokens", n/1024)
	}
	return fmt.Sprintf("%d tokens", n)
}

// modelColorCount is the size of the dot palette in style.css (.model-dot.c0 to .c11).
const modelColorCount = 12

// modelColors gives every model with a run on the challenge a palette index, in order of first
// submission, so a model keeps its dot across boards, sorts and filters and a new model takes the
// next colour. Colours repeat only once a challenge has more models than the palette.
func (a *app) modelColors(challengeID string) (map[string]int, error) {
	rows, err := a.db.Query("SELECT model_name FROM runs WHERE challenge_id=? GROUP BY model_name ORDER BY MIN(submitted_at),model_name", challengeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	colors := map[string]int{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		colors[name] = len(colors) % modelColorCount
	}
	return colors, rows.Err()
}
