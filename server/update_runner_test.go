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

type challengeRow struct{ digest, image, bundle string }

func readChallengeRow(t *testing.T, db *sql.DB, id string) challengeRow {
	t.Helper()
	var r challengeRow
	if e := db.QueryRow("SELECT content_hash,image,bundle_sha256 FROM challenges WHERE id=?", id).Scan(&r.digest, &r.image, &r.bundle); e != nil {
		t.Fatal(e)
	}
	return r
}

// publishedForRunnerUpdate publishes the fixture challenge with one passed run and returns
// the source folder, ready to be edited.
func publishedForRunnerUpdate(t *testing.T) (config, *sql.DB, string) {
	t.Helper()
	c := config{dataDir: t.TempDir()}
	db, err := openDB(c.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	source := fixtureChallenge(t)
	if _, err = publishChallenge(context.Background(), c, db, source, noBuild); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('user','sub','private@example.test','Player',1)"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)", strings.Repeat("c", 24), "abc-001", "user", "passed", 60, 40, 100, 1, "model", "Q4", "digest", "v1", int64(1700000000000000000)); err != nil {
		t.Fatal(err)
	}
	return c, db, source
}

func bundleFiles(t *testing.T, c config) []string {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(c.dataDir, "bundles", "*.tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	for i := range names {
		names[i] = filepath.Base(names[i])
	}
	return names
}

// A runner-only change keeps the id and its runs, and leaves a challenge the grader accepts:
// the folder hashes to the new content hash and the image tag follows it.
func TestUpdateRunnerKeepsRuns(t *testing.T) {
	c, db, source := publishedForRunnerUpdate(t)
	before := readChallengeRow(t, db, "abc-001")
	runner := "#!/bin/sh\necho new runner\n"
	if err := os.WriteFile(filepath.Join(source, runnerPath), []byte(runner), 0600); err != nil {
		t.Fatal(err)
	}
	var built []string
	build := func(_ context.Context, dir, image, _ string) error {
		b, e := os.ReadFile(filepath.Join(dir, runnerPath))
		if e != nil || string(b) != runner {
			t.Errorf("image built from the wrong runner: %q %v", b, e)
		}
		built = append(built, image)
		return nil
	}
	var out bytes.Buffer
	cmds := &recordingCommands{}
	if err := updateRunner(context.Background(), c, db, "abc-001", source, false, &out, build, cmds); err != nil {
		t.Fatalf("dry run: %v\n%s", err, out.String())
	}
	if got := readChallengeRow(t, db, "abc-001"); got != before || len(built) != 0 || !strings.Contains(out.String(), "dry run") {
		t.Fatalf("dry run changed something: %+v built %v\n%s", got, built, out.String())
	}
	if err := updateRunner(context.Background(), c, db, "abc-001", source, true, &out, build, cmds); err != nil {
		t.Fatalf("update: %v\n%s", err, out.String())
	}
	after := readChallengeRow(t, db, "abc-001")
	if after.digest == before.digest || after.bundle == before.bundle {
		t.Fatalf("hashes unchanged: %+v", after)
	}
	if want := "modelpuddle-challenge-abc-001:" + after.digest[:16]; after.image != want || len(built) != 1 || built[0] != want {
		t.Fatalf("image %q, built %v, want %q", after.image, built, want)
	}
	dir := filepath.Join(c.dataDir, "challenges", "abc-001")
	files, err := releaseFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := challengeHash(dir, files); got != after.digest {
		t.Fatalf("published folder hashes to %s, row says %s", got, after.digest)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, runnerPath)); string(b) != runner {
		t.Fatalf("published runner: %q", b)
	}
	if got := bundleFiles(t, c); len(got) != 1 || got[0] != "abc-001-"+after.bundle[:16]+".tar.gz" {
		t.Fatalf("bundles: %v", got)
	}
	var runs int
	db.QueryRow("SELECT count(*) FROM runs WHERE challenge_id='abc-001'").Scan(&runs)
	if runs != 1 {
		t.Fatalf("runs kept: %d", runs)
	}
	if leftovers, _ := filepath.Glob(filepath.Join(c.dataDir, "challenges", ".*")); len(leftovers) != 0 {
		t.Fatalf("staging left behind: %v", leftovers)
	}
	if len(cmds.calls) != 0 {
		t.Fatalf("commands run on success: %v", cmds.calls)
	}
}

