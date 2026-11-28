// Package worker runs jobs for a broker: it claims a task, runs the handler
// registered for the task's kind, keeps the lease alive while the handler
// works, and reports how it went.
package worker

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	jobq "example.com/jobq/src"
	"example.com/jobq/src/job"
)

// Client is the part of the broker a worker talks to. *jobq.Broker
// implements it directly; HTTPClient implements it over the API.
type Client interface {
	Claim(worker string) (jobq.Task, bool, error)
	Heartbeat(id job.ID, token string) (time.Time, error)
	Complete(id job.ID, token, result string) error
	Fail(id job.ID, token, reason string) error
}

// Handler runs one task. Returning an error fails the attempt; the broker
// then retries it after a backoff.
type Handler func(ctx context.Context, t jobq.Task) (string, error)

// Runner claims and runs tasks one at a time.
type Runner struct {
	Name     string
	Client   Client
	Handlers map[string]Handler

	// Beat is how often a running task's lease is renewed. It defaults to a
	// third of the time left on the lease when the task was claimed.
	Beat time.Duration

	// After, if set, replaces time.After for the heartbeat loop, so tests can
	// drive it by hand.
	After func(time.Duration) <-chan time.Time
}

// ErrNoHandler fails a task whose kind has no handler.
var ErrNoHandler = errors.New("no handler for this kind")

// RunOnce claims one task and runs it to the end. It reports false when the
// broker had nothing ready.
func (r *Runner) RunOnce(ctx context.Context) (bool, error) {
	task, ok, err := r.Client.Claim(r.Name)
	if err != nil || !ok {
		return false, err
	}
	h := r.Handlers[task.Kind]
	if h == nil {
		return true, r.Client.Fail(task.Job, task.Token, fmt.Sprintf("%v: %q", ErrNoHandler, task.Kind))
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	lost := make(chan error, 1)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		r.keepAlive(runCtx, task, cancel, lost)
	}()

	result, runErr := r.call(runCtx, h, task)
	cancel()
	wg.Wait()

	select {
	case err := <-lost:
		// The broker has given the task to someone else (or canceled it).
		// Whatever the handler produced must not be reported.
		return true, err
	default:
	}
	if runErr != nil {
		return true, r.Client.Fail(task.Job, task.Token, runErr.Error())
	}
	return true, r.Client.Complete(task.Job, task.Token, result)
}

// call runs the handler, turning a panic into a failed attempt.
func (r *Runner) call(ctx context.Context, h Handler, t jobq.Task) (result string, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("handler panicked: %v", p)
		}
	}()
	return h(ctx, t)
}

func (r *Runner) keepAlive(ctx context.Context, t jobq.Task, cancel func(), lost chan<- error) {
	after := r.After
	if after == nil {
		after = time.After
	}
	beat := r.Beat
	if beat <= 0 {
		beat = time.Until(t.Expires) / 3
		if beat < 100*time.Millisecond {
			beat = 100 * time.Millisecond
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-after(beat):
		}
		if _, err := r.Client.Heartbeat(t.Job, t.Token); err != nil {
			if errors.Is(err, jobq.ErrLeaseLost) || errors.Is(err, jobq.ErrNotFound) {
				lost <- err
				cancel()
				return
			}
			// A network blip: keep working and try again at the next beat.
		}
	}
}

// Run calls RunOnce until ctx ends, waiting idle between empty claims.
func (r *Runner) Run(ctx context.Context, idle time.Duration) error {
	after := r.After
	if after == nil {
		after = time.After
	}
	for {
		if ctx.Err() != nil {
			return nil
		}
		ran, err := r.RunOnce(ctx)
		if err != nil && !errors.Is(err, jobq.ErrLeaseLost) {
			return err
		}
		if ran {
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case <-after(idle):
		}
	}
}
