package bench

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/account"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/ollama"
	"modelpuddle.com/puddle/internal/provider"
)

// MinFreeBytes is the free disk a model download must leave on the model store's volume.
const MinFreeBytes = 30 << 30

// Options configure a sweep.
type Options struct {
	Home, OllamaURL string
	Preset          harness.Preset
	Jobs            []Job
	Resume          bool
	// Download pulls a model that is not installed; the next model of the sweep is pulled in
	// the background while a run is going. A download that would leave less than MinFree
	// bytes free on ModelDir's volume is skipped or stopped.
	Download bool
	ModelDir string
	MinFree  uint64
	// Submit, when set, uploads each finished run right away (in the background); a failed
	// upload is logged and left for puddle submit --bench --all-unsubmitted.
	Submit func(ctx context.Context, runDir string) (account.Verdict, error)
	Server string
	Out    io.Writer
	// Sample, when set, reads the machine for the quiet gate before each run (waiting at
	// most MaxWait) and for the machine record of each run (every WatchInterval).
	Sample        func(ctx context.Context) (Reading, error)
	MaxWait       time.Duration
	WatchInterval time.Duration
	// Stop, when it closes, ends the sweep gracefully: the run going on finishes (with its
	// repair round) and is uploaded, no new run starts, and Sweep returns ErrStopped. A quiet
	// wait before a run ends at once. Cancelling ctx still stops everything at once.
	Stop <-chan struct{}
	// ThinkEffort is --think-effort: every run asks for this reasoning effort level ("" for
	// each model's default). Each model's levels are read once before its first run, and a
	// model that does not offer the level (ollama.Thinking.CheckEffort) is skipped.
	ThinkEffort string
	// EngineManaged is whether puddle started the engine at OllamaURL itself
	// (provider.Session.Managed); every run records it.
	EngineManaged bool

	// Test hooks; nil uses Ollama, the filesystem and the clock.
	Run       func(ctx context.Context, job Job, w *Watch) (Line, error)
	Check     func(ctx context.Context, c challenge.Challenge) error
	Installed func(ctx context.Context, model string) (bool, error)
	Pull      func(ctx context.Context, model string, progress func(api.ProgressResponse)) error
	Unload    func(ctx context.Context, model string) error
	Thinking  func(ctx context.Context, model string) (ollama.Thinking, error)
	FreeBytes func(path string) (uint64, error)
	Sleep     func(ctx context.Context, d time.Duration) error
	Now       func() time.Time

	clock *quietClock
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) printf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintf(l.w, format, args...)
}

// ErrStopped is Sweep's error when Options.Stop closed.
var ErrStopped = errors.New("sweep stopped after the current run; rerun with --resume to go on")

func stopped(stop <-chan struct{}) bool {
	select {
	case <-stop:
		return true
	default:
		return false
	}
}

// stopContext is ctx, also cancelled when stop closes.
func stopContext(ctx context.Context, stop <-chan struct{}) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	if stop != nil {
		go func() {
			select {
			case <-stop:
				cancel()
			case <-ctx.Done():
			}
		}()
	}
	return ctx, cancel
}

