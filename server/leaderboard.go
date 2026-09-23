package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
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
	ID, Title, Difficulty, DifficultyClass, Featured, Acceptance, BestShort, BestTime, Fastest string
	Passed, Submitted                                                                          int
	Best                                                                                       string
	BestDemo, BestEstimate, FastestDemo                                                        bool
}

func (a *app) challengeCards() ([]challengeCard, error) {
	rows, e := a.db.Query(`SELECT c.id,c.title,c.difficulty,c.featured_model,(SELECT count(*) FROM runs r WHERE r.challenge_id=c.id AND r.status='passed'),(SELECT count(*) FROM runs r WHERE r.challenge_id=c.id),best.tokens_total,best.inference_ms,best.inference_source,COALESCE(bu.demo,0),fast.inference_ms,COALESCE(fu.demo,0) FROM challenges c LEFT JOIN runs best ON best.id=(SELECT id FROM runs WHERE challenge_id=c.id AND status='passed' AND mode='blind' ORDER BY tokens_total,human_turns,submitted_at,id LIMIT 1) LEFT JOIN users bu ON bu.id=best.user_id LEFT JOIN runs fast ON fast.id=(SELECT id FROM runs WHERE challenge_id=c.id AND status='passed' AND mode='blind' AND inference_source='measured' AND inference_ms IS NOT NULL ORDER BY inference_ms,tokens_total,submitted_at,id LIMIT 1) LEFT JOIN users fu ON fu.id=fast.user_id ORDER BY c.created_at,c.id`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var cards []challengeCard
	for rows.Next() {
		var x challengeCard
		var best, bestMS, fastestMS sql.NullInt64
		var bestSource sql.NullString
		if e = rows.Scan(&x.ID, &x.Title, &x.Difficulty, &x.Featured, &x.Passed, &x.Submitted, &best, &bestMS, &bestSource, &x.BestDemo, &fastestMS, &x.FastestDemo); e != nil {
			return nil, e
		}
		x.DifficultyClass = strings.ToLower(x.Difficulty)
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
		cards = append(cards, x)
	}
	return cards, rows.Err()
}

type boardRow struct {
	Rank                                       int
	ID, Player, Model, Quant, Date, FirstRunID string
	In, Out, Total, Turns, InferenceMS         int64
	InText, OutText, TotalText                 string
	DepthClass                                 string
	First                                      bool
	Demo                                       bool
	History                                    []historyRun
	MoreLabel                                  string
	TimeText, Hardware                         string
	TimeEstimate                               bool
}

type historyRun struct {
	ID, Date, Status, InText, OutText, TotalText, TurnUnit, Player string
	Turns                                                          int64
	Failed, Demo                                                   bool
	TimeText                                                       string
	TimeEstimate                                                   bool
}

type recordEntry struct {
	Date, Player, Tokens, TimeText, Improvement string
	First, Demo                                 bool
	TimeEstimate                                bool
}

func (a *app) recordHistory(id, mode, model string) ([]recordEntry, error) {
	return a.recordHistorySorted(id, mode, model, "tokens")
}
func (a *app) recordHistorySorted(id, mode, model, order string) ([]recordEntry, error) {
	filter := ""
	if order == "time" {
		filter = " AND r.inference_source='measured' AND r.inference_ms IS NOT NULL"
	}
	rows, err := a.db.Query(`SELECT u.name,u.demo,r.tokens_total,r.inference_ms,r.inference_source,COALESCE(r.completed_at,r.submitted_at) FROM runs r JOIN users u ON u.id=r.user_id WHERE r.challenge_id=? AND r.mode=? AND r.model_name=? AND r.status='passed'`+filter+` ORDER BY COALESCE(r.completed_at,r.submitted_at),r.id`, id, mode, model)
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
		var ms sql.NullInt64
		var source sql.NullString
		if err := rows.Scan(&name, &demo, &tokens, &ms, &source, &submitted); err != nil {
			return nil, err
		}
		value := tokens
		if order == "time" {
			value = ms.Int64
		}
		if len(records) > 0 && value >= best {
			continue
		}
		timeText, estimate := formatInference(ms, source)
		record := recordEntry{Date: time.Unix(0, submitted).UTC().Format("2006-01-02"), Player: name, Tokens: formatCount(tokens), TimeText: timeText, TimeEstimate: estimate, First: len(records) == 0, Demo: demo}
		if len(records) > 0 {
			if order == "time" {
				record.Improvement, _ = formatInference(sql.NullInt64{Int64: best - value, Valid: true}, sql.NullString{String: "measured", Valid: true})
			} else {
				record.Improvement = formatCount(best - value)
			}
		}
		records = append(records, record)
		best = value
	}
	return records, rows.Err()
}

