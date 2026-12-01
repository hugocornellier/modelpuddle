package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/testutil"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestPlayerResultDoesNotChangeToolOutput(t *testing.T) {
	for _, tc := range []struct {
		summary TestSummary
		want    string
	}{
		{TestSummary{Passed: 3, Total: 3}, "All 3 included tests passed"},
		{TestSummary{Passed: 2, Failed: 1, Total: 3}, "2 of 3 included tests passed"},
		{TestSummary{}, "Tests could not run"},
	} {
		if got := tc.summary.PlayerResult(); got != tc.want {
			t.Fatalf("player result %q, want %q", got, tc.want)
		}
	}
	s := TestSummary{Passed: 2, Failed: 1, Total: 3}
	if got := s.String(); got != "2 passed, 1 failed, 3 total" {
		t.Fatalf("tool output changed: %q", got)
	}
}

func TestRunTestsAndVerifyUsePinnedNodeFirst(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "runtime", "bin")
	badBin := filepath.Join(root, "ambient", "bin")
	scripts := filepath.Join(root, "challenge", "scripts")
	for _, dir := range []string{bin, badBin, scripts} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for path, version := range map[string]string{filepath.Join(bin, "node"): "v22.20.0", filepath.Join(badBin, "node"): "v20.19.2"} {
		if err := os.WriteFile(path, []byte("#!/bin/sh\necho "+version+"\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	runnerScript := "#!/bin/sh\nnode --version > \"$NODE_CAPTURE\"\n\"$(dirname \"$0\")/verify.sh\" > \"$VERIFY_CAPTURE\"\nprintf '%s' '{\"numPassedTests\":1,\"numFailedTests\":0,\"numTotalTests\":1,\"testResults\":[]}' > \"$VITEST_JSON_OUTPUT\"\n"
	if err := os.WriteFile(filepath.Join(scripts, "run-tests.sh"), []byte(runnerScript), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scripts, "verify.sh"), []byte("#!/bin/sh\nnode --version\n"), 0755); err != nil {
		t.Fatal(err)
	}
	nodeCapture, verifyCapture := filepath.Join(root, "node.txt"), filepath.Join(root, "verify.txt")
	t.Setenv("NODE_CAPTURE", nodeCapture)
	t.Setenv("VERIFY_CAPTURE", verifyCapture)
	t.Setenv("PATH", badBin+string(os.PathListSeparator)+os.Getenv("PATH"))
	cfg, err := harness.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	r := Runner{Challenge: challenge.Challenge{Dir: filepath.Join(root, "challenge"), RuntimeBin: bin}, Workspace: t.TempDir(), RunDir: t.TempDir(), Config: cfg}
	sum, err := r.RunTests(context.Background())
	if err != nil || !sum.AllPassed() {
		t.Fatalf("runner: %+v %v", sum, err)
	}
	for _, file := range []string{nodeCapture, verifyCapture} {
		b, err := os.ReadFile(file)
		if err != nil || string(b) != "v22.20.0\n" {
			t.Fatalf("%s used wrong Node: %q %v", file, b, err)
		}
	}
}

func fixture(t *testing.T) Runner {
	t.Helper()
	ws := t.TempDir()
	if e := os.Mkdir(filepath.Join(ws, "src"), 0755); e != nil {
		t.Fatal(e)
	}
	os.WriteFile(filepath.Join(ws, "src", "a.ts"), []byte("alpha\nbeta\nalpha\n"), 0644)
	os.WriteFile(filepath.Join(ws, "outside.ts"), []byte("alpha\n"), 0644)
	os.Symlink(t.TempDir(), filepath.Join(ws, "escape"))
	c, e := harness.LoadDefault()
	if e != nil {
		t.Fatal(e)
	}
	c.ToolOutputByteCaps["read_file"] = 100
	return Runner{Workspace: ws, RunDir: t.TempDir(), Config: c, Challenge: challenge.Challenge{Meta: challenge.Meta{AllowedPaths: []string{"src/"}}}}
}
func TestPathSafetyAndEdits(t *testing.T) {
	r := fixture(t)
	ctx := context.Background()
	for _, p := range []string{"/etc/passwd", "../a", "src/../outside.ts", "escape/file"} {
		if _, e := r.Call(ctx, "read_file", map[string]any{"path": p}); e == nil {
			t.Errorf("accepted %s", p)
		}
	}
	if _, e := r.Call(ctx, "edit_file", map[string]any{"path": "outside.ts", "old_text": "alpha", "new_text": "x"}); e == nil {
		t.Fatal("outside edit accepted")
	}
	if e := os.Symlink(filepath.Join(r.Workspace, "outside.ts"), filepath.Join(r.Workspace, "src", "leak.ts")); e != nil {
		t.Fatal(e)
	}
	if _, e := r.Call(ctx, "edit_file", map[string]any{"path": "src/leak.ts", "old_text": "alpha", "new_text": "x"}); e == nil {
		t.Fatal("symlink edit accepted")
	}
	p := filepath.Join(r.Workspace, "src", "a.ts")
	for _, tc := range []struct{ old, count string }{{"missing", "0"}, {"alpha", "2"}} {
		_, e := r.Call(ctx, "edit_file", map[string]any{"path": "src/a.ts", "old_text": tc.old, "new_text": "X"})
		if e == nil || !strings.Contains(e.Error(), tc.count) {
			t.Fatalf("count %s: %v", tc.count, e)
		}
		b, _ := os.ReadFile(p)
		if string(b) != "alpha\nbeta\nalpha\n" {
			t.Fatal("changed on failed edit")
		}
	}
	res, e := r.Call(ctx, "edit_file", map[string]any{"path": "src/a.ts", "old_text": "beta", "new_text": "fixed"})
	if e != nil || !res.Edited {
		t.Fatalf("edit: %+v %v", res, e)
	}
}
func TestDeterministicAndCaps(t *testing.T) {
	r := fixture(t)
	os.Remove(filepath.Join(r.Workspace, "escape"))
	ctx := context.Background()
	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"list_files", map[string]any{}, "outside.ts\nsrc/a.ts"},
		{"search", map[string]any{"text": "alpha"}, "outside.ts:1: alpha\nsrc/a.ts:1: alpha\nsrc/a.ts:3: alpha"},
		{"read_file", map[string]any{"path": "src/a.ts"}, "1: alpha\n2: beta\n3: alpha"},
	}
	for _, tc := range cases {
		one, e := r.Call(ctx, tc.name, tc.args)
		if e != nil {
			t.Fatal(e)
		}
		two, _ := r.Call(ctx, tc.name, tc.args)
		if one.Output != two.Output || one.Output != tc.want {
			t.Errorf("%s: %q / %q", tc.name, one.Output, tc.want)
		}
	}
	r.Config.ToolOutputByteCaps["read_file"] = 5
	res, _ := r.Call(ctx, "read_file", map[string]any{"path": "src/a.ts"})
	if len(res.Output) != 5 || !res.Truncated {
		t.Fatalf("cap: %+v", res)
	}
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"list_files", map[string]any{}},
		{"search", map[string]any{"text": "alpha"}},
	} {
		r.Config.ToolOutputByteCaps[tc.name] = 5
		got, e := r.Call(ctx, tc.name, tc.args)
		if e != nil || len(got.Output) != 5 || !got.Truncated {
			t.Fatalf("%s cap: %+v %v", tc.name, got, e)
		}
	}
}
func TestRootPathsListTheWorkspace(t *testing.T) {
	r := fixture(t)
	os.Remove(filepath.Join(r.Workspace, "escape"))
	ctx := context.Background()
	for _, p := range []any{nil, "", ".", "./", "./.", "src/.."} {
		args := map[string]any{}
		if p != nil {
			args["path"] = p
		}
		list, e := r.Call(ctx, "list_files", args)
		if p == "src/.." {
			if e == nil {
				t.Fatalf("list %q accepted", p)
			}
			continue
		}
		if e != nil || list.Output != "outside.ts\nsrc/a.ts" {
			t.Fatalf("list %v: %q %v", p, list.Output, e)
		}
		args["text"] = "beta"
		hits, e := r.Call(ctx, "search", args)
		if e != nil || hits.Output != "src/a.ts:2: beta" {
			t.Fatalf("search %v: %q %v", p, hits.Output, e)
		}
	}
	for _, p := range []string{"./src", "src/", "./src/"} {
		list, e := r.Call(ctx, "list_files", map[string]any{"path": p})
		if e != nil || list.Output != "src/a.ts" {
			t.Fatalf("list %q: %q %v", p, list.Output, e)
		}
	}
	for _, p := range []string{"/", "/workspace", "..", "../", "./..", "escape/.."} {
		if _, e := r.Call(ctx, "list_files", map[string]any{"path": p}); e == nil {
			t.Fatalf("list %q accepted", p)
		}
	}
}
func TestDirectoryAndMissingPathErrors(t *testing.T) {
	r := fixture(t)
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"read_file", map[string]any{"path": "src"}, "path is a directory; use list_files"},
		{"read_file", map[string]any{"path": "src/"}, "path is a directory; use list_files"},
		{"read_file", map[string]any{"path": "."}, "path is the workspace root, not a file"},
		{"read_file", map[string]any{"path": "src/missing.ts"}, "file not found"},
		{"edit_file", map[string]any{"path": "src/.", "old_text": "a", "new_text": "b"}, "edit outside allowed paths; editable: src/"},
		{"list_files", map[string]any{"path": "test"}, `cannot list path "test": not found`},
		{"search", map[string]any{"path": "test", "text": "x"}, `cannot search path "test": not found`},
	} {
		_, e := r.Call(ctx, tc.name, tc.args)
		if e == nil || !strings.Contains(e.Error(), tc.want) {
			t.Errorf("%s %v: %v, want %q", tc.name, tc.args, e, tc.want)
		}
	}
	if e := os.Mkdir(filepath.Join(r.Workspace, "src", "sub"), 0755); e != nil {
		t.Fatal(e)
	}
	_, e := r.Call(ctx, "edit_file", map[string]any{"path": "src/sub", "old_text": "a", "new_text": "b"})
	if e == nil || !strings.Contains(e.Error(), "path is a directory") {
		t.Fatalf("edit on a directory: %v", e)
	}
}
func TestNormalize(t *testing.T) {
	b, e := os.ReadFile("testdata/vitest.json")
	if e != nil {
		t.Fatal(e)
	}
	s, e := Normalize(b)
	if e != nil {
		t.Fatal(e)
	}
	if got := s.String(); got != "2 passed, 1 failed, 3 total\none request: AssertionError: expected one" {
		t.Fatal(got)
	}
}
func TestNormalizeSuiteError(t *testing.T) {
	b, e := os.ReadFile("testdata/vitest-suite-error.json")
	if e != nil {
		t.Fatal(e)
	}
	s, e := Normalize(b)
	if e != nil {
		t.Fatal(e)
	}
	if got := s.String(); got != "0 passed, 0 failed, 0 total, 1 suite error(s)\none-request.test.tsx: Transform failed with 2 errors:" {
		t.Fatal(got)
	}
}
func TestNormalizeBuggyRepo(t *testing.T) {
	b, e := os.ReadFile("testdata/vitest-buggy-repo.json")
	if e != nil {
		t.Fatal(e)
	}
	s, e := Normalize(b)
	if e != nil {
		t.Fatal(e)
	}
	want := "2 passed, 1 failed, 3 total\nmakes exactly one request after the page settles: AssertionError: expected \"vi.fn()\" to be called 1 times, but got 3 times"
	if s.SuiteErrors != 0 || s.String() != want {
		t.Fatalf("suite errors=%d; summary=%q", s.SuiteErrors, s.String())
	}
}

