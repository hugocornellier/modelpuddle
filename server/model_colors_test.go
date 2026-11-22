package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Model dots: one colour per model on a challenge, in order of first submission, the same on
// every board, sort and model tag; no First Solve badge anywhere.
func TestModelColorsPerChallenge(t *testing.T) {
	c, db, id := deleteFixture(t)
	if _, e := db.Exec("UPDATE runs SET mode='blind',completed_at=submitted_at WHERE id=?", id); e != nil {
		t.Fatal(e)
	}
	if _, e := db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('other','sub2','other@example.test','Other',1)"); e != nil {
		t.Fatal(e)
	}
	// A failed run of a newer model submitted before the second model's passing run: colours
	// follow first submission of any run, so "late-model" is c1 and "third-model" c2.
	for _, row := range []struct {
		id, user, status, mode, model string
		at                            int64
	}{
		{strings.Repeat("b", 24), "other", "failed", "blind", "late-model", 1700000001000000000},
		{strings.Repeat("c", 24), "other", "passed", "informed", "third-model", 1700000002000000000},
		{strings.Repeat("d", 24), "other", "passed", "blind", "late-model", 1700000003000000000},
	} {
		if _, e := db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,mode,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at,completed_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", row.id, "abc-001", row.user, row.status, row.mode, 50, 50, 100, 1, row.model, "Q4", "digest", "v1", row.at, row.at); e != nil {
			t.Fatal(e)
		}
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	colors, e := a.modelColors("abc-001")
	if e != nil {
		t.Fatal(e)
	}
	if len(colors) != 3 || colors["model"] != 0 || colors["late-model"] != 1 || colors["third-model"] != 2 {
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
	blind := get("/c/abc-001?sort=tokens")
	rowModel := `<td class="model-name"><span class="model-dot c0" aria-hidden="true"></span><span>model</span></td>`
	rowLate := `<td class="model-name"><span class="model-dot c1" aria-hidden="true"></span><span>late-model</span></td>`
	if !strings.Contains(blind, rowModel) || !strings.Contains(blind, rowLate) || strings.Contains(blind, "model-dot c2") {
		t.Fatalf("blind board dots wrong: %s", blind)
	}
	if !strings.Contains(blind, `<span class="model-dot c1" aria-hidden="true"></span>late-model</a>`) || strings.Contains(blind, `aria-hidden="true"></span>All models</a>`) {
		t.Fatal("model tags should carry the dot, All models should not")
	}
	if strings.Index(blind, "<th>Model</th>") > strings.Index(blind, "<th>Player</th>") || !strings.Contains(blind, "<th>Rank</th><th>Model</th>") || !strings.Contains(blind, "<th>Tokens used</th><th>Quant</th><th>Size</th><th>Prompts</th>") || !strings.Contains(blind, `<td class="quant mono">Q4</td><td class="mono">`) {
		t.Fatal("model column must come before the player column")
	}
	informed := get("/c/abc-001?board=informed&sort=tokens")
	if !strings.Contains(informed, `<span class="model-dot c2" aria-hidden="true"></span><span>third-model</span>`) || strings.Contains(informed, "model-dot c0") {
		t.Fatalf("informed board must reuse the per-challenge colours: %s", informed)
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
