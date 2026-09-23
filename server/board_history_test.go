package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBoardRunHistory(t *testing.T) {
	c, db, best := deleteFixture(t)
	if _, e := db.Exec("UPDATE runs SET mode='blind',tokens_in=8000,tokens_out=1000,tokens_total=9000,submitted_at=100,completed_at=100 WHERE id=?", best); e != nil {
		t.Fatal(e)
	}
	for _, user := range []struct{ id, name string }{{"bob", "Bob"}, {"carol", "Carol"}} {
		if _, e := db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES(?,?,?,?,1)", user.id, user.id, user.id+"@private.test", user.name); e != nil {
			t.Fatal(e)
		}
	}
	insert := func(letter, user, status, mode, model string, in, out, submitted int64) string {
		t.Helper()
		id := strings.Repeat(letter, 24)
		if _, e := db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,mode,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at,completed_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", id, "abc-001", user, status, mode, in, out, in+out, 2, model, "Q4", "digest", "v1", submitted, submitted); e != nil {
			t.Fatal(e)
		}
		return id
	}
	worse := insert("b", "user", "passed", "blind", "model", 8433, 1203, 200)
	failed := insert("c", "user", "failed", "blind", "model", 8000, 1120, 300)
	if _, e := db.Exec("UPDATE runs SET human_turns=1 WHERE id=?", failed); e != nil {
		t.Fatal(e)
	}
	rejected := insert("d", "user", "rejected", "blind", "model", 1, 1, 400)
	otherBoard := insert("e", "user", "passed", "informed", "model", 8100, 1000, 500)
	otherModel := insert("f", "user", "passed", "blind", "another-model", 8100, 1000, 600)
	queued := insert("i", "user", "queued", "blind", "model", 1, 1, 700)
	grading := insert("j", "user", "grading", "blind", "model", 1, 1, 800)
	oneRun := insert("g", "bob", "passed", "blind", "model", 7500, 1000, 250)
	failedOnly := insert("h", "carol", "failed", "blind", "model", 7000, 1000, 350)
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	get := func(path string) string {
		t.Helper()
		res, e := http.Get(srv.URL + path)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("GET %s: %d %s", path, res.StatusCode, body)
		}
		return string(body)
	}
	board := get("/c/abc-001")
	if !strings.Contains(board, `<div class="table-scroll" role="region" aria-label="Leaderboard" tabindex="0"><table>`) || !strings.Contains(board, "</table></div>") {
		t.Fatal("board table is not inside its scroll container")
	}
	if strings.Count(board, "<td>Player Name") != 1 || strings.Count(board, "<td>Bob") != 1 || strings.Contains(board, "Carol") || strings.Count(board, "<details>") != 1 {
		t.Fatal("ranking, failed-only player, or one-run player changed")
	}
	if !strings.Contains(board, "2 more runs") || !strings.Contains(board, `<span class="history-metric">9,636 (8,433/1,203) tokens</span>`) || !strings.Contains(board, `<span class="history-metric">9,120 (8,000/1,120) tokens</span>`) || !strings.Contains(board, `<span class="history-metric">2 turns</span>`) || !strings.Contains(board, `<span class="history-metric">1 turn</span>`) || strings.Contains(board, "1 turns") || !strings.Contains(board, "<strong>failed</strong>") {
		t.Fatal("history summary, grouped tokens, or failed status missing")
	}
	if strings.Index(board, "/r/"+failed) > strings.Index(board, "/r/"+worse) || strings.Contains(board, "<a href=\"/r/"+best+"\">View</a></li>") {
		t.Fatal("history order wrong or ranked run repeated")
	}
	alice := strings.Index(board, "<td>Player Name")
	if alice < 0 || !strings.Contains(board[alice:], "</tr><tr class=\"run-history-row\"><td colspan=\"7\"") {
		t.Fatal("history is not directly under the ranked row in a full-width cell")
	}
	for _, id := range []string{rejected, otherBoard, otherModel, queued, grading, failedOnly} {
		if strings.Contains(board, "/r/"+id) {
			t.Fatalf("unrelated or excluded run %s shown in Blind history", id)
		}
	}
	if !strings.Contains(board, "<a href=\"/r/"+oneRun+"\">View</a>") || !strings.Contains(board, "<a href=\"/r/"+best+"\">View</a>") {
		t.Fatal("ranked runs missing")
	}
	informed := get("/c/abc-001?board=informed")
	if !strings.Contains(informed, "<a href=\"/r/"+otherBoard+"\">View</a>") || strings.Contains(informed, "<details>") || strings.Contains(informed, "/r/"+failed) {
		t.Fatal("other board history leaked Blind runs")
	}
	modelBoard := get("/c/abc-001?board=blind&model=another-model")
	if !strings.Contains(modelBoard, "<a href=\"/r/"+otherModel+"\">View</a>") || strings.Contains(modelBoard, "<details>") || strings.Contains(modelBoard, "/r/"+worse) {
		t.Fatal("other model history leaked runs")
	}
	if e := setRunMode(db, failed, "informed", true, &bytes.Buffer{}); e != nil {
		t.Fatal(e)
	}
	board = get("/c/abc-001")
	if !strings.Contains(board, "1 more run</summary>") || strings.Contains(board, "/r/"+failed) || !strings.Contains(board, "/r/"+worse) {
		t.Fatal("relabel did not remove failed run from Blind history")
	}
	informed = get("/c/abc-001?board=informed")
	if !strings.Contains(informed, "1 more run</summary>") || !strings.Contains(informed, "/r/"+failed) || !strings.Contains(informed, "<strong>failed</strong>") {
		t.Fatal("relabel did not add failed run to Informed history")
	}
}
