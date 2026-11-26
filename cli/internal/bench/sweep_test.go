package bench

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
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
			return Line{RunID: fmt.Sprintf("%s-%d", j.Model, j.Seed), RunDir: "/runs/" + j.Model, Model: j.Model, ChallengeID: j.Challenge.Meta.ID, Preset: preset.ID, PromptSHA256: preset.SHA256, Seed: j.Seed, Reason: r, Solved: r == "done"}, nil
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

// With --think off, a model that thinks anyway loses its other think-off runs after the first,
// which stays a local harness error; a model Ollama shows as always thinking runs none; the
// others run as usual.
func TestSweepSkipsThinkOffRunsOfAModelThatThinks(t *testing.T) {
	home := t.TempDir()
	log := &sweepLog{}
	jobs := Plan([]string{"thinker", "gptoss", "plain"}, []challenge.Challenge{chal("x")}, 3, 1, RunsFirst)
	for i := range jobs {
		jobs[i].Think = harness.ThinkOff
	}
	opts := fakeSweep(home, log, jobs, func(Job) string { return "done" })
	run := opts.Run
	opts.Run = func(ctx context.Context, j Job, w *Watch) (Line, error) {
		if j.Think != harness.ThinkOff {
			t.Errorf("job %+v lost its thinking setting", j)
		}
		l, err := run(ctx, j, w)
		l.Think = string(j.Think)
		if j.Model == "thinker" {
			err = fmt.Errorf("%w: a reply carried thinking text with thinking off", ollama.ErrThinkingNotDisabled)
			l.Reason, l.Solved = "error", false
		}
		return l, err
	}
	var checked []string
	opts.CheckThinkOff = func(ctx context.Context, model string) error {
		checked = append(checked, model)
		if model == "gptoss" {
			return fmt.Errorf("gptoss: %w (Ollama runs it with gpt-oss reasoning, which has no off setting)", ollama.ErrThinkingNotDisabled)
		}
		return nil
	}
	opts.Server = "https://example.test"
	var uploaded []string
	var mu sync.Mutex
	opts.Submit = func(ctx context.Context, runDir string) (account.Verdict, error) {
		mu.Lock()
		defer mu.Unlock()
		uploaded = append(uploaded, runDir)
		return account.Verdict{Status: "passed"}, nil
	}
	var out strings.Builder
	opts.Out = &out
	lines, err := Sweep(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := log.String(); !strings.HasPrefix(got, "run:thinker/1 unload:thinker unload:gptoss run:plain/1 ") || strings.Count(got, "run:thinker") != 1 || strings.Count(got, "run:gptoss") != 0 || strings.Count(got, "run:plain") != 3 {
		t.Fatalf("runs: %s", got)
	}
	if strings.Join(checked, ",") != "thinker,gptoss,plain" {
		t.Fatalf("each model is checked once up front: %v", checked)
	}
	text := out.String()
	for want, n := range map[string]int{
		"thinker cannot disable thinking: it replied with thinking text although thinking is off. This run is kept as a harness error and not uploaded; its other runs with this thinking setting are skipped.\n": 1,
		"gptoss: the model cannot disable thinking (Ollama runs it with gpt-oss reasoning, which has no off setting); its think-off runs are skipped\n":                                                           1,
		"thinker x seed 2: skipped, the model cannot disable thinking": 1,
		"gptoss x seed 3: skipped, the model cannot disable thinking":  1,
		": skipped, the model cannot disable thinking":                 5,
	} {
		if got := strings.Count(text, want); got != n {
			t.Fatalf("%d of %q, want %d, in:\n%s", got, want, n, text)
		}
	}
	if len(lines) != 4 || lines[0].Reason != "error" || lines[0].Think != "off" {
		t.Fatalf("lines: %+v", lines)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(uploaded) != 3 || slices.Contains(uploaded, "/runs/thinker") {
		t.Fatalf("uploaded: %v", uploaded)
	}
	summary, err := ReadSummary(home)
	if err != nil || len(summary) != 4 || summary[0].Model != "thinker" || summary[0].Reason != "error" || !strings.Contains(summary[0].Error, "cannot disable thinking") {
		t.Fatalf("summary: %+v %v", summary, err)
	}
}

// --resume tells a think-off run from the same combination with thinking auto; a line from
// before --think ran with auto.
func TestKeySeparatesThinkingSettings(t *testing.T) {
	l := Line{Model: "m", ChallengeID: "x", Preset: "minimal", PromptSHA256: "abc", Seed: 1}
	auto, off := l, l
	auto.Think, off.Think = "auto", "off"
	if l.Key() != auto.Key() || l.Key() == off.Key() {
		t.Fatalf("keys: %q %q %q", l.Key(), auto.Key(), off.Key())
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
