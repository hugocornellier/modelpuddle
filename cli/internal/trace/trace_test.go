package trace

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriterRefusesEventsOutsideTheRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trace.jsonl")
	w, e := New(path)
	if e != nil {
		t.Fatal(e)
	}
	defer w.Close()
	if e = w.Event("llm.request", nil); !errors.Is(e, ErrOutOfOrder) {
		t.Fatalf("before run.start: %v", e)
	}
	for _, kind := range []string{"run.start", "harness.msg", "run.end"} {
		if e = w.Event(kind, nil); e != nil {
			t.Fatal(e)
		}
	}
	if e = w.Event("test.run", nil); !errors.Is(e, ErrOutOfOrder) {
		t.Fatalf("after run.end: %v", e)
	}
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	var kinds []string
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var row map[string]any
		if e = json.Unmarshal([]byte(line), &row); e != nil {
			t.Fatal(e)
		}
		kinds = append(kinds, row["event"].(string))
	}
	if strings.Join(kinds, ",") != "schema,run.start,harness.msg,run.end" {
		t.Fatalf("written: %v", kinds)
	}
}

func TestSchemaOrderAndNulls(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trace.jsonl")
	w, e := New(path)
	if e != nil {
		t.Fatal(e)
	}
	if e = w.Event("run.start", map[string]any{"model": nil}); e != nil {
		t.Fatal(e)
	}
	if e = w.Event("llm.response", map[string]any{"eval_count": nil, "streamed_chunks": 3}); e != nil {
		t.Fatal(e)
	}
	if e = w.Close(); e != nil {
		t.Fatal(e)
	}
	f, e := os.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	var rows []map[string]any
	for s.Scan() {
		var row map[string]any
		if e = json.Unmarshal(s.Bytes(), &row); e != nil {
			t.Fatal(e)
		}
		rows = append(rows, row)
	}
	if e = s.Err(); e != nil {
		t.Fatal(e)
	}
	if len(rows) != 3 || rows[0]["event"] != "schema" || rows[0]["version"] != float64(1) || rows[1]["event"] != "run.start" || rows[2]["event"] != "llm.response" {
		t.Fatalf("events: %v", rows)
	}
	if v, ok := rows[1]["model"]; !ok || v != nil {
		t.Fatalf("model null: %v", rows[1])
	}
	if v, ok := rows[2]["eval_count"]; !ok || v != nil {
		t.Fatalf("eval null: %v", rows[2])
	}
	if rows[2]["streamed_chunks"] != float64(3) {
		t.Fatalf("chunks: %v", rows[2])
	}
}
