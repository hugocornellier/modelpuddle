package tools

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed vitest-loader.mjs
var loaderFS embed.FS

type Result struct {
	Output    string
	Summary   string
	Truncated bool
	Edited    bool
	Test      *TestSummary
}
type Runner struct {
	Challenge challenge.Challenge
	Workspace string
	RunDir    string
	Config    harness.Config
}
type cappedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	room := b.max - b.buf.Len()
	if room > 0 {
		if room > len(p) {
			room = len(p)
		}
		b.buf.Write(p[:room])
	}
	return len(p), nil
}
func (b *cappedBuffer) String() string { b.mu.Lock(); defer b.mu.Unlock(); return b.buf.String() }

// resolve turns a tool's path argument into a path in the workspace. With the harness's
// workspace alias ("/workspace", harness 0.3.1-dev on), the alias itself is the workspace
// root and alias + "/x" is "x"; the rest of the path then goes through the same checks as
// any relative path, so ".." and symlinks are still refused. Every other absolute path is.
func (r Runner) resolve(path string, allowEmpty bool) (string, error) {
	if path == "" && allowEmpty {
		return r.Workspace, nil
	}
	if alias := r.Config.WorkspaceAlias; alias != "" && (path == alias || strings.HasPrefix(path, alias+"/")) {
		path = strings.TrimPrefix(path[len(alias):], "/")
		if path == "" {
			path = "."
		}
	}
	if path == "" || filepath.IsAbs(path) {
		return "", Kinded(KindBadPath, fmt.Errorf("invalid relative path"))
	}
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if part == ".." {
			return "", Kinded(KindBadPath, fmt.Errorf("path traversal rejected"))
		}
	}
	clean := filepath.Clean(path)
	if clean == "." && allowEmpty {
		return r.Workspace, nil
	}
	if clean == "." {
		return "", Kinded(KindBadPath, fmt.Errorf("path is the workspace root, not a file"))
	}
	if clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", Kinded(KindBadPath, fmt.Errorf("path escapes workspace"))
	}
	full := filepath.Join(r.Workspace, clean)
	cur := r.Workspace
	for _, part := range strings.Split(clean, string(os.PathSeparator)) {
		cur = filepath.Join(cur, part)
		info, e := os.Lstat(cur)
		if errors.Is(e, os.ErrNotExist) {
			break
		}
		if e != nil {
			return "", e
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", Kinded(KindBadPath, fmt.Errorf("symlink path rejected"))
		}
	}
	return full, nil
}

// WorkspacePath is a file path as read_file and edit_file resolve it, made relative to the
// workspace with slashes ("/workspace/src/./a.ts" is "src/a.ts"), or an error when they would
// refuse it.
func (r Runner) WorkspacePath(path string) (string, error) {
	full, e := r.resolve(path, false)
	if e != nil {
		return "", e
	}
	rel, e := filepath.Rel(r.Workspace, full)
	if e != nil {
		return "", e
	}
	return filepath.ToSlash(rel), nil
}

func (r Runner) cap(name, s string) Result {
	max := r.Config.ToolOutputByteCaps[name]
	if max < 1 {
		max = 1
	}
	if len(s) > max {
		return Result{Output: s[:max], Truncated: true}
	}
	return Result{Output: s}
}
func (r Runner) ErrorResult(err error) Result {
	res := r.cap("error", "error: "+err.Error())
	res.Summary = res.Output
	return res
}

// missingArg is a required argument the call left out; Call turns it into missingError.
type missingArg struct{ key string }

func (m *missingArg) Error() string { return "missing " + m.key }

// missingError names the missing argument, every argument the tool requires, what the
// missing one is (in the harness's own tool descriptions), and the arguments the call sent
// that the tool does not have, which models often send in place of the missing one.
func (r Runner) missingError(tool, key string, args map[string]any) error {
	for _, t := range r.Config.Tools {
		if t.Function.Name != tool {
			continue
		}
		required := t.Function.Parameters.Required
		if !slices.Contains(required, key) {
			required = append([]string{key}, required...)
		}
		msg := fmt.Sprintf("missing %s: %s requires %s.", key, tool, joinAnd(required))
		if p, ok := t.Function.Parameters.Properties.Get(key); ok && p.Description != "" {
			msg += fmt.Sprintf(" %s: %s", key, p.Description)
		}
		var unknown []string
		for name := range args {
			if _, ok := t.Function.Parameters.Properties.Get(name); !ok {
				unknown = append(unknown, name)
			}
		}
		if len(unknown) > 0 {
			sort.Strings(unknown)
			noun := "argument"
			if len(unknown) > 1 {
				noun = "arguments"
			}
			msg += fmt.Sprintf(" %s has no %s named %s; send %s instead.", tool, noun, joinOr(quoteAll(unknown)), key)
		}
		return &KindError{Kind: KindMissingArg, Arg: key, Err: errors.New(msg)}
	}
	return &KindError{Kind: KindMissingArg, Arg: key, Err: &missingArg{key}}
}

