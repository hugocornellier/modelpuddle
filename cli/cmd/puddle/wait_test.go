package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"modelpuddle.com/puddle/internal/work"
)

// testMain is set for the processes these tests start: the test program is then puddle itself,
// with the value as the lock of edit jobs. A detached job inherits it.
const testMain = "PUDDLE_TEST_MAIN"

func TestMain(m *testing.M) {
	if lock := os.Getenv(testMain); lock != "" {
		workLock = lock
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// patience is how long a test waits for something that must happen.
const patience = 2 * time.Minute

// gate holds back one reply of the engine: reached is closed when it is asked for, and it is
// given once release is closed.
type gate struct{ reached, release chan struct{} }

func newGate() *gate { return &gate{make(chan struct{}), make(chan struct{})} }

func (g *gate) wait(t *testing.T) {
	t.Helper()
	select {
	case <-g.reached:
	case <-time.After(patience):
		t.Fatal("the job did not ask the model")
	}
}

const answerCheck = "grep -q 42 answer.txt"

// jobsHome is a PUDDLE_HOME and a lock of edit jobs for one test. Jobs that still run at its
// end are killed.
func jobsHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("PUDDLE_HOME", home)
	t.Setenv(testMain, filepath.Join(t.TempDir(), "lock"))
	t.Cleanup(func() {
		for _, job := range detachedJobs(t, home) {
			if job.Running() {
				_ = unix.Kill(job.PID, unix.SIGKILL)
				<-job.Ended()
			}
		}
	})
	return home
}

func detachedJobs(t *testing.T, home string) []work.Detached {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(work.JobsDir(home), "*", "job.json"))
	if err != nil {
		t.Fatal(err)
	}
	var jobs []work.Detached
	for _, file := range files {
		job, err := work.FindJob(home, filepath.Base(filepath.Dir(file)))
		if err != nil {
			t.Fatal(err)
		}
		jobs = append(jobs, job)
	}
	return jobs
}

// ran is how a puddle command ended.
type ran struct {
	stdout, stderr string
	code           int
}

// puddleCommand is puddle as a program of its own.
func puddleCommand(t *testing.T, dir string, args ...string) *exec.Cmd {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, self, args...)
	cmd.Dir, cmd.WaitDelay = dir, 10*time.Second
	return cmd
}

// begin starts puddle, and the returned function waits for it and for the end of its output: a
// process that kept the caller's output open would be waited for too.
func begin(t *testing.T, dir, stdin string, args ...string) func() ran {
	t.Helper()
	cmd := puddleCommand(t, dir, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(stdin), &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return func() ran {
		t.Helper()
		err := cmd.Wait()
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) || !cmd.ProcessState.Exited() {
			t.Fatalf("puddle %v: %v\n%s%s", args, err, stdout.String(), stderr.String())
		}
		return ran{stdout.String(), stderr.String(), cmd.ProcessState.ExitCode()}
	}
}

func puddle(t *testing.T, dir, stdin string, args ...string) ran {
	t.Helper()
	return begin(t, dir, stdin, args...)()
}

// fields is a line of JSON that is all of the output.
func (r ran) fields(t *testing.T) map[string]any {
	t.Helper()
	var fields map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &fields); err != nil || strings.Count(r.stdout, "\n") != 1 || !strings.HasSuffix(r.stdout, "}\n") {
		t.Fatalf("not one line of JSON (%v): %q\n%s", err, r.stdout, r.stderr)
	}
	return fields
}

// refused tells whether a job that --detach did not start gave the result line and the exit code
// of one in the foreground, which also logs its progress. A busy computer changes the seconds.
func (r ran) refused(front ran) bool {
	timeless := func(s string) string {
		return regexp.MustCompile(`"seconds":\d+`).ReplaceAllString(s, `"seconds":0`)
	}
	return timeless(r.stdout) == timeless(front.stdout) && r.code == front.code && r.stderr == ""
}

// detach starts a job in dir and returns it.
func detach(t *testing.T, home, dir, url string, args ...string) work.Detached {
	t.Helper()
	return handOver(t, home, dir, url, `"status":"started"`, args...)
}

// queue puts a job in the queue.
func queue(t *testing.T, home, dir, url string, position int, args ...string) work.Detached {
	t.Helper()
	return handOver(t, home, dir, url, fmt.Sprintf(`"status":"queued","position":%d`, position), append([]string{"--queue"}, args...)...)
}

