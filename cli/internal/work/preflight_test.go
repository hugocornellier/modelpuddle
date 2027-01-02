package work

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// projects has one project of each kind below the top folder, and none in it.
var projects = map[string]string{
	"readme.txt":           "Hello.\n",
	"server/go.mod":        "module example.com/server\n\ngo 1.27\n",
	"server/a_test.go":     "package server\n\nimport \"testing\"\n\nfunc TestRows(t *testing.T) {}\n",
	"server/sub/s.go":      "package sub\n",
	"crate/Cargo.toml":     "[package]\nname = \"crate1\"\n",
	"crate/src/lib.rs":     "pub fn a() {}\n",
	"crate/tests/one.rs":   "#[test]\nfn t() {}\n",
	"web/package.json":     "{\"name\":\"web\"}\n",
	"web/test/a.test.js":   "require('node:test')('a', () => {})\n",
	"app/pubspec.yaml":     "name: app\n",
	"app/test/a_test.dart": "void main() {}\n",
	"py/tests/test_a.py":   "def test_a():\n    pass\n",
	"tools/check.sh":       "exit 1\n",
}

// What the tools print, as seen on the CI runners (Go 1.27, Cargo, npm 10, Node 22, pytest 9, Dart 3).
const (
	goNoModule    = "go: cannot find main module, but found .git/config in .\n\tto create a module there, run:\n\tgo mod init"
	goNoPattern   = "# ./...\npattern ./...: directory prefix . does not contain main module or its selected dependencies\nFAIL\t./... [setup failed]\nFAIL"
	goOther       = "# ./server\nmain module (example.com/root) does not contain package example.com/root/server\nFAIL\t./server [setup failed]\nFAIL"
	cargoNone     = "error: could not find `Cargo.toml` in `.` or any parent directory"
	npmNone       = "npm error code ENOENT\nnpm error syscall open\nnpm error path package.json\nnpm error errno -2\nnpm error enoent Could not read package.json: Error: ENOENT: no such file or directory, open 'package.json'\nnpm error enoent This is related to npm not being able to find a file."
	yarnNone      = "yarn run v1.22.22\nerror Couldn't find a package.json file in \".\"\ninfo Visit https://yarnpkg.com/en/docs/cli/run for documentation about this command."
	dartNone      = "No pubspec.yaml file found - run this command in your project folder."
	pytestNothing = "============================= test session starts ==============================\ncollected 1 item / 1 deselected / 0 selected\n\n============================ 1 deselected in 0.01s ============================="
	pytestNoFile  = "ERROR: file or directory not found: tests/test_a.py\n\n============================= test session starts ==============================\ncollected 0 items\n\n============================ no tests ran in 0.01s ============================="
)

type preflightCase struct {
	name, check string
	out         string // what the fake tool prints
	code        int    // and its exit code
	files       map[string]string
	brief       string
	kind        string // empty: an ordinary failure, nothing is reported
	end         bool
	reason      string // a part of it
}

// runPreflight runs a job with this check and proves what comes of it: an ended job never
// asked the model, and in any other the model was asked and read the warning.
func runPreflight(t *testing.T, c preflightCase) {
	t.Helper()
	files := c.files
	if files == nil {
		files = projects
	}
	repo := newRepo(t, files)
	res, e := runSteps(t, Job{Repo: repo, Brief: c.brief, Check: strings.ReplaceAll(c.check, "REPO", repo)},
		use("edit_file", "path", "readme.txt", "old_text", "Hello", "new_text", "World"))
	want := StatusFail
	switch {
	case c.end:
		want = StatusBadCheck
	case c.code == 0 && c.out != "" || res.CheckBefore != nil && res.CheckBefore.Pass:
		want = StatusPass
	}
	wantStatus(t, res, want)
	if (e.count() == 0) != c.end {
		t.Errorf("the model got %d requests", e.count())
	}
	if c.end && (res.CheckBefore == nil || res.CheckBefore.Pass || res.CheckAfter != nil || len(res.Files) != 0 || res.Patch != "" || res.LocalTokens != 0 || !strings.Contains(res.Error, res.Preflight.Reason)) {
		t.Errorf("an ended job: %s", res.Line())
	}
	if c.kind == "" {
		if res.Preflight != nil {
			t.Errorf("an ordinary failure has a preflight: %s", res.Line())
		}
		if strings.Contains(e.last(1), "Note on this run") {
			t.Errorf("the model read a note: %s", e.last(1))
		}
		return
	}
	if res.Preflight == nil || res.Preflight.Kind != c.kind || !strings.Contains(res.Preflight.Reason, c.reason) {
		t.Fatalf("want %s with %q: %s", c.kind, c.reason, res.Line())
	}
	if first, _, _ := strings.Cut(c.out, "\n"); !strings.HasPrefix(res.Preflight.Output, first) {
		t.Errorf("the output does not begin with %q: %s", first, res.Line())
	}
	if !c.end {
		contains(t, e.last(1), "Note on this run: "+res.Preflight.Reason)
	}
	log, err := os.ReadFile(res.Log)
	if err != nil {
		t.Fatal(err)
	}
	contains(t, string(log), "preflight: "+c.kind+": ")
}

