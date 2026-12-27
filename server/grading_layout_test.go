package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGradingScriptUsesFlatSeparateTestSets(t *testing.T) {
	input, repo := t.TempDir(), t.TempDir()
	for _, set := range []string{"public", "grade"} {
		dir := filepath.Join(input, set)
		if e := os.MkdirAll(dir, 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(filepath.Join(dir, "one-request.test.tsx"), []byte(set), 0600); e != nil {
			t.Fatal(e)
		}
	}
	if e := os.MkdirAll(filepath.Join(repo, "node_modules", ".bin"), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.MkdirAll(filepath.Join(repo, "tests"), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(repo, "tests", "stale.test.tsx"), []byte("stale"), 0600); e != nil {
		t.Fatal(e)
	}
	const fakeVitest = `#!/bin/sh
set -eu
[ "$1" = run ] || exit 21
[ -f tests/one-request.test.tsx ] || exit 22
[ ! -e tests/stale.test.tsx ] || exit 23
[ ! -d tests/public ] && [ ! -d tests/grade ] || exit 24
set_name=$(cat tests/one-request.test.tsx)
case "$set_name" in public|grade) ;; *) exit 25 ;; esac
for argument do
    case "$argument" in --outputFile=*) report=${argument#--outputFile=} ;; esac
done
[ -n "${report:-}" ] || exit 26
printf '%s\n' "$set_name" >> "$CALLS"
printf '%s\n' '{"testResults":[{"name":"tests/one-request.test.tsx","assertionResults":[{"status":"passed"}]}]}' > "$report"
line=1
while [ "$line" -le 201 ]; do
    printf '%s line %s\n' "$set_name" "$line"
    line=$((line + 1))
done
`
	vitest := filepath.Join(repo, "node_modules", ".bin", "vitest")
	if e := os.WriteFile(vitest, []byte(fakeVitest), 0755); e != nil {
		t.Fatal(e)
	}
	if e := os.Chmod(vitest, 0755); e != nil {
		t.Fatal(e)
	}
	calls := filepath.Join(t.TempDir(), "calls")
	cmd := exec.Command("sh", "-c", gradingScript, "grader", input)
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "CALLS="+calls)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if e := cmd.Run(); e != nil {
		t.Fatalf("grading script: %v; stderr=%s", e, stderr.String())
	}
	b, e := os.ReadFile(calls)
	if e != nil || string(b) != "public\ngrade\n" {
		t.Fatalf("test sets not invoked separately: %q %v", b, e)
	}
	if b, e = os.ReadFile(filepath.Join(repo, "tests", "one-request.test.tsx")); e != nil || string(b) != "grade" {
		t.Fatalf("hidden set did not replace public set: %q %v", b, e)
	}
	var reports struct {
		Public json.RawMessage `json:"public"`
		Hidden json.RawMessage `json:"hidden"`
	}
	if e = json.Unmarshal(stdout.Bytes(), &reports); e != nil {
		t.Fatalf("two JSON reports: %s: %v", stdout.String(), e)
	}
	for _, raw := range []json.RawMessage{reports.Public, reports.Hidden} {
		if passed, total, e := countTests(raw); e != nil || passed != 1 || total != 1 {
			t.Fatalf("report classification: %d/%d %v", passed, total, e)
		}
	}
	if !strings.Contains(stderr.String(), "public line 200\n") || !strings.Contains(stderr.String(), "grade line 200\n") || strings.Contains(stderr.String(), "line 201\n") {
		t.Fatalf("diagnostic output did not stop at 200 lines per set: %s", stderr.String())
	}
	t.Log("each invocation saw the same file name directly in tests/; the second set replaced the first")
}

type shellGradingRunner struct{ repo string }

func (shellGradingRunner) LookPath(string) error { return nil }
func (r shellGradingRunner) Run(ctx context.Context, name string, args []string, _ io.Reader, stdout, stderr io.Writer) error {
	if name != "docker" || len(args) < 4 || args[0] != "run" || args[len(args)-3] != gradingScript {
		return errors.New("unexpected Docker invocation")
	}
	var input string
	for _, arg := range args {
		if strings.HasPrefix(arg, "type=bind,src=") && strings.HasSuffix(arg, ",dst=/input,readonly") {
			input = strings.TrimSuffix(strings.TrimPrefix(arg, "type=bind,src="), ",dst=/input,readonly")
		}
	}
	if input == "" {
		return errors.New("missing read-only input mount")
	}
	cmd := exec.CommandContext(ctx, "sh", "-c", gradingScript, "grader", input)
	cmd.Dir = r.repo
	cmd.Stdout, cmd.Stderr = stdout, stderr
	return cmd.Run()
}

func TestLongVitestDiagnosticsDoNotRejectValidGrade(t *testing.T) {
	challenge := fixtureChallenge(t)
	repo := t.TempDir()
	if e := os.MkdirAll(filepath.Join(repo, "node_modules", ".bin"), 0700); e != nil {
		t.Fatal(e)
	}
	longLine := strings.Repeat("X", 5000)
	fakeVitest := `#!/bin/sh
set -eu
[ "$1" = run ] || exit 21
[ -f tests/a.test.js ] || exit 22
for argument do
    case "$argument" in --outputFile=*) report=${argument#--outputFile=} ;; esac
done
[ -n "${report:-}" ] || exit 23
printf '%s\n' '{"testResults":[{"name":"tests/a.test.js","assertionResults":[{"status":"passed"}]}]}' > "$report"
line=1
while [ "$line" -le 200 ]; do
    printf '%s\n' '` + longLine + `'
    line=$((line + 1))
done
`
	vitest := filepath.Join(repo, "node_modules", ".bin", "vitest")
	if e := os.WriteFile(vitest, []byte(fakeVitest), 0755); e != nil {
		t.Fatal(e)
	}
	if e := os.Chmod(vitest, 0755); e != nil {
		t.Fatal(e)
	}
	result, e := dockerGrade(context.Background(), challenge, "fixture:local", nil, shellGradingRunner{repo: repo}, "", gradingScript)
	if e != nil || !result.passed() || result.PublicTotal != 1 || result.HiddenTotal != 1 {
		t.Fatalf("long diagnostics changed a valid grade: %+v %v", result, e)
	}
	t.Log("two 200-line Vitest logs with 5,000 bytes per line stayed below the 256 KiB stderr cap")
}

type malformedReportRunner struct{}

func (malformedReportRunner) LookPath(string) error { return nil }
func (malformedReportRunner) Run(_ context.Context, _ string, _ []string, _ io.Reader, stdout, stderr io.Writer) error {
	io.WriteString(stdout, `{"public":null,"hidden":null}`)
	for i := 1; i <= 200; i++ {
		fmt.Fprintf(stderr, "vitest line %d\n", i)
	}
	return nil
}

func TestInternalGradingErrorKeepsAdminDiagnostics(t *testing.T) {
	challenge := fixtureChallenge(t)
	runDir := t.TempDir()
	_, e := dockerGrade(context.Background(), challenge, "unused:local", nil, malformedReportRunner{}, runDir, gradingScript)
	var ge gradeError
	if !errors.As(e, &ge) || ge.code != "invalid_test_report" {
		t.Fatalf("missing report error: %v", e)
	}
	files, e := filepath.Glob(filepath.Join(runDir, "grader-output-*.txt"))
	if e != nil || len(files) != 1 {
		t.Fatalf("admin diagnostic file: %v %v", files, e)
	}
	b, e := os.ReadFile(files[0])
	if e != nil || !bytes.Contains(b, []byte("vitest line 1\n")) || !bytes.Contains(b, []byte("vitest line 200\n")) {
		t.Fatalf("admin diagnostics incomplete: %v", e)
	}
	info, e := os.Stat(files[0])
	if e != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("admin diagnostics permissions: %v %v", info, e)
	}
}

func TestPublishRejectsMacJunkByName(t *testing.T) {
	source := fixtureChallenge(t)
	for _, rel := range []string{"repo/._SettingsPage.tsx", "tests/public/.DS_Store", "repo/node_modules/._cached"} {
		if e := os.MkdirAll(filepath.Dir(filepath.Join(source, rel)), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(filepath.Join(source, rel), []byte("junk"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	c := config{env: "dev", baseURL: "http://example.test", dataDir: t.TempDir()}
	db, e := openDB(c.dataDir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	called := false
	_, e = publishChallenge(context.Background(), c, db, source, func(context.Context, string, string, string) error {
		called = true
		return nil
	})
	if e == nil || !strings.Contains(e.Error(), "repo/._SettingsPage.tsx") || !strings.Contains(e.Error(), "tests/public/.DS_Store") || !strings.Contains(e.Error(), "repo/node_modules/._cached") || called {
		t.Fatalf("macOS junk accepted or files unnamed: %v", e)
	}
}
