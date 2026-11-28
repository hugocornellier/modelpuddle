package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

type denyingRunner struct{ calls atomic.Int32 }

func (d *denyingRunner) LookPath(string) error {
	d.calls.Add(1)
	return errors.New("web attempted command lookup")
}
func (d *denyingRunner) Run(context.Context, string, []string, io.Reader, io.Writer, io.Writer) error {
	d.calls.Add(1)
	return errors.New("web attempted external command")
}

const fixPatch = "--- a/src/a.js\n+++ b/src/a.js\n@@ -1 +1 @@\n-bug\n+fixed\n"
const almostPatch = "--- a/src/a.js\n+++ b/src/a.js\n@@ -1 +1 @@\n-bug\n+almost\n"
const rejectPatch = "--- a/src/a.js\n+++ b/src/a.js\n@@ -1 +1 @@\n-bug\n+broken\n"

func fixtureChallenge(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{"challenge.yaml": "id: abc-001\ntitle: Fix it\ndifficulty: easy\ndescription: description.md\nnode_version: 22.20.0\nallowed_paths: [src/]\nfeatured_model: qwen3:4b-instruct\nharness_version: 0.1.0-dev\n", "description.md": "Fix the bug.", "repo/package.json": "{}", "repo/package-lock.json": "{}", "repo/src/a.js": "bug\n", "tests/public/a.test.js": "public", "secret/tests/grade/a.test.js": "hidden", "scripts/run-tests.sh": "#!/bin/sh\n"}
	for name, content := range files {
		p := filepath.Join(dir, name)
		if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(p, []byte(content), 0600); e != nil {
			t.Fatal(e)
		}
	}
	return dir
}
func makeTrace(challenge string, patch []byte, total, turns int, model string) []byte {
	h := sha256.Sum256(patch)
	lines := []any{map[string]any{"event": "schema", "version": 1}, map[string]any{"event": "run.start", "challenge_id": challenge, "harness_version": "0.1.0-dev", "model_identity": map[string]any{"name": model, "quantization_level": "Q4", "digest": "sha256:fake"}}, map[string]any{"event": "user.msg", "text": "Please fix it <script>alert(1)</script>", "turn": 1}, map[string]any{"event": "llm.response", "text": "I will fix it"}, map[string]any{"event": "tool.call", "name": "edit_file", "arguments": map[string]string{"path": "src/a.js"}}, map[string]any{"event": "tool.result", "name": "edit_file", "output": "edited"}, map[string]any{"event": "test.run", "summary": "public tests passed"}, map[string]any{"event": "run.end", "reason": "done", "totals": map[string]any{"prompt_tokens": total - 20, "completion_tokens": 20, "total_tokens": total, "human_turns": turns}, "final_patch_sha256": hex.EncodeToString(h[:])}}
	var out bytes.Buffer
	for _, line := range lines {
		b, _ := json.Marshal(line)
		out.Write(b)
		out.WriteByte('\n')
	}
	return out.Bytes()
}
func postRun(t *testing.T, base, token, id string, trace, patch []byte) (int, map[string]any) {
	return postRunWithModes(t, base, token, id, trace, patch, nil)
}
func postRunWithModes(t *testing.T, base, token, id string, trace, patch []byte, modes []string) (int, map[string]any) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	mw.WriteField("challenge_id", id)
	for _, mode := range modes {
		mw.WriteField("mode", mode)
	}
	f, _ := mw.CreateFormFile("trace.jsonl", "trace.jsonl")
	f.Write(trace)
	f, _ = mw.CreateFormFile("final.patch", "final.patch")
	f.Write(patch)
	mw.Close()
	req, _ := http.NewRequest("POST", base+"/api/runs", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	res, e := http.DefaultClient.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	var v map[string]any
	json.NewDecoder(res.Body).Decode(&v)
	return res.StatusCode, v
}
func TestSubmissionEndToEnd(t *testing.T) {
	ctx := context.Background()
	source := fixtureChallenge(t)
	c := config{env: "dev", baseURL: "http://example.test", dataDir: t.TempDir()}
	db, e := openDB(c.dataDir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	builds := 0
	builder := func(_ context.Context, dir, image, version string) error {
		builds++
		if version != "22.20.0" || !strings.HasPrefix(image, "modelpuddle-challenge-abc-001:") {
			t.Error("invalid image build input")
		}
		if _, e := os.Stat(filepath.Join(dir, "secret/tests/grade/a.test.js")); e != nil {
			t.Error("secret test omitted from release")
		}
		if _, e := os.Stat(filepath.Join(dir, "repo/node_modules")); !os.IsNotExist(e) {
			t.Error("node_modules copied into release")
		}
		return nil
	}
	if _, e = publishChallenge(ctx, c, db, source, builder); e != nil {
		t.Fatal(e)
	}
	if builds != 1 {
		t.Fatal("builder not called")
	}
	if _, e = publishChallenge(ctx, c, db, source, builder); e != nil {
		t.Fatal("idempotent publish failed")
	}
	if builds != 1 {
		t.Fatal("identical publish rebuilt image")
	}
	if e = os.WriteFile(filepath.Join(source, "description.md"), []byte("changed"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = publishChallenge(ctx, c, db, source, builder); e == nil {
		t.Fatal("changed challenge accepted")
	}
	webCommands := &denyingRunner{}
	var a = &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}, commands: webCommands}
	g := &grader{c: c, db: db}
	g.grade = func(_ context.Context, dir, image string, patch []byte) (gradingResult, error) {
		if _, e := os.Stat(filepath.Join(dir, "secret/tests/grade/a.test.js")); e != nil || !strings.HasPrefix(image, "modelpuddle-challenge-abc-001:") {
			t.Error("grader input invalid")
		}
		switch string(patch) {
		case fixPatch:
			return gradingResult{3, 3, 6, 6, 0}, nil
		case almostPatch:
			return gradingResult{3, 3, 5, 6, 0}, nil
		case rejectPatch:
			return gradingResult{}, gradeError{"image_tampered", os.ErrNotExist}
		default:
			t.Errorf("unexpected patch: %q", patch)
			return gradingResult{}, nil
		}
	}
	for _, name := range []string{"alice", "bob"} {
		uid := hash("dev:" + name)
		if _, e = db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES(?,?,?,?,?)", uid, "dev:"+name, name+"@secret.test", strings.ToUpper(name), now()); e != nil {
			t.Fatal(e)
		}
		token := "pud_" + strings.Repeat(name[:1], 43)
		if _, e = db.Exec("INSERT INTO cli_tokens(token_hash,user_id,label,created_at) VALUES(?,?,?,?)", hash(token), uid, "test", now()); e != nil {
			t.Fatal(e)
		}
	}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	alice := "pud_" + strings.Repeat("a", 43)
	aliceID, bobID := hash("dev:alice"), hash("dev:bob")
	testsPatch := []byte("--- a/tests/public/a.test.js\n+++ b/tests/public/a.test.js\n@@ -1 +1 @@\n-old\n+new\n")
	var se submissionError
	if _, e := submitValidated(c, db, aliceID, "abc-001", "blind", makeTrace("abc-001", testsPatch, 50, 1, "qwen3:4b-instruct"), testsPatch); !errors.As(e, &se) || se.code != "invalid_patch" {
		t.Fatalf("tests patch accepted: %v", e)
	}
	badHash := makeTrace("abc-001", []byte("different"), 50, 1, "qwen3:4b-instruct")
	if _, e := submitValidated(c, db, aliceID, "abc-001", "blind", badHash, []byte(fixPatch)); !errors.As(e, &se) || se.code != "invalid_trace" {
		t.Fatalf("mismatched hash accepted: %v", e)
	}
	// Freestyle uploads over HTTP are refused (TestFreestyleUploadRefused); freestyle runs still
	// come from admin demo-submit, through the same validation, and the grader grades them.
	submit := func(uid string, patch []byte, total, turns int) string {
		t.Helper()
		id, e := submitValidated(c, db, uid, "abc-001", "blind", makeTrace("abc-001", patch, total, turns, "qwen3:4b-instruct"), patch)
		if e != nil {
			t.Fatalf("submit: %v", e)
		}
		if done, e := g.processNext(ctx); e != nil || !done {
			t.Fatalf("process: %v %v", done, e)
		}
		return id
	}
	first := submit(aliceID, []byte(fixPatch), 100, 3)
	for name, want := range map[string][]byte{"trace.jsonl": makeTrace("abc-001", []byte(fixPatch), 100, 3, "qwen3:4b-instruct"), "final.patch": []byte(fixPatch)} {
		stored, readErr := os.ReadFile(filepath.Join(c.dataDir, "runs", first, name))
		if readErr != nil || !bytes.Equal(stored, want) {
			t.Fatalf("submission stored %s incorrectly: %v", name, readErr)
		}
	}
	second := submit(bobID, []byte(fixPatch), 100, 3)
	third := submit(aliceID, []byte(fixPatch), 90, 4)
	fourth := submit(bobID, []byte(fixPatch), 80, 5)
	for _, id := range []string{second, third, fourth} {
		var status string
		if e := db.QueryRow("SELECT status FROM runs WHERE id=? AND track='freestyle'", id).Scan(&status); e != nil || status != "passed" {
			t.Fatalf("run %s: %v %s", id, e, status)
		}
	}
	failed := submit(aliceID, []byte(almostPatch), 70, 2)
	req, _ := http.NewRequest("GET", srv.URL+"/api/runs/"+failed, nil)
	req.Header.Set("Authorization", "Bearer "+alice)
	res, e := http.DefaultClient.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	var poll map[string]any
	json.NewDecoder(res.Body).Decode(&poll)
	res.Body.Close()
	if poll["status"] != "failed" || poll["hidden_result"].(map[string]any)["passed"] != float64(5) {
		t.Fatalf("invalid fix result: %v", poll)
	}
	rejected := submit(aliceID, []byte(rejectPatch), 60, 2)
	req, _ = http.NewRequest("GET", srv.URL+"/api/runs/"+rejected, nil)
	req.Header.Set("Authorization", "Bearer "+alice)
	res, e = http.DefaultClient.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	poll = map[string]any{}
	json.NewDecoder(res.Body).Decode(&poll)
	res.Body.Close()
	if poll["status"] != "rejected" || poll["error"].(map[string]any)["code"] != "image_tampered" {
		t.Fatalf("grader error not reported clearly: %v", poll)
	}
	res, e = http.Get(srv.URL + "/r/" + first)
	if e != nil {
		t.Fatal(e)
	}
	page, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !bytes.Contains(page, []byte("Please fix it")) || !bytes.Contains(page, []byte("Final patch")) || bytes.Contains(page, []byte("First Solve")) || !bytes.Contains(page, []byte("&lt;script&gt;")) || strings.Contains(pageWithoutStyle(string(page)), "<script>") || bytes.Contains(page, []byte("@secret.test")) {
		t.Fatal("run permalink content wrong")
	}
	res, e = http.Get(srv.URL + "/")
	if e != nil {
		t.Fatal(e)
	}
	home, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !bytes.Contains(home, []byte("Fix it")) || !bytes.Contains(home, []byte("<th>Fewest tokens</th>")) || !bytes.Contains(home, []byte("<td class=\"mono\">none yet</td>")) || bytes.Contains(home, []byte("<th>Status</th>")) || bytes.Contains(home, []byte("@secret.test")) {
		t.Fatal("home challenge list wrong")
	}
	var count int
	db.QueryRow("SELECT count(*) FROM runs").Scan(&count)
	if count != 6 {
		t.Fatalf("invalid submissions entered queue: %d rows", count)
	}
	if webCommands.calls.Load() != 0 {
		t.Fatalf("web role attempted %d external commands", webCommands.calls.Load())
	}
	// As board runs, the four passes are one model's: the board shows its best (fewest tokens)
	// run, and deleting it brings back the next best.
	asBoardRuns(t, db)
	readBoard := func() string {
		t.Helper()
		res, e := http.Get(srv.URL + "/c/abc-001?sort=tokens")
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 || bytes.Contains(b, []byte("@secret.test")) {
			t.Fatalf("board %d or email exposed", res.StatusCode)
		}
		return string(b)
	}
	if board := withoutRecords(readBoard()); !strings.Contains(board, "/r/"+fourth) || strings.Contains(board, "/r/"+third) || strings.Contains(board, "First Solve") || !strings.Contains(board, "4 of 5 benchmark runs solved (80.0%)") {
		t.Fatal("board must show the model's best run, and count graded runs")
	}
	var deletion bytes.Buffer
	if e := deleteRun(c, db, fourth, true, &deletion); e != nil {
		t.Fatal(e)
	}
	if board := readBoard(); strings.Contains(board, "/r/"+fourth) || !strings.Contains(board, "/r/"+third) {
		t.Fatal("deleting the best run did not update the board")
	}
	if res, e := http.Get(srv.URL + "/r/" + fourth); e != nil || res.StatusCode != 404 {
		t.Fatalf("deleted run still served: %v", e)
	} else {
		res.Body.Close()
	}
	t.Log("published immutable fixture; rejected tests/ patch and wrong hash before queue; graded pass and public-only fix; checked the poll API, escaped pages, and the board after a delete")
}
func TestDockerGrader(t *testing.T) {
	if _, e := exec.LookPath("docker"); e != nil {
		t.Skip("Docker is absent on this host; deploy/grader-selftest.sh runs the real abc-001 grader on the droplet")
	}
	dir := os.Getenv("PUDDLE_GRADER_CHALLENGE_DIR")
	if dir == "" {
		t.Skip("set PUDDLE_GRADER_CHALLENGE_DIR to a published abc-001 for Docker integration")
	}
	meta, e := readChallenge(dir)
	if e != nil {
		t.Fatal(e)
	}
	if meta.ID != "abc-001" {
		t.Fatal("expected abc-001")
	}
	b, e := os.ReadFile(filepath.Join(dir, "secret/solution.patch"))
	if e != nil {
		t.Fatal(e)
	}
	hash, e := challengeHash(dir, mustReleaseFiles(t, dir))
	if e != nil {
		t.Fatal(e)
	}
	result, e := dockerGrade(context.Background(), dir, "modelpuddle-challenge-abc-001:"+hash[:16], b, osCommandRunner{}, "", gradingScript)
	if e != nil || !result.passed() {
		t.Fatalf("real Docker grader: %v %+v", e, result)
	}
}
func TestDockerUnavailableError(t *testing.T) {
	if _, e := exec.LookPath("docker"); e == nil {
		t.Skip("Docker is installed")
	}
	_, e := dockerGrade(context.Background(), "missing", "missing", nil, osCommandRunner{}, "", gradingScript)
	var ge gradeError
	if !errors.As(e, &ge) || ge.code != "docker_unavailable" {
		t.Fatalf("missing Docker error unclear: %v", e)
	}
}
func mustReleaseFiles(t *testing.T, dir string) []string {
	t.Helper()
	files, e := releaseFiles(dir)
	if e != nil {
		t.Fatal(e)
	}
	return files
}

