package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"strings"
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

// challengeCard is a home page row: the challenge's Benchmark board for the default prompt
// (the current minimal preset), the same board /c/<id> opens on.
type challengeCard struct {
	Tags                                   []challengeTag
	ID, Title, Difficulty, DifficultyClass string
	Solved, Graded, Models                 int
	SolvedPercent                          string // "·" with no graded runs
	Leader, LeaderRate, LeaderTokens       string // the board's top row, "·" when it is empty
}

func (a *app) challengeCards() ([]challengeCard, error) {
	tags, e := loadChallengeTags(context.Background(), a.db, "")
	if e != nil {
		return nil, e
	}
	rows, e := a.db.Query("SELECT id,title,difficulty FROM challenges ORDER BY created_at,id")
	if e != nil {
		return nil, e
	}
	var cards []challengeCard
	for rows.Next() {
		var x challengeCard
		if e = rows.Scan(&x.ID, &x.Title, &x.Difficulty); e != nil {
			rows.Close()
			return nil, e
		}
		cards = append(cards, x)
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return nil, e
	}
	prompt := currentPresetSHA("minimal")
	for i := range cards {
		x := &cards[i]
		x.DifficultyClass = strings.ToLower(x.Difficulty)
		x.Tags = tags[x.ID]
		if x.DifficultyClass != "easy" && x.DifficultyClass != "medium" && x.DifficultyClass != "hard" {
			x.DifficultyClass = "other"
		}
		board, e := a.benchBoard("r.challenge_id=? AND r.preset_id='minimal' AND r.preset_sha256=?", []any{x.ID, prompt}, map[string]int{})
		if e != nil {
			return nil, e
		}
		for _, row := range board {
			x.Solved += row.Solved
			x.Graded += row.Runs
		}
		x.Models = len(board)
		x.SolvedPercent, x.Leader, x.LeaderRate, x.LeaderTokens = "·", "·", "", "·"
		if x.Graded > 0 {
			x.SolvedPercent = fmt.Sprintf("%.1f%%", 100*float64(x.Solved)/float64(x.Graded))
			x.Leader, x.LeaderRate, x.LeaderTokens = board[0].Model, board[0].Rate, board[0].MedianTokens
		}
	}
	return cards, nil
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
	// The site is benchmark-only. Links from the Freestyle boards (?track=, ?board=, ?sort=,
	// ?size=, ?model=) redirect to the Benchmark board, keeping its own parameters.
	query := r.URL.Query()
	old := false
	for _, key := range []string{"track", "board", "sort", "size", "model"} {
		if query.Has(key) {
			old = true
			query.Del(key)
		}
	}
	if old {
		u := "/c/" + id
		if len(query) > 0 {
			u += "?" + query.Encode()
		}
		http.Redirect(w, r, u, http.StatusMovedPermanently)
		return
	}
	data := map[string]any{"Tags": tags[id], "ID": id, "Title": title, "Description": description, "Difficulty": difficulty, "DifficultyClass": difficultyClass, "Harness": harness, "ShowHarness": showHarness, "IncludedTests": publicTests.Int64, "ContextWindow": contextWindowLabel(contextWindow), "Frame": true}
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
