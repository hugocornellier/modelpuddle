package main

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlayerResultWording(t *testing.T) {
	n := func(v int64) sql.NullInt64 { return sql.NullInt64{Int64: v, Valid: true} }
	for _, tc := range []struct {
		status         string
		pp, pt, hp, ht sql.NullInt64
		want, detail   string
	}{
		{"passed", n(3), n(3), n(6), n(6), "All tests passed", ""},
		{"failed", n(3), n(3), n(5), n(6), "5 of 6 tests passed", "Passed the included tests, but not the full suite."},
		{"failed", n(2), n(3), n(4), n(6), "4 of 6 tests passed", ""},
		{"failed", n(0), n(0), sql.NullInt64{}, sql.NullInt64{}, "Tests could not run", couldNotRunDetail},
		{"rejected", sql.NullInt64{}, sql.NullInt64{}, sql.NullInt64{}, sql.NullInt64{}, "Tests could not run", ""},
	} {
		got, detail := displayResult(tc.status, "", tc.pp, tc.pt, tc.hp, tc.ht, 0)
		if got != tc.want || detail != tc.detail {
			t.Fatalf("%s: %q %q", tc.status, got, detail)
		}
	}
}

func TestPlayerPagesAvoidInternalTestNames(t *testing.T) {
	c, db, id := deleteFixture(t)
	c.baseURL = "http://example.test"
	if _, err := db.Exec("UPDATE runs SET mode='blind',status='failed',public_passed=3,public_total=3,hidden_passed=5,hidden_total=6 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.dataDir, "runs", id, "final.patch"), []byte(fixPatch), 0600); err != nil {
		t.Fatal(err)
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	for _, path := range []string{"/", "/c/abc-001", "/r/" + id, "/privacy"} {
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("%s: %d", path, res.StatusCode)
		}
		lower := strings.ToLower(pageWithoutStyle(string(body)))
		for _, internal := range []string{"featured", "public", "hidden"} {
			if path == "/privacy" && internal == "public" {
				continue
			}
			if strings.Contains(lower, internal) {
				t.Fatalf("%s exposes %q", path, internal)
			}
		}
		if path == "/r/"+id && (!strings.Contains(string(body), "FAILED · 5 of 6 tests passed") || !strings.Contains(string(body), "Passed the included tests, but not the full suite.")) {
			t.Fatal("run verdict wording")
		}
		if path == "/c/abc-001" && (!strings.Contains(string(body), "Tests</dt>") || !strings.Contains(string(body), "3 included; the full suite runs when you submit")) {
			t.Fatal("challenge tests fact")
		}
	}
}

func TestPublishWithoutModelHint(t *testing.T) {
	source := fixtureChallenge(t)
	path := filepath.Join(source, "challenge.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte(strings.ReplaceAll(string(raw), "featured_model: qwen3:4b-instruct\n", ""))
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	c := config{dataDir: t.TempDir()}
	db, err := openDB(c.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = publishChallenge(context.Background(), c, db, source, func(context.Context, string, string, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	var stored string
	if err = db.QueryRow("SELECT featured_model FROM challenges WHERE id='abc-001'").Scan(&stored); err != nil || stored != "" {
		t.Fatalf("legacy column: %v %q", err, stored)
	}
}

func TestAllModelsChoosesBestAcrossModels(t *testing.T) {
	c, db, first := deleteFixture(t)
	if _, err := db.Exec("UPDATE runs SET mode='blind',tokens_total=100,tokens_in=80,tokens_out=20,submitted_at=100,completed_at=100 WHERE id=?", first); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('bob','bob-sub','bob@invalid','Bob',1)"); err != nil {
		t.Fatal(err)
	}
	add := func(id, user, model string, tokens, stamp int64) {
		t.Helper()
		if _, err := db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,mode,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at,completed_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", id, "abc-001", user, "passed", "blind", tokens-20, 20, tokens, 1, model, "Q4", "digest", "v1", stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	best := strings.Repeat("b", 24)
	bob := strings.Repeat("c", 24)
	add(best, "user", "other-model", 80, 200)
	add(bob, "bob", "other-model", 90, 300)
	asBoardRuns(t, db)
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
			t.Fatalf("%s: %d %s", path, res.StatusCode, body)
		}
		return string(body)
	}
	all := get("/c/abc-001?sort=tokens")
	// One row per model: other-model's best run (user, 80) and model's only run (user, 100).
	if strings.Count(all, `<tr><td>`) != 2 || !strings.Contains(all, `href="/r/`+best+`">View</a>`) || !strings.Contains(all, `href="/r/`+first+`">View</a>`) || strings.Contains(all, `href="/r/`+bob+`">View</a>`) || strings.Contains(all, "more run") ||
		strings.Index(all, `href="/r/`+best+`">View</a>`) > strings.Index(all, `href="/r/`+first+`">View</a>`) {
		t.Fatal("All models ranking or row count wrong")
	}
	if strings.Contains(all, `>All models</a>`) || strings.Contains(all, `aria-label="Models"`) {
		t.Fatal("the board has no model filter chips")
	}
	// An old ?model= link loads the whole board, and the tabs drop the old params.
	filtered := get("/c/abc-001?sort=tokens&model=model")
	if !strings.Contains(filtered, `href="/r/`+first+`">View</a>`) || !strings.Contains(filtered, `href="/r/`+best+`">View</a>`) {
		t.Fatal("an old model link must show every model")
	}
	other := get("/c/abc-001?board=blind&sort=tokens&model=other-model")
	if !strings.Contains(other, `href="/c/abc-001?sort=time"`) || strings.Contains(other, "model=other-model") || strings.Contains(other, "board=") {
		t.Fatal("sort links must drop the old model and board params")
	}
	records, err := a.recordHistorySorted("abc-001", "tokens")
	if err != nil || len(records) != 2 || records[0].Tokens != "100" || records[1].Tokens != "80" {
		t.Fatalf("All models record history: %v %+v", err, records)
	}
}

func TestRunPageResultStates(t *testing.T) {
	c, db, id := deleteFixture(t)
	c.baseURL = "http://example.test"
	if err := os.WriteFile(filepath.Join(c.dataDir, "runs", id, "final.patch"), []byte(fixPatch), 0600); err != nil {
		t.Fatal(err)
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	get := func(cookie *http.Cookie) string {
		t.Helper()
		req := httptest.NewRequest("GET", "/r/"+id, nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("run page %d", w.Code)
		}
		return w.Body.String()
	}
	if _, err := db.Exec("UPDATE runs SET status='passed',public_passed=3,public_total=3,hidden_passed=6,hidden_total=6 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if body := get(nil); !strings.Contains(body, "PASSED · All tests passed") {
		t.Fatal("passed result missing")
	}
	if _, err := db.Exec("UPDATE runs SET status='failed',public_passed=3,public_total=3,hidden_passed=5,hidden_total=6 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if body := get(nil); !strings.Contains(body, "FAILED · 5 of 6 tests passed") || !strings.Contains(body, "Passed the included tests, but not the full suite.") {
		t.Fatal("failed result missing")
	}
	if _, err := db.Exec("UPDATE runs SET status='rejected',public_passed=NULL,public_total=NULL,hidden_passed=NULL,hidden_total=NULL WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	session := httptest.NewRecorder()
	if err := a.newSession(session, "user"); err != nil {
		t.Fatal(err)
	}
	if body := get(session.Result().Cookies()[0]); !strings.Contains(body, "REJECTED · Tests could not run") {
		t.Fatal("rejected result missing")
	}
}
