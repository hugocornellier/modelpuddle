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
		{"failed", n(0), n(0), sql.NullInt64{}, sql.NullInt64{}, "Tests could not run", ""},
		{"rejected", sql.NullInt64{}, sql.NullInt64{}, sql.NullInt64{}, sql.NullInt64{}, "Tests could not run", ""},
	} {
		got, detail := displayResult(tc.status, tc.pp, tc.pt, tc.hp, tc.ht)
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