func handOver(t *testing.T, home, dir, url, status string, args ...string) work.Detached {
	t.Helper()
	r := puddle(t, dir, "Make it 42.", append([]string{"work", "--detach", "--brief", "-", "--check", answerCheck, "--ollama-url", url}, args...)...)
	id := fmt.Sprint(r.fields(t)["job"])
	log := filepath.Join(work.JobsDir(home), id, "log.txt")
	if want := fmt.Sprintf(`{"job":%q,%s,"log":%q}`+"\n", id, status, log); r.code != 0 || r.stdout != want || r.stderr != "" {
		t.Fatalf("exit code %d, printed %q and %q, want %q", r.code, r.stdout, r.stderr, want)
	}
	if _, err := os.Stat(log); err != nil {
		t.Error(err)
	}
	job, err := work.FindJob(home, id)
	if err != nil {
		t.Fatal(err)
	}
	return job
}

func TestWorkDetachThenWait(t *testing.T) {
	home, dir := jobsHome(t), newAnswerRepo(t)
	start, edited := newGate(), newGate()
	job := detach(t, home, dir, editEngine(t, start, edited))
	start.wait(t)
	// A session of its own: no terminal, and no process group of the caller's.
	if sid, err := unix.Getsid(job.PID); err != nil || sid != job.PID || sid == os.Getpid() {
		t.Errorf("session %d of process %d, %v", sid, job.PID, err)
	}
	running := func(files int) string {
		return fmt.Sprintf(`{"job":%q,"status":"running","minutes":M,"files_changed":%d,"checks_run":1,"last_check":"fail","limit_minutes":20}`+"\n", job.ID, files)
	}
	look := func(want string, args ...string) {
		t.Helper()
		r := puddle(t, dir, "", append([]string{"wait"}, args...)...)
		minutes := fmt.Sprintf(`"minutes":%v,`, r.fields(t)["minutes"])
		if got := strings.Replace(r.stdout, minutes, `"minutes":M,`, 1); r.code != 3 || got != want || r.stderr != "" {
			t.Errorf("wait %v: exit code %d, printed %q and %q, want %q", args, r.code, r.stdout, r.stderr, want)
		}
	}
	look(running(0), "--timeout", "0")
	close(start.release)
	edited.wait(t)
	look(running(1), "--timeout=0.01", job.ID)
	look(running(1), job.ID, "--timeout", "100ms")

	// Two commands that wait for the same job, and one that comes after its end.
	first, second := begin(t, dir, "", "wait"), begin(t, dir, "", "wait", job.ID, "--timeout", "30")
	close(edited.release)
	r := first()
	res := r.fields(t)
	if r.code != 0 || r.stderr != "" || res["status"] != "pass" || res["log"] != job.Log() {
		t.Errorf("exit code %d, printed %q and %q", r.code, r.stdout, r.stderr)
	}
	if other := second(); other != r {
		t.Errorf("the second wait: %+v, the first: %+v", other, r)
	}
	if later := puddle(t, dir, "", "wait"); later != r {
		t.Errorf("after the end: %+v, before: %+v", later, r)
	}
	if out, err := exec.Command("git", "-C", dir, "apply", fmt.Sprint(res["patch"])).CombinedOutput(); err != nil {
		t.Errorf("git apply: %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "answer.txt")); string(b) != "42\n" {
		t.Errorf("after git apply: %q", b)
	}
	log, err := os.ReadFile(job.Log())
	if err != nil || strings.Count(string(log), "run_tests: pass") != 1 {
		t.Errorf("the log: %q, %v", log, err)
	}

	// A job in the foreground prints the same fields, and puddle wait does not know it.
	dir = newAnswerRepo(t)
	front := puddle(t, dir, "Make it 42.", "work", "--brief", "-", "--check", answerCheck, "--ollama-url", editEngine(t))
	if got, want := keys(front.fields(t)), keys(res); front.code != 0 || !slices.Equal(got, want) || !strings.Contains(front.stderr, "run_tests: pass") {
		t.Errorf("in the foreground: exit code %d, fields %v, want %v\n%s", front.code, got, want, front.stderr)
	}
	if r := puddle(t, dir, "", "wait"); r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, "no job was started from this repository") {
		t.Errorf("waiting for a job in the foreground: %+v", r)
	}
}