func quoteAll(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = strconv.Quote(n)
	}
	return out
}

// joinOr lists names as "a", "a or b" or "a, b or c".
func joinOr(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}

// joinAnd lists names as "a", "a and b" or "a, b and c".
func joinAnd(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}
func argString(a map[string]any, k string, required bool) (string, error) {
	v, ok := a[k]
	if !ok {
		if required {
			return "", &missingArg{k}
		}
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", Kinded(KindBadArg, fmt.Errorf("%s must be a string", k))
	}
	return s, nil
}

// argInt reads an integer argument. Like other tool-calling frameworks it also takes a whole
// number written as a string ("5") or as a float (5.0), which models often send; anything
// else, such as "five" or 5.5, is refused.
func argInt(a map[string]any, k string, def int) (int, error) {
	v, ok := a[k]
	if !ok {
		return def, nil
	}
	var n float64
	switch x := v.(type) {
	case float64:
		n = x
	case int:
		return x, nil
	case int64:
		n = float64(x)
	case json.Number:
		n, ok = parseWhole(x.String())
	case string:
		n, ok = parseWhole(x)
	default:
		ok = false
	}
	if !ok || math.IsInf(n, 0) || math.IsNaN(n) || n != math.Trunc(n) || math.Abs(n) > 1<<53 {
		shown, _ := json.Marshal(v)
		return 0, Kinded(KindBadArg, fmt.Errorf("%s must be an integer, not %s", k, shown))
	}
	return int(n), nil
}
func parseWhole(s string) (float64, bool) {
	n, e := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return n, e == nil
}
func (r Runner) Call(ctx context.Context, name string, args map[string]any) (Result, error) {
	res, e := r.call(ctx, name, args)
	var missing *missingArg
	if errors.As(e, &missing) {
		e = r.missingError(name, missing.key, args)
	}
	return res, e
}
func (r Runner) call(ctx context.Context, name string, args map[string]any) (Result, error) {
	switch name {
	case "list_files":
		path, e := argString(args, "path", false)
		if e != nil {
			return Result{}, e
		}
		root, e := r.resolve(path, true)
		if e != nil {
			return Result{}, e
		}
		var files []string
		e = filepath.WalkDir(root, func(p string, d os.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if d.Name() == "node_modules" {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return Kinded(KindBadPath, fmt.Errorf("symlink path rejected"))
			}
			if !d.IsDir() {
				rel, _ := filepath.Rel(r.Workspace, p)
				files = append(files, filepath.ToSlash(rel))
			}
			return nil
		})
		if e != nil {
			return Result{}, walkError("list", path, e)
		}
		sort.Strings(files)
		res := r.cap(name, strings.Join(files, "\n"))
		res.Summary = fmt.Sprintf("%d files", len(files))
		return res, nil
	case "search":
		needle, e := argString(args, "text", true)
		if e != nil {
			return Result{}, e
		}
		if needle == "" {
			return Result{}, Kinded(KindBadArg, fmt.Errorf("text must be nonempty"))
		}
		path, e := argString(args, "path", false)
		if e != nil {
			return Result{}, e
		}
		root, e := r.resolve(path, true)
		if e != nil {
			return Result{}, e
		}
		var hits []string
		e = filepath.WalkDir(root, func(p string, d os.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if d.Name() == "node_modules" {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return Kinded(KindBadPath, fmt.Errorf("symlink path rejected"))
			}
			if d.IsDir() {
				return nil
			}
			b, e := os.ReadFile(p)
			if e != nil {
				return e
			}
			rel, _ := filepath.Rel(r.Workspace, p)
			for i, line := range strings.Split(string(b), "\n") {
				if strings.Contains(line, needle) {
					hits = append(hits, fmt.Sprintf("%s:%d: %s", filepath.ToSlash(rel), i+1, line))
				}
			}
			return nil
		})
		if e != nil {
			return Result{}, walkError("search", path, e)
		}
		res := r.cap(name, strings.Join(hits, "\n"))
		res.Summary = fmt.Sprintf("%d matches", len(hits))
		return res, nil
	case "read_file":
		path, e := argString(args, "path", true)
		if e != nil {
			return Result{}, e
		}
		p, e := r.resolve(path, false)
		if e != nil {
			return Result{}, e
		}
		if e = notDir(p); e != nil {
			return Result{}, e
		}
		b, e := os.ReadFile(p)
		if e != nil {
			return Result{}, fileError(e)
		}
		start, e := argInt(args, "start_line", 1)
		if e != nil {
			return Result{}, e
		}
		end, e := argInt(args, "end_line", int(^uint(0)>>1))
		if e != nil {
			return Result{}, e
		}
		if start < 1 || end < start {
			return Result{}, Kinded(KindBadArg, fmt.Errorf("invalid line range"))
		}
		lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
		var out []string
		for i := start; i <= end && i <= len(lines); i++ {
			out = append(out, fmt.Sprintf("%d: %s", i, lines[i-1]))
		}
		res := r.cap(name, strings.Join(out, "\n"))
		res.Summary = fmt.Sprintf("%d lines", len(out))
		return res, nil
	case "edit_file":
		path, e := argString(args, "path", true)
		if e != nil {
			return Result{}, e
		}
		p, e := r.resolve(path, false)
		if e != nil {
			return Result{}, e
		}
		rel, _ := filepath.Rel(r.Workspace, p)
		allowed := false
		for _, prefix := range r.Challenge.Meta.AllowedPaths {
			if strings.HasPrefix(filepath.ToSlash(rel), strings.TrimSuffix(prefix, "/")+"/") {
				allowed = true
			}
		}
		if !allowed {
			return Result{}, Kinded(KindNotAllowed, fmt.Errorf("edit outside allowed paths; editable: %s", strings.Join(r.Challenge.Meta.AllowedPaths, ", ")))
		}
		old, e := argString(args, "old_text", true)
		if e != nil {
			return Result{}, e
		}
		newText, e := argString(args, "new_text", true)
		if e != nil {
			return Result{}, e
		}
		if old == "" {
			return Result{}, Kinded(KindBadArg, fmt.Errorf("old_text empty"))
		}
		if e = notDir(p); e != nil {
			return Result{}, e
		}
		b, e := os.ReadFile(p)
		if e != nil {
			return Result{}, fileError(e)
		}
		updated, resultText, e := editMatch(b, old, newText)
		if e != nil {
			return Result{}, e
		}
		info, e := os.Stat(p)
		if e != nil {
			return Result{}, fileError(e)
		}
		if e = os.WriteFile(p, updated, info.Mode().Perm()); e != nil {
			return Result{}, fileError(e)
		}
		res := r.cap(name, resultText)
		res.Summary = resultText
		res.Edited = true
		return res, nil
	case "run_tests":
		sum, e := r.RunTests(ctx)
		if e != nil {
			return Result{}, e
		}
		res := r.cap(name, sum.String())
		res.Summary = fmt.Sprintf("%d passed, %d failed", sum.Passed, sum.Failed)
		if sum.SuiteErrors > 0 {
			res.Summary += fmt.Sprintf(", %d suite error(s)", sum.SuiteErrors)
		}
		res.Test = &sum
		return res, nil
	default:
		return Result{}, Kinded(KindUnknownTool, fmt.Errorf("unknown tool %q", name))
	}
}
func notDir(p string) error {
	if info, e := os.Stat(p); e == nil && info.IsDir() {
		return Kinded(KindBadPath, fmt.Errorf("path is a directory; use list_files to see its files"))
	}
	return nil
}
func walkError(verb, path string, e error) error {
	if errors.Is(e, os.ErrNotExist) {
		return Kinded(KindNotFound, fmt.Errorf("cannot %s path %q: not found", verb, path))
	}
	// A symlink the walk refused keeps its kind (bad_path).
	return Kinded(ErrorKind(e), fmt.Errorf("cannot %s path %q", verb, path))
}
func fileError(e error) error {
	if errors.Is(e, os.ErrNotExist) {
		return Kinded(KindNotFound, fmt.Errorf("file not found"))
	}
	return fmt.Errorf("file access error")
}

