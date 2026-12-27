// Package journal is the broker's write-ahead log. Every change to the job
// table is written here as an event before it is applied, and on start the
// daemon replays the file to rebuild the table exactly as it was.
//
// The file starts with a header line, then holds one event per line:
//
//	jobq-journal 1
//	1a2b3c4d {"seq":1,"kind":"submit",...}
//
// The first field is the CRC-32 (IEEE) of the JSON that follows it. A crash
// can leave the last line half written; Read stops quietly at such a line.
// A damaged line anywhere else is an error.
package journal

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"strconv"
	"time"

	"example.com/jobq/src/job"
)

// Header is the first line of every journal.
const Header = "jobq-journal 1"

// Kind names what an event did.
type Kind string

const (
	Submit    Kind = "submit"    // Job, Spec, At
	Claim     Kind = "claim"     // Job, Token, Worker, At, Until
	Heartbeat Kind = "heartbeat" // Job, Token, At, Until
	Complete  Kind = "complete"  // Job, Token, At, Result
	Fail      Kind = "fail"      // Job, Token, At, Error
	Expire    Kind = "expire"    // Job, Token, At
	Cancel    Kind = "cancel"    // Job, At
)

var kinds = map[Kind]bool{Submit: true, Claim: true, Heartbeat: true, Complete: true, Fail: true, Expire: true, Cancel: true}

// Event is one journal entry.
type Event struct {
	Seq    uint64    `json:"seq"`
	Kind   Kind      `json:"kind"`
	At     time.Time `json:"at"`
	Job    job.ID    `json:"job"`
	Spec   *job.Spec `json:"spec,omitempty"`
	Token  string    `json:"token,omitempty"`
	Worker string    `json:"worker,omitempty"`
	Until  time.Time `json:"until,omitzero"`
	Result string    `json:"result,omitempty"`
	Error  string    `json:"error,omitempty"`
}

// Check reports an event that cannot have been written by the broker.
func (e Event) Check() error {
	if !kinds[e.Kind] {
		return fmt.Errorf("unknown event kind %q", e.Kind)
	}
	if e.Job.Seq() == 0 {
		return fmt.Errorf("%s event names no valid job (%q)", e.Kind, e.Job)
	}
	if e.At.IsZero() {
		return fmt.Errorf("%s event for %s has no time", e.Kind, e.Job)
	}
	switch e.Kind {
	case Submit:
		if e.Spec == nil {
			return fmt.Errorf("submit event for %s has no spec", e.Job)
		}
	case Claim, Heartbeat:
		if e.Token == "" || e.Until.IsZero() {
			return fmt.Errorf("%s event for %s needs a token and an expiry", e.Kind, e.Job)
		}
	case Complete, Fail, Expire:
		if e.Token == "" {
			return fmt.Errorf("%s event for %s has no token", e.Kind, e.Job)
		}
	}
	return nil
}

// Writer appends events. A nil underlying writer keeps no journal but still
// numbers the events.
type Writer struct {
	w       io.Writer
	seq     uint64
	started bool
}

// Tail describes where a replayed journal ended.
type Tail struct {
	Last   uint64 // sequence number of the last event
	Header bool   // whether the header line was there
}

// NewWriter returns a writer that carries on after t: its next event gets
// sequence number t.Last+1, and it writes the header first unless the
// journal already has one.
func NewWriter(w io.Writer, t Tail) *Writer {
	return &Writer{w: w, seq: t.Last, started: t.Header || t.Last > 0}
}

// Last returns the sequence number of the last event written.
func (w *Writer) Last() uint64 { return w.seq }