func keys(fields map[string]any) []string {
	var names []string
	for name := range fields {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func TestWorkWaitSeveralJobs(t *testing.T) {
	home, one, two := jobsHome(t), newAnswerRepo(t), newAnswerRepo(t)
	if err := os.WriteFile(filepath.Join(one, "brief.md"), []byte("Make it 42."), 0644); err != nil {
		t.Fatal(err)
	}
	a := detach(t, home, one, editEngine(t), "--brief", "brief.md")
	passed := puddle(t, one, "", "wait")
	if passed.code != 0 || passed.fields(t)["log"] != a.Log() {
		t.Fatalf("the first job: %+v", passed)
	}
	g := newGate()
	b := detach(t, home, two, editEngine(t, g), "--limit", "90s")
	g.wait(t)

	// Each repository has its own newest job, also seen from a folder in it.
	sub := filepath.Join(one, "sub")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatal(err)
	}
	if r := puddle(t, sub, "", "wait", "--timeout", "0"); r != passed {
		t.Errorf("in the first repository: %+v, want %+v", r, passed)
	}
	r := puddle(t, two, "", "wait", "--timeout", "0")
	if f := r.fields(t); r.code != 3 || f["job"] != b.ID || f["limit_minutes"] != 1.5 {
		t.Errorf("in the second repository: %+v", r)
	}
	// One line for each job, in the order given.
	for _, c := range []struct {
		jobs []string
		done int
	}{{[]string{a.ID, b.ID}, 0}, {[]string{b.ID, a.ID}, 1}} {
		r := puddle(t, home, "", append([]string{"wait", "--timeout", "0"}, c.jobs...)...)
		lines := strings.SplitAfter(r.stdout, "\n")
		if r.code != 3 || len(lines) != 3 || lines[c.done] != passed.stdout || !strings.HasPrefix(lines[1-c.done], `{"job":"`+b.ID+`","status":"running",`) {
			t.Errorf("wait %v: exit code %d, printed %q", c.jobs, r.code, r.stdout)
		}
	}

	// A second job at the same time is refused, as it is in the foreground.
	args := []string{"--brief", "brief.md", "--check", answerCheck}
	front, back := puddle(t, one, "", append([]string{"work"}, args...)...), puddle(t, one, "", append([]string{"work", "--detach"}, args...)...)
	if !back.refused(front) || back.code != 4 || back.fields(t)["status"] != "busy" {
		t.Errorf("a second job: %+v, in the foreground: %+v", back, front)
	}
	if n := len(detachedJobs(t, home)); n != 2 {
		t.Errorf("%d jobs, want 2", n)
	}

	both := begin(t, home, "", "wait", b.ID, a.ID)
	close(g.release)
	if r := both(); r.code != 0 || strings.Count(r.stdout, "\n") != 2 || strings.Count(r.stdout, `{"status":"pass",`) != 2 || !strings.HasSuffix(r.stdout, passed.stdout) {
		t.Errorf("both: %+v", r)
	}

	// The exit code is that of the first job that did not pass.
	c := detach(t, home, one, editEngine(t), "--check", "false")
	failed := puddle(t, one, "", "wait")
	if f := failed.fields(t); failed.code != 1 || f["status"] != "fail" || f["log"] != c.Log() {
		t.Errorf("the newest job of the first repository: %+v", failed)
	}
	if r := puddle(t, home, "", "wait", a.ID, c.ID, b.ID); r.code != 1 || strings.Count(r.stdout, "\n") != 3 {
		t.Errorf("all three: %+v", r)
	}
}

// A check that cannot work ends the job before the model is asked, with an exit code of its own.
func TestWorkWaitBadCheck(t *testing.T) {
	home, dir := jobsHome(t), newAnswerRepo(t)
	url := editEngine(t)
	job := detach(t, home, dir, url, "--check", "puddle-no-such-tool")
	waited := puddle(t, dir, "", "wait", job.ID)
	front := puddle(t, dir, "Make it 42.", "work", "--brief", "-", "--check", "puddle-no-such-tool", "--ollama-url", url)
	for name, r := range map[string]ran{"waited": waited, "in the foreground": front} {
		f := r.fields(t)
		preflight, _ := f["preflight"].(map[string]any)
		if r.code != 6 || f["status"] != "bad_check" || preflight["kind"] != "missing_program" || preflight["reason"] == "" || f["local_tokens"] != 0.0 || f["check_after"] != nil {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

func TestWorkWaitStop(t *testing.T) {
	home, dir := jobsHome(t), newAnswerRepo(t)
	g := newGate()
	job := detach(t, home, dir, editEngine(t, nil, g))
	g.wait(t)
	waiting := begin(t, dir, "", "wait")
	r := puddle(t, dir, "", "wait", "--stop")
	res := r.fields(t)
	if files, _ := res["files"].([]any); r.code != 2 || res["status"] != "error" || res["error"] != "interrupted" || len(files) != 1 || r.stderr != "" {
		t.Errorf("stopped: %+v", r)
	}
	if other := waiting(); other != r {
		t.Errorf("a command that waited for it: %+v, want %+v", other, r)
	}
	if again := puddle(t, dir, "", "wait", "--stop", job.ID); again != r {
		t.Errorf("stopped again: %+v, want %+v", again, r)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "answer.txt")); string(b) != "41\n" {
		t.Errorf("the repository changed: %q", b)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(job.Log()), "copy")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the copy is still there: %v", err)
	}
	// Nothing of it is in the way of the next one.
	next := detach(t, home, dir, editEngine(t))
	if r := puddle(t, dir, "", "wait"); r.code != 0 || r.fields(t)["log"] != next.Log() {
		t.Errorf("the next job: %+v", r)
	}
}

// The caller's tool call is cut: everything in its process group is killed.
func TestWorkWaitKilledJobGoesOn(t *testing.T) {
	home, dir := jobsHome(t), newAnswerRepo(t)
	g := newGate()
	cmd := puddleCommand(t, dir)
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd.Path, cmd.Args = sh, []string{"sh", "-c", `"$0" work --detach --brief brief.md --check "$1" --ollama-url "$2"; "$0" wait; echo ended`, cmd.Path, answerCheck, editEngine(t, g)}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := os.WriteFile(filepath.Join(dir, "brief.md"), []byte("Make it 42."), 0644); err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var started struct{ Job string }
	if err := json.NewDecoder(out).Decode(&started); err != nil {
		t.Fatal(err)
	}
	g.wait(t)
	if err := unix.Kill(-cmd.Process.Pid, unix.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Error("the caller was not killed")
	}
	job, err := work.FindJob(home, started.Job)
	if err != nil || !job.Running() {
		t.Fatalf("the job did not go on: %v", err)
	}

	// The same for a command that is asked to end.
	t.Chdir(dir)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stdout, stderr bytes.Buffer
	err = runWait(ctx, []string{job.ID}, &stdout, &stderr)
	var code exitCode
	if !errors.As(err, &code) || code != 130 || stdout.Len() > 0 || strings.Count(stderr.String(), "\n") != 1 || !job.Running() {
		t.Errorf("interrupted: %v, printed %q and %q", err, stdout.String(), stderr.String())
	}

	close(g.release)
	if r := puddle(t, dir, "", "wait"); r.code != 0 || r.fields(t)["status"] != "pass" {
		t.Errorf("the job: %+v", r)
	}
}

func TestWorkWaitDeadJob(t *testing.T) {
	home, dir := jobsHome(t), newAnswerRepo(t)
	g := newGate()
	job := detach(t, home, dir, editEngine(t, g))
	g.wait(t)
	waiting := begin(t, dir, "", "wait")
	if err := unix.Kill(job.PID, unix.SIGKILL); err != nil {
		t.Fatal(err)
	}
	r := waiting()
	if res := r.fields(t); r.code != 2 || res["status"] != "error" || !strings.Contains(fmt.Sprint(res["error"]), "ended without a result") || res["log"] != job.Log() {
		t.Errorf("a job that was killed: %+v", r)
	}
	for _, args := range [][]string{{"wait"}, {"wait", "--timeout", "0", job.ID}, {"wait", "--stop"}} {
		if later := puddle(t, dir, "", args...); later != r {
			t.Errorf("%v: %+v, want %+v", args, later, r)
		}
	}
	// The next job runs, and removes the copy that was left.
	folder := filepath.Dir(job.Log())
	if _, err := os.Stat(filepath.Join(folder, "copy")); err != nil {
		t.Error(err)
	}
	detach(t, home, dir, editEngine(t))
	if r := puddle(t, dir, "", "wait"); r.code != 0 {
		t.Errorf("the next job: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(folder, "copy")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the copy is still there: %v", err)
	}
}

func TestWorkDetachBadArguments(t *testing.T) {
	home, dir, outside := jobsHome(t), newAnswerRepo(t), t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		dir, brief, want string
		args             []string
	}{
		{dir, "x", "needs both --brief and --check", []string{"--brief", "-"}},
		{dir, "x", "missing value for --check", []string{"--brief", "-", "--check"}},
		{dir, "x", "unknown argument", []string{"--brief", "-", "--check", "true", "--nope"}},
		{dir, "x", "no such file", []string{"--brief", "missing.md", "--check", "true"}},
		{dir, " ", "the brief is empty", []string{"--brief", "-", "--check", "true"}},
		{dir, strings.Repeat("x", 200000), "larger than 64 KB", []string{"--brief", "-", "--check", "true"}},
		{dir, "x", "--hide needs --verify", []string{"--brief", "-", "--check", "true", "--hide", "a"}},
		{sub, "x", "top folder of the repository", []string{"--brief", "-", "--check", "true"}},
		{outside, "x", "not a git repository", []string{"--brief", "-", "--check", "true"}},
	} {
		front := puddle(t, c.dir, c.brief, append([]string{"work"}, c.args...)...)
		r := puddle(t, c.dir, c.brief, append([]string{"work", "--detach"}, c.args...)...)
		if res := r.fields(t); r.code != 2 || res["status"] != "error" || !strings.Contains(fmt.Sprint(res["error"]), c.want) || !r.refused(front) {
			t.Errorf("%v: %+v, in the foreground %+v, want %q", c.args, r, front, c.want)
		}
	}
	if r := puddle(t, dir, "", "work", "--detach", "--fit"); r.code != 2 || !strings.Contains(r.stdout, "does not take --detach") {
		t.Errorf("with --fit: %+v", r)
	}
	if r := puddle(t, dir, "x", "work", "--queue", "--brief", "-", "--check", "true"); r.code != 2 || !strings.Contains(r.stdout, "--queue needs --detach") {
		t.Errorf("--queue alone: %+v", r)
	}
	if r := puddle(t, outside, "x", "work", "--detach", "--queue", "--brief", "-", "--check", "true"); r.code != 2 || !strings.Contains(r.stdout, "not a git repository") {
		t.Errorf("queued outside a repository: %+v", r)
	}
	if jobs := detachedJobs(t, home); len(jobs) > 0 {
		t.Errorf("started %v", jobs)
	}

	for _, c := range []struct {
		dir, want string
		args      []string
	}{
		{dir, "no job was started from this repository", nil},
		{outside, "name the job", nil},
		{dir, `no job "nope" was started`, []string{"nope"}},
		{dir, "no job", []string{"../edit"}},
		{dir, "no job", []string{""}},
		{dir, "no job", []string{"--stop", "nope"}},
		{dir, "missing value", []string{"--timeout"}},
		{dir, "number of minutes", []string{"--timeout", "soon"}},
		{dir, "number of minutes", []string{"--timeout", "-1"}},
		{dir, "number of minutes", []string{"--timeout", "NaN"}},
		{dir, "number of minutes", []string{"--timeout", "1e9"}},
		{dir, "unknown argument", []string{"--forever"}},
	} {
		r := puddle(t, c.dir, "", append([]string{"wait"}, c.args...)...)
		if r.code != 2 || r.stdout != "" || strings.Count(r.stderr, "\n") != 1 || !strings.Contains(r.stderr, c.want) {
			t.Errorf("wait %v: %+v, want %q", c.args, r, c.want)
		}
	}

	// What only shows once the engine is asked is the job's result.
	detach(t, home, dir, editEngine(t), "--model", "other:1")
	if r := puddle(t, dir, "", "wait"); r.code != 2 || !strings.Contains(fmt.Sprint(r.fields(t)["error"]), "the model other:1 is not installed") {
		t.Errorf("a model that is not there: %+v", r)
	}
}

func TestWorkWaitHelp(t *testing.T) {
	dir := t.TempDir()
	jobsHome(t)
	for _, args := range [][]string{{"wait", "--help"}, {"wait", "-h"}, {"work", "--help"}, {"work", "--detach", "--help"}, {"--help"}} {
		r := puddle(t, dir, "", args...)
		for _, want := range []string{"puddle work --detach", "puddle work --detach --queue", "puddle wait [<job> ...] [--timeout <minutes>]", "puddle wait --stop", "Waiting costs the calling agent one turn per call: use one long wait, not many short ones."} {
			if r.code != 0 || !strings.Contains(r.stdout, want) {
				t.Errorf("%v: exit code %d, no %q in %q", args, r.code, want, r.stdout)
			}
		}
	}
}

// look is what puddle wait says now about each job: its status, and its place in the queue.
func look(t *testing.T, home string, jobs ...work.Detached) string {
	t.Helper()
	args := []string{"wait", "--timeout", "0"}
	for _, job := range jobs {
		args = append(args, job.ID)
	}
	r := puddle(t, home, "", args...)
	var said []string
	for i, text := range strings.Split(strings.TrimSuffix(r.stdout, "\n"), "\n") {
		var line struct {
			Job, Status, Error, Log string
			Position                int
		}
		if err := json.Unmarshal([]byte(text), &line); err != nil || i >= len(jobs) || line.Job != jobs[i].ID && line.Log != jobs[i].Log() {
			t.Fatalf("line %d, %v: %+v", i, err, r)
		}
		if line.Position > 0 {
			line.Status += fmt.Sprintf(" %d", line.Position)
		}
		said = append(said, line.Status)
	}
	return fmt.Sprintf("%s, exit code %d", strings.Join(said, ", "), r.code)
}

func wantLook(t *testing.T, want, home string, jobs ...work.Detached) {
	t.Helper()
	if got := look(t, home, jobs...); got != want {
		t.Errorf("puddle wait says %q, want %q", got, want)
	}
}

func TestWorkQueueInOrder(t *testing.T) {
	home, one, two := jobsHome(t), newAnswerRepo(t), newAnswerRepo(t)
	first, second, third := newGate(), newGate(), newGate()
	// With nothing before it a job starts at once.
	a := detach(t, home, one, editEngine(t, first), "--queue")
	first.wait(t)
	b := queue(t, home, two, editEngine(t, second), 1)
	c := queue(t, home, one, editEngine(t, third), 2)
	wantLook(t, "running, queued 1, queued 2, exit code 3", home, a, b, c)
	// Without --queue a job is still refused.
	if r := puddle(t, two, "x", "work", "--detach", "--brief", "-", "--check", "true"); r.code != 4 || r.fields(t)["status"] != "busy" {
		t.Errorf("a job without --queue: %+v", r)
	}
	all := begin(t, home, "", "wait", a.ID, b.ID, c.ID)
	close(first.release)
	second.wait(t)
	r := puddle(t, home, "", "wait", a.ID) // its process may still be ending
	wantLook(t, "pass, running, queued 1, exit code 3", home, a, b, c)
	if res := r.fields(t); r.code != 0 || res["status"] != "pass" {
		t.Errorf("the first job: %+v", r)
	}
	// A queued job copies the repository when it starts: this is not too late for it.
	if err := os.WriteFile(filepath.Join(one, "answer.txt"), []byte("41 later\n"), 0644); err != nil {
		t.Fatal(err)
	}
	close(second.release)
	third.wait(t)
	puddle(t, home, "", "wait", b.ID)
	wantLook(t, "pass, pass, running, exit code 3", home, a, b, c)
	close(third.release)
	r = all()
	lines := strings.Split(r.stdout, "\n")
	if r.code != 0 || r.stderr != "" || len(lines) != 4 {
		t.Fatalf("all: %+v", r)
	}
	for i, want := range []string{"+42\n", "+42\n", "+42 later\n"} {
		var res work.Result
		if err := json.Unmarshal([]byte(lines[i]), &res); err != nil {
			t.Fatal(err)
		}
		if patch, err := os.ReadFile(res.Patch); err != nil || !strings.Contains(string(patch), want) {
			t.Errorf("job %d: %v, no %q in\n%s", i, err, want, patch)
		}
	}
}

// Three pieces handed over in one script, with one wait for all.
func TestWorkQueueOneHandoff(t *testing.T) {
	home := jobsHome(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"-c", `for i in 1 2 3; do
	id=$(cd "$1" && "$0" work --detach --queue --brief "$1/brief.md" --check "$2" --ollama-url "$3" | sed 's/.*"job":"\([^"]*\)".*/\1/') || exit 9
	ids="$ids $id"; shift 3
done
"$0" wait $ids`, self}
	for range 3 {
		dir := newAnswerRepo(t)
		if err := os.WriteFile(filepath.Join(dir, "brief.md"), []byte("Make it 42."), 0644); err != nil {
			t.Fatal(err)
		}
		args = append(args, dir, answerCheck, editEngine(t))
	}
	out, err := exec.Command("sh", args...).CombinedOutput()
	if err != nil || strings.Count(string(out), "\n") != 3 || strings.Count(string(out), `{"status":"pass",`) != 3 {
		t.Fatalf("%v: %s", err, out)
	}
	jobs := detachedJobs(t, home)
	slices.SortFunc(jobs, func(a, b work.Detached) int { return a.Created.Compare(b.Created) })
	if len(jobs) != 3 || jobs[1].Started.Before(jobs[0].Started) || jobs[2].Started.Before(jobs[1].Started) {
		t.Errorf("the jobs: %+v", jobs)
	}
}

func TestWorkQueueStop(t *testing.T) {
	home, one, two := jobsHome(t), newAnswerRepo(t), newAnswerRepo(t)
	first, third := newGate(), newGate()
	a := detach(t, home, one, editEngine(t, first))
	first.wait(t)
	b := queue(t, home, two, editEngine(t), 1)
	c := queue(t, home, two, editEngine(t, third), 2)
	r := puddle(t, home, "", "wait", "--stop", b.ID)
	if res := r.fields(t); r.code != 2 || res["status"] != "error" || res["error"] != "stopped before it started" || res["log"] != b.Log() || res["check_before"] != nil {
		t.Errorf("a queued job that was stopped: %+v", r)
	}
	if again := puddle(t, home, "", "wait", b.ID); again != r {
		t.Errorf("later: %+v, want %+v", again, r)
	}
	wantLook(t, "running, error, queued 1, exit code 3", home, a, b, c)
	if r := puddle(t, one, "", "wait", "--stop"); r.code != 2 || r.fields(t)["error"] != "interrupted" {
		t.Errorf("the running job: %+v", r)
	}
	third.wait(t)
	d, e := queue(t, home, one, editEngine(t), 1), queue(t, home, one, editEngine(t), 2)
	// All at once: none of the queued ones asks a model.
	if r := puddle(t, home, "", "wait", "--stop", c.ID, d.ID, e.ID); r.code != 2 || strings.Count(r.stdout, `"status":"error"`) != 3 || strings.Count(r.stdout, `"error":"stopped before it started"`) != 2 {
		t.Errorf("all: %+v", r)
	}
	detach(t, home, one, editEngine(t), "--queue")
	if r := puddle(t, one, "", "wait"); r.code != 0 {
		t.Errorf("the next job: %+v", r)
	}
}

// Nothing in front of a job keeps it in the queue for good.
func TestWorkQueueAfterDeadJobs(t *testing.T) {
	home, one, two := jobsHome(t), newAnswerRepo(t), newAnswerRepo(t)
	first := newGate()
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	a := detach(t, home, one, editEngine(t, first))
	first.wait(t)
	b := queue(t, home, two, editEngine(t), 1)
	c := queue(t, home, two, gone.URL, 2)
	d := queue(t, home, one, editEngine(t), 3)
	kill := func(job work.Detached) {
		t.Helper()
		if err := unix.Kill(job.PID, unix.SIGKILL); err != nil {
			t.Fatal(err)
		}
		<-job.Ended()
	}
	kill(b)
	wantLook(t, "running, error, queued 1, queued 2, exit code 3", home, a, b, c, d)
	kill(a)
	r := puddle(t, home, "", "wait", a.ID, b.ID, c.ID, d.ID)
	lines := strings.Split(r.stdout, "\n")
	if r.code != 2 || len(lines) != 5 {
		t.Fatalf("all: %+v", r)
	}
	for i, want := range []string{"ended without a result", "ended before it was the job's turn", `"status":"error"`, `"status":"pass"`} {
		if !strings.Contains(lines[i], want) {
			t.Errorf("job %d: no %q in %s", i, want, lines[i])
		}
	}
	// The place of the killed one is taken away by the next job that comes.
	detach(t, home, two, editEngine(t), "--queue")
	if r := puddle(t, two, "", "wait"); r.code != 0 {
		t.Errorf("the next job: %+v", r)
	}
	left, err := filepath.Glob(os.Getenv(testMain) + ".queue/0*")
	if err != nil || len(left) > 0 {
		t.Errorf("left in the queue: %v, %v", left, err)
	}
}
