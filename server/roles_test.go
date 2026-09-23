package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
)

const fakeDocker = `#!/bin/sh
set -eu
[ "$1" = run ] || exit 71
pull=0; network=0; caps=0; priv=0; mount=0; user=0; memory=0; cpu=0; pids=0; image=0
previous=
for argument do
    case "$previous:$argument" in
        --pull:never) pull=1 ;;
        --network:none) network=1 ;;
        --cap-drop:ALL) caps=1 ;;
        --security-opt:no-new-privileges) priv=1 ;;
        --user:10001:10001) user=1 ;;
        --memory:768m) memory=1 ;;
        --cpus:1) cpu=1 ;;
        --pids-limit:128) pids=1 ;;
        --mount:type=bind,src=/*,dst=/input,readonly) mount=$((mount + 1)) ;;
        --mount:*) exit 72 ;;
    esac
    case "$argument" in
        modelpuddle-challenge-*) [ "$argument" = "$EXPECTED_IMAGE" ] || exit 73; image=1 ;;
    esac
    previous=$argument
done
[ "$pull$network$caps$priv$mount$user$memory$cpu$pids$image" = 1111111111 ] || exit 74
printf 'run\n' >> "$FAKE_DOCKER_LOG"
printf '%s\000' "$@" > "$FAKE_DOCKER_ARGS"
printf '%s\n' '{"public":{"testResults":[{"name":"/work/repo/tests/a.test.js","assertionResults":[{"status":"passed"}]}]},"hidden":{"testResults":[{"name":"/work/repo/tests/a.test.js","assertionResults":[{"status":"passed"}]}]}}'
`

func setupQueuedJob(t *testing.T, db *sql.DB, c config, patch []byte) string {
	t.Helper()
	id := random(18)
	dir := filepath.Join(c.dataDir, "runs", id)
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(dir, "final.patch"), patch, 0600); e != nil {
		t.Fatal(e)
	}
	uid := hash("dev:alice")
	_, e := db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)", id, "abc-001", uid, "queued", 80, 20, 100, 1, "qwen3:4b-instruct", "Q4", "fake", "0.1.0-dev", now())
	if e != nil {
		t.Fatal(e)
	}
	return id
}

