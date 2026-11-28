// Package lease tracks which worker holds which running job, and until when.
//
// A worker that claims a job gets a lease token. Every later report from that
// worker (heartbeat, complete, fail) quotes the token. A lease lasts for the
// job's timeout and is pushed out by each heartbeat; one that runs out is
// expired by the broker's sweep and the job goes back in line.
package lease

import (
	"sort"
	"time"

	"example.com/jobq/src/job"
)

// Lease is one worker's hold on one attempt of a job.
type Lease struct {
	Token   string    `json:"token"`
	Job     job.ID    `json:"job"`
	Worker  string    `json:"worker"`
	Attempt int       `json:"attempt"`
	Granted time.Time `json:"granted"`
	Expires time.Time `json:"expires"`
}

// Expired reports whether the lease has run out at now.
func (l Lease) Expired(now time.Time) bool { return now.After(l.Expires) }

// Table is not safe for concurrent use; the broker guards it.
type Table struct {
	byToken map[string]*Lease
	byJob   map[job.ID]string
}

// NewTable returns an empty table.
func NewTable() *Table {
	return &Table{byToken: map[string]*Lease{}, byJob: map[job.ID]string{}}
}

// Len reports how many leases are held.
func (t *Table) Len() int { return len(t.byJob) }

// Put records a lease. A job holds at most one lease, so any lease the job
// already held is dropped.
func (t *Table) Put(l Lease) {
	if old, ok := t.byJob[l.Job]; ok && old != l.Token {
		delete(t.byToken, old)
	}
	c := l
	t.byToken[l.Token] = &c
	t.byJob[l.Job] = l.Token
}

// Get returns the lease a token stands for.
func (t *Table) Get(token string) (Lease, bool) {
	l, ok := t.byToken[token]
	if !ok {
		return Lease{}, false
	}
	return *l, true
}

// ForJob returns the lease a job is running under.
func (t *Table) ForJob(id job.ID) (Lease, bool) {
	token, ok := t.byJob[id]
	if !ok {
		return Lease{}, false
	}
	return t.Get(token)
}

// Extend pushes a lease's expiry out to until. It never shortens a lease.
func (t *Table) Extend(token string, until time.Time) (Lease, bool) {
	l, ok := t.byToken[token]
	if !ok {
		return Lease{}, false
	}
	if until.After(l.Expires) {
		l.Expires = until
	}
	return *l, true
}

// Release drops a lease once its attempt has ended.
func (t *Table) Release(token string) (Lease, bool) {
	l, ok := t.byToken[token]
	if !ok {
		return Lease{}, false
	}
	delete(t.byToken, token)
	if t.byJob[l.Job] == token {
		delete(t.byJob, l.Job)
	}
	return *l, true
}

// Due returns every lease that has run out at now, oldest expiry first. It
// changes nothing; the broker expires each one through its journal.
func (t *Table) Due(now time.Time) []Lease {
	var out []Lease
	for _, token := range t.byJob {
		if l := t.byToken[token]; l != nil && l.Expired(now) {
			out = append(out, *l)
		}
	}
	sortLeases(out)
	return out
}

// Expire takes a run-out lease off its job, so the job can be handed out
// again.
func (t *Table) Expire(token string) (Lease, bool) {
	l, ok := t.byToken[token]
	if !ok {
		return Lease{}, false
	}
	if t.byJob[l.Job] == token {
		delete(t.byJob, l.Job)
	}
	return *l, true
}

// All returns every held lease, oldest expiry first.
func (t *Table) All() []Lease {
	out := make([]Lease, 0, len(t.byJob))
	for _, token := range t.byJob {
		if l := t.byToken[token]; l != nil {
			out = append(out, *l)
		}
	}
	sortLeases(out)
	return out
}

func sortLeases(ls []Lease) {
	sort.Slice(ls, func(i, j int) bool {
		if !ls[i].Expires.Equal(ls[j].Expires) {
			return ls[i].Expires.Before(ls[j].Expires)
		}
		if ls[i].Job != ls[j].Job {
			return ls[i].Job.Seq() < ls[j].Job.Seq()
		}
		return ls[i].Token < ls[j].Token
	})
}
