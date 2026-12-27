package bench

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"modelpuddle.com/puddle/internal/account"
	"modelpuddle.com/puddle/internal/challenge"
)

// Closing Stop while a run is going on lets that run finish and be uploaded; no other run
// starts, and the sweep ends with ErrStopped.
func TestSweepStopFinishesTheCurrentRun(t *testing.T) {
	home := t.TempDir()
	log := &sweepLog{}
	stop := make(chan struct{})
	opts := fakeSweep(home, log, Plan([]string{"a"}, []challenge.Challenge{chal("x")}, 3, 1, RunsFirst), func(Job) string { return "done" })
	run := opts.Run
	opts.Run = func(ctx context.Context, j Job, w *Watch) (Line, error) {
		if j.Seed == 1 {
			close(stop)
			// The run goes on after the signal; its context is not cancelled.
			select {
			case <-ctx.Done():
				return Line{}, ctx.Err()
			case <-time.After(20 * time.Millisecond):
			}
		}
		return run(ctx, j, w)
	}
	opts.Stop = stop
	opts.Server = "https://example.test"
	var mu sync.Mutex
	var uploaded []string
	opts.Submit = func(ctx context.Context, runDir string) (account.Verdict, error) {
		time.Sleep(20 * time.Millisecond)
		if ctx.Err() != nil {
			return account.Verdict{}, ctx.Err()
		}
		mu.Lock()
		defer mu.Unlock()
		uploaded = append(uploaded, runDir)
		return account.Verdict{RunID: "remote", Status: "passed"}, nil
	}
	var out strings.Builder
	opts.Out = &out
	lines, err := Sweep(context.Background(), opts)
	if !errors.Is(err, ErrStopped) || len(lines) != 1 || lines[0].Reason != "done" || log.String() != "run:a/1 unload:a" {
		t.Fatalf("sweep: %d lines, %v, log %s\n%s", len(lines), err, log.String(), out.String())
	}
	if len(uploaded) != 1 || !strings.Contains(out.String(), "uploaded a-1: passed") {
		t.Fatalf("upload: %v\n%s", uploaded, out.String())
	}
	if left, _ := Unsubmitted(home, opts.Server); len(left) != 0 {
		t.Fatalf("unsubmitted after a graceful stop: %+v", left)
	}
}

// Closing Stop during the quiet-machine wait before a run ends the wait at once, and no run
// starts.
func TestSweepStopEndsTheQuietWait(t *testing.T) {
	log := &sweepLog{}
	stop := make(chan struct{})
	opts := fakeSweep(t.TempDir(), log, Plan([]string{"a"}, []challenge.Challenge{chal("x")}, 2, 1, RunsFirst), func(Job) string { return "done" })
	opts.Stop = stop
	opts.MaxWait = time.Hour
	opts.Sample = func(context.Context) (Reading, error) { return Reading{}, errors.New("busy") }
	var once sync.Once
	opts.Sleep = func(ctx context.Context, d time.Duration) error {
		once.Do(func() { close(stop) })
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Second):
			return errors.New("the wait was not stopped")
		}
	}
	var out strings.Builder
	opts.Out = &out
	start := time.Now()
	lines, err := Sweep(context.Background(), opts)
	if !errors.Is(err, ErrStopped) || len(lines) != 0 || strings.Contains(log.String(), "run:") || time.Since(start) > 5*time.Second {
		t.Fatalf("sweep: %d lines, %v, log %s\n%s", len(lines), err, log.String(), out.String())
	}
}
