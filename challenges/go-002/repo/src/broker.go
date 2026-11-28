// Package jobq is a small job queue. Clients submit jobs, workers claim them
// under a lease, keep the lease alive with heartbeats, and report the result.
// A job whose attempt fails is retried after a backoff until it runs out of
// attempts. Every change is journaled first, so a restarted broker replays
// the journal and carries on where it stopped.
package jobq

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"example.com/jobq/src/backoff"
	"example.com/jobq/src/clock"
	"example.com/jobq/src/job"
	"example.com/jobq/src/journal"
	"example.com/jobq/src/lease"
	"example.com/jobq/src/queue"
)

var (
	// ErrNotFound means no job has the given ID.
	ErrNotFound = errors.New("no such job")
	// ErrLeaseLost means the lease quoted in a report is not (or no longer)
	// the one the job is running under. The worker must stop and drop its
	// work; the report changed nothing.
	ErrLeaseLost = errors.New("lease lost")
	// ErrFinished means the job is done or dead and cannot be changed.
	ErrFinished = errors.New("job already finished")
	// ErrBadRequest wraps errors about a request that is missing something.
	ErrBadRequest = errors.New("bad request")
)

// Defaults for specs that leave a field out.
const (
	DefaultTimeout     = 30 * time.Second
	DefaultMaxAttempts = 3
)

// Options configures a broker.
type Options struct {
	Clock   clock.Clock    // defaults to the wall clock
	Journal io.Writer      // where events are written; nil keeps no journal
	Backoff backoff.Policy // zero fields come from backoff.Default

	DefaultTimeout     time.Duration // for specs without a timeout
	DefaultMaxAttempts int           // for specs without max_attempts
}

// Task is what a worker gets when it claims a job.
type Task struct {
	Job     job.ID    `json:"job"`
	Token   string    `json:"token"`
	Kind    string    `json:"kind"`
	Payload string    `json:"payload,omitempty"`
	Attempt int       `json:"attempt"`
	Expires time.Time `json:"expires"`
}

// Stats counts what the broker has done since its journal began.
type Stats struct {
	Submitted int `json:"submitted"`
	Claimed   int `json:"claimed"`
	Completed int `json:"completed"`
	Failed    int `json:"failed"`
	TimedOut  int `json:"timed_out"`
	Canceled  int `json:"canceled"`
	Dead      int `json:"dead"`

	Pending int `json:"pending"`
	Running int `json:"running"`
}

// Broker owns the job table. All methods are safe for concurrent use.
type Broker struct {
	mu      sync.Mutex
	clock   clock.Clock
	policy  backoff.Policy
	timeout time.Duration
	tries   int
	log     *journal.Writer

	jobs    map[job.ID]*job.Job
	queue   *queue.Queue
	leases  *lease.Table
	lastJob int
	lastTok int
	stats   Stats
}

func newBroker(opts Options) *Broker {
	b := &Broker{
		clock:   opts.Clock,
		policy:  opts.Backoff.Normalize(),
		timeout: opts.DefaultTimeout,
		tries:   opts.DefaultMaxAttempts,
		jobs:    map[job.ID]*job.Job{},
		queue:   queue.New(),
		leases:  lease.NewTable(),
	}
	if b.clock == nil {
		b.clock = clock.Real{}
	}
	if b.timeout <= 0 {
		b.timeout = DefaultTimeout
	}
	if b.tries <= 0 {
		b.tries = DefaultMaxAttempts
	}
	return b
}

// New returns a broker with an empty job table that journals to
// opts.Journal.
func New(opts Options) *Broker {
	b := newBroker(opts)
	b.log = journal.NewWriter(opts.Journal, journal.Tail{})
	return b
}

// Open rebuilds a broker from the journal in r, then journals new events to
// opts.Journal (normally the same file, opened for appending). Workers that
// were running when the old broker stopped keep their leases.
func Open(opts Options, r io.Reader) (*Broker, error) {
	b := newBroker(opts)
	tail, err := journal.Read(r, b.apply)
	if err != nil {
		return nil, err
	}
	b.log = journal.NewWriter(opts.Journal, tail)
	return b, nil
}

// record journals e and then applies it. Nothing changes unless the event
// was written.
func (b *Broker) record(e journal.Event) error {
	e, err := b.log.Append(e)
	if err != nil {
		return err
	}
	return b.apply(e)
}

// apply changes the job table for one event. It runs both for live events
// and while replaying a journal, so it must only use what the event holds.
func (b *Broker) apply(e journal.Event) error {
	switch e.Kind {
	case journal.Submit:
		return b.applySubmit(e)
	case journal.Claim:
		return b.applyClaim(e)
	case journal.Heartbeat:
		return b.applyHeartbeat(e)
	case journal.Complete:
		return b.applyComplete(e)
	case journal.Fail:
		return b.applyFail(e)
	case journal.Expire:
		return b.applyExpire(e)
	case journal.Cancel:
		return b.applyCancel(e)
	}
	return fmt.Errorf("unknown event kind %q", e.Kind)
}

