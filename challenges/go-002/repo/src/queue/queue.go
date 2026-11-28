// Package queue keeps the line of jobs waiting to run. Jobs that are waiting
// out a backoff sit in a delayed heap ordered by the time they become ready;
// once ready they move to a run heap ordered by priority, then by arrival.
package queue

import (
	"container/heap"
	"time"

	"example.com/jobq/src/job"
)

// Entry is one job waiting in line.
type Entry struct {
	ID       job.ID
	Priority int
	ReadyAt  time.Time
	seq      uint64
	index    int
	ready    bool
}

// Queue is not safe for concurrent use; the broker guards it.
type Queue struct {
	delayed delayedHeap
	ready   readyHeap
	byID    map[job.ID]*Entry
	seq     uint64
}

// New returns an empty queue.
func New() *Queue { return &Queue{byID: map[job.ID]*Entry{}} }

// Len reports how many jobs are waiting, ready or not.
func (q *Queue) Len() int { return len(q.byID) }

// Has reports whether id is waiting.
func (q *Queue) Has(id job.ID) bool { _, ok := q.byID[id]; return ok }

// Push adds a job that becomes ready at readyAt. A job that is already
// waiting is moved to its new place instead of being added twice.
func (q *Queue) Push(id job.ID, priority int, readyAt time.Time) {
	q.Remove(id)
	q.seq++
	e := &Entry{ID: id, Priority: priority, ReadyAt: readyAt, seq: q.seq}
	q.byID[id] = e
	heap.Push(&q.delayed, e)
}

// Remove takes id out of line. It reports whether it was there.
func (q *Queue) Remove(id job.ID) bool {
	e, ok := q.byID[id]
	if !ok {
		return false
	}
	delete(q.byID, id)
	if e.ready {
		heap.Remove(&q.ready, e.index)
	} else {
		heap.Remove(&q.delayed, e.index)
	}
	return true
}

// promote moves every entry whose backoff has ended to the run heap.
func (q *Queue) promote(now time.Time) {
	for len(q.delayed) > 0 && !q.delayed[0].ReadyAt.After(now) {
		e := heap.Pop(&q.delayed).(*Entry)
		e.ready = true
		heap.Push(&q.ready, e)
	}
}

// Pop takes the best ready job out of line.
func (q *Queue) Pop(now time.Time) (Entry, bool) {
	q.promote(now)
	if len(q.ready) == 0 {
		return Entry{}, false
	}
	e := heap.Pop(&q.ready).(*Entry)
	delete(q.byID, e.ID)
	return *e, true
}

// Peek returns the best ready job without taking it.
func (q *Queue) Peek(now time.Time) (Entry, bool) {
	q.promote(now)
	if len(q.ready) == 0 {
		return Entry{}, false
	}
	return *q.ready[0], true
}

// NextReady returns the earliest time a delayed job becomes ready.
func (q *Queue) NextReady() (time.Time, bool) {
	if len(q.delayed) == 0 {
		return time.Time{}, false
	}
	return q.delayed[0].ReadyAt, true
}

// Ready counts the jobs that could be handed out at now.
func (q *Queue) Ready(now time.Time) int {
	q.promote(now)
	return len(q.ready)
}

type delayedHeap []*Entry

func (h delayedHeap) Len() int { return len(h) }
func (h delayedHeap) Less(i, j int) bool {
	if !h[i].ReadyAt.Equal(h[j].ReadyAt) {
		return h[i].ReadyAt.Before(h[j].ReadyAt)
	}
	return h[i].seq < h[j].seq
}
func (h delayedHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].index, h[j].index = i, j
}
func (h *delayedHeap) Push(x any) {
	e := x.(*Entry)
	e.index = len(*h)
	*h = append(*h, e)
}
func (h *delayedHeap) Pop() any {
	old := *h
	e := old[len(old)-1]
	old[len(old)-1] = nil
	*h = old[:len(old)-1]
	return e
}

type readyHeap []*Entry

func (h readyHeap) Len() int { return len(h) }
func (h readyHeap) Less(i, j int) bool {
	if h[i].Priority != h[j].Priority {
		return h[i].Priority > h[j].Priority
	}
	return h[i].seq < h[j].seq
}
func (h readyHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].index, h[j].index = i, j
}
func (h *readyHeap) Push(x any) {
	e := x.(*Entry)
	e.index = len(*h)
	*h = append(*h, e)
}
func (h *readyHeap) Pop() any {
	old := *h
	e := old[len(old)-1]
	old[len(old)-1] = nil
	*h = old[:len(old)-1]
	return e
}
