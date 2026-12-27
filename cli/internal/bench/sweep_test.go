package bench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/account"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/ollama"
)

func chal(id string) challenge.Challenge {
	return challenge.Challenge{Meta: challenge.Meta{ID: id}}
}

func jobNames(jobs []Job) string {
	var s []string
	for _, j := range jobs {
		s = append(s, fmt.Sprintf("%s/%s/%d", j.Model, j.Challenge.Meta.ID, j.Seed))
	}
	return strings.Join(s, " ")
}

func TestPlanOrders(t *testing.T) {
	cs := []challenge.Challenge{chal("x"), chal("y")}
	got := jobNames(Plan([]string{"a", "b"}, cs, 2, 5, RunsFirst))
	if want := "a/x/5 a/y/5 b/x/5 b/y/5 a/x/6 a/y/6 b/x/6 b/y/6"; got != want {
		t.Fatalf("runs-first:\n got %s\nwant %s", got, want)
	}
	got = jobNames(Plan([]string{"a", "b"}, cs, 2, 1, ModelFirst))
	if want := "a/x/1 a/x/2 a/y/1 a/y/2 b/x/1 b/x/2 b/y/1 b/y/2"; got != want {
		t.Fatalf("model-first:\n got %s\nwant %s", got, want)
	}
}

type sweepLog struct {
	mu     sync.Mutex
	events []string
}

func (s *sweepLog) add(f string, args ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, fmt.Sprintf(f, args...))
}

func (s *sweepLog) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.events, " ")
}

func fakeSweep(home string, log *sweepLog, jobs []Job, reason func(Job) string) Options {
	preset := harness.Preset{ID: "minimal", SHA256: "abc"}
	return Options{
		Home: home, Preset: preset, Jobs: jobs,
		Run: func(ctx context.Context, j Job, w *Watch) (Line, error) {
			log.add("run:%s/%d", j.Model, j.Seed)
			r := reason(j)
			if r == "fail" {
				return Line{}, errors.New("model failed to load")
			}
			return Line{RunID: fmt.Sprintf("%s-%d", j.Model, j.Seed), RunDir: "/runs/" + j.Model, Model: j.Model, ChallengeID: j.Challenge.Meta.ID, Preset: preset.ID, PromptSHA256: preset.SHA256, Seed: j.Seed, HarnessVersion: harness.BenchVersion, Reason: r, Solved: r == "done"}, nil
		},
		Installed: func(ctx context.Context, m string) (bool, error) { return true, nil },
		Check:     func(context.Context, challenge.Challenge) error { return nil },
		Unload: func(ctx context.Context, m string) error {
			log.add("unload:%s", m)
			return nil
		},
	}
}

