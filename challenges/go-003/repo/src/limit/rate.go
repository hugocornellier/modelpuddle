// Package limit holds the token buckets behind the gateway's rate limits.
package limit

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Rate is Count tokens per Per, for example 60 per minute.
type Rate struct {
	Count int
	Per   time.Duration
}

// minInterval keeps rules from asking for more precision than the gateway
// can honour.
const minInterval = time.Millisecond

var units = map[string]time.Duration{
	"s": time.Second, "sec": time.Second, "second": time.Second,
	"m": time.Minute, "min": time.Minute, "minute": time.Minute,
	"h": time.Hour, "hour": time.Hour,
	"d": 24 * time.Hour, "day": 24 * time.Hour,
}

// ParseRate reads "60/min", "5/s", "1000/hour" or "3/90s". The part after the
// slash is a unit name or a Go duration.
func ParseRate(s string) (Rate, error) {
	count, per, ok := strings.Cut(strings.TrimSpace(s), "/")
	if !ok {
		return Rate{}, fmt.Errorf("rate %q: want COUNT/UNIT, like 60/min", s)
	}
	n, err := strconv.Atoi(strings.TrimSpace(count))
	if err != nil || n <= 0 {
		return Rate{}, fmt.Errorf("rate %q: count must be a positive integer", s)
	}
	per = strings.ToLower(strings.TrimSpace(per))
	d, ok := units[per]
	if !ok {
		d, err = time.ParseDuration(per)
		if err != nil || d <= 0 {
			return Rate{}, fmt.Errorf("rate %q: unknown unit %q", s, per)
		}
	}
	r := Rate{Count: n, Per: d}
	if r.Interval() < minInterval {
		return Rate{}, fmt.Errorf("rate %q: faster than one per %v", s, minInterval)
	}
	return r, nil
}

// Interval is the time it takes to earn one token.
func (r Rate) Interval() time.Duration {
	return r.Per / time.Duration(r.Count)
}

// String formats r the way ParseRate reads it.
func (r Rate) String() string {
	for _, u := range []struct {
		name string
		d    time.Duration
	}{{"day", 24 * time.Hour}, {"hour", time.Hour}, {"min", time.Minute}, {"s", time.Second}} {
		if r.Per == u.d {
			return fmt.Sprintf("%d/%s", r.Count, u.name)
		}
	}
	return fmt.Sprintf("%d/%s", r.Count, r.Per)
}

// Limit is one rule's bucket shape: how fast tokens come back and how many a
// bucket holds at most.
type Limit struct {
	Rate  Rate
	Burst int
}

// Validate reports whether l can back a bucket.
func (l Limit) Validate() error {
	if l.Rate.Count <= 0 || l.Rate.Per <= 0 {
		return errors.New("limit: rate is not set")
	}
	if l.Burst < 1 {
		return fmt.Errorf("limit: burst %d must be at least 1", l.Burst)
	}
	return nil
}