// Append numbers e, writes it, and returns it with its number.
func (w *Writer) Append(e Event) (Event, error) {
	e.Seq = w.seq + 1
	if err := e.Check(); err != nil {
		return Event{}, err
	}
	if w.w != nil {
		data, err := json.Marshal(e)
		if err != nil {
			return Event{}, err
		}
		var line bytes.Buffer
		if !w.started {
			line.WriteString(Header + "\n")
		}
		fmt.Fprintf(&line, "%08x %s\n", crc32.ChecksumIEEE(data), data)
		if _, err := w.w.Write(line.Bytes()); err != nil {
			return Event{}, fmt.Errorf("journal write: %w", err)
		}
		if s, ok := w.w.(interface{ Sync() error }); ok {
			if err := s.Sync(); err != nil {
				return Event{}, fmt.Errorf("journal sync: %w", err)
			}
		}
	}
	w.seq, w.started = e.Seq, true
	return e, nil
}

// ErrCorrupt wraps every error about damaged journal content.
var ErrCorrupt = errors.New("journal is damaged")

// Read calls fn for every event in r, in order, and returns where the
// journal ended. An empty r is an empty journal.
func Read(r io.Reader, fn func(Event) error) (Tail, error) {
	br := bufio.NewReader(r)
	var t Tail
	first := true
	lineNo := 0
	for {
		raw, err := br.ReadBytes('\n')
		if err != nil && err != io.EOF {
			return t, err
		}
		complete := len(raw) > 0 && raw[len(raw)-1] == '\n'
		if len(raw) == 0 {
			return t, nil
		}
		lineNo++
		text := bytes.TrimRight(raw, "\r\n")
		if first {
			if !complete && Header[:min(len(text), len(Header))] == string(text) {
				// The header itself was torn: the journal never held an event.
				return t, nil
			}
			if string(text) != Header {
				return t, fmt.Errorf("%w: line 1 is %q, not the journal header", ErrCorrupt, text)
			}
			first, t.Header = false, true
			if err == io.EOF {
				return t, nil
			}
			continue
		}
		e, perr := parseLine(text)
		if perr != nil || !complete {
			if !complete {
				// A crash mid-write leaves a torn last line. Nothing after it
				// was ever acknowledged, so it is safe to drop.
				return t, nil
			}
			return t, fmt.Errorf("%w: line %d: %v", ErrCorrupt, lineNo, perr)
		}
		if e.Seq != t.Last+1 {
			return t, fmt.Errorf("%w: line %d has seq %d after %d", ErrCorrupt, lineNo, e.Seq, t.Last)
		}
		if err := fn(e); err != nil {
			return t, fmt.Errorf("replaying event %d (%s %s): %w", e.Seq, e.Kind, e.Job, err)
		}
		t.Last = e.Seq
		if err == io.EOF {
			return t, nil
		}
	}
}

func parseLine(text []byte) (Event, error) {
	sum, data, ok := bytes.Cut(text, []byte(" "))
	if !ok || len(sum) != 8 {
		return Event{}, errors.New("missing checksum")
	}
	want, err := strconv.ParseUint(string(sum), 16, 32)
	if err != nil {
		return Event{}, errors.New("bad checksum field")
	}
	if crc32.ChecksumIEEE(data) != uint32(want) {
		return Event{}, errors.New("checksum mismatch")
	}
	var e Event
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&e); err != nil {
		return Event{}, err
	}
	if err := e.Check(); err != nil {
		return Event{}, err
	}
	return e, nil
}

// ReadAll returns every event in r.
func ReadAll(r io.Reader) ([]Event, error) {
	var out []Event
	_, err := Read(r, func(e Event) error {
		out = append(out, e)
		return nil
	})
	return out, err
}

// Dump writes a readable listing of the events in r, one per line.
func Dump(w io.Writer, r io.Reader) error {
	_, err := Read(r, func(e Event) error {
		line := fmt.Sprintf("%6d %s %-9s %-6s", e.Seq, e.At.Format(time.RFC3339), e.Kind, e.Job)
		if e.Token != "" {
			line += " token=" + e.Token
		}
		if e.Worker != "" {
			line += " worker=" + e.Worker
		}
		if !e.Until.IsZero() {
			line += " until=" + e.Until.Format(time.RFC3339)
		}
		if e.Error != "" {
			line += " error=" + strconv.Quote(e.Error)
		}
		_, err := fmt.Fprintln(w, line)
		return err
	})
	return err
}