func (a *app) challengePage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var title, description, featured, difficulty, harness string
	e := a.db.QueryRow("SELECT title,description,featured_model,difficulty,harness_version FROM challenges WHERE id=?", id).Scan(&title, &description, &featured, &difficulty, &harness)
	if e == sql.ErrNoRows {
		a.notFound(w, r)
		return
	}
	if e != nil {
		fail(w, 500, "challenge unavailable")
		return
	}
	description = normalizeDescription(description)
	showHarness := strings.TrimSpace(harness) != "" && !strings.EqualFold(strings.TrimSpace(harness), "TBD")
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
		order = "tokens"
	}
	if order != "tokens" && order != "time" {
		fail(w, 400, "invalid sort")
		return
	}
	model := r.URL.Query().Get("model")
	if model == "" {
		model = featured
	}
	if len(model) > 200 {
		fail(w, 400, "invalid model")
		return
	}
	var firstUser, firstRun string
	a.db.QueryRow("SELECT user_id,id FROM runs WHERE challenge_id=? AND mode=? AND status='passed' ORDER BY completed_at,submitted_at,id LIMIT 1", id, mode).Scan(&firstUser, &firstRun)
	filter := ""
	userOrder, boardOrder := "r.tokens_total,r.human_turns,r.submitted_at,r.id", "tokens_total,human_turns,submitted_at,id"
	if order == "time" {
		filter = " AND r.inference_source='measured' AND r.inference_ms IS NOT NULL"
		userOrder, boardOrder = "r.inference_ms,r.tokens_total,r.submitted_at,r.id", "inference_ms,tokens_total,submitted_at,id"
	}
	boardQuery := `WITH ranked AS (SELECT r.id,r.user_id,u.name,u.demo,r.model_name,r.model_quant,r.tokens_in,r.tokens_out,r.tokens_total,r.human_turns,r.submitted_at,r.inference_ms,r.inference_source,r.hardware,ROW_NUMBER() OVER (PARTITION BY r.user_id ORDER BY ` + userOrder + `) AS user_rank FROM runs r JOIN users u ON u.id=r.user_id WHERE r.challenge_id=? AND r.mode=? AND r.status='passed' AND r.model_name=?` + filter + `) SELECT id,user_id,name,demo,model_name,model_quant,tokens_in,tokens_out,tokens_total,human_turns,submitted_at,inference_ms,inference_source,hardware FROM ranked WHERE user_rank=1 ORDER BY ` + boardOrder
	rows, e := a.db.Query(boardQuery, id, mode, model)
	if e != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	defer rows.Close()
	var board []boardRow
	rankedByUser := map[string]int{}
	for rows.Next() {
		var x boardRow
		var uid string
		var ts int64
		var ms sql.NullInt64
		var source, hardware sql.NullString
		if e = rows.Scan(&x.ID, &uid, &x.Player, &x.Demo, &x.Model, &x.Quant, &x.In, &x.Out, &x.Total, &x.Turns, &ts, &ms, &source, &hardware); e != nil {
			fail(w, 500, "leaderboard unavailable")
			return
		}
		x.Rank = len(board) + 1
		x.InText, x.OutText, x.TotalText = formatCount(x.In), formatCount(x.Out), formatCount(x.Total)
		x.First = uid == firstUser
		if x.First {
			x.FirstRunID = firstRun
		}
		x.Date = time.Unix(0, ts).UTC().Format("2006-01-02")
		x.TimeText, x.TimeEstimate = formatInference(ms, source)
		if ms.Valid {
			x.InferenceMS = ms.Int64
		}
		if hardware.Valid {
			x.Hardware = hardware.String
		} else {
			x.Hardware = "·"
		}
		rankedByUser[uid] = len(board)
		board = append(board, x)
	}
	if rows.Err() != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	var largest int64
	for _, row := range board {
		value := row.Total
		if order == "time" {
			value = row.InferenceMS
		}
		if value > largest {
			largest = value
		}
	}
	for i := range board {
		depth := 0
		value := board[i].Total
		if order == "time" {
			value = board[i].InferenceMS
		}
		if largest > 0 {
			depth = int(value * 18 / largest)
		}
		if depth < 0 {
			depth = 0
		}
		if depth > 18 {
			depth = 18
		}
		board[i].DepthClass = fmt.Sprintf("depth-bar-%d", depth)
	}
	historyRows, e := a.db.Query("SELECT r.id,r.user_id,u.name,u.demo,r.status,r.tokens_in,r.tokens_out,r.tokens_total,r.human_turns,r.submitted_at,r.inference_ms,r.inference_source FROM runs r JOIN users u ON u.id=r.user_id WHERE r.challenge_id=? AND r.mode=? AND r.model_name=? AND r.status IN ('passed','failed')"+filter+" ORDER BY r.submitted_at DESC,r.id DESC", id, mode, model)
	if e != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	defer historyRows.Close()
	for historyRows.Next() {
		var runID, uid, player, status string
		var demo bool
		var in, out, total, turns, submitted int64
		var ms sql.NullInt64
		var source sql.NullString
		if e = historyRows.Scan(&runID, &uid, &player, &demo, &status, &in, &out, &total, &turns, &submitted, &ms, &source); e != nil {
			fail(w, 500, "leaderboard unavailable")
			return
		}
		i, ranked := rankedByUser[uid]
		if !ranked || runID == board[i].ID {
			continue
		}
		turnUnit := "turns"
		if turns == 1 {
			turnUnit = "turn"
		}
		timeText, estimate := formatInference(ms, source)
		board[i].History = append(board[i].History, historyRun{ID: runID, Date: time.Unix(0, submitted).UTC().Format("2006-01-02"), Status: status, InText: formatCount(in), OutText: formatCount(out), TotalText: formatCount(total), Turns: turns, TurnUnit: turnUnit, Failed: status == "failed", Player: player, Demo: demo, TimeText: timeText, TimeEstimate: estimate})
	}
	if historyRows.Err() != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	for i := range board {
		if n := len(board[i].History); n > 0 {
			board[i].MoreLabel = fmt.Sprintf("%d more run", n)
			if n != 1 {
				board[i].MoreLabel += "s"
			}
		}
	}
	models, e := a.db.Query("SELECT DISTINCT r.model_name FROM runs r WHERE r.challenge_id=? AND r.mode=? AND r.status='passed'"+filter+" ORDER BY r.model_name", id, mode)
	if e != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	defer models.Close()
	type tab struct {
		Name, URL string
		Selected  bool
		Featured  bool
	}
	tabs := []tab{{featured, "/c/" + id + "?board=" + mode + "&model=" + url.QueryEscape(featured) + "&sort=" + order, model == featured, true}}
	for models.Next() {
		var name string
		if models.Scan(&name) != nil {
			continue
		}
		if name != featured {
			tabs = append(tabs, tab{name, "/c/" + id + "?board=" + mode + "&model=" + url.QueryEscape(name) + "&sort=" + order, model == name, false})
		}
	}
	var passed, submitted int
	if e = a.db.QueryRow("SELECT count(*),COALESCE(sum(CASE WHEN status='passed' THEN 1 ELSE 0 END),0) FROM runs WHERE challenge_id=?", id).Scan(&submitted, &passed); e != nil {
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
	boardTabs := []tab{{"Blind", "/c/" + id + "?board=blind&model=" + url.QueryEscape(model) + "&sort=" + order, mode == "blind", false}, {"Informed", "/c/" + id + "?board=informed&model=" + url.QueryEscape(model) + "&sort=" + order, mode == "informed", false}}
	sortTabs := []tab{{"Fewest tokens", "/c/" + id + "?board=" + mode + "&sort=tokens&model=" + url.QueryEscape(model), order == "tokens", false}, {"Fastest", "/c/" + id + "?board=" + mode + "&sort=time&model=" + url.QueryEscape(model), order == "time", false}}
	records, e := a.recordHistorySorted(id, mode, model, order)
	if e != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	var publicTests sql.NullInt64
	a.db.QueryRow("SELECT max(public_total) FROM runs WHERE challenge_id=?", id).Scan(&publicTests)
	patchScope := ""
	if meta, err := readChallenge(filepath.Join(a.c.dataDir, "challenges", id)); err == nil && meta.ID == id {
		patchScope = strings.Join(meta.AllowedPaths, ", ")
	}
	difficultyClass := strings.ToLower(difficulty)
	if difficultyClass != "easy" && difficultyClass != "medium" && difficultyClass != "hard" {
		difficultyClass = "other"
	}
	a.renderPage(w, r, title, challengeBody, map[string]any{"ID": id, "Title": title, "Description": description, "Difficulty": difficulty, "DifficultyClass": difficultyClass, "Featured": featured, "Harness": harness, "ShowHarness": showHarness, "PublicTests": publicTests.Int64, "PatchScope": patchScope, "Acceptance": acceptance, "BoardTabs": boardTabs, "SortTabs": sortTabs, "Fastest": order == "time", "Explanation": explanation, "Tabs": tabs, "Board": board, "Records": records})
}
