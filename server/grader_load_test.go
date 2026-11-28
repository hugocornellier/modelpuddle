package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// vitestParseFailure is the shape Vitest 3 writes when a source file does not parse: every test
// file fails to load and reports no assertions (captured from webdev-001 run NZNuw7s6qFgxKQCZWJVBxHKq).
const vitestParseFailure = `{"numTotalTestSuites":1,"numPassedTestSuites":0,"numFailedTestSuites":1,"numTotalTests":0,"numPassedTests":0,"numFailedTests":0,"success":false,"testResults":[{"assertionResults":[],"status":"failed","message":"Transform failed with 1 error:\n[PARSE_ERROR] Unexpected token src/useProfile.ts:48:4","name":"/work/repo/tests/a.test.js"}]}`

func TestCountReportLoadFailures(t *testing.T) {
	cases := []struct {
		name                     string
		raw                      string
		passed, total, notLoaded int
	}{
		{"vitest parse failure", vitestParseFailure, 0, 1, 1},
		{"one of two files did not load", `{"testResults":[{"name":"a","status":"passed","assertionResults":[{"status":"passed"},{"status":"passed"}]},{"name":"b","status":"failed","message":"SyntaxError","assertionResults":[]}]}`, 2, 3, 1},
		{"runner build failure with numTotalTests", `{"numTotalTests":9,"testResults":[{"name":"build","message":"build failed: error: expected ';'","assertionResults":[]}]}`, 0, 9, 1},
		{"numTotalTests below the file count", `{"numTotalTests":0,"testResults":[{"name":"a","status":"failed","assertionResults":[]},{"name":"b","status":"failed","assertionResults":[]}]}`, 0, 2, 2},
		{"every file loaded", `{"numTotalTests":99,"testResults":[{"name":"a","status":"failed","assertionResults":[{"status":"passed"},{"status":"failed"}]}]}`, 1, 2, 0},
	}
	for _, tc := range cases {
		counts, e := countReport(json.RawMessage(tc.raw))
		if e != nil || counts.passed != tc.passed || counts.total != tc.total || len(counts.notLoaded) != tc.notLoaded {
			t.Fatalf("%s: %d/%d not loaded %d: %v", tc.name, counts.passed, counts.total, len(counts.notLoaded), e)
		}
		if tc.notLoaded > 0 && !strings.Contains(counts.notLoaded[0], ": ") {
			t.Fatalf("%s: note lacks the file name: %q", tc.name, counts.notLoaded[0])
		}
		if _, _, e := countTests(json.RawMessage(tc.raw)); (e != nil) != (tc.notLoaded > 0) {
			t.Fatalf("%s: strict count disagrees: %v", tc.name, e)
		}
	}
	for name, raw := range map[string]string{
		"null":                     `null`,
		"empty":                    ``,
		"not JSON":                 `{"testResults":`,
		"no test files":            `{"testResults":[]}`,
		"empty file marked passed": `{"testResults":[{"name":"a","status":"passed","assertionResults":[]}]}`,
	} {
		if _, e := countReport(json.RawMessage(raw)); e == nil {
			t.Fatalf("%s: malformed report accepted", name)
		}
	}
}

type fixedReportRunner struct{ public, hidden string }

func (fixedReportRunner) LookPath(string) error { return nil }
func (r fixedReportRunner) Run(_ context.Context, _ string, _ []string, _ io.Reader, stdout, stderr io.Writer) error {
	io.WriteString(stdout, `{"public":`+r.public+`,"hidden":`+r.hidden+"}\n")
	io.WriteString(stderr, "=== public vitest (first 200 lines) ===\nJSON report written\n")
	return nil
}

func TestPatchThatBreaksLoadingIsNormalFailedGrade(t *testing.T) {
	challenge, runDir := fixtureChallenge(t), t.TempDir()
	result, e := dockerGrade(context.Background(), challenge, "unused:local", nil, fixedReportRunner{vitestParseFailure, vitestParseFailure}, runDir, gradingScript)
	if e != nil || result.passed() || result != (gradingResult{0, 1, 0, 1, 2}) {
		t.Fatalf("syntax error patch: %+v %v", result, e)
	}
	files, _ := filepath.Glob(filepath.Join(runDir, "grader-output-*.txt"))
	if len(files) != 1 {
		t.Fatalf("admin diagnostics for a load failure: %v", files)
	}
	if b, e := os.ReadFile(files[0]); e != nil || !bytes.Contains(b, []byte("a.test.js: Transform failed")) || !bytes.Contains(b, []byte("JSON report written")) {
		t.Fatalf("diagnostics lack the load error: %s %v", b, e)
	}

	// A report that loaded is graded as before and writes no diagnostics.
	loaded := `{"testResults":[{"name":"a","status":"passed","assertionResults":[{"status":"passed"}]}]}`
	cleanDir := t.TempDir()
	if result, e = dockerGrade(context.Background(), challenge, "unused:local", nil, fixedReportRunner{loaded, loaded}, cleanDir, gradingScript); e != nil || result != (gradingResult{1, 1, 1, 1, 0}) {
		t.Fatalf("loaded report: %+v %v", result, e)
	}
	if files, _ = filepath.Glob(filepath.Join(cleanDir, "grader-output-*.txt")); len(files) != 0 {
		t.Fatalf("diagnostics for a normal grade: %v", files)
	}

	// A malformed or missing report is still the grader's invalid_test_report.
	for _, r := range []fixedReportRunner{{"null", loaded}, {loaded, `{"testResults":[]}`}, {loaded, `{"testResults":[{"name":"a","status":"passed","assertionResults":[]}]}`}} {
		_, e = dockerGrade(context.Background(), challenge, "unused:local", nil, r, t.TempDir(), gradingScript)
		var ge gradeError
		if !errors.As(e, &ge) || ge.code != "invalid_test_report" {
			t.Fatalf("malformed report %+v: %v", r, e)
		}
	}
}

