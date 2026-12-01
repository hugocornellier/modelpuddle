// Package backoff decides how long a job waits before it runs again after a
// failed attempt.
package backoff

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Policy is exponential backoff: the wait after attempt n is
// Base * Factor^(n-1), never more than Max.
type Policy struct {
	Base   time.Duration
	Factor int
	Max    time.Duration
}

// Default is what the daemon uses when no policy is configured.
var Default = Policy{Base: 10 * time.Second, Factor: 2, Max: 5 * time.Minute}

// Normalize fills in zero fields from Default.
func (p Policy) Normalize() Policy {
	if p.Base <= 0 {
		p.Base = Default.Base
	}
	if p.Factor < 1 {
		p.Factor = Default.Factor
	}
	if p.Max <= 0 {
		p.Max = Default.Max
	}
	if p.Max < p.Base {
		p.Max = p.Base
	}
	return p
}

// Delay returns the wait after the given attempt (1 for the first run)
// failed.
func (p Policy) Delay(attempt int) time.Duration {
	p = p.Normalize()
	d := p.Base
	for i := 1; i < attempt; i++ {
		if d >= p.Max/time.Duration(p.Factor) {
			return p.Max
		}
		d *= time.Duration(p.Factor)
	}
	if d > p.Max {
		return p.Max
	}
	return d
}

// Schedule lists the waits after each of the first n attempts.
func (p Policy) Schedule(n int) []time.Duration {
	out := make([]time.Duration, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, p.Delay(i))
	}
	return out
}

// String formats the policy the way Parse reads it, e.g. "10s*2<=5m0s".
func (p Policy) String() string {
	return fmt.Sprintf("%s*%d<=%s", p.Base, p.Factor, p.Max)
}

// Parse reads a policy written as "base*factor<=max". The factor and the
// cap may be left out: "10s", "10s*3" and "10s<=1m" are all accepted.
func Parse(s string) (Policy, error) {
	var p Policy
	rest := strings.TrimSpace(s)
	if before, after, ok := strings.Cut(rest, "<="); ok {
		d, err := time.ParseDuration(strings.TrimSpace(after))
		if err != nil {
			return Policy{}, fmt.Errorf("backoff cap: %w", err)
		}
		p.Max, rest = d, before
	}
	if before, after, ok := strings.Cut(rest, "*"); ok {
		f, err := strconv.Atoi(strings.TrimSpace(after))
		if err != nil || f < 1 {
			return Policy{}, fmt.Errorf("backoff factor %q must be a whole number of at least 1", after)
		}
		p.Factor, rest = f, before
	}
	d, err := time.ParseDuration(strings.TrimSpace(rest))
	if err != nil {
		return Policy{}, fmt.Errorf("backoff base: %w", err)
	}
	if d <= 0 {
		return Policy{}, fmt.Errorf("backoff base %s must be positive", d)
	}
	p.Base = d
	return p.Normalize(), nil
}