// Sweep runs the jobs in order and returns the lines of this sweep (with --resume, the
// earlier lines of skipped combinations too), ready for Table.
func Sweep(ctx context.Context, o Options) ([]Line, error) {
	o.defaults()
	out := &lockedWriter{w: o.Out}
	finished := map[string]Line{}
	if o.Resume {
		earlier, err := ReadSummary(o.Home)
		if err != nil {
			return nil, err
		}
		for _, l := range earlier {
			if l.Finished() {
				finished[l.Key()] = l
			}
		}
	}
	uploads := make(chan Line, len(o.Jobs))
	var uploaders sync.WaitGroup
	if o.Submit != nil {
		uploaders.Add(1)
		go func() {
			defer uploaders.Done()
			var resume time.Time
			for l := range uploads {
				if wait := resume.Sub(o.Now()); wait > 0 && o.Sleep(ctx, wait) != nil {
					continue
				}
				if o.upload(ctx, out, l) {
					resume = o.Now().Add(QueueFullBackoff)
				}
			}
		}()
	}
	fetches := map[string]chan error{}
	fetch := func(model string, background bool) chan error {
		if ch, ok := fetches[model]; ok {
			return ch
		}
		ch := make(chan error, 1)
		fetches[model] = ch
		work := func() { ch <- o.ensureModel(ctx, out, model, background) }
		if background {
			go work()
		} else {
			work()
		}
		return ch
	}
	var lines []Line
	current, unavailable := "", map[string]error{}
	broken := map[string]error{}
	var sweepErr error
	refused := map[string]error{}
	for i, job := range o.Jobs {
		job.Effort = o.ThinkEffort
		if ctx.Err() != nil {
			sweepErr = ctx.Err()
			break
		}
		if stopped(o.Stop) {
			sweepErr = ErrStopped
			break
		}
		key := Line{Model: job.Model, ChallengeID: job.Challenge.Meta.ID, Preset: o.Preset.ID, PromptSHA256: o.Preset.SHA256, Seed: job.Seed, HarnessVersion: harness.BenchVersion, ThinkEffort: job.Effort}.Key()
		if l, ok := finished[key]; ok {
			out.printf("[%d/%d] %s %s seed %d: already done (%s), skipped\n", i+1, len(o.Jobs), job.Model, job.Challenge.Meta.ID, job.Seed, l.Reason)
			lines = append(lines, l)
			continue
		}
		id := job.Challenge.Meta.ID
		if _, checked := broken[id]; !checked {
			broken[id] = o.Check(ctx, job.Challenge)
			if broken[id] != nil && ctx.Err() == nil {
				out.printf("challenge %s: its runs are skipped (for a local challenge folder, put the pinned runtime on PATH): %v\n", id, broken[id])
			}
		}
		if err := broken[id]; err != nil {
			if ctx.Err() != nil {
				sweepErr = ctx.Err()
				break
			}
			out.printf("[%d/%d] %s %s seed %d: skipped, challenge environment not ready\n", i+1, len(o.Jobs), job.Model, id, job.Seed)
			continue
		}
		if job.Model != current {
			if current != "" {
				o.unload(ctx, current)
			}
			current = job.Model
			if _, seen := unavailable[job.Model]; !seen {
				err := <-fetch(job.Model, false)
				fetches[job.Model] = closedWith(err)
				if err != nil {
					unavailable[job.Model] = err
				}
			}
		}
		if err := unavailable[job.Model]; err != nil {
			out.printf("[%d/%d] %s %s seed %d: skipped, model unavailable: %v\n", i+1, len(o.Jobs), job.Model, job.Challenge.Meta.ID, job.Seed, err)
			continue
		}
		if job.Effort != "" {
			err, checked := refused[job.Model]
			if !checked {
				var t ollama.Thinking
				if t, err = o.Thinking(ctx, job.Model); err == nil {
					err = t.CheckEffort(job.Model, job.Effort)
				}
				refused[job.Model] = err
			}
			if err != nil {
				out.printf("[%d/%d] %s %s seed %d: skipped, reasoning effort refused: %v\n", i+1, len(o.Jobs), job.Model, job.Challenge.Meta.ID, job.Seed, err)
				continue
			}
		}
		if next := nextModel(o.Jobs, i, finished, o.Preset, o.ThinkEffort); next != "" && o.Download {
			fetch(next, true)
		}
		label := fmt.Sprintf("[%d/%d] %s %s seed %d", i+1, len(o.Jobs), job.Model, job.Challenge.Meta.ID, job.Seed)
		var watch *Watch
		if o.Sample != nil {
			gateCtx, cancelGate := stopContext(ctx, o.Stop)
			gate, err := o.waitQuiet(gateCtx, out, label)
			cancelGate()
			if err != nil && ctx.Err() == nil && stopped(o.Stop) {
				err = ErrStopped
			}
			if err != nil {
				sweepErr = err
				break
			}
			watch = &Watch{Sample: o.Sample, Interval: o.WatchInterval, Gate: gate, clock: o.clock, now: o.Now}
		}
		if stopped(o.Stop) {
			sweepErr = ErrStopped
			break
		}
		out.printf("%s: running\n", label)
		l, err := o.Run(ctx, job, watch)
		if err != nil {
			l.Reason, l.Error = "error", err.Error()
			l.FinishedAt = time.Now().UTC().Format(time.RFC3339)
		}
		if err := appendLine(SummaryPath(o.Home), l); err != nil {
			sweepErr = err
			break
		}
		lines = append(lines, l)
		out.printf("[%d/%d] %s %s seed %d: %s\n", i+1, len(o.Jobs), job.Model, job.Challenge.Meta.ID, job.Seed, describe(l))
		if o.Submit != nil && l.Finished() && !l.Submitted {
			uploads <- l
		}
		if l.Reason == "abandoned" {
			sweepErr = context.Canceled
			break
		}
	}
	if current != "" {
		o.unload(context.WithoutCancel(ctx), current)
	}
	close(uploads)
	uploaders.Wait()
	return lines, sweepErr
}

