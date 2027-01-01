package work

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A queued job has its whole time from when it starts, and a caller that still stops the engine
// keeps the next one waiting.
func TestEditQueueTimeAndLock(t *testing.T) {
	t.Parallel()
	home, repo := t.TempDir(), answerRepo(t)
	lock := filepath.Join(home, "lock")
	free, err := lockJob(lock)
	if err != nil {
		t.Fatal(err)
	}
	const limit = time.Hour
	var deadline time.Time
	var release func()
	queued, ended := make(chan Detached, 1), make(chan Result, 1)
	no := errors.New("no model")
	go func() {
		ended <- RunJob(context.Background(), Job{Home: home, Lock: lock, Repo: repo, Brief: "x", Check: "true", Limit: limit, Queue: true,
			Started: func(d Detached) error { queued <- d; return nil },
			Hold:    func(f func()) { release = f },
			Connect: func(ctx context.Context) (string, string, error) {
				deadline, _ = ctx.Deadline()
				return "", "", no
			}})
	}()
	job := <-queued
	if !job.Started.IsZero() || !held(job.Ticket) {
		t.Errorf("not in the queue: %+v", job)
	}
	freed := time.Now()
	free()
	res := <-ended
	if res.Status != StatusError || res.Error != no.Error() {
		t.Errorf("the job: %s", res.Line())
	}
	if deadline.Before(freed.Add(limit)) {
		t.Errorf("the time ran from %s, before the job started at %s", deadline.Add(-limit), freed)
	}
	if now, err := readJob(filepath.Dir(job.Log())); err != nil || now.Started.Before(freed) {
		t.Errorf("recorded %+v, %v", now, err)
	}
	if _, err := os.Stat(job.Ticket); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("its place is still there: %v", err)
	}
	if _, err := lockJob(lock); !errors.Is(err, ErrBusy) {
		t.Errorf("the lock was free before the engine was stopped: %v", err)
	}
	release()
	if free, err = lockJob(lock); err != nil {
		t.Errorf("the lock is not free: %v", err)
	} else {
		free()
	}
}

// A folder of the queue that is not one is refused: others can write to /tmp too.
func TestEditQueueFolder(t *testing.T) {
	t.Parallel()
	lock := filepath.Join(t.TempDir(), "lock")
	if err := os.Symlink(t.TempDir(), lock+".queue"); err != nil {
		t.Fatal(err)
	}
	if _, err := takeTicket(lock); err == nil {
		t.Error("a link was taken for the queue")
	}
}