func TestGraderUntrustedQueueAndAtomicClaims(t *testing.T) {
	c := config{env: "dev", baseURL: "http://example.test", dataDir: t.TempDir()}
	db, e := openDB(c.dataDir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	source := fixtureChallenge(t)
	if _, e = publishChallenge(context.Background(), c, db, source, func(_ context.Context, dir, image, version string) error {
		if _, e := os.Stat(filepath.Join(dir, "secret/tests/grade/a.test.js")); e != nil {
			t.Error("fake builder did not receive secret tests")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	uid := hash("dev:alice")
	if _, e = db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES(?,?,?,?,?)", uid, "dev:alice", "alice@localhost", "Alice", now()); e != nil {
		t.Fatal(e)
	}
	var digest string
	if e = db.QueryRow("SELECT content_hash FROM challenges WHERE id='abc-001'").Scan(&digest); e != nil {
		t.Fatal(e)
	}
	expected := "modelpuddle-challenge-abc-001:" + digest[:16]
	if _, e = db.Exec("UPDATE challenges SET image='attacker.example/evil:latest' WHERE id='abc-001'"); e != nil {
		t.Fatal(e)
	}
	fakeDir := t.TempDir()
	fakePath := filepath.Join(fakeDir, "docker")
	if e = os.WriteFile(fakePath, []byte(fakeDocker), 0755); e != nil {
		t.Fatal(e)
	}
	if e = os.Chmod(fakePath, 0755); e != nil {
		t.Fatal(e)
	}
	logPath := filepath.Join(t.TempDir(), "calls.log")
	argsPath := filepath.Join(t.TempDir(), "args.bin")
	t.Setenv("PATH", fakeDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("EXPECTED_IMAGE", expected)
	t.Setenv("FAKE_DOCKER_LOG", logPath)
	t.Setenv("FAKE_DOCKER_ARGS", argsPath)
	g := &grader{c: c, db: db, commands: osCommandRunner{}}
	tamperedID := setupQueuedJob(t, db, c, []byte(fixPatch))
	if done, e := g.processNext(context.Background()); e != nil || !done {
		t.Fatalf("tampered image claim: %v %v", done, e)
	}
	var status, code string
	if e = db.QueryRow("SELECT status,error_code FROM runs WHERE id=?", tamperedID).Scan(&status, &code); e != nil || status != "rejected" || code != "image_tampered" {
		t.Fatalf("tampered image status %q/%q: %v", status, code, e)
	}
	if _, e = os.Stat(logPath); !os.IsNotExist(e) {
		t.Fatal("Docker ran for tampered image row")
	}
	if _, e = db.Exec("UPDATE challenges SET image=? WHERE id='abc-001'", expected); e != nil {
		t.Fatal(e)
	}
	goodID := setupQueuedJob(t, db, c, []byte(fixPatch))
	if done, e := g.processNext(context.Background()); e != nil || !done {
		t.Fatalf("grade: %v %v", done, e)
	}
	if e = db.QueryRow("SELECT status FROM runs WHERE id=?", goodID).Scan(&status); e != nil || status != "passed" {
		t.Fatalf("derived image run status %q: %v", status, e)
	}
	argsBytes, e := os.ReadFile(argsPath)
	if e != nil {
		t.Fatal(e)
	}
	split := bytes.Split(argsBytes, []byte{0})
	if len(split) != 31 {
		t.Fatalf("unexpected Docker argument count %d", len(split)-1)
	}
	args := make([]string, 30)
	for i := range args {
		args[i] = string(split[i])
	}
	want := map[int]string{0: "run", 1: "--rm", 2: "--name", 4: "--pull", 5: "never", 6: "--network", 7: "none", 8: "--user", 9: "10001:10001", 10: "--memory", 11: "768m", 12: "--cpus", 13: "1", 14: "--pids-limit", 15: "128", 16: "--cap-drop", 17: "ALL", 18: "--security-opt", 19: "no-new-privileges", 20: "--mount", 22: "--workdir", 23: "/work/repo", 24: expected, 25: "sh", 26: "-c"}
	for i, value := range want {
		if args[i] != value {
			t.Fatalf("Docker arg %d = %q, want %q", i, args[i], value)
		}
	}
	if !strings.HasPrefix(args[3], "puddle-grade-") || !strings.HasPrefix(args[21], "type=bind,src="+filepath.Join(c.dataDir, "challenges", ".grade-")) || !strings.HasSuffix(args[21], ",dst=/input,readonly") || args[27] != gradingScript || args[28] != "grader" || args[29] != "/input" {
		t.Fatal("Docker dynamic arguments invalid")
	}
	badPatch := []byte("--- a/tests/a.test.js\n+++ b/tests/a.test.js\n@@ -1 +1 @@\n-old\n+new\n")
	badID := setupQueuedJob(t, db, c, badPatch)
	if done, e := g.processNext(context.Background()); e != nil || !done {
		t.Fatalf("bad patch claim: %v %v", done, e)
	}
	if e = db.QueryRow("SELECT status,error_code FROM runs WHERE id=?", badID).Scan(&status, &code); e != nil || status != "rejected" || code != "invalid_patch" {
		t.Fatalf("tampered patch status %q/%q: %v", status, code, e)
	}
	logBytes, e := os.ReadFile(logPath)
	if e != nil || string(logBytes) != "run\n" {
		t.Fatalf("fake Docker invoked for invalid patch: %q %v", logBytes, e)
	}
	// Separate SQLite connections model independent grader processes racing to claim one job.
	queuedID := setupQueuedJob(t, db, c, []byte(fixPatch))
	db2, e := openDB(c.dataDir)
	if e != nil {
		t.Fatal(e)
	}
	defer db2.Close()
	g2 := &grader{c: c, db: db2, commands: osCommandRunner{}}
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	results := make(chan bool, 2)
	errorsCh := make(chan error, 2)
	for _, claimer := range []*grader{g, g2} {
		go func(x *grader) {
			defer wg.Done()
			<-start
			job, ok, e := x.claimNext()
			if ok && job.id != queuedID {
				e = os.ErrInvalid
			}
			results <- ok
			errorsCh <- e
		}(claimer)
	}
	close(start)
	wg.Wait()
	close(results)
	close(errorsCh)
	claimed := 0
	for ok := range results {
		if ok {
			claimed++
		}
	}
	for e := range errorsCh {
		if e != nil {
			t.Fatal(e)
		}
	}
	if claimed != 1 {
		t.Fatalf("two claimers claimed %d jobs", claimed)
	}
	t.Log("fake Docker validated exact isolation arguments and derived image; tampered image and patch rejected before Docker; one of two independent SQLite claimers won")
}

func TestSharedSQLiteModes(t *testing.T) {
	old := syscall.Umask(0007)
	defer syscall.Umask(old)
	dir := t.TempDir()
	if e := os.Chmod(dir, os.ModeSetgid|0770); e != nil {
		t.Fatal(e)
	}
	db, e := openDB(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if _, e = db.Exec("INSERT INTO wal_probes(nonce,created_at) VALUES(?,?)", "mode-test", now()); e != nil {
		t.Fatal(e)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		path := filepath.Join(dir, "modelpuddle.sqlite") + suffix
		info, e := os.Stat(path)
		if e != nil {
			t.Fatalf("SQLite file %s: %v", suffix, e)
		}
		if info.Mode().Perm()&0060 != 0060 {
			t.Fatalf("SQLite file %s lacks group read/write: %o", suffix, info.Mode().Perm())
		}
	}
	if info, e := os.Stat(dir); e != nil || info.Mode().Perm()&0070 != 0070 {
		t.Fatalf("shared data directory permissions: %v %v", info, e)
	} else if info.Mode()&os.ModeSetgid == 0 && runtime.GOOS != "darwin" {
		t.Fatal("shared data directory lost setgid bit")
	} else if info.Mode()&os.ModeSetgid == 0 {
		t.Log("macOS temporary filesystem did not retain setgid; droplet setup enforces mode 2770")
	}
}

func TestWorkerConfigDoesNotOpenGoogleSecret(t *testing.T) {
	t.Setenv("PUDDLE_ENV", "prod")
	t.Setenv("PUDDLE_BASE_URL", "https://modelpuddle.com")
	t.Setenv("PUDDLE_DATA_DIR", t.TempDir())
	t.Setenv("PUDDLE_GOOGLE_OAUTH_FILE", filepath.Join(t.TempDir(), "missing.json"))
	if _, e := loadBaseConfig(); e != nil {
		t.Fatalf("worker configuration needed Google secret: %v", e)
	}
	if _, e := loadConfig(); !errors.Is(e, os.ErrNotExist) {
		t.Fatalf("serve configuration should open Google secret: %v", e)
	}
}