// TestEditPreflightOfTestTools runs checks with fake test tools, which print what the real ones do.
func TestEditPreflightOfTestTools(t *testing.T) {
	bin := t.TempDir()
	for _, tool := range []string{"go", "cargo", "pytest", "python3", "npm", "yarn", "node", "npx", "dart", "flutter"} {
		put(t, bin, tool, "#!/bin/sh\nprintf '%s\\n' \"$FAKE_OUTPUT\"\nexit \"$FAKE_CODE\"\n")
		if err := os.Chmod(filepath.Join(bin, tool), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(filepath.ListSeparator)+os.Getenv("PATH"))
	rootModule := map[string]string{"go.mod": "module example.com/root\n", "readme.txt": "Hello.\n", "server/go.mod": "module example.com/server\n", "server/s.go": "package server\n"}
	workspace := map[string]string{"go.work": "go 1.27\n", "readme.txt": "Hello.\n", "server/go.mod": "module example.com/server\n", "server/s.go": "package server\n"}
	for _, c := range []preflightCase{
		// The check runs above the project that it names.
		{name: "go package", check: "go test ./server -run 'TestRows|TestBoardSize'", out: goNoModule, code: 1, kind: faultWrongFolder, end: true, reason: "./server belongs to the Go module in server/"},
		{name: "go package below the module", check: `GOPROXY=off go test -count=1 -run "^TestRows$" ./server/sub/... 2>&1`, out: goNoModule, code: 1, kind: faultWrongFolder, end: true, reason: "the Go module in server/"},
		{name: "go test name", check: "env GOPROXY=off go test -run '^(TestNew|TestRows)$' ./...", out: goNoPattern, code: 1, kind: faultWrongFolder, end: true, reason: "TestRows belongs to the Go module in server/"},
		{name: "go package of another module", check: "go test ./server", out: goOther, code: 1, files: rootModule, kind: faultWrongFolder, end: true, reason: "./server belongs to"},
		{name: "go vet first", check: "go vet ./server && go test ./server", out: goNoModule, code: 1, kind: faultWrongFolder, end: true},
		{name: "cargo package", check: "cargo test -p crate1", out: cargoNone, code: 101, kind: faultWrongFolder, end: true, reason: "the package crate1 belongs to the Cargo package in crate/"},
		{name: "cargo test target", check: "cargo test --quiet --test one", out: cargoNone, code: 101, kind: faultWrongFolder, end: true, reason: "the test target one"},
		{name: "npm file", check: "npm test -- web/test/a.test.js", out: npmNone, code: 254, kind: faultWrongFolder, end: true, reason: "web/test/a.test.js belongs to the Node package in web/"},
		{name: "yarn file", check: "yarn test web/test/a.test.js", out: yarnNone, code: 1, kind: faultWrongFolder, end: true},
		{name: "dart file", check: "dart test app/test/a_test.dart", out: dartNone, code: 65, kind: faultWrongFolder, end: true, reason: "app/test/a_test.dart belongs to the Dart package in app/"},
		{name: "flutter file", check: "flutter test app/test/a_test.dart", out: "Error: No pubspec.yaml file found.\nThis command should be run from the root of your Flutter project.", code: 1, kind: faultWrongFolder, end: true},
		{name: "pytest is missing", check: "python3 -m pytest -q py", out: "/usr/bin/python3: No module named pytest", code: 1, kind: faultMissingProgram, end: true, reason: "pytest is not installed for python3"},

		// The same words where a change can help, or may be meant: the job goes on.
		{name: "go without a name", check: "go test ./...", out: goNoPattern, code: 1, kind: faultNoManifest, reason: "the repository has server/go.mod"},
		{name: "go new package", check: "go test ./newpkg", out: goNoModule, code: 1, kind: faultNoManifest},
		{name: "brief about go.mod", check: "go test ./server", out: goNoModule, code: 1, brief: "Add a go.mod at the top.", kind: faultNoManifest},
		{name: "brief about a workspace", check: "go test ./server", out: goNoModule, code: 1, brief: "Make this a Go workspace.", kind: faultNoManifest},
		{name: "brief that merges modules", check: "go test ./server", out: goNoModule, code: 1, brief: "Merge the server module into the top folder.", kind: faultNoManifest},
		{name: "brief that sets up a project", check: "npm test -- web/test/a.test.js", out: npmNone, code: 254, brief: "Set up npm at the top, with one test script.", kind: faultNoManifest},
		{name: "brief that names the module", check: "go test ./server", out: goNoModule, code: 1, brief: "Cut the rows. The Go module is in server/.", kind: faultWrongFolder, end: true},
		{name: "go with a workspace file", check: "go test ./server", out: "directory server is contained in a module that is not one of the workspace modules listed in go.work. You can add the module to the workspace using:\n\tgo work use server", code: 1, files: workspace, kind: faultMissingTarget},
		{name: "another command first", check: "go generate . && go test ./server", out: goNoModule, code: 1, kind: faultNoManifest},
		{name: "another tool inside", check: "npm test -- ./server", out: goNoModule, code: 1, kind: faultNoManifest},
		{name: "a pipe", check: "go test ./server | tail -5; exit 1", out: goNoModule, code: 1, kind: faultNoManifest},
		{name: "a subshell", check: "(go test ./server)", out: goNoModule, code: 1, kind: faultNoManifest},
		{name: "a variable", check: "go test ./server -run $NAME", out: goNoModule, code: 1, kind: faultNoManifest},
		{name: "cargo without a name", check: "cargo test", out: cargoNone, code: 101, kind: faultNoManifest, reason: "crate/Cargo.toml"},
		{name: "cargo new package", check: "cargo test -p crate2", out: cargoNone, code: 101, kind: faultNoManifest},
		{name: "npm without a name", check: "npm test", out: npmNone, code: 254, kind: faultNoManifest, reason: "web/package.json"},
		{name: "npm script with a folder's name", check: "npm run web", out: npmNone, code: 254, kind: faultNoManifest},
		{name: "dart without a name", check: "dart test", out: dartNone, code: 65, kind: faultNoManifest, reason: "app/pubspec.yaml"},

		// What the check names is not there: the model may be about to write it.
		{name: "go no folder", check: "cd server && go test ./nope", out: "# ./nope\nstat server/nope: directory not found\nFAIL\t./nope [setup failed]\nFAIL", code: 1, kind: faultMissingTarget, reason: "stat server/nope: directory not found"},
		{name: "go no package", check: "cd server && go test nope", out: "# nope\npackage nope is not in std (/opt/go/src/nope)\nFAIL\tnope [setup failed]", code: 1, kind: faultMissingTarget},
		{name: "cargo no target", check: "cd crate && cargo test --test nope", out: "error: no test target named `nope` in default-run packages", code: 101, kind: faultMissingTarget},
		{name: "cargo no package", check: "cd crate && cargo test -p nope", out: "error: package ID specification `nope` did not match any packages", code: 101, kind: faultMissingTarget},
		{name: "cargo no command", check: "cd crate && cargo nextest run", out: "error: no such command: `nextest`", code: 101, kind: faultMissingTarget},
		{name: "pytest no file", check: "pytest tests/test_a.py", out: pytestNoFile, code: 4, kind: faultMissingTarget, reason: "the repository has py/tests/test_a.py"},
		{name: "pytest no test", check: "pytest py/tests/test_a.py::test_b", out: "ERROR: not found: py/tests/test_a.py::test_b\n(no match in any of [<Module test_a.py>])", code: 4, kind: faultMissingTarget},
		{name: "npm no script", check: "cd web && npm test", out: "npm error Missing script: \"test\"\nnpm error\nnpm error To see a list of scripts, run:", code: 1, kind: faultMissingTarget},
		{name: "node no test file", check: "node --test nope/x.test.js", out: "Could not find 'nope/x.test.js'", code: 1, kind: faultMissingTarget},
		{name: "node no script", check: "node nope.js", out: "node:internal/modules/cjs/loader:1386\n  throw err;\n  ^\n\nError: Cannot find module '/x/nope.js'", code: 1, kind: faultMissingTarget},
		{name: "dart no file", check: "cd app && dart test test/nope_test.dart", out: "00:00 +0 -1: loading test/nope_test.dart [E]\nFailed to load \"test/nope_test.dart\": Does not exist.", code: 1, kind: faultMissingTarget},

		// No test ran.
		{name: "pytest nothing selected", check: "pytest py -k zzz", out: pytestNothing, code: 5, kind: faultNoTests},
		{name: "dart nothing selected", check: "cd app && dart test -n zzz", out: "0 tests passed.\nNo tests match regular expression \"zzz\".", code: 79, kind: faultNoTests},
		{name: "jest found nothing", check: "cd web && npx jest zzz", out: "No tests found, exiting with code 1", code: 1, kind: faultNoTests},
		{name: "go passes without a test", check: "cd server && go test -run TestNope ./...", out: "ok  \texample.com/server\t0.002s [no tests to run]\n?   \texample.com/server/sub\t[no test files]", kind: faultNoTests, reason: "no tests to run"},
		{name: "go passes without a test in one package", check: "cd server && go test -run TestNope .", out: "ok  \texample.com/server\t0.002s [no tests to run]", kind: faultNoTests},
		{name: "cargo passes without a test", check: "cd crate && cargo test zzz", out: "running 0 tests\n\ntest result: ok. 0 passed; 0 failed\n\nrunning 0 tests", kind: faultNoTests},
		{name: "node passes without a test", check: "cd web && node --test", out: "TAP version 13\n1..0\n# tests 0\n# pass 0", kind: faultNoTests},

		// The check passes before the work.
		{name: "go passes", check: "cd server && go test ./...", out: "ok  \texample.com/server\t0.002s\n?   \texample.com/server/sub\t[no test files]", kind: faultAlreadyPasses},
		{name: "cargo passes", check: "cd crate && cargo test", out: "running 0 tests\n\nrunning 3 tests\ntest a ... ok", kind: faultAlreadyPasses},

		// Ordinary failures: the work is not done yet.
		{name: "go does not build", check: "cd server && go test ./...", out: "# example.com/server [example.com/server.test]\n./a_test.go:9:2: undefined: sizeRows\nFAIL\texample.com/server [build failed]\nFAIL", code: 1},
		{name: "go import is missing", check: "go -C server test ./...", out: "# example.com/server\na.go:3:8: package example.com/server/new is not in std (/opt/go/src/example.com/server/new)\nb.go:4:2: no required module provides package example.com/x; to add it:\n\tgo get example.com/x\nFAIL\texample.com/server [setup failed]", code: 1},
		{name: "go test fails", check: "cd server && go vet . && go test -run '^(TestA|TestB)$' .", out: "--- FAIL: TestA (0.00s)\n    a_test.go:8: got 1, want 2\nFAIL\nexit status 1\nFAIL\texample.com/server\t0.2s", code: 1},
		{name: "cargo does not build", check: "cd crate && cargo test", out: "   Compiling crate1 v0.1.0\nerror[E0432]: unresolved import `crate1::new`\n --> tests/one.rs:1:5\nerror: could not compile `crate1` (test \"one\") due to 1 previous error", code: 101},
		{name: "pytest import fails", check: "cd py && pytest", out: "collected 0 items / 1 error\n\n==================================== ERRORS ====================================\nE   ModuleNotFoundError: No module named 'new'\n=========================== short test summary info ============================\nERROR tests/test_a.py", code: 2},
		{name: "node import fails", check: "cd web && node --test", out: "# Error: Cannot find module '../src/new.js'\n# tests 1\n# fail 1\nError: Cannot find module '../src/new.js'", code: 1},
		{name: "dart import fails", check: "cd app && dart test", out: "00:00 +0 -1: loading test/a_test.dart [E]\n  Failed to load \"test/a_test.dart\":\n  test/a_test.dart:1:8: Error: Error when reading 'lib/new.dart': No such file or directory", code: 1},
		{name: "npm test fails", check: "cd web && npm test", out: "> web@1.0.0 test\n> node --test\n\n# tests 4\n# pass 3\n# fail 1", code: 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("FAKE_OUTPUT", c.out)
			t.Setenv("FAKE_CODE", fmt.Sprint(c.code))
			runPreflight(t, c)
		})
	}
}

