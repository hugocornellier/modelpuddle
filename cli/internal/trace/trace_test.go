package trace

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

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
