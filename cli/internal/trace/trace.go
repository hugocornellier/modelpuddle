package trace

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ErrOutOfOrder is returned for an event the server would reject by its place in the trace:
// anything but the schema header before run.start, or anything after run.end.
var ErrOutOfOrder = errors.New("trace event outside run.start..run.end")

type Writer struct {
	mu             sync.Mutex
	f              *os.File
	started, ended bool
}

func New(path string) (*Writer, error) {
	f, e := os.Create(path)
	if e != nil {
		return nil, e
	}
	w := &Writer{f: f}
	e = w.Event("schema", map[string]any{"version": 1})
	return w, e
}
func (w *Writer) Event(kind string, fields map[string]any) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ended || !w.started && kind != "schema" && kind != "run.start" {
		return ErrOutOfOrder
	}
	w.started = w.started || kind == "run.start"
	w.ended = kind == "run.end"
	m := map[string]any{"event": kind, "ts": time.Now().UTC().Format(time.RFC3339Nano)}
	for k, v := range fields {
		m[k] = v
	}
	b, e := json.Marshal(m)
	if e != nil {
		return e
	}
	_, e = w.f.Write(append(b, '\n'))
	return e
}

// Append reopens the closed trace at path for a bench repair round (harness 0.3.0-dev on):
// the file keeps attempt 1's events, its run.end included, and the new events go after them,
// from repair.start up to the run's final run.end.
func Append(path string) (*Writer, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	if !bytes.HasSuffix(b, []byte("\n")) || !bytes.Contains(lastLine(b), []byte(`"event":"run.end"`)) {
		return nil, errors.New("trace does not end with run.end")
	}
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if e != nil {
		return nil, e
	}
	return &Writer{f: f, started: true}, nil
}

// lastLine is the last newline-terminated line of b, without its newline.
func lastLine(b []byte) []byte {
	b = bytes.TrimSuffix(b, []byte("\n"))
	if i := bytes.LastIndexByte(b, '\n'); i >= 0 {
		return b[i+1:]
	}
	return b
}

func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if e := w.f.Sync(); e != nil {
		return e
	}
	return w.f.Close()
}

// UpdateStart sets fields on the run.start event of the closed trace at path, replacing the
// file whole so a crash leaves either trace and never a mix.
func UpdateStart(path string, fields map[string]any) error {
	info, e := os.Stat(path)
	if e != nil {
		return e
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	lines := bytes.SplitAfter(b, []byte("\n"))
	for i, line := range lines {
		var event map[string]json.RawMessage
		if json.Unmarshal(line, &event) != nil || string(event["event"]) != `"run.start"` {
			continue
		}
		for k, v := range fields {
			if event[k], e = json.Marshal(v); e != nil {
				return e
			}
		}
		out, e := json.Marshal(event)
		if e != nil {
			return e
		}
		lines[i] = append(out, '\n')
		tmp, e := os.CreateTemp(filepath.Dir(path), ".trace-*")
		if e != nil {
			return e
		}
		defer os.Remove(tmp.Name())
		if e = tmp.Chmod(info.Mode().Perm()); e == nil {
			_, e = tmp.Write(bytes.Join(lines, nil))
		}
		if e == nil {
			e = tmp.Sync()
		}
		if e2 := tmp.Close(); e == nil {
			e = e2
		}
		if e != nil {
			return e
		}
		return os.Rename(tmp.Name(), path)
	}
	return errors.New("trace has no run.start")
}
