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
	ID, Title, Difficulty, DifficultyClass, Featured, Acceptance, BestShort string
	Passed, Submitted                                                       int
	Best                                                                    string
	BestDemo                                                                bool
}

func (a *app) challengeCards() ([]challengeCard, error) {
	rows, e := a.db.Query(`SELECT c.id,c.title,c.difficulty,c.featured_model,(SELECT count(*) FROM runs r WHERE r.challenge_id=c.id AND r.status='passed'),(SELECT count(*) FROM runs r WHERE r.challenge_id=c.id),(SELECT min(tokens_total) FROM runs r WHERE r.challenge_id=c.id AND r.status='passed' AND r.mode='blind'),COALESCE((SELECT u.demo FROM runs r JOIN users u ON u.id=r.user_id WHERE r.challenge_id=c.id AND r.status='passed' AND r.mode='blind' ORDER BY r.tokens_total,r.human_turns,r.submitted_at,r.id LIMIT 1),0) FROM challenges c ORDER BY c.created_at,c.id`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var cards []challengeCard
	for rows.Next() {
		var x challengeCard
		var best sql.NullInt64
		if e = rows.Scan(&x.ID, &x.Title, &x.Difficulty, &x.Featured, &x.Passed, &x.Submitted, &best, &x.BestDemo); e != nil {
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
		} else {
			x.Best = "no blind solves yet"
			x.BestShort = "·"
		}
		cards = append(cards, x)
	}
	return cards, rows.Err()
}

type boardRow struct {
	Rank                                       int
	ID, Player, Model, Quant, Date, FirstRunID string
	In, Out, Total, Turns                      int64
	InText, OutText, TotalText                 string
	DepthClass                                 string
	First                                      bool
	Demo                                       bool
	History                                    []historyRun
	MoreLabel                                  string
}

type historyRun struct {
	ID, Date, Status, InText, OutText, TotalText, TurnUnit, Player string
	Turns                                                          int64
	Failed, Demo                                                   bool
}

type recordEntry struct {
	Date, Player, Tokens, Improvement string
	First, Demo                       bool
}

func (a *app) recordHistory(id, mode, model string) ([]recordEntry, error) {
	rows, err := a.db.Query(`SELECT u.name,u.demo,r.tokens_total,COALESCE(r.completed_at,r.submitted_at) FROM runs r JOIN users u ON u.id=r.user_id WHERE r.challenge_id=? AND r.mode=? AND r.model_name=? AND r.status='passed' ORDER BY COALESCE(r.completed_at,r.submitted_at),r.id`, id, mode, model)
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
		if err := rows.Scan(&name, &demo, &tokens, &submitted); err != nil {
			return nil, err
		}
		if len(records) > 0 && tokens >= best {
			continue
		}
		record := recordEntry{Date: time.Unix(0, submitted).UTC().Format("2006-01-02"), Player: name, Tokens: formatCount(tokens), First: len(records) == 0, Demo: demo}
		if len(records) > 0 {
			record.Improvement = formatCount(best - tokens)
		}
		records = append(records, record)
		best = tokens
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
	rows, e := a.db.Query(`WITH ranked AS (SELECT r.id,r.user_id,u.name,u.demo,r.model_name,r.model_quant,r.tokens_in,r.tokens_out,r.tokens_total,r.human_turns,r.submitted_at,ROW_NUMBER() OVER (PARTITION BY r.user_id ORDER BY r.tokens_total,r.human_turns,r.submitted_at,r.id) AS user_rank FROM runs r JOIN users u ON u.id=r.user_id WHERE r.challenge_id=? AND r.mode=? AND r.status='passed' AND r.model_name=?) SELECT id,user_id,name,demo,model_name,model_quant,tokens_in,tokens_out,tokens_total,human_turns,submitted_at FROM ranked WHERE user_rank=1 ORDER BY tokens_total,human_turns,submitted_at,id`, id, mode, model)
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
		if e = rows.Scan(&x.ID, &uid, &x.Player, &x.Demo, &x.Model, &x.Quant, &x.In, &x.Out, &x.Total, &x.Turns, &ts); e != nil {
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
		rankedByUser[uid] = len(board)
		board = append(board, x)
	}
	if rows.Err() != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	var largest int64
	for _, row := range board {
		if row.Total > largest {
			largest = row.Total
		}
	}
	for i := range board {
		depth := 0
		if largest > 0 {
			depth = int(board[i].Total * 18 / largest)
		}
		if depth < 0 {
			depth = 0
		}
		if depth > 18 {
			depth = 18
		}
		board[i].DepthClass = fmt.Sprintf("depth-bar-%d", depth)
	}
	historyRows, e := a.db.Query("SELECT r.id,r.user_id,u.name,u.demo,r.status,r.tokens_in,r.tokens_out,r.tokens_total,r.human_turns,r.submitted_at FROM runs r JOIN users u ON u.id=r.user_id WHERE r.challenge_id=? AND r.mode=? AND r.model_name=? AND r.status IN ('passed','failed') ORDER BY r.submitted_at DESC,r.id DESC", id, mode, model)
	if e != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	defer historyRows.Close()
	for historyRows.Next() {
		var runID, uid, player, status string
		var demo bool
		var in, out, total, turns, submitted int64
		if e = historyRows.Scan(&runID, &uid, &player, &demo, &status, &in, &out, &total, &turns, &submitted); e != nil {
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
		board[i].History = append(board[i].History, historyRun{ID: runID, Date: time.Unix(0, submitted).UTC().Format("2006-01-02"), Status: status, InText: formatCount(in), OutText: formatCount(out), TotalText: formatCount(total), Turns: turns, TurnUnit: turnUnit, Failed: status == "failed", Player: player, Demo: demo})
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
	models, e := a.db.Query("SELECT DISTINCT model_name FROM runs WHERE challenge_id=? AND mode=? AND status='passed' ORDER BY model_name", id, mode)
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
	tabs := []tab{{featured, "/c/" + id + "?board=" + mode + "&model=" + url.QueryEscape(featured), model == featured, true}}
	for models.Next() {
		var name string
		if models.Scan(&name) != nil {
			continue
		}
		if name != featured {
			tabs = append(tabs, tab{name, "/c/" + id + "?board=" + mode + "&model=" + url.QueryEscape(name), model == name, false})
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
	boardTabs := []tab{{"Blind", "/c/" + id + "?board=blind&model=" + url.QueryEscape(model), mode == "blind", false}, {"Informed", "/c/" + id + "?board=informed&model=" + url.QueryEscape(model), mode == "informed", false}}
	records, e := a.recordHistory(id, mode, model)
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
	a.renderPage(w, r, title, challengeBody, map[string]any{"ID": id, "Title": title, "Description": description, "Difficulty": difficulty, "DifficultyClass": difficultyClass, "Featured": featured, "Harness": harness, "ShowHarness": showHarness, "PublicTests": publicTests.Int64, "PatchScope": patchScope, "Acceptance": acceptance, "BoardTabs": boardTabs, "Explanation": explanation, "Tabs": tabs, "Board": board, "Records": records})
}