func (b *Broker) applySubmit(e journal.Event) error {
	if _, ok := b.jobs[e.Job]; ok {
		return fmt.Errorf("job %s submitted twice", e.Job)
	}
	j := &job.Job{ID: e.Job, Spec: *e.Spec, State: job.Pending, Created: e.At, ReadyAt: e.At}
	b.jobs[j.ID] = j
	if n := j.ID.Seq(); n > b.lastJob {
		b.lastJob = n
	}
	b.queue.Push(j.ID, j.Spec.Priority, j.ReadyAt)
	b.stats.Submitted++
	return nil
}

func (b *Broker) applyClaim(e journal.Event) error {
	j, err := b.find(e.Job)
	if err != nil {
		return err
	}
	if j.State != job.Pending {
		return fmt.Errorf("claim of %s while %s", j.ID, j.State)
	}
	b.queue.Remove(j.ID)
	j.State = job.Running
	j.Attempts++
	j.History = append(j.History, job.Attempt{N: j.Attempts, Worker: e.Worker, Started: e.At, Outcome: job.OutcomeRunning})
	b.leases.Put(lease.Lease{Token: e.Token, Job: j.ID, Worker: e.Worker, Attempt: j.Attempts, Granted: e.At, Expires: e.Until})
	b.stats.Claimed++
	return nil
}

func (b *Broker) applyHeartbeat(e journal.Event) error {
	if _, ok := b.leases.Extend(e.Token, e.Until); !ok {
		return fmt.Errorf("heartbeat for unknown lease %s", e.Token)
	}
	return nil
}

func (b *Broker) applyComplete(e journal.Event) error {
	j, err := b.find(e.Job)
	if err != nil {
		return err
	}
	b.leases.Release(e.Token)
	j.Close(e.At, job.OutcomeDone, "")
	j.State = job.Done
	j.Result = e.Result
	j.LastError = ""
	j.Finished = e.At
	b.stats.Completed++
	return nil
}

func (b *Broker) applyFail(e journal.Event) error {
	j, err := b.find(e.Job)
	if err != nil {
		return err
	}
	b.leases.Release(e.Token)
	j.Close(e.At, job.OutcomeFailed, e.Error)
	j.LastError = e.Error
	b.stats.Failed++
	if j.AttemptsLeft() == 0 {
		j.State = job.Dead
		j.Finished = e.At
		b.queue.Remove(j.ID)
		b.stats.Dead++
		return nil
	}
	j.State = job.Pending
	j.ReadyAt = e.At.Add(b.policy.Delay(j.Attempts))
	b.queue.Push(j.ID, j.Spec.Priority, j.ReadyAt)
	return nil
}

func (b *Broker) applyExpire(e journal.Event) error {
	j, err := b.find(e.Job)
	if err != nil {
		return err
	}
	b.leases.Expire(e.Token)
	j.Close(e.At, job.OutcomeTimedOut, "lease expired")
	b.stats.TimedOut++
	// The worker went quiet. Put the job back in line for another worker.
	j.State = job.Pending
	j.ReadyAt = e.At
	b.queue.Push(j.ID, j.Spec.Priority, j.ReadyAt)
	return nil
}

func (b *Broker) applyCancel(e journal.Event) error {
	j, err := b.find(e.Job)
	if err != nil {
		return err
	}
	if l, ok := b.leases.ForJob(j.ID); ok {
		b.leases.Release(l.Token)
	}
	b.queue.Remove(j.ID)
	j.Close(e.At, job.OutcomeCanceled, "canceled")
	j.State = job.Dead
	j.LastError = "canceled"
	j.Finished = e.At
	b.stats.Canceled++
	b.stats.Dead++
	return nil
}

func (b *Broker) find(id job.ID) (*job.Job, error) {
	j, ok := b.jobs[id]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return j, nil
}

// normalize fills in a spec's defaults.
func (b *Broker) normalize(s job.Spec) job.Spec {
	s.Kind = strings.TrimSpace(s.Kind)
	if s.MaxAttempts == 0 {
		s.MaxAttempts = b.tries
	}
	if s.Timeout == 0 {
		s.Timeout = b.timeout
	}
	return s
}

