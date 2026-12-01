package limit

import (
	"sort"
	"sync"
	"time"
)

// Key names one bucket: a rule and the client it limits.
type Key struct {
	Rule   string
	Client string
}

// Store holds every live bucket. Buckets are created full on first use and
// dropped by Sweep once they are full again.
type Store struct {
	mu      sync.Mutex
	buckets map[Key]*Bucket
}

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{buckets: make(map[Key]*Bucket)}
}

// Take asks the bucket for k, shaped by l, for cost tokens at now.
func (s *Store) Take(k Key, l Limit, cost int, now time.Time) Decision {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.buckets[k]
	if !ok {
		b = NewBucket(l, now)
		s.buckets[k] = b
	}
	return b.Take(now, cost)
}

// Sweep drops every bucket that is full at now and returns how many it
// dropped. The next request for a dropped key gets a new, full bucket, which
// is exactly what it would have found.
func (s *Store) Sweep(now time.Time) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for k, b := range s.buckets {
		if b.Full(now) {
			delete(s.buckets, k)
			n++
		}
	}
	return n
}

// Len is the number of live buckets.
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.buckets)
}

// Entry is one bucket as the debug endpoint shows it.
type Entry struct {
	Rule   string `json:"rule"`
	Client string `json:"client"`
	Tokens int    `json:"tokens"`
}

// Snapshot lists the live buckets for rule (all rules if rule is empty),
// sorted by rule then client.
func (s *Store) Snapshot(rule string, now time.Time) []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Entry{}
	for k, b := range s.buckets {
		if rule != "" && k.Rule != rule {
			continue
		}
		out = append(out, Entry{Rule: k.Rule, Client: k.Client, Tokens: b.Tokens(now)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Rule != out[j].Rule {
			return out[i].Rule < out[j].Rule
		}
		return out[i].Client < out[j].Client
	})
	return out
}
