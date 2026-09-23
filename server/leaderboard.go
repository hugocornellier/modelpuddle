package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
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

type challengeCard struct {
	ID, Title         string
	Passed, Submitted int
	Best              string
}

func (a *app) challengeCards() ([]challengeCard, error) {
	rows, e := a.db.Query(`SELECT c.id,c.title,(SELECT count(*) FROM runs r WHERE r.challenge_id=c.id AND r.status='passed'),(SELECT count(*) FROM runs r WHERE r.challenge_id=c.id),(SELECT min(tokens_total) FROM runs r WHERE r.challenge_id=c.id AND r.status='passed' AND r.mode='blind') FROM challenges c ORDER BY c.created_at,c.id`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var cards []challengeCard
	for rows.Next() {
		var x challengeCard
		var best sql.NullInt64
		if e = rows.Scan(&x.ID, &x.Title, &x.Passed, &x.Submitted, &best); e != nil {
			return nil, e
		}
		if best.Valid {
			x.Best = formatCount(best.Int64) + " tokens"
		} else {
			x.Best = "no blind solves yet"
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
	First                                      bool
	History                                    []historyRun
	MoreLabel                                  string
}

type historyRun struct {
	ID, Date, Status, InText, OutText, TotalText, TurnUnit string
	Turns                                                  int64
	Failed                                                 bool
}

func (a *app) challengePage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var title, description, featured string
	e := a.db.QueryRow("SELECT title,description,featured_model FROM challenges WHERE id=?", id).Scan(&title, &description, &featured)
	if e == sql.ErrNoRows {
		http.NotFound(w, r)
		return
	}
	if e != nil {
		fail(w, 500, "challenge unavailable")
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
	rows, e := a.db.Query(`WITH ranked AS (SELECT r.id,r.user_id,u.name,r.model_name,r.model_quant,r.tokens_in,r.tokens_out,r.tokens_total,r.human_turns,r.submitted_at,ROW_NUMBER() OVER (PARTITION BY r.user_id ORDER BY r.tokens_total,r.human_turns,r.submitted_at,r.id) AS user_rank FROM runs r JOIN users u ON u.id=r.user_id WHERE r.challenge_id=? AND r.mode=? AND r.status='passed' AND r.model_name=?) SELECT id,user_id,name,model_name,model_quant,tokens_in,tokens_out,tokens_total,human_turns,submitted_at FROM ranked WHERE user_rank=1 ORDER BY tokens_total,human_turns,submitted_at,id`, id, mode, model)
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
		if e = rows.Scan(&x.ID, &uid, &x.Player, &x.Model, &x.Quant, &x.In, &x.Out, &x.Total, &x.Turns, &ts); e != nil {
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
	historyRows, e := a.db.Query("SELECT id,user_id,status,tokens_in,tokens_out,tokens_total,human_turns,submitted_at FROM runs WHERE challenge_id=? AND mode=? AND model_name=? AND status IN ('passed','failed') ORDER BY submitted_at DESC,id DESC", id, mode, model)
	if e != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	defer historyRows.Close()
	for historyRows.Next() {
		var runID, uid, status string
		var in, out, total, turns, submitted int64
		if e = historyRows.Scan(&runID, &uid, &status, &in, &out, &total, &turns, &submitted); e != nil {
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
		board[i].History = append(board[i].History, historyRun{ID: runID, Date: time.Unix(0, submitted).UTC().Format("2006-01-02"), Status: status, InText: formatCount(in), OutText: formatCount(out), TotalText: formatCount(total), Turns: turns, TurnUnit: turnUnit, Failed: status == "failed"})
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
	}
	tabs := []tab{{featured, "/c/" + id + "?board=" + mode + "&model=" + url.QueryEscape(featured), model == featured}}
	for models.Next() {
		var name string
		if models.Scan(&name) != nil {
			continue
		}
		if name != featured {
			tabs = append(tabs, tab{name, "/c/" + id + "?board=" + mode + "&model=" + url.QueryEscape(name), model == name})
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
	boardTabs := []tab{{"Blind", "/c/" + id + "?board=blind&model=" + url.QueryEscape(model), mode == "blind"}, {"Informed", "/c/" + id + "?board=informed&model=" + url.QueryEscape(model), mode == "informed"}}
	render(w, title, `<h1>{{.Title}}</h1><p>{{.Description}}</p><p>{{.Acceptance}}</p><nav class="tabs">{{range .BoardTabs}}<a href="{{.URL}}" {{if .Selected}}aria-current="page"{{end}}>{{.Name}}</a>{{end}}</nav><p>{{.Explanation}}</p><nav class="tabs">{{range .Tabs}}<a href="{{.URL}}" {{if .Selected}}aria-current="page"{{end}}>{{.Name}}</a>{{end}}</nav><h2>Leaderboard</h2><div class="table-scroll" role="region" aria-label="Leaderboard" tabindex="0"><table><thead><tr><th>Rank</th><th>Player</th><th>Tokens (in/out)</th><th>Turns</th><th>Model + quant</th><th>Date</th><th>Run</th></tr></thead><tbody>{{range .Board}}<tr><td>{{.Rank}}</td><td>{{.Player}}{{if .First}} <a class="badge" href="/r/{{.FirstRunID}}">First Solve</a>{{end}}</td><td>{{.TotalText}} ({{.InText}}/{{.OutText}})</td><td>{{.Turns}}</td><td>{{.Model}} {{.Quant}}</td><td>{{.Date}}</td><td><a href="/r/{{.ID}}">View</a></td></tr>{{if .History}}<tr class="run-history-row"><td colspan="7" class="run-history"><details><summary>{{.MoreLabel}}</summary><ul>{{range .History}}<li>{{.TotalText}} ({{.InText}}/{{.OutText}}) tokens · {{.Turns}} {{.TurnUnit}} · {{.Date}} · {{if .Failed}}<strong>failed</strong>{{else}}{{.Status}}{{end}} · <a href="/r/{{.ID}}">View</a></li>{{end}}</ul></details></td></tr>{{end}}{{else}}<tr><td colspan="7">No passing runs for this model yet.</td></tr>{{end}}</tbody></table></div>`, map[string]any{"Title": title, "Description": description, "Acceptance": acceptance, "BoardTabs": boardTabs, "Explanation": explanation, "Tabs": tabs, "Board": board})
}

type traceBlock struct{ Kind, Text, Detail string }

func traceBlocks(b []byte) []traceBlock {
	var blocks []traceBlock
	for _, line := range bytes.Split(b, []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var v map[string]json.RawMessage
		if json.Unmarshal(line, &v) != nil {
			continue
		}
		event := field(v, "event")
		switch event {
		case "user.msg":
			blocks = append(blocks, traceBlock{"You", field(v, "text"), ""})
		case "llm.response":
			text := field(v, "text")
			thinking := field(v, "thinking")
			if text != "" || thinking != "" {
				blocks = append(blocks, traceBlock{"Model", text, thinking})
			}
		case "tool.call":
			name := field(v, "name")
			var args any
			json.Unmarshal(v["arguments"], &args)
			pretty, _ := json.MarshalIndent(args, "", "  ")
			blocks = append(blocks, traceBlock{"Tool: " + name, "", "Arguments:\n" + string(pretty)})
		case "tool.result":
			if len(blocks) > 0 && blocks[len(blocks)-1].Kind == "Tool: "+field(v, "name") {
				blocks[len(blocks)-1].Detail += "\nResult:\n" + field(v, "output")
			} else {
				blocks = append(blocks, traceBlock{"Tool result: " + field(v, "name"), "", field(v, "output")})
			}
		case "test.run":
			blocks = append(blocks, traceBlock{"Tests", field(v, "summary"), ""})
		}
	}
	return blocks
}
func (a *app) runPage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var name, challengeID, model, quant, status, mode string
	var in, out, total, turns int64
	var owner string
	var pp, pt, hp, ht sql.NullInt64
	e := a.db.QueryRow("SELECT u.name,r.user_id,r.challenge_id,r.model_name,r.model_quant,r.status,r.mode,r.tokens_in,r.tokens_out,r.tokens_total,r.human_turns,r.public_passed,r.public_total,r.hidden_passed,r.hidden_total FROM runs r JOIN users u ON u.id=r.user_id WHERE r.id=?", id).Scan(&name, &owner, &challengeID, &model, &quant, &status, &mode, &in, &out, &total, &turns, &pp, &pt, &hp, &ht)
	if e == sql.ErrNoRows {
		http.NotFound(w, r)
		return
	}
	if e != nil {
		fail(w, 500, "run unavailable")
		return
	}
	if status != "passed" {
		viewer, ok := a.session(r)
		if !ok || viewer.ID != owner {
			http.NotFound(w, r)
			return
		}
	}
	var firstRun string
	a.db.QueryRow("SELECT id FROM runs WHERE challenge_id=? AND mode=? AND status='passed' ORDER BY completed_at,submitted_at,id LIMIT 1", challengeID, mode).Scan(&firstRun)
	trace, e := os.ReadFile(filepath.Join(a.c.dataDir, "runs", id, "trace.jsonl"))
	if e != nil {
		fail(w, 500, "run unavailable")
		return
	}
	patch, e := os.ReadFile(filepath.Join(a.c.dataDir, "runs", id, "final.patch"))
	if e != nil {
		fail(w, 500, "run unavailable")
		return
	}
	result := status
	if pt.Valid {
		result = fmt.Sprintf("%s · public %d/%d · hidden %d/%d", status, pp.Int64, pt.Int64, hp.Int64, ht.Int64)
	}
	modeTitle := "Blind"
	if mode == "informed" {
		modeTitle = "Informed"
	}
	turnUnit := "turns"
	if turns == 1 {
		turnUnit = "turn"
	}
	render(w, "Run "+id, `<h1>Run by {{.Player}} {{if .First}}<span class="badge">First Solve</span>{{end}}</h1><p><a href="/c/{{.Challenge}}?board={{.Mode}}">{{.Challenge}}</a> · {{.Model}} {{.Quant}} · {{.Result}}</p><p>Mode: {{.ModeTitle}}</p><p>{{.Total}} tokens ({{.In}} in / {{.Out}} out), {{.Turns}} {{.TurnUnit}} · self-reported</p><h2>Conversation</h2>{{range .Blocks}}<section><h3>{{.Kind}}</h3>{{if .Text}}<pre>{{.Text}}</pre>{{end}}{{if .Detail}}<details><summary>Details</summary><pre>{{.Detail}}</pre></details>{{end}}</section>{{end}}<h2>Final patch</h2><pre class="diff">{{.Patch}}</pre>`, map[string]any{"Player": name, "Challenge": challengeID, "Model": model, "Quant": quant, "Mode": mode, "ModeTitle": modeTitle, "Result": result, "Total": formatCount(total), "In": formatCount(in), "Out": formatCount(out), "Turns": turns, "TurnUnit": turnUnit, "First": id == firstRun, "Blocks": traceBlocks(trace), "Patch": string(patch)})
}