type Failure struct {
	Title   string
	Message string
}

var ansiPattern = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// absPathPattern matches an absolute path (or file:// URL) where a path can start, so the
// run's temporary directories stay out of the output while relative paths such as
// lib/main.dart:5:3 or example.com/todos stay readable.
var absPathPattern = regexp.MustCompile(`(^|[\s"'(\[<=])(?:file://)?/[^\s:"')\]>]*`)

// noiseLine matches lines that only fill the output: stack frames (Dart "#3 ..." and
// "test/x.dart 6:5  main", JavaScript "at f (file:3:9)"), Dart's stack header and async
// markers, and Go's test progress lines.
var noiseLine = regexp.MustCompile(`^(#\d+\s|at\s.*:\d+\)?$|(package:\S+|\S+\.dart \d+(:\d+)?)\s+\S|<asynchronous suspension>|When the exception was thrown, this was the stack|=== (RUN|PAUSE|CONT|NAME)\b|--- FAIL: )`)

// ruleRun is a long run of box-drawing characters, as in Flutter's exception banners.
var ruleRun = regexp.MustCompile(`[═─━]{4,}`)

// Per failure, the message keeps at most this many lines and bytes: enough for an
// expected/actual pair or a compiler error with its location.
const failureLines, failureBytes = 12, 1000

