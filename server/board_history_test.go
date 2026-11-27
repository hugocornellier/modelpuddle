package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The board keeps one row per model: its best passing run, whoever ran it. A run with another
// preset (here otherBoard) is not a board run.
func TestBoardShowsOnlyBestRowPerModel(t *testing.T) {
	c, db, best := deleteFixture(t)
	if _, err := db.Exec("UPDATE runs SET mode='blind',tokens_in=8000,tokens_out=1000,tokens_total=9000,submitted_at=100,completed_at=100 WHERE id=?", best); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('bob','bob','bob@private.test','Bob',1)"); err != nil {
		t.Fatal(err)
	}
	insert := func(letter, user, status, mode, model string, total, submitted int64) string {
		t.Helper()
		id := strings.Repeat(letter, 24)
		if _, err := db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,mode,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at,completed_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", id, "abc-001", user, status, mode, total-100, 100, total, 2, model, "Q4", "digest", "v1", submitted, submitted); err != nil {
			t.Fatal(err)
		}
		return id
	}
	worse := insert("b", "user", "passed", "blind", "model", 9636, 200)
	third := insert("c", "user", "passed", "blind", "model", 10000, 300)
	failed := insert("d", "user", "failed", "blind", "model", 11000, 400)
	otherBoard := insert("e", "user", "passed", "informed", "model", 8000, 500)
	otherModel := insert("f", "user", "passed", "blind", "another-model", 8100, 600)
	bob := insert("g", "bob", "passed", "blind", "model", 8500, 250)
	asBoardRuns(t, db)
	if _, err := db.Exec("UPDATE runs SET preset_id='guided' WHERE id=?", otherBoard); err != nil {
		t.Fatal(err)
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	get := func(path string) string {
		t.Helper()
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("GET %s: %d %s", path, res.StatusCode, body)
		}
		return string(body)
	}
	board := get("/c/abc-001?sort=tokens&model=model")
	if strings.Count(board, `<tr><td>`) != 1 || !strings.Contains(board, "/r/"+bob) {
		t.Fatal("expected one ranked row for the model: Bob's best run")
	}
	// The record history below the board links the runs that set each record; the board
	// itself shows only the ranked row.
	table := withoutRecords(board)
	for _, id := range []string{best, worse, third, failed, otherBoard, otherModel} {
		if strings.Contains(table, "/r/"+id) {
			t.Fatalf("unranked run %s appears on board", id)
		}
	}
	if strings.Contains(board, "more run") || strings.Contains(board, "run-history-row") || strings.Contains(board, "<details>") {
		t.Fatal("board still includes collapsed run history")
	}
	if !strings.Contains(board, `<div class="table-scroll" role="region" aria-label="Leaderboard" tabindex="0"><table>`) || !strings.Contains(board, "Record history") {
		t.Fatal("scroll wrapper or record history missing")
	}
	allModels := get("/c/abc-001?sort=tokens")
	if strings.Count(allModels, `<tr><td>`) != 2 || !strings.Contains(allModels, "/r/"+otherModel) || !strings.Contains(allModels, "/r/"+bob) || strings.Index(allModels, "/r/"+otherModel) > strings.Index(allModels, "/r/"+bob) {
		t.Fatal("All models did not choose each model's best run")
	}
}

// withoutRecords cuts a challenge page at its record history, which links the runs that set
// each record, so a check sees only the board.
func withoutRecords(page string) string {
	if i := strings.Index(page, `class="record-history"`); i >= 0 {
		return page[:i]
	}
	return page
}