func closedWith(err error) chan error {
	ch := make(chan error, 1)
	ch <- err
	return ch
}

func describe(l Line) string {
	s := fmt.Sprintf("%s, tests %d/%d, %d tokens, %d nudges, %.0f s", l.Reason, l.Passed, l.Total, l.TotalTokens, l.Nudges, float64(l.WallMS)/1000)
	if l.Timeout != "" {
		s += " (" + l.Timeout + " timeout)"
	}
	if l.Cap != "" {
		s += " (" + l.Cap + ")"
	}
	if l.Error != "" {
		s += ": " + l.Error
	}
	if m := l.Machine; m != nil && !m.Quiet {
		s += fmt.Sprintf(" (machine busy: other programs median %.1f cores, %d busy foreign runners", m.OtherCPUMedian/100, m.ForeignGPUProcs)
		if m.Gate.TimedOut {
			s += ", quiet gate timed out"
		}
		s += ")"
	}
	if f := l.FirstTry; f != nil {
		s += fmt.Sprintf(" (first try %s", f.Status)
		if f.HiddenTotal > 0 {
			s += fmt.Sprintf(", hidden %d/%d", f.HiddenPassed, f.HiddenTotal)
		}
		s += ")"
	}
	if l.Repair != "" && l.Repair != "not eligible" {
		s += " (repair: " + l.Repair + ")"
	}
	if l.RunDir != "" {
		s += "\n    run: " + l.RunDir
	}
	return s
}

// nextModel is the first model after job i, other than job i's own, that still has a run.
func nextModel(jobs []Job, i int, finished map[string]Line, preset harness.Preset, effort string) string {
	for _, j := range jobs[i+1:] {
		if j.Model == jobs[i].Model {
			continue
		}
		key := Line{Model: j.Model, ChallengeID: j.Challenge.Meta.ID, Preset: preset.ID, PromptSHA256: preset.SHA256, Seed: j.Seed, HarnessVersion: harness.BenchVersion, ThinkEffort: effort}.Key()
		if _, done := finished[key]; !done {
			return j.Model
		}
	}
	return ""
}

// QueueFullBackoff is how long uploads pause after the server's bench queue was full.
const QueueFullBackoff = 60 * time.Second

// DuplicateVerdict is what an upload the server refused as duplicate_run is recorded as: that
// seed is already on the server, so the run counts as submitted.
var DuplicateVerdict = account.Verdict{Status: account.CodeDuplicateRun}

// gradeFirst uploads attempt 1 of a run with a repair round and waits for its grade (see
// RunOneGraded). The upload is recorded as submitted; a run that then gets its repair round
// stays listed by Unsubmitted until attempt 2 is uploaded too.
func (o *Options) gradeFirst(ctx context.Context, runDir string) (account.Verdict, error) {
	v, err := o.Submit(ctx, runDir)
	if err != nil {
		return v, err
	}
	if err := MarkSubmitted(o.Home, o.Server, filepath.Base(runDir), v); err != nil {
		return v, err
	}
	return v, nil
}

