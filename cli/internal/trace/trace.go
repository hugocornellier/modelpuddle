package trace

import (
	"encoding/json"
	"os"
	"sync"
	"time"
)

type Writer struct {
	mu sync.Mutex
	f  *os.File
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
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if e := w.f.Sync(); e != nil {
		return e
	}
	return w.f.Close()
}