func TestSweepResumeSkipsFinishedCombinations(t *testing.T) {
	home := t.TempDir()
	jobs := Plan([]string{"a", "b"}, []challenge.Challenge{chal("x")}, 2, 1, RunsFirst)
	first := &sweepLog{}
	lines, err := Sweep(context.Background(), fakeSweep(home, first, jobs, func(j Job) string {
		if j.Model == "b" && j.Seed == 2 {
			return "fail"
		}
		if j.Seed == 2 {
			return "timeout"
		}
		return "done"
	}))
	if err != nil || len(lines) != 4 || lines[3].Reason != "error" {
		t.Fatalf("first sweep: %+v %v", lines, err)
	}
	if got := first.String(); got != "run:a/1 unload:a run:b/1 unload:b run:a/2 unload:a run:b/2 unload:b" {
		t.Fatalf("first sweep order: %s", got)
	}
	second := &sweepLog{}
	opts := fakeSweep(home, second, jobs, func(Job) string { return "cap_hit" })
	opts.Resume = true
	lines, err = Sweep(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := second.String(); got != "run:b/2 unload:b" {
		t.Fatalf("resume ran %s, want only the errored b seed 2", got)
	}
	if len(lines) != 4 || lines[0].Reason != "done" || lines[2].Reason != "timeout" || lines[3].Reason != "cap_hit" {
		t.Fatalf("resume lines: %+v", lines)
	}
	third := &sweepLog{}
	opts = fakeSweep(home, third, jobs, func(Job) string { return "done" })
	opts.Resume = true
	if _, err := Sweep(context.Background(), opts); err != nil || third.String() != "" {
		t.Fatalf("everything finished, yet ran %q (%v)", third.String(), err)
	}
	opts.Preset.SHA256 = "other"
	if _, err := Sweep(context.Background(), opts); err != nil || strings.Count(third.String(), "run:") != 4 {
		t.Fatalf("a different preset text must rerun everything: %q", third.String())
	}
	// Runs finished on an older bench harness are rerun on the current one.
	older, fourth := t.TempDir(), &sweepLog{}
	opts = fakeSweep(older, fourth, Plan([]string{"a"}, []challenge.Challenge{chal("x")}, 2, 1, RunsFirst), func(Job) string { return "done" })
	opts.Resume = true
	old, _ := json.Marshal(Line{Model: "a", ChallengeID: "x", Preset: opts.Preset.ID, PromptSHA256: opts.Preset.SHA256, Seed: 1, HarnessVersion: "0.2.1-dev", Reason: "done"})
	current, _ := json.Marshal(Line{Model: "a", ChallengeID: "x", Preset: opts.Preset.ID, PromptSHA256: opts.Preset.SHA256, Seed: 2, HarnessVersion: harness.BenchVersion, Reason: "done"})
	if err := os.MkdirAll(Dir(older), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(SummaryPath(older), append(append(old, '\n'), append(current, '\n')...), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Sweep(context.Background(), opts); err != nil || fourth.String() != "run:a/1 unload:a" {
		t.Fatalf("resume on a new harness ran %q (%v), want only the seed finished on 0.2.1-dev", fourth.String(), err)
	}
}

func TestSweepPrefetchesNextModelAndKeepsDiskFloor(t *testing.T) {
	home := t.TempDir()
	log := &sweepLog{}
	jobs := Plan([]string{"a", "b", "big"}, []challenge.Challenge{chal("x")}, 1, 1, RunsFirst)
	opts := fakeSweep(home, log, jobs, func(Job) string { return "done" })
	opts.Download, opts.ModelDir = true, home
	installed := map[string]bool{"a": true}
	var mu sync.Mutex
	opts.Installed = func(ctx context.Context, m string) (bool, error) {
		mu.Lock()
		defer mu.Unlock()
		return installed[m], nil
	}
	const gb = 1 << 30
	opts.FreeBytes = func(string) (uint64, error) { return 40 * gb, nil }
	opts.Pull = func(ctx context.Context, m string, progress func(api.ProgressResponse)) error {
		log.add("pull:%s", m)
		size := int64(5 * gb)
		if m == "big" {
			size = 20 * gb
		}
		progress(api.ProgressResponse{Digest: "sha256:" + m, Total: size})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		mu.Lock()
		installed[m] = true
		mu.Unlock()
		return nil
	}
	var out strings.Builder
	opts.Out = &out
	lines, err := Sweep(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || lines[0].Model != "a" || lines[1].Model != "b" {
		t.Fatalf("lines: %+v\n%s", lines, out.String())
	}
	got := log.String()
	if !strings.Contains(got, "pull:b") || !strings.Contains(got, "pull:big") || strings.Index(got, "pull:b ") > strings.Index(got, "run:b/1") {
		t.Fatalf("events: %s", got)
	}
	if !strings.Contains(out.String(), "downloading in the background b") || !strings.Contains(out.String(), "big x seed 1: skipped, model unavailable: download stopped: it would leave less than 30 GB free") {
		t.Fatalf("output:\n%s", out.String())
	}

	low := &sweepLog{}
	opts = fakeSweep(t.TempDir(), low, Plan([]string{"c"}, []challenge.Challenge{chal("x")}, 1, 1, RunsFirst), func(Job) string { return "done" })
	opts.Download = true
	opts.Installed = func(context.Context, string) (bool, error) { return false, nil }
	opts.FreeBytes = func(string) (uint64, error) { return 29 * gb, nil }
	opts.Pull = func(context.Context, string, func(api.ProgressResponse)) error {
		t.Fatal("pulled below the floor")
		return nil
	}
	out.Reset()
	opts.Out = &out
	if lines, err := Sweep(context.Background(), opts); err != nil || len(lines) != 0 || !strings.Contains(out.String(), "below the 30 GB floor") {
		t.Fatalf("low disk: %v %v\n%s", lines, err, out.String())
	}
	opts.Download = false
	out.Reset()
	if _, err := Sweep(context.Background(), opts); err != nil || !strings.Contains(out.String(), "downloads are off") {
		t.Fatalf("no download: %v\n%s", err, out.String())
	}
}

func TestSweepSubmitsEachFinishedRunAndLeavesFailuresForRetry(t *testing.T) {
	home := t.TempDir()
	log := &sweepLog{}
	jobs := Plan([]string{"a", "b"}, []challenge.Challenge{chal("x")}, 2, 1, RunsFirst)
	opts := fakeSweep(home, log, jobs, func(j Job) string {
		if j.Model == "b" && j.Seed == 2 {
			return "fail"
		}
		return "done"
	})
	opts.Server = "https://example.test"
	opts.Submit = func(ctx context.Context, runDir string) (account.Verdict, error) {
		if runDir == "/runs/b" {
			return account.Verdict{}, errors.New("network failure")
		}
		return account.Verdict{RunID: "remote", Status: "passed"}, nil
	}
	var out strings.Builder
	opts.Out = &out
	if _, err := Sweep(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), "uploaded ") != 2 || !strings.Contains(out.String(), "upload of b-1 failed: network failure (retry: puddle submit --bench --all-unsubmitted)") {
		t.Fatalf("output:\n%s", out.String())
	}
	left, err := Unsubmitted(home, opts.Server)
	if err != nil || len(left) != 1 || left[0].RunID != "b-1" {
		t.Fatalf("unsubmitted: %+v %v", left, err)
	}
	if other, _ := Unsubmitted(home, "https://other.test"); len(other) != 3 {
		t.Fatalf("another server has all three finished runs to send, got %d", len(other))
	}
}

// A 409 duplicate_run counts as submitted; a 429 bench_queue_full keeps the run for
// puddle submit --bench --all-unsubmitted and holds the next upload for 60 s while the sweep goes on.
func TestSweepHandlesDuplicateAndFullQueue(t *testing.T) {
	home := t.TempDir()
	log := &sweepLog{}
	opts := fakeSweep(home, log, Plan([]string{"a"}, []challenge.Challenge{chal("x")}, 3, 1, RunsFirst), func(Job) string { return "done" })
	opts.Server = "https://example.test"
	answers := []error{
		&account.ServerError{Status: 409, Code: account.CodeDuplicateRun, Message: "this seed was already submitted"},
		&account.ServerError{Status: 429, Code: account.CodeBenchQueueFull, Message: "queue full"},
		nil,
	}
	var mu sync.Mutex
	var calls int
	var waits []time.Duration
	opts.Submit = func(ctx context.Context, runDir string) (account.Verdict, error) {
		mu.Lock()
		defer mu.Unlock()
		err := answers[calls]
		calls++
		if err != nil {
			return account.Verdict{}, err
		}
		return account.Verdict{RunID: "remote", Status: "passed"}, nil
	}
	opts.Sleep = func(ctx context.Context, d time.Duration) error {
		mu.Lock()
		defer mu.Unlock()
		waits = append(waits, d)
		return nil
	}
	var out strings.Builder
	opts.Out = &out
	lines, err := Sweep(context.Background(), opts)
	if err != nil || len(lines) != 3 {
		t.Fatalf("sweep: %d lines, %v", len(lines), err)
	}
	text := out.String()
	for _, want := range []string{
		"upload of a-1: this seed is already on the server (duplicate_run); marked submitted\n",
		"upload of a-2: the server's benchmark queue is full (bench_queue_full); kept for puddle submit --bench --all-unsubmitted, next upload in 1m0s\n",
		"uploaded a-3: passed",
	} {
		if strings.Count(text, want) != 1 {
			t.Fatalf("want one %q in output:\n%s", want, text)
		}
	}
	if calls != 3 {
		t.Fatalf("each run is uploaded once, no retry: %d calls", calls)
	}
	var backoffs []time.Duration
	for _, d := range waits {
		if d > QueueFullBackoff-10*time.Second {
			backoffs = append(backoffs, d)
		}
	}
	if len(backoffs) != 1 || backoffs[0] > QueueFullBackoff {
		t.Fatalf("want one wait of up to 60 s before the next upload, got %v", waits)
	}
	left, err := Unsubmitted(home, opts.Server)
	if err != nil || len(left) != 1 || left[0].RunID != "a-2" {
		t.Fatalf("unsubmitted: %+v %v", left, err)
	}
}

func TestSweepStopsWhenAbandoned(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := &sweepLog{}
	opts := fakeSweep(t.TempDir(), log, Plan([]string{"a"}, []challenge.Challenge{chal("x")}, 3, 1, RunsFirst), func(Job) string { return "abandoned" })
	start := time.Now()
	if _, err := Sweep(ctx, opts); !errors.Is(err, context.Canceled) || log.String() != "run:a/1 unload:a" || time.Since(start) > 5*time.Second {
		t.Fatalf("abandon: %v %s", err, log.String())
	}
}

func TestCheckEnvironmentCatchesMissingToolchain(t *testing.T) {
	home := t.TempDir()
	c := loadABC(t)
	if err := CheckEnvironment(context.Background(), home, c); err != nil {
		t.Fatalf("abc-001 with its pinned node on PATH: %v", err)
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	err := CheckEnvironment(context.Background(), home, c)
	if err == nil || !strings.Contains(err.Error(), "harness environment error") {
		t.Fatalf("no node on PATH: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(Dir(home), "envcheck-*")); len(left) != 0 {
		t.Fatalf("check left %v behind", left)
	}
}

func TestSweepSkipsChallengeWhoseEnvironmentIsBroken(t *testing.T) {
	home := t.TempDir()
	log := &sweepLog{}
	jobs := Plan([]string{"a"}, []challenge.Challenge{chal("x"), chal("y")}, 2, 1, RunsFirst)
	opts := fakeSweep(home, log, jobs, func(Job) string { return "done" })
	checks := 0
	opts.Check = func(_ context.Context, c challenge.Challenge) error {
		checks++
		if c.Meta.ID == "x" {
			return errors.New("the tests cannot run here: harness environment error: Go 1.27.3 is required")
		}
		return nil
	}
	var out strings.Builder
	opts.Out = &out
	lines, err := Sweep(context.Background(), opts)
	if err != nil || checks != 2 || len(lines) != 2 || lines[0].ChallengeID != "y" || strings.Count(log.String(), "run:") != 2 {
		t.Fatalf("lines %+v, checks %d, events %s, err %v", lines, checks, log.String(), err)
	}
	if !strings.Contains(out.String(), "challenge x: its runs are skipped (for a local challenge folder, put the pinned runtime on PATH): the tests cannot run here") || strings.Count(out.String(), "challenge environment not ready") != 2 {
		t.Fatalf("output:\n%s", out.String())
	}
	if summary, _ := ReadSummary(home); len(summary) != 2 {
		t.Fatalf("skipped runs must not reach the summary: %+v", summary)
	}
}

func TestSweepThinkEffortRefusesModelsAndKeysResume(t *testing.T) {
	home := t.TempDir()
	jobs := Plan([]string{"a", "b"}, []challenge.Challenge{chal("x")}, 2, 1, RunsFirst)
	log := &sweepLog{}
	asked := map[string]int{}
	effortSweep := func(effort string) Options {
		opts := fakeSweep(home, log, jobs, func(Job) string { return "done" })
		run := opts.Run
		opts.Run = func(ctx context.Context, j Job, w *Watch) (Line, error) {
			l, err := run(ctx, j, w)
			l.ThinkEffort = j.Effort
			log.add("effort:%q", j.Effort)
			return l, err
		}
		opts.ThinkEffort = effort
		opts.Resume = true
		opts.Thinking = func(ctx context.Context, model string) (ollama.Thinking, error) {
			asked[model]++
			if model == "b" {
				return ollama.Thinking{Levels: []string{"low", "medium", "high"}, Default: "medium"}, nil
			}
			return ollama.Thinking{Levels: []string{"off", "low", "high", "xhigh"}, Default: "high"}, nil
		}
		return opts
	}
	var out strings.Builder
	opts := effortSweep("xhigh")
	opts.Out = &out
	lines, err := Sweep(context.Background(), opts)
	if err != nil || len(lines) != 2 || lines[0].ThinkEffort != "xhigh" {
		t.Fatalf("xhigh sweep: %+v %v", lines, err)
	}
	if got := log.String(); got != `run:a/1 effort:"xhigh" unload:a unload:b run:a/2 effort:"xhigh" unload:a unload:b` {
		t.Fatalf("xhigh sweep ran %s; b does not offer xhigh", got)
	}
	if asked["a"] != 1 || asked["b"] != 1 || strings.Count(out.String(), "reasoning effort refused") != 2 {
		t.Fatalf("levels read %v times; output:\n%s", asked, out.String())
	}
	// The default level's runs are not done by the xhigh runs, and the xhigh runs are done.
	log = &sweepLog{}
	if _, err := Sweep(context.Background(), effortSweep("")); err != nil || strings.Count(log.String(), `effort:""`) != 4 {
		t.Fatalf("default sweep after xhigh ran %s (%v)", log.String(), err)
	}
	log = &sweepLog{}
	if _, err := Sweep(context.Background(), effortSweep("xhigh")); err != nil || strings.Contains(log.String(), "run:") {
		t.Fatalf("xhigh resume reran %s (%v)", log.String(), err)
	}
	log = &sweepLog{}
	if _, err := Sweep(context.Background(), effortSweep("low")); err != nil || strings.Count(log.String(), `effort:"low"`) != 4 {
		t.Fatalf("low sweep ran %s (%v)", log.String(), err)
	}
}

func TestLineKeyAddsTheEffortLevelOnlyWhenSet(t *testing.T) {
	l := Line{Model: "m", ChallengeID: "c", Preset: "minimal", PromptSHA256: "abc", Seed: 2, HarnessVersion: "0.3.0-dev"}
	if got := l.Key(); got != "m\x00c\x00minimal\x00abc\x002\x000.3.0-dev" {
		t.Fatalf("key without a level changed: %q", got)
	}
	keys := map[string]bool{l.Key(): true}
	for _, level := range ollama.EffortLevels {
		l.ThinkEffort = level
		if keys[l.Key()] {
			t.Fatalf("level %s shares a key", level)
		}
		keys[l.Key()] = true
	}
	raw, _ := json.Marshal(Line{Model: "m"})
	if strings.Contains(string(raw), "think_effort") {
		t.Fatalf("a line without a level writes think_effort: %s", raw)
	}
}