// upload sends one finished run and reports whether the server's bench queue was full.
func (o *Options) upload(ctx context.Context, out *lockedWriter, l Line) (queueFull bool) {
	v, err := o.Submit(ctx, l.RunDir)
	switch {
	case account.IsDuplicateRun(err):
		if err := MarkSubmitted(o.Home, o.Server, l.RunID, DuplicateVerdict); err != nil {
			out.printf("upload of %s: %v\n", l.RunID, err)
		}
		out.printf("upload of %s: this seed is already on the server (duplicate_run); marked submitted\n", l.RunID)
		return false
	case account.IsRepairClosed(err):
		if err := MarkSubmitted(o.Home, o.Server, l.RunID, account.Verdict{Status: account.CodeRepairClosed, Attempt: 2}); err != nil {
			out.printf("upload of %s: %v\n", l.RunID, err)
		}
		out.printf("upload of %s: the server has no open repair for this run (repair_closed); attempt 1 stands, marked submitted\n", l.RunID)
		return false
	case account.IsBenchQueueFull(err):
		out.printf("upload of %s: the server's benchmark queue is full (bench_queue_full); kept for puddle submit --bench --all-unsubmitted, next upload in %s\n", l.RunID, QueueFullBackoff)
		return true
	case err != nil:
		out.printf("upload of %s failed: %v (retry: puddle submit --bench --all-unsubmitted)\n", l.RunID, err)
		return false
	}
	if err := MarkSubmitted(o.Home, o.Server, l.RunID, v); err != nil {
		out.printf("upload of %s: %v\n", l.RunID, err)
	}
	out.printf("uploaded %s: %s %s\n", l.RunID, v.Status, v.Permalink)
	return false
}

// ensureModel makes the model available, downloading it if allowed.
func (o *Options) ensureModel(ctx context.Context, out *lockedWriter, model string, background bool) error {
	ok, err := o.Installed(ctx, model)
	if err != nil || ok {
		return err
	}
	if !o.Download {
		return errors.New("not installed (downloads are off)")
	}
	free, err := o.FreeBytes(o.ModelDir)
	if err != nil {
		return fmt.Errorf("check free disk: %w", err)
	}
	if free < o.MinFree {
		return fmt.Errorf("not installed; download skipped: %d GB free, below the %d GB floor", free>>30, o.MinFree>>30)
	}
	label := "downloading"
	if background {
		label = "downloading in the background"
	}
	out.printf("%s %s\n", label, model)
	pullCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	totals, done := map[string]int64{}, map[string]int64{}
	var floorErr error
	last := time.Time{}
	err = o.Pull(pullCtx, model, func(p api.ProgressResponse) {
		if p.Digest == "" || p.Total <= 0 {
			return
		}
		totals[p.Digest], done[p.Digest] = p.Total, p.Completed
		if time.Since(last) < time.Second {
			return
		}
		last = time.Now()
		var remaining int64
		for d, t := range totals {
			remaining += t - done[d]
		}
		if free, err := o.FreeBytes(o.ModelDir); err == nil && int64(free)-remaining < int64(o.MinFree) {
			floorErr = fmt.Errorf("download stopped: it would leave less than %d GB free", o.MinFree>>30)
			cancel()
		}
	})
	if floorErr != nil {
		return floorErr
	}
	if err != nil {
		return fmt.Errorf("download: %w", err)
	}
	out.printf("downloaded %s\n", model)
	return nil
}

func (o *Options) unload(ctx context.Context, model string) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	_ = o.Unload(ctx, model)
}

