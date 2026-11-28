package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Model badges: one colour per model within its family (these three share the "model"
// monogram), given in order of first submission from each one's colourStart (9, 6 and 3, all
// free), the same on every board, sort and model tag; no First Solve badge anywhere.
func TestModelColorsPerChallenge(t *testing.T) {
	c, db, id := deleteFixture(t)
	if _, e := db.Exec("UPDATE runs SET mode='blind',completed_at=submitted_at WHERE id=?", id); e != nil {
		t.Fatal(e)
	}
	if _, e := db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('other','sub2','other@example.test','Other',1)"); e != nil {
		t.Fatal(e)
	}
	// A failed run of a newer model submitted before the second model's passing run: colours
	// follow first submission of any run, so "model-late" is coloured before "model-third".
	for _, row := range []struct {
		id, user, status, mode, model string
		at                            int64
	}{
		{strings.Repeat("b", 24), "other", "failed", "blind", "model-late", 1700000001000000000},
		{strings.Repeat("c", 24), "other", "passed", "informed", "model-third", 1700000002000000000},
		{strings.Repeat("d", 24), "other", "passed", "blind", "model-late", 1700000003000000000},
	} {
		if _, e := db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,mode,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at,completed_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", row.id, "abc-001", row.user, row.status, row.mode, 50, 50, 100, 1, row.model, "Q4", "digest", "v1", row.at, row.at); e != nil {
			t.Fatal(e)
		}
	}
	asBoardRuns(t, db)
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	colors, e := a.modelBadges()
	if e != nil {
		t.Fatal(e)
	}
	if len(colors) != 3 || colors.of("model").Colour != 9 || colors.of("model-late").Colour != 6 || colors.of("model-third").Colour != 3 {
		t.Fatalf("colours: %v", colors)
	}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	get := func(path string) string {
		res, e := http.Get(srv.URL + path)
		if e != nil {
			t.Fatal(e)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("GET %s: %d", path, res.StatusCode)
		}
		return string(body)
	}
	board := get("/c/abc-001?sort=tokens")
	rowModel := `<td class="model-name"><span class="model-line"><span class="model-badge c9 monogram" title="model (maker not listed)" aria-hidden="true">M</span><a class="model-link" href="/model/model"><span>model</span></a></span></td>`
	rowLate := `<td class="model-name"><span class="model-line"><span class="model-badge c6 monogram" title="model (maker not listed)" aria-hidden="true">M</span><a class="model-link" href="/model/model-late"><span>model-late</span></a></span></td>`
	rowThird := `<td class="model-name"><span class="model-line"><span class="model-badge c3 monogram" title="model (maker not listed)" aria-hidden="true">M</span><a class="model-link" href="/model/model-third"><span>model-third</span></a></span></td>`
	if !strings.Contains(board, rowModel) || !strings.Contains(board, rowLate) || !strings.Contains(board, rowThird) {
		t.Fatalf("board dots wrong: %s", board)
	}
	if !strings.Contains(board, `<span class="model-badge c6 monogram" title="model (maker not listed)" aria-hidden="true">M</span>model-late</a>`) || strings.Contains(board, `</span>All models</a>`) {
		t.Fatal("model tags should carry the dot, All models should not")
	}
	if strings.Index(board, "<th>Model</th>") > strings.Index(board, "<th>By</th>") || !strings.Contains(board, "<th>Rank</th><th>Model</th>") || !strings.Contains(board, "<th>Tokens used</th><th>Quant</th><th>Size</th><th>By</th>") || !strings.Contains(board, `<td class="quant mono">Q4</td><td class="mono">`) {
		t.Fatal("model column must come before the player column")
	}
	if bench := get("/c/abc-001?preset=minimal&sort=tokens"); !strings.Contains(bench, `<span class="model-badge c3 monogram"`) {
		t.Fatalf("preset board must reuse the per-challenge colours: %s", bench)
	}
	if !strings.Contains(get("/c/abc-001?sort=time"), `<th>Rank</th><th>Model</th><th>Inference</th><th>Quant</th>`) {
		t.Fatal("fastest board column order wrong")
	}
	for _, path := range []string{"/c/abc-001", "/c/abc-001?board=informed", "/u/Other"} {
		if page := get(path); strings.Contains(page, "First Solve") || strings.Contains(page, "First solve") || strings.Contains(page, `class="badge"`) {
			t.Fatalf("%s still shows First Solve", path)
		}
	}
	if strings.Contains(get("/u/Other"), "First Solves") {
		t.Fatal("profile still shows First Solves")
	}
}