// TestEditPreflightOfTheShell has checks that fail in the shell itself.
func TestEditPreflightOfTheShell(t *testing.T) {
	t.Parallel()
	for _, c := range []preflightCase{
		{name: "no program", check: "puddle-no-such-tool --all", kind: faultMissingProgram, end: true, reason: "puddle-no-such-tool is not installed"},
		{name: "no program after cd", check: "cd server && CI=1 puddle-no-such-tool && true", kind: faultMissingProgram, end: true},
		{name: "no program with env", check: "env CI=1 puddle-no-such-tool", kind: faultMissingProgram, end: true},
		{name: "own PATH", check: "PATH=./tools:$PATH puddle-no-such-tool", kind: faultMissingProgram},
		{name: "no program later", check: "true && puddle-no-such-tool", kind: faultMissingProgram},
		{name: "no program inside a script", check: "sh tools/run.sh", files: map[string]string{"readme.txt": "Hello.\n", "tools/run.sh": "puddle-no-such-tool\n"}, kind: faultMissingProgram},
		{name: "not executable", check: "./tools/check.sh", kind: faultNotExecutable, end: true, reason: "for example sh ./tools/check.sh"},
		{name: "not executable after cd", check: "cd tools && ./check.sh", kind: faultNotExecutable, end: true},
		{name: "a folder as a program", check: "./tools", kind: faultNotExecutable},
		{name: "a script to be written", check: "./tools/new.sh", kind: faultMissingTarget, reason: "start it with its interpreter"},
		{name: "sh without the script", check: "sh check.sh", kind: faultMissingTarget, reason: "the repository has tools/check.sh"},
		{name: "own repository", check: "cd REPO/server && false", kind: faultOtherFolder, end: true, reason: "is made in a copy"},
		{name: "own repository with quotes", check: `cd "REPO" && false`, kind: faultOtherFolder, end: true},
		{name: "own repository passes", check: "cd REPO && true", kind: faultOtherFolder},
		{name: "a file of the own repository", check: "grep -q World REPO/readme.txt", kind: faultOtherFolder},
		{name: "no folder outside", check: "cd /puddle-no-such-folder/x && false", kind: faultMissingFolder, end: true},
		{name: "no folder beside it", check: "cd ../puddle-no-such-folder && false", kind: faultMissingFolder, end: true},
		{name: "no folder inside", check: "cd sub && false", kind: faultMissingFolder, reason: "the repository has server/sub"},
		{name: "a folder outside", check: "cd / && false"},
		{name: "a test fails", check: "grep -q Bye readme.txt"},
		{name: "a script fails", check: "sh tools/check.sh"},
		{name: "a test passes", check: "true", kind: faultAlreadyPasses},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			runPreflight(t, c)
		})
	}
}

