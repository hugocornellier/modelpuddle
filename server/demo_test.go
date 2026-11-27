package main

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDemoMigrationPreservesExistingUsers(t *testing.T) {
	dir := t.TempDir()
	legacy, err := sql.Open("sqlite", filepath.Join(dir, "modelpuddle.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = legacy.Exec("CREATE TABLE schema_migrations(version TEXT PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"001_auth", "002_runs", "003_grader", "004_run_mode"} {
		body, readErr := migrations.ReadFile("migrations/" + version + ".sql")
		if readErr != nil {
			t.Fatal(readErr)
		}
		if _, err = legacy.Exec(string(body)); err != nil {
			t.Fatal(err)
		}
		if _, err = legacy.Exec("INSERT INTO schema_migrations(version) VALUES(?)", version); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = legacy.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('real','google-sub','real@example.test','Real User',1)"); err != nil {
		t.Fatal(err)
	}
	legacy.Close()
	db, err := openDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var demo int
	if err = db.QueryRow("SELECT demo FROM users WHERE id='real'").Scan(&demo); err != nil || demo != 0 {
		t.Fatalf("legacy user demo=%d: %v", demo, err)
	}
	if _, err = db.Exec("UPDATE users SET demo=2 WHERE id='real'"); err == nil {
		t.Fatal("demo check constraint absent")
	}
}

func TestDemoPlayersSubmissionMarkingAndPurge(t *testing.T) {
	c := config{env: "dev", baseURL: "http://example.test", dataDir: t.TempDir()}
	db, err := openDB(c.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = publishChallenge(context.Background(), c, db, fixtureChallenge(t), func(context.Context, string, string, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('real','google-real','real@example.test','RealPlayer',1)"); err != nil {
		t.Fatal(err)
	}
	var created bytes.Buffer
	if err = demoUserCreate(db, "DemoPlayer", &created); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(created.String(), "DemoPlayer") || !strings.Contains(created.String(), "Demo user ID:") {
		t.Fatal("create output missing user")
	}
	for _, name := range []string{"DemoPlayer", "RealPlayer", " ", "Bad\nName"} {
		if err = demoUserCreate(db, name, io.Discard); err == nil {
			t.Fatalf("accepted duplicate or invalid name %q", name)
		}
	}
	var uid, sub, email string
	var demo int
	if err = db.QueryRow("SELECT id,google_sub,email,demo FROM users WHERE name='DemoPlayer'").Scan(&uid, &sub, &email, &demo); err != nil {
		t.Fatal(err)
	}
	if demo != 1 || !strings.HasPrefix(sub, "demo:") || !strings.HasSuffix(email, ".invalid") {
		t.Fatalf("synthetic account wrong: %q %q %d", sub, email, demo)
	}
	importDir := filepath.Join(c.dataDir, "import", "demo-run")
	if err = os.MkdirAll(importDir, 0770); err != nil {
		t.Fatal(err)
	}
	writeImport := func(patch string, total int) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(importDir, "final.patch"), []byte(patch), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(importDir, "trace.jsonl"), makeTrace("abc-001", []byte(patch), total, 1, "qwen3:4b-instruct"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeImport(fixPatch, 80)
	if err = demoSubmit(c, db, "RealPlayer", "blind", importDir, io.Discard); err == nil {
		t.Fatal("real user accepted")
	}
	if err = demoSubmit(c, db, "DemoPlayer", "other", importDir, io.Discard); err == nil {
		t.Fatal("invalid mode accepted")
	}
	if err = demoSubmit(c, db, "DemoPlayer", "blind", filepath.Dir(importDir), io.Discard); err == nil {
		t.Fatal("import root accepted as run directory")
	}
	if err = os.WriteFile(filepath.Join(importDir, "trace.jsonl"), makeTrace("abc-001", []byte(almostPatch), 80, 1, "qwen3:4b-instruct"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = demoSubmit(c, db, "DemoPlayer", "blind", importDir, io.Discard); err == nil || !strings.Contains(err.Error(), "invalid_trace") {
		t.Fatalf("mismatched patch hash accepted: %v", err)
	}
	badPathPatch := "--- a/tests/a.test.js\n+++ b/tests/a.test.js\n@@ -1 +1 @@\n-old\n+new\n"
	writeImport(badPathPatch, 80)
	if err = demoSubmit(c, db, "DemoPlayer", "blind", importDir, io.Discard); err == nil || !strings.Contains(err.Error(), "invalid_patch") {
		t.Fatalf("disallowed patch accepted: %v", err)
	}
	writeImport(fixPatch, 80)
	var out bytes.Buffer
	if err = demoSubmit(c, db, "DemoPlayer", "blind", importDir, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), c.baseURL+"/r/") {
		t.Fatal("permalink missing")
	}
	var first, status, mode string
	if err = db.QueryRow("SELECT id,status,mode FROM runs WHERE user_id=?", uid).Scan(&first, &status, &mode); err != nil || status != "queued" || mode != "blind" {
		t.Fatalf("queued run: %s %s %v", status, mode, err)
	}
	g := &grader{c: c, db: db}
	g.grade = func(_ context.Context, _, _ string, patch []byte) (gradingResult, error) {
		if string(patch) == fixPatch {
			return gradingResult{3, 3, 6, 6}, nil
		}
		return gradingResult{3, 3, 5, 6}, nil
	}
	if done, err := g.processNext(context.Background()); err != nil || !done {
		t.Fatalf("grade first: %v %v", done, err)
	}
	writeImport(almostPatch, 90)
	if err = demoSubmit(c, db, "DemoPlayer", "blind", importDir, io.Discard); err != nil {
		t.Fatal(err)
	}
	if done, err := g.processNext(context.Background()); err != nil || !done {
		t.Fatalf("grade second: %v %v", done, err)
	}
	var second string
	if err = db.QueryRow("SELECT id FROM runs WHERE user_id=? AND status='failed'", uid).Scan(&second); err != nil {
		t.Fatal(err)
	}
	realTrace := makeTrace("abc-001", []byte(fixPatch), 110, 1, "qwen3:4b-instruct")
	realRun, err := storeRun(c, db, "abc-001", "real", "passed", "blind", realTrace, []byte(fixPatch), score{In: 90, Out: 20, Total: 110, Turns: 1, Model: "qwen3:4b-instruct", Quant: "Q4", Harness: "0.1.0-dev"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE runs SET completed_at=? WHERE id=?", time.Now().Add(time.Minute).UnixNano(), realRun); err != nil {
		t.Fatal(err)
	}
	asBoardRuns(t, db)
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	for path, wants := range map[string][]string{
		"/":                      {"<th>Fewest Tokens</th>", `>80<small>`},
		"/c/abc-001?sort=tokens": {"DemoPlayer", "Record history", "2 of 3 benchmark runs solved"},
		"/r/" + first:            {`Run by <a href="/u/DemoPlayer">DemoPlayer</a>`},
		"/r/" + second:           {`Run by <a href="/u/DemoPlayer">DemoPlayer</a>`, "FAILED"},
	} {
		res, getErr := http.Get(srv.URL + path)
		if getErr != nil {
			t.Fatal(getErr)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("%s: %d", path, res.StatusCode)
		}
		for _, want := range wants {
			if !strings.Contains(string(body), want) {
				t.Fatalf("%s lacks %q", path, want)
			}
		}
		if strings.Contains(string(body), "@demo.invalid") || strings.Contains(string(body), `class="tag demo"`) {
			t.Fatal("internal demo details shown")
		}
	}
	res, err := http.Get(srv.URL + "/c/abc-001?sort=tokens")
	if err != nil {
		t.Fatal(err)
	}
	boardBytes, _ := io.ReadAll(res.Body)
	res.Body.Close()
	board := string(boardBytes)
	if strings.Contains(board, `class="tag demo"`) || strings.Contains(board, "<th>Date</th>") || strings.Contains(board, `<td class="mono">2026-`) {
		t.Fatal("board still shows demo labels or date column")
	}
	var list bytes.Buffer
	if err = demoList(db, &list); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(list.String(), "passed 1, failed 1, total 2") {
		t.Fatalf("demo list: %s", list.String())
	}
	if _, err = db.Exec("INSERT INTO sessions(id_hash,user_id,expires_at) VALUES('demo-session',?,?)", uid, now()+60); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO cli_auth_codes(code_hash,user_id,challenge,label,expires_at) VALUES('demo-code',?,'challenge','label',?)", uid, now()+60); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO cli_tokens(token_hash,user_id,label,created_at) VALUES('demo-token',?,'label',?)", uid, now()); err != nil {
		t.Fatal(err)
	}
	var dry bytes.Buffer
	if err = demoPurge(c, db, false, &dry); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dry.String(), first) || !strings.Contains(dry.String(), second) || !strings.Contains(dry.String(), "Dry run") {
		t.Fatal("purge dry run did not list runs")
	}
	var count int
	if err = db.QueryRow("SELECT count(*) FROM runs WHERE user_id=?", uid).Scan(&count); err != nil || count != 2 {
		t.Fatal("dry run changed rows")
	}
	if _, err = os.Stat(filepath.Join(c.dataDir, "runs", first)); err != nil {
		t.Fatal("dry run removed directory")
	}
	if _, err = db.Exec("UPDATE runs SET status='grading' WHERE id=?", second); err != nil {
		t.Fatal(err)
	}
	if err = demoPurge(c, db, true, io.Discard); err == nil {
		t.Fatal("purged grading run")
	}
	if _, err = db.Exec("UPDATE runs SET status='failed' WHERE id=?", second); err != nil {
		t.Fatal(err)
	}
	secondDir := filepath.Join(c.dataDir, "runs", second)
	movedDir := secondDir + "-held"
	if err = os.Rename(secondDir, movedDir); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(movedDir, secondDir); err != nil {
		t.Fatal(err)
	}
	if err = demoPurge(c, db, true, io.Discard); err == nil {
		t.Fatal("purged through symlinked run directory")
	}
	if err = db.QueryRow("SELECT count(*) FROM runs WHERE user_id=?", uid).Scan(&count); err != nil || count != 2 {
		t.Fatal("symlink refusal changed rows")
	}
	if err = os.Remove(secondDir); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(movedDir, secondDir); err != nil {
		t.Fatal(err)
	}
	if err = demoPurge(c, db, true, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"users", "runs", "sessions", "cli_auth_codes", "cli_tokens"} {
		query := map[string]string{"users": "SELECT count(*) FROM users WHERE id=?", "runs": "SELECT count(*) FROM runs WHERE user_id=?", "sessions": "SELECT count(*) FROM sessions WHERE user_id=?", "cli_auth_codes": "SELECT count(*) FROM cli_auth_codes WHERE user_id=?", "cli_tokens": "SELECT count(*) FROM cli_tokens WHERE user_id=?"}[table]
		if err = db.QueryRow(query, uid).Scan(&count); err != nil || count != 0 {
			t.Fatalf("%s remained: %d %v", table, count, err)
		}
	}
	for _, id := range []string{first, second} {
		if _, err = os.Stat(filepath.Join(c.dataDir, "runs", id)); !os.IsNotExist(err) {
			t.Fatalf("demo run directory remained: %s %v", id, err)
		}
	}
	if err = db.QueryRow("SELECT count(*) FROM runs WHERE id=? AND user_id='real'", realRun).Scan(&count); err != nil || count != 1 {
		t.Fatal("real run removed")
	}
	if _, err = os.Stat(filepath.Join(c.dataDir, "runs", realRun)); err != nil {
		t.Fatal("real directory removed")
	}
	res, err = http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	home, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if strings.Contains(string(home), `class="tag demo"`) || !strings.Contains(string(home), ">110<small>·</small></td>") {
		t.Fatal("home did not return to real best score after purge")
	}
}