func scrubPaths(s string) string {
	return absPathPattern.ReplaceAllStringFunc(s, func(m string) string {
		lead := absPathPattern.FindStringSubmatch(m)[1]
		path := strings.TrimRight(m[len(lead):], "/")
		if base := filepath.Base(strings.TrimPrefix(path, "file://")); base != "/" && base != "." {
			return lead + "<path>/" + base
		}
		return lead + "<path>"
	})
}

// failureText is the part of a test failure message the model sees: its lines without
// colour codes, temporary paths, stack frames and progress noise, capped by failureLines
// and failureBytes, continuation lines indented under the first.
func failureText(s string) string {
	var lines []string
	size := 0
	for _, line := range strings.Split(ansiPattern.ReplaceAllString(s, ""), "\n") {
		line = strings.TrimRight(line, " \t\r")
		if strings.TrimSpace(line) == "" || noiseLine.MatchString(strings.TrimSpace(line)) {
			continue
		}
		line = ruleRun.ReplaceAllString(scrubPaths(line), "═══")
		if len(lines) == failureLines || size+len(line) > failureBytes {
			if len(lines) == 0 {
				line = strings.ToValidUTF8(line[:failureBytes], "") + "..."
			} else {
				line = "..."
			}
			lines = append(lines, line)
			break
		}
		lines = append(lines, line)
		size += len(line) + 1
	}
	return strings.Join(lines, "\n  ")
}

type TestSummary struct {
	Passed      int
	Failed      int
	Total       int
	SuiteErrors int
	Failures    []Failure
}

func (s TestSummary) String() string {
	out := fmt.Sprintf("%d passed, %d failed, %d total", s.Passed, s.Failed, s.Total)
	if s.SuiteErrors > 0 {
		out += fmt.Sprintf(", %d suite error(s)", s.SuiteErrors)
	}
	for _, f := range s.Failures {
		out += "\n" + f.Title + ": " + f.Message
	}
	return out
}
func (s TestSummary) AllPassed() bool {
	return s.Total > 0 && s.Passed == s.Total && s.Failed == 0 && s.SuiteErrors == 0
}
func (s TestSummary) PlayerResult() string {
	if s.Total <= 0 {
		return "Tests could not run"
	}
	if s.AllPassed() {
		return fmt.Sprintf("All %d included tests passed", s.Total)
	}
	return fmt.Sprintf("%d of %d included tests passed", s.Passed, s.Total)
}
func Normalize(b []byte) (TestSummary, error) {
	var report struct {
		NumPassedTests int `json:"numPassedTests"`
		NumFailedTests int `json:"numFailedTests"`
		NumTotalTests  int `json:"numTotalTests"`
		TestResults    []struct {
			Name             string `json:"name"`
			Message          string `json:"message"`
			AssertionResults []struct {
				FullName        string   `json:"fullName"`
				Title           string   `json:"title"`
				Status          string   `json:"status"`
				FailureMessages []string `json:"failureMessages"`
			} `json:"assertionResults"`
		} `json:"testResults"`
	}
	if e := json.Unmarshal(b, &report); e != nil {
		return TestSummary{}, Kinded(KindTestError, e)
	}
	s := TestSummary{Passed: report.NumPassedTests, Failed: report.NumFailedTests, Total: report.NumTotalTests}
	for _, file := range report.TestResults {
		if file.Message != "" && len(file.AssertionResults) == 0 {
			s.SuiteErrors++
			s.Failures = append(s.Failures, Failure{filepath.Base(file.Name), failureText(file.Message)})
		}
		for _, a := range file.AssertionResults {
			if a.Status != "failed" {
				continue
			}
			title := a.FullName
			if title == "" {
				title = a.Title
			}
			title = scrubPaths(title)
			msg := ""
			if len(a.FailureMessages) > 0 {
				msg = failureText(a.FailureMessages[0])
			}
			s.Failures = append(s.Failures, Failure{title, msg})
		}
	}
	if s.Total == 0 && s.SuiteErrors == 0 {
		return s, Kinded(KindTestError, fmt.Errorf("zero tests in vitest JSON"))
	}
	sort.Slice(s.Failures, func(i, j int) bool { return s.Failures[i].Title < s.Failures[j].Title })
	return s, nil
}

