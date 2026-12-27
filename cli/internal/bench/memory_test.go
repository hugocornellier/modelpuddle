package bench

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"modelpuddle.com/puddle/internal/ollama"
	"modelpuddle.com/puddle/internal/trace"
)

// The peak is the largest loaded size seen, kept with its own VRAM, context and quant;
// polls that fail or do not see the model are skipped, and stop polls once more.
func TestWatchMemoryKeepsTheLargestReading(t *testing.T) {
	readings := []struct {
		l   ollama.Loaded
		ok  bool
		err error
	}{
		{ok: false},
		{l: ollama.Loaded{Size: 100, SizeVRAM: 90, ContextLength: 4096, Quant: "Q8_0"}, ok: true},
		{err: errors.New("engine away")},
		{l: ollama.Loaded{Size: 300, SizeVRAM: 250, ContextLength: 65536, Quant: "Q4_K_M"}, ok: true},
		{l: ollama.Loaded{Size: 200, SizeVRAM: 200, ContextLength: 8192, Quant: "Q4_K_M"}, ok: true},
	}
	var mu sync.Mutex
	calls := 0
	poll := func(context.Context) (ollama.Loaded, bool, error) {
		mu.Lock()
		defer mu.Unlock()
		r := readings[min(calls, len(readings)-1)]
		calls++
		return r.l, r.ok, r.err
	}
	stop := watchMemory(context.Background(), time.Millisecond, poll)
	for {
		mu.Lock()
		n := calls
		mu.Unlock()
		if n >= len(readings) {
			break
		}
		time.Sleep(time.Millisecond)
	}
	got := stop()
	if got == nil || got.SizeBytes != 300 || got.SizeVRAMBytes != 250 || got.ContextLength != 65536 || got.QuantizationLevel != "Q4_K_M" || got.Samples < 4 {
		t.Fatalf("peak: %+v", got)
	}
}

// An engine without /api/ps, or one that never shows the model, records nothing.
func TestWatchMemoryWithoutReadingsIsNil(t *testing.T) {
	for _, poll := range []func(context.Context) (ollama.Loaded, bool, error){
		func(context.Context) (ollama.Loaded, bool, error) { return ollama.Loaded{}, false, errors.New("404") },
		func(context.Context) (ollama.Loaded, bool, error) { return ollama.Loaded{}, false, nil },
		func(context.Context) (ollama.Loaded, bool, error) { return ollama.Loaded{Size: 0}, true, nil },
	} {
		if got := watchMemory(context.Background(), time.Hour, poll)(); got != nil {
			t.Fatalf("peak: %+v", got)
		}
	}
}

// A bench run records the engine's memory for its model as run.end engine_memory and in
// its summary line, and the trace still passes the bench submission checks.
func TestBenchRunRecordsEngineMemory(t *testing.T) {
	f := newFakeOllama(t, func(i int) string {
		return []string{readCall, fixCall, testCall, stopReply}[min(i, 4)-1]
	})
	f.mu.Lock()
	f.ps = `{"models":[{"name":"other:7b","model":"other:7b","size":999999999999,"size_vram":1,"context_length":2048},{"name":"fake:latest","model":"fake:latest","size":22247123189,"size_vram":22247123189,"context_length":65536,"details":{"quantization_level":"Q4_K_M"}}]}`
	f.mu.Unlock()
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, minimal(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if m := line.EngineMemory; m == nil || m.SizeBytes != 22247123189 || m.SizeVRAMBytes != 22247123189 || m.ContextLength != 65536 || m.QuantizationLevel != "Q4_K_M" || m.Samples < 1 {
		t.Fatalf("line engine_memory: %+v", line.EngineMemory)
	}
	evs := events(t, line.RunDir)
	end := evs[len(evs)-1]
	m, ok := end["engine_memory"].(map[string]any)
	if !ok || m["size_bytes"] != float64(22247123189) || m["size_vram_bytes"] != float64(22247123189) || m["context_length"] != float64(65536) || m["quantization_level"] != "Q4_K_M" {
		t.Fatalf("run.end: %v", end)
	}
	if err := trace.CheckBenchSubmission(line.RunDir); err != nil {
		t.Fatal(err)
	}
}

// An engine without /api/ps leaves engine_memory out, as old CLIs do.
func TestBenchRunWithoutProcessListOmitsEngineMemory(t *testing.T) {
	f := newFakeOllama(t, func(i int) string {
		return []string{readCall, fixCall, testCall, stopReply}[min(i, 4)-1]
	})
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, minimal(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	evs := events(t, line.RunDir)
	if _, ok := evs[len(evs)-1]["engine_memory"]; ok || line.EngineMemory != nil {
		t.Fatalf("run.end: %v", evs[len(evs)-1])
	}
}