// Submit adds a job and returns its ID.
func (b *Broker) Submit(spec job.Spec) (job.ID, error) {
	spec = b.normalize(spec)
	if err := spec.Validate(); err != nil {
		return "", err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	id := job.FormatID(b.lastJob + 1)
	if err := b.record(journal.Event{Kind: journal.Submit, At: b.clock.Now(), Job: id, Spec: &spec}); err != nil {
		return "", err
	}
	return id, nil
}

// Claim hands the best ready job to worker. It reports false when no job is
// ready.
func (b *Broker) Claim(worker string) (Task, bool, error) {
	worker = strings.TrimSpace(worker)
	if worker == "" {
		return Task{}, false, fmt.Errorf("%w: worker name is required", ErrBadRequest)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.clock.Now()
	for {
		entry, ok := b.queue.Pop(now)
		if !ok {
			return Task{}, false, nil
		}
		j := b.jobs[entry.ID]
		if j == nil || j.State != job.Pending {
			continue
		}
		b.lastTok++
		token := "lease-" + strconv.Itoa(b.lastTok)
		until := now.Add(j.Spec.Timeout)
		err := b.record(journal.Event{Kind: journal.Claim, At: now, Job: j.ID, Token: token, Worker: worker, Until: until})
		if err != nil {
			b.queue.Push(j.ID, j.Spec.Priority, j.ReadyAt)
			return Task{}, false, err
		}
		return Task{Job: j.ID, Token: token, Kind: j.Spec.Kind, Payload: j.Spec.Payload, Attempt: j.Attempts, Expires: until}, true, nil
	}
}

// held finds the lease a worker's report quotes.
func (b *Broker) held(id job.ID, token string) (lease.Lease, error) {
	if _, ok := b.jobs[id]; !ok {
		return lease.Lease{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	l, ok := b.leases.Get(token)
	if !ok {
		return lease.Lease{}, fmt.Errorf("%w: %s", ErrLeaseLost, token)
	}
	return l, nil
}

// Heartbeat keeps a lease alive for another full timeout and returns the new
// expiry.
func (b *Broker) Heartbeat(id job.ID, token string) (time.Time, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	l, err := b.held(id, token)
	if err != nil {
		return time.Time{}, err
	}
	now := b.clock.Now()
	until := now.Add(b.jobs[l.Job].Spec.Timeout)
	if err := b.record(journal.Event{Kind: journal.Heartbeat, At: now, Job: l.Job, Token: token, Until: until}); err != nil {
		return time.Time{}, err
	}
	return until, nil
}

// Complete records a successful attempt.
func (b *Broker) Complete(id job.ID, token, result string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	l, err := b.held(id, token)
	if err != nil {
		return err
	}
	return b.record(journal.Event{Kind: journal.Complete, At: b.clock.Now(), Job: l.Job, Token: token, Result: result})
}

// Fail records a failed attempt. The job runs again after its backoff, or is
// dead once it has used all its attempts.
func (b *Broker) Fail(id job.ID, token, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "failed"
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	l, err := b.held(id, token)
	if err != nil {
		return err
	}
	return b.record(journal.Event{Kind: journal.Fail, At: b.clock.Now(), Job: l.Job, Token: token, Error: reason})
}

// Cancel gives up on a job that has not finished. A worker running it learns
// at its next report, which is refused with ErrLeaseLost.
func (b *Broker) Cancel(id job.ID) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	j, err := b.find(id)
	if err != nil {
		return err
	}
	if j.State.Final() {
		return fmt.Errorf("%w: %s is %s", ErrFinished, id, j.State)
	}
	return b.record(journal.Event{Kind: journal.Cancel, At: b.clock.Now(), Job: id})
}

// Reap expires every lease that has run out and returns how many it
// expired. The daemon calls it every few seconds.
func (b *Broker) Reap() (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.clock.Now()
	due := b.leases.Due(now)
	for i, l := range due {
		if err := b.record(journal.Event{Kind: journal.Expire, At: now, Job: l.Job, Token: l.Token}); err != nil {
			return i, err
		}
	}
	return len(due), nil
}

// Job returns a copy of one job.
func (b *Broker) Job(id job.ID) (job.Job, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	j, err := b.find(id)
	if err != nil {
		return job.Job{}, err
	}
	return j.Clone(), nil
}

// Jobs returns copies of the jobs in the given states, oldest first. With no
// states it returns every job.
func (b *Broker) Jobs(states ...job.State) []job.Job {
	b.mu.Lock()
	defer b.mu.Unlock()
	want := map[job.State]bool{}
	for _, s := range states {
		want[s] = true
	}
	out := make([]job.Job, 0, len(b.jobs))
	for _, j := range b.jobs {
		if len(want) == 0 || want[j.State] {
			out = append(out, j.Clone())
		}
	}
	sort.Slice(out, func(i, k int) bool { return out[i].ID.Seq() < out[k].ID.Seq() })
	return out
}

// Leases returns every lease currently held, oldest expiry first.
func (b *Broker) Leases() []lease.Lease {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.leases.All()
}

// Stats returns the broker's counters.
func (b *Broker) Stats() Stats {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.stats
	for _, j := range b.jobs {
		switch j.State {
		case job.Pending:
			s.Pending++
		case job.Running:
			s.Running++
		}
	}
	return s
}

// NextWake returns when the broker next has something to do on its own: the
// earliest lease expiry or end of a backoff. The daemon sleeps until then.
func (b *Broker) NextWake() (time.Time, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var next time.Time
	if t, ok := b.queue.NextReady(); ok {
		next = t
	}
	if held := b.leases.All(); len(held) > 0 {
		if next.IsZero() || held[0].Expires.Before(next) {
			next = held[0].Expires
		}
	}
	return next, !next.IsZero()
}
