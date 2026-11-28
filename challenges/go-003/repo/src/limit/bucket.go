package limit

import (
	"fmt"
	"time"
)

// Bucket is one client's token bucket for one rule. A request takes its cost
// in tokens; tokens come back one per Interval, up to Burst. A Bucket is not
// safe for concurrent use; Store serialises access.
type Bucket struct {
	interval time.Duration
	burst    int
	tokens   int
	// last is when tokens was last brought up to date.
	last time.Time
}

// Decision is the outcome of one Take.
type Decision struct {
	Allowed bool
	// Remaining is the number of whole tokens left after the request.
	Remaining int
	// Wait is how long until the refused request would be allowed. It is
	// zero for an allowed request.
	Wait time.Duration
}

// NewBucket returns a full bucket for l, created at now.
func NewBucket(l Limit, now time.Time) *Bucket {
	return &Bucket{interval: l.Rate.Interval(), burst: l.Burst, tokens: l.Burst, last: now}
}

// refill credits the tokens earned since the last update.
func (b *Bucket) refill(now time.Time) {
	if now.Before(b.last) {
		// A clock that steps back earns nothing until it catches up.
		return
	}
	earned := int(now.Sub(b.last) / b.interval)
	b.tokens += earned
	if b.tokens > b.burst {
		b.tokens = b.burst
	}
	b.last = now
}

// Take asks for cost tokens at now. If there are enough they are taken;
// otherwise nothing changes and the Decision says how long to wait.
func (b *Bucket) Take(now time.Time, cost int) Decision {
	if cost < 1 || cost > b.burst {
		panic(fmt.Sprintf("limit: cost %d outside 1..%d", cost, b.burst))
	}
	b.refill(now)
	if b.tokens >= cost {
		b.tokens -= cost
		return Decision{Allowed: true, Remaining: b.tokens}
	}
	return Decision{Remaining: b.tokens, Wait: b.wait(now, cost)}
}

// wait is how long until cost tokens are in the bucket. It expects tokens to
// be up to date at now.
func (b *Bucket) wait(now time.Time, cost int) time.Duration {
	missing := cost - b.tokens
	if missing <= 0 {
		return 0
	}
	return time.Duration(missing)*b.interval - now.Sub(b.last)
}

// Tokens reports the whole tokens in the bucket at now.
func (b *Bucket) Tokens(now time.Time) int {
	b.refill(now)
	return b.tokens
}

// Full reports whether the bucket is full at now. A full bucket is the same
// as one that was never created, so the sweep may drop it.
func (b *Bucket) Full(now time.Time) bool {
	return b.Tokens(now) == b.burst
}