func TestSelfTestRequiresEveryFileLoaded(t *testing.T) {
	if e := requireAllLoaded("solution", gradingResult{3, 3, 6, 6, 0}); e != nil {
		t.Fatal(e)
	}
	e := requireAllLoaded("solution", gradingResult{0, 3, 0, 6, 9})
	if e == nil || !strings.Contains(e.Error(), "invalid_test_report") || !strings.Contains(e.Error(), "9 test file") {
		t.Fatalf("self-test accepted a reference that did not load: %v", e)
	}
}

// vitestCopyRunner runs the real grading script in a fresh copy of a webdev repo whose
// node_modules is linked in, so the same repo serves several patches.
type vitestCopyRunner struct{ repo string }

func (vitestCopyRunner) LookPath(string) error { return nil }
func (r vitestCopyRunner) Run(ctx context.Context, _ string, args []string, _ io.Reader, stdout, stderr io.Writer) error {
	var input string
	for _, arg := range args {
		if strings.HasPrefix(arg, "type=bind,src=") {
			input = strings.TrimSuffix(strings.TrimPrefix(arg, "type=bind,src="), ",dst=/input,readonly")
		}
	}
	work, e := os.MkdirTemp(filepath.Dir(input), "repo-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(work)
	if e = copyRelease(r.repo, work, mustReleaseFilesErr(r.repo)); e != nil {
		return e
	}
	if e = os.Symlink(filepath.Join(r.repo, "node_modules"), filepath.Join(work, "node_modules")); e != nil {
		return e
	}
	cmd := exec.CommandContext(ctx, "sh", "-c", gradingScript, "grader", input)
	cmd.Dir, cmd.Stdout, cmd.Stderr = work, stdout, stderr
	return cmd.Run()
}

func mustReleaseFilesErr(dir string) []string {
	files, _ := releaseFiles(dir)
	return files
}

// TestRealVitestSyntaxErrorIsNormalFailedGrade runs the real Vitest of a webdev challenge (set
// PUDDLE_VITEST_CHALLENGE to a webdev challenge such as abc-001 whose repo has node_modules): the
// reference still passes, and a patch that does not parse fails every test instead of being
// rejected as invalid_test_report.
func TestRealVitestSyntaxErrorIsNormalFailedGrade(t *testing.T) {
	dir := os.Getenv("PUDDLE_VITEST_CHALLENGE")
	if dir == "" {
		t.Skip("set PUDDLE_VITEST_CHALLENGE to a webdev challenge with repo/node_modules installed")
	}
	repo := filepath.Join(dir, "repo")
	reference, e := os.ReadFile(filepath.Join(dir, "secret/solution.patch"))
	if e != nil {
		t.Fatal(e)
	}
	// Break the file the reference fixes, which every test imports.
	target := ""
	for _, line := range strings.Split(string(reference), "\n") {
		if strings.HasPrefix(line, "+++ b/") {
			target = strings.TrimPrefix(line, "+++ b/")
			break
		}
	}
	source := filepath.Join(repo, target)
	broken := filepath.Join(t.TempDir(), "broken")
	original, e := os.ReadFile(source)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(broken, append(original, []byte("export const broken = (;\n")...), 0600); e != nil {
		t.Fatal(e)
	}
	syntaxError, _ := exec.Command("diff", "-u", "--label", "a/"+target, "--label", "b/"+target, source, broken).Output()
	if !bytes.Contains(syntaxError, []byte("+export const broken = (;")) {
		t.Fatalf("could not build the syntax-error patch: %s", syntaxError)
	}
	passing, e := dockerGrade(context.Background(), dir, "unused:local", reference, vitestCopyRunner{repo}, "", gradingScript)
	if e != nil || !passing.passed() || passing.NotLoaded != 0 || requireAllLoaded("solution", passing) != nil {
		t.Fatalf("reference: %+v %v", passing, e)
	}
	failing, e := dockerGrade(context.Background(), dir, "unused:local", syntaxError, vitestCopyRunner{repo}, t.TempDir(), gradingScript)
	if e != nil || failing.passed() || failing.PublicPassed != 0 || failing.HiddenPassed != 0 || failing.PublicTotal == 0 || failing.HiddenTotal == 0 || failing.NotLoaded == 0 {
		t.Fatalf("syntax error: %+v %v (reference %+v)", failing, e, passing)
	}
	t.Logf("reference %d/%d %d/%d; syntax error %d/%d %d/%d with %d test files not loaded", passing.PublicPassed, passing.PublicTotal, passing.HiddenPassed, passing.HiddenTotal, failing.PublicPassed, failing.PublicTotal, failing.HiddenPassed, failing.HiddenTotal, failing.NotLoaded)
}