// TestEditPreflightWithGo has the check that cost a real job its 20 minutes, with the real go.
func TestEditPreflightWithGo(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"readme.txt": "Hello.\n", "server/go.mod": "module example.com/server\n\ngo 1.21\n", "server/a.go": "package server\n\nfunc A() int { return 1 }\n",
		"server/a_test.go": "package server\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {\n\tif A() != 2 {\n\t\tt.Fatal(A())\n\t}\n}\n",
	}
	runPreflight(t, preflightCase{check: "go test ./server -run 'TestA|TestB'", files: files, kind: faultWrongFolder, end: true, reason: "./server belongs to the Go module in server/"})
	runPreflight(t, preflightCase{check: "go test ./...", files: files, kind: faultNoManifest})
	runPreflight(t, preflightCase{check: "cd server && go test ./nope", files: files, kind: faultMissingTarget})
	// The corrected check is an ordinary failure, and the job does its work.
	res, _ := runSteps(t, Job{Repo: newRepo(t, files), Check: "cd server && go test . -run 'TestA|TestB'"},
		use("edit_file", "path", "server/a.go", "old_text", "return 1", "new_text", "return 2"), use("run_tests"))
	wantStatus(t, res, StatusPass)
	if res.Preflight != nil {
		t.Errorf("the corrected check: %s", res.Line())
	}
}