func (o *Options) defaults() {
	if o.MinFree == 0 {
		o.MinFree = MinFreeBytes
	}
	if o.Out == nil {
		o.Out = io.Discard
	}
	if o.Run == nil {
		o.Run = func(ctx context.Context, job Job, w *Watch) (Line, error) {
			var grade Grade
			if o.Submit != nil {
				grade = o.gradeFirst
			}
			job.EngineManaged = o.EngineManaged
			return RunOneGraded(ctx, o.Home, o.OllamaURL, job, o.Preset, w, grade)
		}
	}
	if o.WatchInterval <= 0 {
		o.WatchInterval = WatchInterval
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Sleep == nil {
		o.Sleep = func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-t.C:
				return nil
			}
		}
	}
	o.clock = &quietClock{}
	if o.Thinking == nil {
		o.Thinking = func(ctx context.Context, model string) (ollama.Thinking, error) {
			return ollama.FetchThinking(ctx, o.OllamaURL, model)
		}
	}
	if o.Check == nil {
		o.Check = func(ctx context.Context, c challenge.Challenge) error {
			return CheckEnvironment(ctx, o.Home, c)
		}
	}
	if o.Installed == nil {
		o.Installed = func(ctx context.Context, model string) (bool, error) {
			models, err := provider.Probe(ctx, o.OllamaURL)
			if err != nil {
				return false, err
			}
			for _, m := range models {
				if m.Name == model || m.Model == model || m.Name == model+":latest" {
					return true, nil
				}
			}
			return false, nil
		}
	}
	if o.Pull == nil {
		o.Pull = func(ctx context.Context, model string, progress func(api.ProgressResponse)) error {
			client, err := apiClient(o.OllamaURL)
			if err != nil {
				return err
			}
			return client.Pull(ctx, &api.PullRequest{Model: model}, func(p api.ProgressResponse) error { progress(p); return nil })
		}
	}
	if o.Unload == nil {
		o.Unload = func(ctx context.Context, model string) error {
			client, err := apiClient(o.OllamaURL)
			if err != nil {
				return err
			}
			stream := false
			zero := api.Duration{}
			return client.Generate(ctx, &api.GenerateRequest{Model: model, Stream: &stream, KeepAlive: &zero}, func(api.GenerateResponse) error { return nil })
		}
	}
	if o.FreeBytes == nil {
		o.FreeBytes = freeBytes
	}
}

func apiClient(raw string) (*api.Client, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	return api.NewClient(u, &http.Client{}), nil
}

// freeBytes is the free space on path's volume, or on its nearest existing parent.
func freeBytes(path string) (uint64, error) {
	for {
		var stat syscall.Statfs_t
		err := syscall.Statfs(path, &stat)
		if err == nil {
			return uint64(stat.Bavail) * uint64(stat.Bsize), nil
		}
		parent := filepath.Dir(path)
		if parent == path {
			return 0, err
		}
		path = parent
	}
}

// Submission is one uploaded benchmark run ($PUDDLE_HOME/bench/submitted.jsonl).
type Submission struct {
	RunID       string `json:"run_id"`
	Server      string `json:"server"`
	RemoteRunID string `json:"remote_run_id"`
	Status      string `json:"status"`
	Permalink   string `json:"permalink,omitempty"`
	SubmittedAt string `json:"submitted_at"`
	// Attempt is the server's attempt number for runs with a repair round (2 for the
	// repaired upload).
	Attempt int `json:"attempt,omitempty"`
}

func submittedPath(home string) string { return filepath.Join(Dir(home), "submitted.jsonl") }

// MarkSubmitted records an upload so --all-unsubmitted skips it.
func MarkSubmitted(home, server, runID string, v account.Verdict) error {
	return appendLine(submittedPath(home), Submission{RunID: runID, Server: server, RemoteRunID: v.RunID, Status: v.Status, Permalink: v.Permalink, SubmittedAt: time.Now().UTC().Format(time.RFC3339), Attempt: v.Attempt})
}

// Unsubmitted lists the finished runs in the summary not yet uploaded to server, oldest
// first, once each. A run whose folder has a repair round (account.RepairFile) is listed
// until its attempt 2 is uploaded.
func Unsubmitted(home, server string) ([]Line, error) {
	lines, err := ReadSummary(home)
	if err != nil {
		return nil, err
	}
	subs, err := readLines[Submission](submittedPath(home))
	if err != nil {
		return nil, err
	}
	sent, repaired := map[string]bool{}, map[string]bool{}
	for _, s := range subs {
		if s.Server == server {
			sent[s.RunID] = true
			repaired[s.RunID] = repaired[s.RunID] || s.Attempt == 2
		}
	}
	var out []Line
	for _, l := range lines {
		if !l.Finished() || l.RunID == "" {
			continue
		}
		if sent[l.RunID] && !repaired[l.RunID] && l.RunDir != "" {
			if _, ok, _ := account.ReadRepair(l.RunDir); ok {
				sent[l.RunID] = false
			}
		}
		if !sent[l.RunID] {
			sent[l.RunID] = true
			out = append(out, l)
		}
	}
	return out, nil
}