// Anything beyond the runner (repo, tests, description, metadata or the file set) needs a
// new id, as before, and an unchanged runner or a run being graded is refused.
func TestUpdateRunnerRefuses(t *testing.T) {
	cases := []struct {
		name, want string
		edit       func(t *testing.T, db *sql.DB, source string)
	}{
		{"unchanged", "unchanged; nothing to update", func(*testing.T, *sql.DB, string) {}},
		{"repo-file", "outside scripts/run-tests.sh: repo/src/a.js", func(t *testing.T, _ *sql.DB, source string) {
			writeFile(t, filepath.Join(source, runnerPath), "#!/bin/sh\necho new\n")
			writeFile(t, filepath.Join(source, "repo/src/a.js"), "fixed\n")
		}},
		{"hidden-test", "outside scripts/run-tests.sh: secret/tests/grade/a.test.js", func(t *testing.T, _ *sql.DB, source string) {
			writeFile(t, filepath.Join(source, runnerPath), "#!/bin/sh\necho new\n")
			writeFile(t, filepath.Join(source, "secret/tests/grade/a.test.js"), "easier")
		}},
		{"new-file", "different set of files", func(t *testing.T, _ *sql.DB, source string) {
			writeFile(t, filepath.Join(source, runnerPath), "#!/bin/sh\necho new\n")
			writeFile(t, filepath.Join(source, "tests/public/b.test.js"), "more")
		}},
		{"grading", "being graded", func(t *testing.T, db *sql.DB, source string) {
			writeFile(t, filepath.Join(source, runnerPath), "#!/bin/sh\necho new\n")
			if _, e := db.Exec("UPDATE runs SET status='grading'"); e != nil {
				t.Fatal(e)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, db, source := publishedForRunnerUpdate(t)
			before := readChallengeRow(t, db, "abc-001")
			bundles := bundleFiles(t, c)
			tc.edit(t, db, source)
			var out bytes.Buffer
			err := updateRunner(context.Background(), c, db, "abc-001", source, true, &out, func(context.Context, string, string, string) error {
				t.Error("image built for a refused update")
				return nil
			}, &recordingCommands{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want an error containing %q", err, tc.want)
			}
			if got := readChallengeRow(t, db, "abc-001"); got != before {
				t.Fatalf("row changed: %+v", got)
			}
			if got := bundleFiles(t, c); strings.Join(got, ",") != strings.Join(bundles, ",") {
				t.Fatalf("bundles changed: %v", got)
			}
		})
	}
}

// An update that fails in the database step puts the old folder back and removes the new
// bundle and image tag, so the challenge grades exactly as before.
func TestUpdateRunnerFailureRestores(t *testing.T) {
	c, db, source := publishedForRunnerUpdate(t)
	before := readChallengeRow(t, db, "abc-001")
	bundles := bundleFiles(t, c)
	dir := filepath.Join(c.dataDir, "challenges", "abc-001")
	oldRunner, err := os.ReadFile(filepath.Join(dir, runnerPath))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(source, runnerPath), "#!/bin/sh\necho new\n")
	if _, err = db.Exec("CREATE TRIGGER fail_update BEFORE UPDATE ON challenges BEGIN SELECT RAISE(ABORT, 'update refused'); END"); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	cmds := &recordingCommands{}
	err = updateRunner(context.Background(), c, db, "abc-001", source, true, &out, noBuild, cmds)
	if err == nil || !strings.Contains(err.Error(), "update refused") {
		t.Fatalf("update did not fail in the database step: %v\n%s", err, out.String())
	}
	if got := readChallengeRow(t, db, "abc-001"); got != before {
		t.Fatalf("row changed: %+v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, runnerPath)); !bytes.Equal(b, oldRunner) {
		t.Fatalf("old runner not restored: %q", b)
	}
	files, err := releaseFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := challengeHash(dir, files); got != before.digest {
		t.Fatalf("restored folder hashes to %s, want %s", got, before.digest)
	}
	if got := bundleFiles(t, c); strings.Join(got, ",") != strings.Join(bundles, ",") {
		t.Fatalf("bundles after failure: %v, want %v", got, bundles)
	}
	if leftovers, _ := filepath.Glob(filepath.Join(c.dataDir, "challenges", ".*")); len(leftovers) != 0 {
		t.Fatalf("staging left behind: %v", leftovers)
	}
	if len(cmds.calls) != 1 || len(cmds.calls[0]) != 3 || cmds.calls[0][0] != "docker" || cmds.calls[0][1] != "rmi" || !strings.HasPrefix(cmds.calls[0][2], "modelpuddle-challenge-abc-001:") || cmds.calls[0][2] == before.image {
		t.Fatalf("new image tag not removed: %v", cmds.calls)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(path, []byte(content), 0600); e != nil {
		t.Fatal(e)
	}
}