// A check that was stopped at its time limit says nothing, whatever it had printed.
func TestEditPreflightOfAStoppedCheck(t *testing.T) {
	t.Parallel()
	r := jobRun{Job: Job{Check: "cd /puddle-no-such-folder && false"}, w: &workcopy{repo: repo{dir: t.TempDir()}, src: t.TempDir()}}
	if p, end := r.preflight(outcome{stopped: true, code: -1, output: goNoModule}); p != nil || end {
		t.Errorf("%+v, %v", p, end)
	}
}

func TestEditPreflightReadsTheShell(t *testing.T) {
	t.Parallel()
	for text, want := range map[string][][]string{
		`go test ./a -run 'A|B' 2>&1`:        {{"go", "test", "./a", "-run", "A|B"}},
		`cd "my dir" && npm test -- a\ b ''`: {{"cd", "my dir"}, {"npm", "test", "--", "a b", ""}},
		`x "^(A|B)$" "a\"b" 'c'd`:            {{"x", "^(A|B)$", `a"b`, "cd"}},
		"a; b":                               nil,
		"a | b":                              nil,
		"a || b":                             nil,
		"a & b":                              nil,
		"a &&":                               nil,
		"&& a":                               nil,
		"a > b":                              nil,
		"a 2> b":                             nil,
		"a\nb":                               nil,
		"(a)":                                nil,
		"a $B":                               nil,
		`a "$B"`:                             nil,
		`a "$(b)"`:                           nil,
		"a `b`":                              nil,
		"a *.go":                             nil,
		"cd ~/x && a":                        nil,
		`a "b`:                               nil,
		"a 'b":                               nil,
		"":                                   nil,
	} {
		if got, ok := splitShell(text); ok != (want != nil) || ok && !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %q, %v, want %q", text, got, ok, want)
		}
	}
}

func TestEditPreflightFitsInTheLine(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{"long": strings.Repeat("é \"x\"\n", 400), "control characters": strings.Repeat("\x01", 5000)} {
		p := &Preflight{Kind: faultWrongFolder, Reason: cutText(text, reasonBytes), Output: firstLines(text)}
		if len(p.Output) > preflightOutput || strings.Count(p.Output, "\n") >= preflightLines {
			t.Errorf("%s: the first lines: %q", name, p.Output)
		}
		before := *p
		line := Result{Status: StatusBadCheck, CheckBefore: &Check{false, 1}, Error: text, Preflight: p, Log: "/home/x/log.txt", Model: "m"}.Line()
		if len(line)+1 > lineBytes || !strings.Contains(line, `"status":"bad_check"`) || !strings.Contains(line, `"kind":"wrong_folder"`) {
			t.Errorf("%s: %d bytes: %s", name, len(line), line)
		}
		if *p != before {
			t.Errorf("%s: Line changed the result", name)
		}
	}
	if line := (Result{Status: StatusFail}).Line(); strings.Contains(line, "preflight") {
		t.Errorf("a result without one: %s", line)
	}
}