// TestNormalizeKeepsFailureDetail covers the reporters' real message shapes: the line that
// says what went wrong is rarely the first one.
func TestNormalizeKeepsFailureDetail(t *testing.T) {
	report := func(title, message string) []byte {
		b, e := json.Marshal(map[string]any{"numPassedTests": 0, "numFailedTests": 1, "numTotalTests": 1, "testResults": []any{map[string]any{"name": "/tmp/x/suite", "assertionResults": []any{map[string]any{"fullName": title, "status": "failed", "failureMessages": []string{message}}}}}})
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	cases := []struct{ name, title, message, want string }{
		{"flutter", "added item appears in the list",
			"Test failed. See exception logs above.\nThe test description was: added item appears in the list\n\x1b[31m══╡ EXCEPTION CAUGHT BY FLUTTER TEST FRAMEWORK ╞══════════════════════════════════\x1b[0m\nThe following TestFailure was thrown running a test:\nExpected: exactly one matching candidate\n  Actual: _TextWidgetFinder:<Found 0 widgets with text \"milk\": []>\n   Which: means none were found but one was expected\n\nWhen the exception was thrown, this was the stack:\n#4      main.<anonymous closure> (file:///private/var/folders/x/puddle-flutter.1/repo/test/challenge_test.dart:14:5)\n<asynchronous suspension>\n",
			"added item appears in the list: Test failed. See exception logs above.\n  The test description was: added item appears in the list\n  ══╡ EXCEPTION CAUGHT BY FLUTTER TEST FRAMEWORK ╞═══\n  The following TestFailure was thrown running a test:\n  Expected: exactly one matching candidate\n    Actual: _TextWidgetFinder:<Found 0 widgets with text \"milk\": []>\n     Which: means none were found but one was expected"},
		{"go", "TestSecondPage",
			"=== RUN   TestSecondPage\n    todos_test.go:14: Page(2, 3) = [4 5 6], want [3 4 5]\n--- FAIL: TestSecondPage (0.00s)",
			"TestSecondPage:     todos_test.go:14: Page(2, 3) = [4 5 6], want [3 4 5]"},
		{"go build", "go test",
			"No tests discovered or go test failed: # example.com/todos [example.com/todos.test]\n./todos.go:9:2: declared and not used: start\nFAIL\texample.com/todos [build failed]",
			"go test: No tests discovered or go test failed: # example.com/todos [example.com/todos.test]\n  ./todos.go:9:2: declared and not used: start\n  FAIL\texample.com/todos [build failed]"},
		{"dart expect", "formats hours",
			"Expected: '1:05:09'\n  Actual: '65:09'\n   Which: is different.\n\npackage:matcher expect\ntest/challenge_test.dart 6:5  main.<fn>\n",
			"formats hours: Expected: '1:05:09'\n    Actual: '65:09'\n     Which: is different."},
		{"dart load", "loading /private/var/folders/x/puddle-dart.2/repo/test/challenge_test.dart",
			"Failed to load \"/private/var/folders/x/puddle-dart.2/repo/test/challenge_test.dart\":\nlib/format_duration.dart:5:10: Error: Expected ';' after this.\n  return x\n         ^",
			"loading <path>/challenge_test.dart: Failed to load \"<path>/challenge_test.dart\":\n  lib/format_duration.dart:5:10: Error: Expected ';' after this.\n    return x\n           ^"},
		{"vitest", "makes one request",
			"AssertionError: expected \"vi.fn()\" to be called 1 times, but got 3 times\n    at /tmp/w/tests/one-request.test.tsx:40:21\n    at processTicksAndRejections (node:internal/process/task_queues:95:5)",
			"makes one request: AssertionError: expected \"vi.fn()\" to be called 1 times, but got 3 times"},
	}
	for _, c := range cases {
		s, e := Normalize(report(c.title, c.message))
		if e != nil {
			t.Fatalf("%s: %v", c.name, e)
		}
		if got := strings.TrimPrefix(s.String(), "0 passed, 1 failed, 1 total\n"); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// TestFailureTextCaps keeps a long failure to failureLines lines and failureBytes bytes.
func TestFailureTextCaps(t *testing.T) {
	var many []string
	for i := range 40 {
		many = append(many, fmt.Sprintf("line %d", i))
	}
	got := strings.Split(failureText(strings.Join(many, "\n")), "\n")
	if len(got) != failureLines+1 || got[failureLines] != "  ..." || got[0] != "line 0" {
		t.Fatalf("line cap: %q", got)
	}
	long := failureText(strings.Repeat("é", failureBytes))
	if !utf8.ValidString(long) || !strings.HasSuffix(long, "...") || len(long) > failureBytes+3 {
		t.Fatalf("byte cap: %d bytes, valid %v", len(long), utf8.ValidString(long))
	}
	if got := failureText("x\n" + strings.Repeat("y", failureBytes)); got != "x\n  ..." {
		t.Fatalf("byte cap after the first line: %q", got)
	}
}

func TestBuggyRepoPublicToolSummary(t *testing.T) {
	c, e := challenge.Load(testutil.PatientChallenge(t, "../../../challenges/abc-001"))
	if e != nil {
		t.Fatal(e)
	}
	cfg, e := harness.LoadDefault()
	if e != nil {
		t.Fatal(e)
	}
	run, ws, e := c.CreateRun(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	r := Runner{Challenge: c, Workspace: ws, RunDir: run, Config: cfg}
	result, e := r.Call(context.Background(), "run_tests", map[string]any{})
	if e != nil {
		t.Fatal(e)
	}
	if result.Test == nil || result.Test.SuiteErrors != 0 || result.Test.Passed != 2 || result.Test.Failed != 1 {
		t.Fatalf("summary: %+v", result.Test)
	}
	t.Logf("tool output: %s", result.Output)
}

// Models often send line numbers as strings or as whole floats; other tool-calling frameworks
// take those, so read_file does too, and still refuses anything that is not a whole number.
func TestReadFileLineArgumentsAcceptStringsAndWholeFloats(t *testing.T) {
	r := fixture(t)
	ctx := context.Background()
	for _, start := range []any{float64(2), "2", " 2 ", "2.0", float64(2.0), 2, json.Number("2")} {
		res, e := r.Call(ctx, "read_file", map[string]any{"path": "src/a.ts", "start_line": start, "end_line": "2"})
		if e != nil || res.Output != "2: beta" {
			t.Errorf("start_line %#v: %q %v", start, res.Output, e)
		}
	}
	for _, bad := range []any{"two", "2.5", float64(2.5), "", true, nil, []any{2}, "NaN", "Inf", "1e300"} {
		_, e := r.Call(ctx, "read_file", map[string]any{"path": "src/a.ts", "start_line": bad})
		if e == nil || !strings.Contains(e.Error(), "start_line must be an integer, not ") {
			t.Errorf("start_line %#v accepted: %v", bad, e)
		}
	}
}

// RunTests creates the report file before the runner starts, so a runner that writes nothing
// leaves an empty file: that must read as "no report" with the end of the runner's output,
// not as a JSON parse error.
func TestRunTestsWithoutReport(t *testing.T) {
	cfg, err := harness.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("x", 3000)
	for _, tc := range []struct{ name, script, want, notWant string }{
		{"empty report", "#!/bin/sh\necho 'SyntaxError: Unexpected token' >&2\nexit 1\n", "the test runner produced no report (exit status 1). The end of its output:\nSyntaxError: Unexpected token", ""},
		{"removed report", "#!/bin/sh\nrm -f \"$VITEST_JSON_OUTPUT\"\necho boom\n", "the test runner produced no report (exit status 0). The end of its output:\nboom", ""},
		{"blank report", "#!/bin/sh\nprintf '\\n' > \"$VITEST_JSON_OUTPUT\"\nexit 1\n", "the test runner produced no report (exit status 1) and printed nothing", ""},
		{"long output", "#!/bin/sh\necho start-" + long + "\necho last-line\nexit 1\n", "\n..." + strings.Repeat("x", 1490) + "\nlast-line", "start-"},
	} {
		dir := filepath.Join(t.TempDir(), "challenge")
		if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "scripts", "run-tests.sh"), []byte(tc.script), 0755); err != nil {
			t.Fatal(err)
		}
		r := Runner{Challenge: challenge.Challenge{Dir: dir}, Workspace: t.TempDir(), RunDir: t.TempDir(), Config: cfg}
		_, err := r.RunTests(context.Background())
		if err == nil || !strings.Contains(err.Error(), tc.want) || (tc.notWant != "" && strings.Contains(err.Error(), tc.notWant)) || strings.Contains(err.Error(), "JSON") {
			t.Errorf("%s: %v", tc.name, err)
		}
		if err != nil && len(err.Error()) > 1700 {
			t.Errorf("%s: %d bytes", tc.name, len(err.Error()))
		}
		res, err := r.Call(context.Background(), "run_tests", nil)
		if err == nil || res.Test != nil {
			t.Errorf("%s: run_tests must fail without a summary: %+v %v", tc.name, res, err)
		}
	}
}

// A call that leaves out a required argument is told which one, which arguments the tool
// requires, and what the missing one is, from the harness's own tool descriptions.
func TestMissingRequiredArgumentNamesToolAndArgument(t *testing.T) {
	r := fixture(t)
	ctx := context.Background()
	for _, tc := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"edit_file", map[string]any{"old_text": "beta", "new_text": "x"}, `missing path: edit_file requires path, old_text and new_text. path: Relative path under src/.`},
		{"edit_file", map[string]any{"path": "src/a.ts", "new_text": "x"}, `missing old_text: edit_file requires path, old_text and new_text. old_text: Exact existing text, without the "N: " line numbers read_file shows.`},
		{"edit_file", map[string]any{"path": "src/a.ts", "old_text": "beta"}, `missing new_text: edit_file requires path, old_text and new_text. new_text: Replacement text.`},
		{"read_file", map[string]any{}, `missing path: read_file requires path. path: Relative file path.`},
		{"search", map[string]any{"path": "src"}, `missing text: search requires text. text: Literal text to find.`},
	} {
		_, e := r.Call(ctx, tc.tool, tc.args)
		if e == nil || e.Error() != tc.want {
			t.Errorf("%s %v: %v", tc.tool, tc.args, e)
		}
	}
	requireFile(t, filepath.Join(r.Workspace, "src", "a.ts"), "alpha\nbeta\nalpha\n")
	// The bench harness's own descriptions are used, and a tool the config does not
	// describe keeps the plain error.
	c, err := harness.ForBench(harness.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	r.Config = c
	if _, e := r.Call(ctx, "read_file", map[string]any{}); e == nil || e.Error() != "missing path: read_file requires path. path: File path relative to the workspace root." {
		t.Fatalf("bench read_file: %v", e)
	}
	r.Config.Tools = nil
	if _, e := r.Call(ctx, "read_file", map[string]any{}); e == nil || e.Error() != "missing path" {
		t.Fatalf("undescribed read_file: %v", e)
	}
}
