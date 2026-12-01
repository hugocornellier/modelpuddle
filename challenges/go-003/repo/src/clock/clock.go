// Package clock lets the gateway run on the real clock in production and on
// a hand-driven clock in tests.
package clock

import (
	"fmt"
	"sync"
	"time"
)

// Clock tells the time. Everything in the gateway reads time through one.
type Clock interface {
	Now() time.Time
}

// Real is the system clock.
type Real struct{}

// Now returns the current time. The result keeps its monotonic reading, so
// differences between two calls are not disturbed by wall clock jumps.
func (Real) Now() time.Time { return time.Now() }

// Fake is a clock that only moves when told to, and only forward.
type Fake struct {
	mu  sync.Mutex
	now time.Time
}

// NewFake returns a Fake set to start.
func NewFake(start time.Time) *Fake {
	return &Fake{now: start}
}

// Now returns the fake time.
func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// Advance moves the clock forward by d.
func (f *Fake) Advance(d time.Duration) {
	if d < 0 {
		panic(fmt.Sprintf("clock: Advance(%v): the fake clock only moves forward", d))
	}
	f.mu.Lock()
	f.now = f.now.Add(d)
	f.mu.Unlock()
}

// Set moves the clock to t, which must not be before the current fake time.
func (f *Fake) Set(t time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t.Before(f.now) {
		panic(fmt.Sprintf("clock: Set(%v) is before %v", t, f.now))
	}
	f.now = t
}
