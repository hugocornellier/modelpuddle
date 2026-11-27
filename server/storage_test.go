package main

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// RestrictSUIDSGID rejects explicit special bits even when creating a directory.
// The provisioned data directory supplies setgid through kernel inheritance.
func TestNoSpecialModeRequests(t *testing.T) {
	e := filepath.WalkDir(".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		body, e := os.ReadFile(name)
		if e != nil {
			return e
		}
		for _, special := range []string{"os.ModeSetgid", "os.ModeSetuid", "os.ModeSticky"} {
			if bytes.Contains(body, []byte(special)) {
				t.Errorf("%s requests %s under RestrictSUIDSGID", name, special)
			}
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
}

func TestDataDirMustBeProvisioned(t *testing.T) {
	parent := t.TempDir()
	for _, path := range []string{filepath.Join(parent, "missing"), parent} {
		if e := requireDataDir(path); e == nil || !strings.Contains(e.Error(), "2770") {
			t.Fatalf("unprovisioned data dir accepted or unclear: %q %v", path, e)
		}
	}
	file := filepath.Join(parent, "regular-file")
	if e := os.WriteFile(file, []byte("x"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := requireDataDir(file); e == nil || !strings.Contains(e.Error(), "2770") {
		t.Fatalf("regular file accepted as data dir: %v", e)
	}
	if _, e := os.Stat(filepath.Join(parent, "missing")); !os.IsNotExist(e) {
		t.Fatal("startup check created the missing data directory")
	}
}

func TestStorageProbeCleansUp(t *testing.T) {
	c := config{dataDir: t.TempDir()}
	db, e := openDB(c.dataDir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e := storageProbe(c, db); e != nil {
		t.Fatal(e)
	}
	for _, table := range []string{"users", "challenges", "runs"} {
		var count int
		if e := db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); e != nil || count != 0 {
			t.Fatalf("probe left %s rows: %d %v", table, count, e)
		}
	}
	entries, e := os.ReadDir(filepath.Join(c.dataDir, "runs"))
	if e != nil || len(entries) != 0 {
		t.Fatalf("probe left run files: %v %v", entries, e)
	}
}

func TestSubmission500LogsUnderlyingStorageError(t *testing.T) {
	env := newBenchEnv(t)
	runs := filepath.Join(env.c.dataDir, "runs")
	if e := os.RemoveAll(runs); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(runs, []byte("x"), 0600); e != nil {
		t.Fatal(e)
	}
	oldOutput := log.Writer()
	var journal bytes.Buffer
	log.SetOutput(&journal)
	defer log.SetOutput(oldOutput)
	status, response := env.post(env.alice, "abc-001", benchTrace(benchOpts{}), nil, "bench", "1")
	if status != 500 || response["error"].(map[string]any)["code"] != "server_error" {
		t.Fatalf("submission response changed: %d %v", status, response)
	}
	if !strings.Contains(journal.String(), "submit run storage: create runs directory:") || strings.Contains(journal.String(), env.alice) {
		t.Fatalf("underlying storage error missing or token leaked: %s", journal.String())
	}
	if _, e := env.db.Exec("DROP TABLE challenges"); e != nil {
		t.Fatal(e)
	}
	status, response = env.post(env.alice, "abc-001", benchTrace(benchOpts{}), nil, "bench", "1")
	if status != 500 || response["error"].(map[string]any)["code"] != "server_error" || !strings.Contains(journal.String(), "submit run challenge lookup:") || strings.Contains(journal.String(), env.alice) {
		t.Fatalf("challenge lookup 500 was not logged safely: %d %v %s", status, response, journal.String())
	}
}

func TestGradingErrorLogsUnderlyingCause(t *testing.T) {
	c := config{env: "dev", dataDir: t.TempDir()}
	db, e := openDB(c.dataDir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	source := fixtureChallenge(t)
	if _, e := publishChallenge(context.Background(), c, db, source, func(context.Context, string, string, string) error { return nil }); e != nil {
		t.Fatal(e)
	}
	uid := hash("dev:alice")
	if _, e := db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES(?,?,?,?,?)", uid, "dev:alice", "alice@localhost", "Alice", now()); e != nil {
		t.Fatal(e)
	}
	id := setupQueuedJob(t, db, c, []byte(fixPatch))
	g := &grader{c: c, db: db, grade: func(context.Context, string, string, []byte) (gradingResult, error) {
		return gradingResult{}, gradeError{"invalid_test_report", errors.New("report missing")}
	}}
	oldOutput := log.Writer()
	var journal bytes.Buffer
	log.SetOutput(&journal)
	defer log.SetOutput(oldOutput)
	if done, e := g.processNext(context.Background()); e != nil || !done {
		t.Fatalf("grade process: %v %v", done, e)
	}
	if !strings.Contains(journal.String(), id) || !strings.Contains(journal.String(), "invalid_test_report: report missing") || strings.Contains(journal.String(), fixPatch) {
		t.Fatalf("grading error missing or patch leaked: %s", journal.String())
	}
}