// testPipeGrace is how long RunTests waits for the test output to close once the time limit
// has passed or the script has ended.
const testPipeGrace = 2 * time.Second

func killTestGroup(cmd *exec.Cmd) error {
	err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	}
	return err
}

func (r Runner) RunTests(ctx context.Context) (TestSummary, error) {
	loader, e := loaderFS.ReadFile("vitest-loader.mjs")
	if e != nil {
		return TestSummary{}, e
	}
	loaderPath := filepath.Join(r.RunDir, "vitest-loader.mjs")
	if e = os.WriteFile(loaderPath, loader, 0644); e != nil {
		return TestSummary{}, e
	}
	f, e := os.CreateTemp(r.RunDir, "vitest-*.json")
	if e != nil {
		return TestSummary{}, e
	}
	path := f.Name()
	f.Close()
	defer os.Remove(path)
	timeout := time.Duration(r.Config.Caps.CommandTimeoutSeconds) * time.Second
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, filepath.Join(r.Challenge.Dir, "scripts", "run-tests.sh"), "public", r.Workspace)
	cmd.Env = append(os.Environ(), "VITEST_JSON_OUTPUT="+path, "NODE_OPTIONS=--import="+loaderPath)
	if r.Challenge.RuntimeBin != "" {
		cmd.Env = append(cmd.Env, "PATH="+r.Challenge.RuntimeBin+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	outCap := r.Config.ToolOutputByteCaps["run_tests"]
	stdout, stderr := &cappedBuffer{max: outCap}, &cappedBuffer{max: outCap}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	// The time limit kills the whole process group, not only the script: a process the tests
	// started keeps the output pipes open, and Run waits for those. testPipeGrace bounds that
	// wait for a process that left the group, or that outlives a script that ended by itself.
	// Whatever is left of the group is killed either way.
	cmd.Cancel = func() error { return killTestGroup(cmd) }
	cmd.WaitDelay = testPipeGrace
	e = cmd.Run()
	if cmd.Process != nil {
		_ = killTestGroup(cmd)
	}
	if errors.Is(e, exec.ErrWaitDelay) {
		e = nil // the script itself ended with status 0
	}
	if runCtx.Err() != nil {
		return TestSummary{}, Kinded(KindTimeout, fmt.Errorf("test runner timeout: %w", runCtx.Err()))
	}
	if e != nil {
		var ex *exec.ExitError
		if errors.As(e, &ex) && ex.ExitCode() == 2 {
			return TestSummary{}, Kinded(KindEnv, fmt.Errorf("harness environment error: %s", strings.ReplaceAll(strings.TrimSpace(stderr.String()+"\n"+stdout.String()), r.Workspace, "<workspace>")))
		}
	}
	// The report file is created above, so a runner that wrote nothing leaves it empty.
	b, re := os.ReadFile(path)
	if re != nil || len(bytes.TrimSpace(b)) == 0 {
		return TestSummary{}, noReport(e, strings.ReplaceAll(strings.TrimSpace(stderr.String()+"\n"+stdout.String()), r.Workspace, "<workspace>"))
	}
	return Normalize(b)
}

// noReportTail is how much of the runner's output a missing report shows: the end, where
// the error usually is, within the error output cap.
const noReportTail = 1500

// noReport is the error for a test run that wrote no report (a crash before the reporter
// ran, a syntax error the runner could not load), with the end of the runner's output.
func noReport(runErr error, output string) error {
	return Kinded(KindTestError, noReportError(runErr, output))
}

func noReportError(runErr error, output string) error {
	status := "exit status 0"
	if runErr != nil {
		status = runErr.Error()
	}
	if output == "" {
		return fmt.Errorf("the test runner produced no report (%s) and printed nothing", status)
	}
	if len(output) > noReportTail {
		cut := len(output) - noReportTail
		for cut < len(output) && output[cut]&0xC0 == 0x80 {
			cut++
		}
		output = "..." + output[cut:]
	}
	return fmt.Errorf("the test runner produced no report (%s). The end of its output:\n%s", status, output)
}
