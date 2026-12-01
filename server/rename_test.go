package main

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func noBuild(context.Context, string, string, string) error { return nil }

func aliasOf(t *testing.T, db *sql.DB, id string) string {
	t.Helper()
	var target string
	if e := db.QueryRow("SELECT new_id FROM challenge_aliases WHERE old_id=?", id).Scan(&target); e != nil && e != sql.ErrNoRows {
		t.Fatal(e)
	}
	return target
}

// A challenge re-revisioned twice keeps the same id: rename it away, publish the new
// content under the id, and do it again. The second rename used to fail on the stale alias.
func TestRenameChallengeTwiceReplacesStaleAlias(t *testing.T) {
	c := config{dataDir: t.TempDir()}
	db, err := openDB(c.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	source := fixtureChallenge(t)
	var out bytes.Buffer
	cmds := &recordingCommands{}
	if _, err = publishChallenge(context.Background(), c, db, source, noBuild); err != nil {
		t.Fatal(err)
	}
	if err = renameChallenge(context.Background(), c, db, "abc-001", "abc-001-r1", true, &out, cmds); err != nil {
		t.Fatalf("first rename: %v\n%s", err, out.String())
	}
	if got := aliasOf(t, db, "abc-001"); got != "abc-001-r1" {
		t.Fatalf("alias after first rename: %q", got)
	}
	if err = os.WriteFile(filepath.Join(source, "repo/src/a.js"), []byte("bug two\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = publishChallenge(context.Background(), c, db, source, noBuild); err != nil {
		t.Fatalf("publish of the new revision: %v", err)
	}
	if got := aliasOf(t, db, "abc-001"); got != "" {
		t.Fatalf("publish kept the stale alias to %q", got)
	}
	// A database that still holds a stale alias (from before this fix) must not block the rename.
	if _, err = db.Exec("INSERT INTO challenge_aliases(old_id,new_id,renamed_at) VALUES('abc-001','abc-001-r1',1)"); err != nil {
		t.Fatal(err)
	}
	if err = renameChallenge(context.Background(), c, db, "abc-001", "abc-001-r2", true, &out, cmds); err != nil {
		t.Fatalf("second rename: %v\n%s", err, out.String())
	}
	if got := aliasOf(t, db, "abc-001"); got != "abc-001-r2" {
		t.Fatalf("alias after second rename: %q", got)
	}
	var ids []string
	rows, err := db.Query("SELECT id FROM challenges ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	if strings.Join(ids, ",") != "abc-001-r1,abc-001-r2" {
		t.Fatalf("challenges: %v", ids)
	}
	// An alias that led to the renamed id follows it.
	if err = renameChallenge(context.Background(), c, db, "abc-001-r2", "abc-001-r9", true, &out, cmds); err != nil {
		t.Fatalf("third rename: %v\n%s", err, out.String())
	}
	if got := aliasOf(t, db, "abc-001"); got != "abc-001-r9" {
		t.Fatalf("alias chain not followed: abc-001 -> %q", got)
	}
}

// A rename that fails in the database step leaves no new folder, bundle or image tag behind,
// and the old challenge with its runs is untouched.
func TestRenameChallengeFailureCleansUp(t *testing.T) {
	c := config{dataDir: t.TempDir()}
	db, err := openDB(c.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m, err := publishChallenge(context.Background(), c, db, fixtureChallenge(t), noBuild)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('user','sub','private@example.test','Player',1)"); err != nil {
		t.Fatal(err)
	}
	runID := strings.Repeat("c", 24)
	if _, err = db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)", runID, m.ID, "user", "passed", 60, 40, 100, 1, "model", "Q4", "digest", "v1", int64(1700000000000000000)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TRIGGER fail_alias BEFORE INSERT ON challenge_aliases BEGIN SELECT RAISE(ABORT, 'alias insert refused'); END"); err != nil {
		t.Fatal(err)
	}
	var image string
	db.QueryRow("SELECT image FROM challenges WHERE id=?", m.ID).Scan(&image)
	before, _ := filepath.Glob(filepath.Join(c.dataDir, "bundles", "*.tar.gz"))
	var out bytes.Buffer
	cmds := &recordingCommands{}
	err = renameChallenge(context.Background(), c, db, m.ID, "webdev-001", true, &out, cmds)
	if err == nil || !strings.Contains(err.Error(), "alias insert refused") {
		t.Fatalf("rename did not fail in the database step: %v", err)
	}
	if _, e := os.Stat(filepath.Join(c.dataDir, "challenges", "webdev-001")); !os.IsNotExist(e) {
		t.Fatalf("new challenge folder left behind: %v", e)
	}
	if _, e := os.Stat(filepath.Join(c.dataDir, "challenges", m.ID, "challenge.yaml")); e != nil {
		t.Fatalf("old challenge folder damaged: %v", e)
	}
	after, _ := filepath.Glob(filepath.Join(c.dataDir, "bundles", "*.tar.gz"))
	if strings.Join(after, ",") != strings.Join(before, ",") {
		t.Fatalf("bundles changed: %v -> %v", before, after)
	}
	leftovers, _ := filepath.Glob(filepath.Join(c.dataDir, "challenges", ".rename-*"))
	if len(leftovers) != 0 {
		t.Fatalf("staging left behind: %v", leftovers)
	}
	if len(cmds.calls) != 2 || cmds.calls[0][1] != "tag" || cmds.calls[1][0] != "docker" || cmds.calls[1][1] != "rmi" || cmds.calls[1][2] != cmds.calls[0][3] || cmds.calls[1][2] == image {
		t.Fatalf("docker calls: %v (published image %s)", cmds.calls, image)
	}
	var challengeID string
	var count int
	db.QueryRow("SELECT challenge_id FROM runs WHERE id=?", runID).Scan(&challengeID)
	db.QueryRow("SELECT count(*) FROM challenges").Scan(&count)
	if challengeID != m.ID || count != 1 {
		t.Fatalf("database changed: run on %q, %d challenges", challengeID, count)
	}
	// Once the cause is gone the same rename goes through.
	if _, err = db.Exec("DROP TRIGGER fail_alias"); err != nil {
		t.Fatal(err)
	}
	if err = renameChallenge(context.Background(), c, db, m.ID, "webdev-001", true, &out, cmds); err != nil {
		t.Fatalf("retry: %v\n%s", err, out.String())
	}
}
