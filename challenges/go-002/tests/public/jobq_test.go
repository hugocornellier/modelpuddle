package jobq

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"example.com/jobq/src/clock"
	"example.com/jobq/src/job"
)

var start = time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)

func setup(t *testing.T) (*Broker, *clock.Fake, *bytes.Buffer) {
	t.Helper()
	clk, log := clock.NewFake(start), &bytes.Buffer{}
	return New(Options{Clock: clk, Journal: log}), clk, log
}

func submit(t *testing.T, b *Broker, max int) job.ID {
	t.Helper()
	id, err := b.Submit(job.Spec{Kind: "render", MaxAttempts: max, Timeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func claim(t *testing.T, b *Broker, worker string) Task {
	t.Helper()
	task, ok, err := b.Claim(worker)
	if err != nil || !ok {
		t.Fatalf("%s: claim = %v, %v; want a task", worker, ok, err)
	}
	return task
}

func TestRunToCompletion(t *testing.T) {
	b, clk, _ := setup(t)
	id := submit(t, b, 3)
	task := claim(t, b, "w1")
	clk.Advance(20 * time.Second)
	if _, err := b.Heartbeat(id, task.Token); err != nil {
		t.Fatal(err)
	}
	clk.Advance(20 * time.Second)
	if n, _ := b.Reap(); n != 0 {
		t.Fatalf("reap expired %d leases; the heartbeat should have kept it", n)
	}
	if err := b.Complete(id, task.Token, "ok"); err != nil {
		t.Fatal(err)
	}
	if j, _ := b.Job(id); j.State != job.Done || j.Result != "ok" {
		t.Fatalf("job = %+v", j)
	}
}

func TestFailedAttemptsBackOffThenDie(t *testing.T) {
	b, clk, _ := setup(t)
	id := submit(t, b, 2)
	task := claim(t, b, "w1")
	if err := b.Fail(id, task.Token, "boom"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := b.Claim("w2"); ok {
		t.Fatal("claimed during the backoff")
	}
	clk.Advance(11 * time.Second)
	task = claim(t, b, "w2")
	if err := b.Fail(id, task.Token, "boom again"); err != nil {
		t.Fatal(err)
	}
	if j, _ := b.Job(id); j.State != job.Dead || j.LastError != "boom again" {
		t.Fatalf("job = %+v", j)
	}
}

func TestRestartKeepsRunningWorker(t *testing.T) {
	b, clk, log := setup(t)
	j1, j2 := submit(t, b, 3), submit(t, b, 3)
	task := claim(t, b, "w1")
	b, err := Open(Options{Clock: clk, Journal: log}, bytes.NewReader(append([]byte(nil), log.Bytes()...)))
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Complete(j1, task.Token, "ok"); err != nil {
		t.Fatal(err)
	}
	if got := claim(t, b, "w2"); got.Job != j2 {
		t.Fatalf("w2 got %s, want %s", got.Job, j2)
	}
}

func TestLateWorkerIsRefused(t *testing.T) {
	b, clk, _ := setup(t)
	id := submit(t, b, 3)
	old := claim(t, b, "w1")
	clk.Advance(31 * time.Second)
	if n, _ := b.Reap(); n != 1 {
		t.Fatalf("reap expired %d leases, want 1", n)
	}
	clk.Advance(time.Minute)
	cur := claim(t, b, "w2")
	if err := b.Complete(id, old.Token, "late"); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("late complete = %v, want ErrLeaseLost", err)
	}
	if err := b.Complete(id, cur.Token, "fresh"); err != nil {
		t.Fatal(err)
	}
	if j, _ := b.Job(id); j.Result != "fresh" {
		t.Fatalf("result = %q, want fresh", j.Result)
	}
}
