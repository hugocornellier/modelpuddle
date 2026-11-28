// Package job holds the job record the broker keeps for every submitted job:
// what to run, where it is in its life, and what each attempt did.
package job

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ID names a job. The broker hands them out in order: j1, j2, ...
type ID string

// Seq returns the number inside a broker ID, or 0 if id is not one.
func (id ID) Seq() int {
	s, ok := strings.CutPrefix(string(id), "j")
	if !ok {
		return 0
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// FormatID returns the ID for sequence number n.
func FormatID(n int) ID { return ID("j" + strconv.Itoa(n)) }

// State is where a job is in its life.
type State int

const (
	Pending State = iota // waiting in line, possibly until a backoff ends
	Running              // held by a worker under a lease
	Done                 // finished; Result holds the output
	Dead                 // given up on; LastError says why
)

var stateNames = [...]string{"pending", "running", "done", "dead"}

func (s State) String() string {
	if s >= 0 && int(s) < len(stateNames) {
		return stateNames[s]
	}
	return "state(" + strconv.Itoa(int(s)) + ")"
}

// ParseState is the inverse of State.String.
func ParseState(name string) (State, error) {
	for i, n := range stateNames {
		if n == name {
			return State(i), nil
		}
	}
	return 0, fmt.Errorf("unknown job state %q", name)
}

// Final reports whether a job in this state will never run again.
func (s State) Final() bool { return s == Done || s == Dead }

func (s State) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

func (s *State) UnmarshalText(b []byte) error {
	v, err := ParseState(string(b))
	if err == nil {
		*s = v
	}
	return err
}

// Spec is what a client submits.
type Spec struct {
	Kind        string        `json:"kind"`
	Payload     string        `json:"payload,omitempty"`
	Priority    int           `json:"priority,omitempty"`
	MaxAttempts int           `json:"max_attempts,omitempty"`
	Timeout     time.Duration `json:"-"`
}

type specJSON struct {
	Kind        string `json:"kind"`
	Payload     string `json:"payload,omitempty"`
	Priority    int    `json:"priority,omitempty"`
	MaxAttempts int    `json:"max_attempts,omitempty"`
	Timeout     string `json:"timeout,omitempty"`
}

// MarshalJSON writes Timeout as a Go duration string such as "30s".
func (s Spec) MarshalJSON() ([]byte, error) {
	out := specJSON{Kind: s.Kind, Payload: s.Payload, Priority: s.Priority, MaxAttempts: s.MaxAttempts}
	if s.Timeout != 0 {
		out.Timeout = s.Timeout.String()
	}
	return json.Marshal(out)
}

func (s *Spec) UnmarshalJSON(b []byte) error {
	var in specJSON
	if err := json.Unmarshal(b, &in); err != nil {
		return err
	}
	*s = Spec{Kind: in.Kind, Payload: in.Payload, Priority: in.Priority, MaxAttempts: in.MaxAttempts}
	if in.Timeout != "" {
		d, err := time.ParseDuration(in.Timeout)
		if err != nil {
			return fmt.Errorf("timeout: %w", err)
		}
		s.Timeout = d
	}
	return nil
}

// Limits on what a spec may ask for.
const (
	MaxKindLen     = 64
	MaxPayloadLen  = 64 << 10
	MaxAttemptsCap = 100
	MinTimeout     = time.Second
	MaxTimeout     = 24 * time.Hour
	MaxPriority    = 1000
)

// ErrInvalid wraps every validation error.
var ErrInvalid = errors.New("invalid job spec")

// Validate checks a spec after the broker has filled in its defaults.
func (s Spec) Validate() error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
	}
	if s.Kind == "" {
		return bad("kind is required")
	}
	if len(s.Kind) > MaxKindLen {
		return bad("kind is longer than %d bytes", MaxKindLen)
	}
	for _, r := range s.Kind {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
			return bad("kind %q may only use a-z, 0-9, '-', '_' and '.'", s.Kind)
		}
	}
	if len(s.Payload) > MaxPayloadLen {
		return bad("payload is longer than %d bytes", MaxPayloadLen)
	}
	if s.Priority < -MaxPriority || s.Priority > MaxPriority {
		return bad("priority %d is outside -%d..%d", s.Priority, MaxPriority, MaxPriority)
	}
	if s.MaxAttempts < 1 || s.MaxAttempts > MaxAttemptsCap {
		return bad("max_attempts %d is outside 1..%d", s.MaxAttempts, MaxAttemptsCap)
	}
	if s.Timeout < MinTimeout || s.Timeout > MaxTimeout {
		return bad("timeout %s is outside %s..%s", s.Timeout, MinTimeout, MaxTimeout)
	}
	return nil
}

// Outcome is how one attempt ended.
type Outcome string

const (
	OutcomeRunning  Outcome = "running"
	OutcomeDone     Outcome = "done"
	OutcomeFailed   Outcome = "failed"
	OutcomeTimedOut Outcome = "timed out"
	OutcomeCanceled Outcome = "canceled"
)

// Attempt records one run of a job by one worker.
type Attempt struct {
	N       int       `json:"n"`
	Worker  string    `json:"worker"`
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended,omitzero"`
	Outcome Outcome   `json:"outcome"`
	Error   string    `json:"error,omitempty"`
}

// Job is the broker's record of a submitted job.
type Job struct {
	ID        ID        `json:"id"`
	Spec      Spec      `json:"spec"`
	State     State     `json:"state"`
	Attempts  int       `json:"attempts"`
	Created   time.Time `json:"created"`
	ReadyAt   time.Time `json:"ready_at,omitzero"`
	Finished  time.Time `json:"finished,omitzero"`
	Result    string    `json:"result,omitempty"`
	LastError string    `json:"last_error,omitempty"`
	History   []Attempt `json:"history,omitempty"`
}

// Clone returns a deep copy, so callers can never change the broker's record.
func (j *Job) Clone() Job {
	c := *j
	c.History = append([]Attempt(nil), j.History...)
	return c
}

// Current returns the attempt that is still running, if any.
func (j *Job) Current() *Attempt {
	if n := len(j.History); n > 0 && j.History[n-1].Outcome == OutcomeRunning {
		return &j.History[n-1]
	}
	return nil
}

// Close ends the running attempt with the given outcome.
func (j *Job) Close(at time.Time, outcome Outcome, msg string) {
	if a := j.Current(); a != nil {
		a.Ended, a.Outcome, a.Error = at, outcome, msg
	}
}

// AttemptsLeft reports how many more times the job may run.
func (j *Job) AttemptsLeft() int {
	if left := j.Spec.MaxAttempts - j.Attempts; left > 0 {
		return left
	}
	return 0
}
