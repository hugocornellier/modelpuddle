package main

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func deleteFixture(t *testing.T) (config, *sql.DB, string) {
	t.Helper()
	c := config{dataDir: t.TempDir()}
	db, e := openDB(c.dataDir)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	if _, e = db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('user','sub','private@example.test','Player Name',1)"); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec("INSERT INTO challenges(id,title,difficulty,description,content_hash,image,featured_model,harness_version,created_at) VALUES('abc-001','Title','easy','Desc','hash','image','model','v1',1)"); e != nil {
		t.Fatal(e)
	}
	id := strings.Repeat("a", 24)
	if _, e = db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)", id, "abc-001", "user", "passed", 60, 40, 100, 2, "model", "Q4", "digest", "v1", int64(1700000000000000000)); e != nil {
		t.Fatal(e)
	}
	dir := filepath.Join(c.dataDir, "runs", id)
	if e = os.MkdirAll(dir, 0770); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "trace.jsonl"), []byte("trace"), 0600); e != nil {
		t.Fatal(e)
	}
	return c, db, id
}

func TestAdminDeleteRun(t *testing.T) {
	c, db, id := deleteFixture(t)
	dir := filepath.Join(c.dataDir, "runs", id)
	var out bytes.Buffer
	if e := deleteRun(c, db, id, false, &out); e != nil {
		t.Fatal(e)
	}
	for _, want := range []string{id, "abc-001", "Player Name", "passed", "100", "model", "2023-11-14T22:13:20Z", "Dry run"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("dry run lacks %q: %s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "private@example.test") {
		t.Fatal("email printed")
	}
	var count int
	if e := db.QueryRow("SELECT count(*) FROM runs WHERE id=?", id).Scan(&count); e != nil || count != 1 {
		t.Fatal("dry run changed database", e)
	}
	if _, e := os.Stat(dir); e != nil {
		t.Fatal("dry run removed files", e)
	}
	if e := deleteRun(c, db, "../invalid", true, &out); e == nil {
		t.Fatal("invalid ID accepted")
	}
	if e := deleteRun(c, db, id, true, &out); e != nil {
		t.Fatal(e)
	}
	if e := db.QueryRow("SELECT count(*) FROM runs WHERE id=?", id).Scan(&count); e != nil || count != 0 {
		t.Fatal("row remained", e)
	}
	if _, e := os.Stat(dir); !os.IsNotExist(e) {
		t.Fatalf("directory remained: %v", e)
	}
	if e := deleteRun(c, db, id, true, &out); e == nil {
		t.Fatal("missing row and directory reported success")
	}
}

func TestAdminDeleteRunRefusalsAndCleanup(t *testing.T) {
	t.Run("grading", func(t *testing.T) {
		c, db, id := deleteFixture(t)
		if _, e := db.Exec("UPDATE runs SET status='grading' WHERE id=?", id); e != nil {
			t.Fatal(e)
		}
		if e := deleteRun(c, db, id, true, &bytes.Buffer{}); e == nil {
			t.Fatal("grading run deleted")
		}
		var status string
		if e := db.QueryRow("SELECT status FROM runs WHERE id=?", id).Scan(&status); e != nil || status != "grading" {
			t.Fatal("grading row changed", e)
		}
		if _, e := os.Stat(filepath.Join(c.dataDir, "runs", id)); e != nil {
			t.Fatal("grading files removed", e)
		}
	})
	t.Run("symlink", func(t *testing.T) {
		c, db, id := deleteFixture(t)
		dir := filepath.Join(c.dataDir, "runs", id)
		outside := t.TempDir()
		if e := os.RemoveAll(dir); e != nil {
			t.Fatal(e)
		}
		if e := os.Symlink(outside, dir); e != nil {
			t.Fatal(e)
		}
		if e := deleteRun(c, db, id, true, &bytes.Buffer{}); e == nil {
			t.Fatal("symlinked directory accepted")
		}
		var count int
		if e := db.QueryRow("SELECT count(*) FROM runs WHERE id=?", id).Scan(&count); e != nil || count != 1 {
			t.Fatal("row removed despite symlink", e)
		}
	})
	t.Run("orphan", func(t *testing.T) {
		c, db, id := deleteFixture(t)
		if _, e := db.Exec("DELETE FROM runs WHERE id=?", id); e != nil {
			t.Fatal(e)
		}
		var out bytes.Buffer
		if e := deleteRun(c, db, id, false, &out); e != nil || !strings.Contains(out.String(), "orphaned") {
			t.Fatalf("orphan dry run: %v %s", e, out.String())
		}
		if e := deleteRun(c, db, id, true, &out); e != nil {
			t.Fatal(e)
		}
		if _, e := os.Stat(filepath.Join(c.dataDir, "runs", id)); !os.IsNotExist(e) {
			t.Fatal("orphan directory remained", e)
		}
	})
}