func TestPatchValidation(t *testing.T) {
	repo := t.TempDir()
	os.MkdirAll(filepath.Join(repo, "src"), 0700)
	os.WriteFile(filepath.Join(repo, "src/a.js"), []byte("bug\n"), 0600)
	bad := []string{"--- a/tests/a.js\n+++ b/tests/a.js\n@@ -1 +1 @@\n-a\n+b\n", "--- a/src/../tests/a.js\n+++ b/src/../tests/a.js\n@@ -1 +1 @@\n-a\n+b\n", "--- /absolute/a.js\n+++ b/src/a.js\n@@ -1 +1 @@\n-a\n+b\n", "GIT binary patch\n", "diff --git a/src/a.js b/src/a.js\nnew file mode 120000\n--- /dev/null\n+++ b/src/a.js\n@@ -0,0 +1 @@\n+target\n"}
	for _, patch := range bad {
		if e := validatePatch([]byte(patch), repo); e == nil {
			t.Fatalf("unsafe patch accepted: %q", patch)
		}
	}
	if e := validatePatch([]byte(fixPatch), repo); e != nil {
		t.Fatalf("valid patch rejected: %v", e)
	}
	if e := os.Symlink(filepath.Join(repo, "src/a.js"), filepath.Join(repo, "src/link.js")); e == nil {
		linkPatch := "--- a/src/link.js\n+++ b/src/link.js\n@@ -1 +1 @@\n-bug\n+fixed\n"
		if validatePatch([]byte(linkPatch), repo) == nil {
			t.Fatal("symlink patch accepted")
		}
	}
}

type exitStatus int

func (s exitStatus) Error() string { return fmt.Sprintf("exit status %d", int(s)) }
func (s exitStatus) ExitCode() int { return int(s) }

// exitRunner finds Docker and makes every docker run exit with one status.
type exitRunner struct{ status int }

func (exitRunner) LookPath(string) error { return nil }
func (r exitRunner) Run(context.Context, string, []string, io.Reader, io.Writer, io.Writer) error {
	return exitStatus(r.status)
}

// A failing docker run is told apart from a failing patch: only the patch's own failures are
// grading_failed or patch_apply_failed, which the benchmark counts as failed attempts.
func TestDockerExitCodes(t *testing.T) {
	dir := fixtureChallenge(t)
	for status, want := range map[int]string{42: "patch_apply_failed", 125: "docker_unavailable", 1: "grading_failed"} {
		_, e := dockerGrade(context.Background(), dir, "image", []byte(fixPatch), exitRunner{status}, "", gradingScript)
		var ge gradeError
		if !errors.As(e, &ge) || ge.code != want {
			t.Errorf("docker exit %d: %v, want %s", status, e, want)
		}
	}
}
