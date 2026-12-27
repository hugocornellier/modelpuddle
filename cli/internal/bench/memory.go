package bench

import (
	"context"
	"sync"
	"time"

	"modelpuddle.com/puddle/internal/ollama"
)

// MemoryInterval is how often a bench run asks the engine how much memory its model holds
// (GET /api/ps, a small JSON reply that does not touch the model), and MemoryPollTimeout how
// long one ask may take.
const (
	MemoryInterval    = 5 * time.Second
	MemoryPollTimeout = 2 * time.Second
)

// EngineMemory is the most memory the engine held for the run's model while it worked
// (run.end engine_memory): the loaded footprint in bytes with the part of it in GPU memory,
// and the context length and quantization it was loaded with. Samples counts the polls
// that saw the model loaded. Runner is the engine's runner for the model (harness 0.3.1-dev
// on), from the largest reading or else any reading that named one.
type EngineMemory struct {
	SizeBytes         int64  `json:"size_bytes"`
	SizeVRAMBytes     int64  `json:"size_vram_bytes"`
	ContextLength     int    `json:"context_length"`
	QuantizationLevel string `json:"quantization_level,omitempty"`
	Runner            string `json:"runner,omitempty"`
	Samples           int    `json:"samples"`
}

// watchMemory polls every interval until stop, which polls once more and returns the
// largest reading, or nil when no poll saw the model loaded. Failed polls are skipped.
func watchMemory(ctx context.Context, interval time.Duration, poll func(context.Context) (ollama.Loaded, bool, error)) (stop func() *EngineMemory) {
	var mu sync.Mutex
	var peak *EngineMemory
	take := func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, MemoryPollTimeout)
		defer cancel()
		l, ok, err := poll(ctx)
		if err != nil || !ok || l.Size <= 0 {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if peak == nil {
			peak = &EngineMemory{}
		}
		peak.Samples++
		if l.Size > peak.SizeBytes {
			peak.SizeBytes, peak.SizeVRAMBytes, peak.ContextLength, peak.QuantizationLevel = l.Size, l.SizeVRAM, l.ContextLength, l.Quant
			if l.Runner != "" {
				peak.Runner = l.Runner
			}
		}
		if peak.Runner == "" {
			peak.Runner = l.Runner
		}
	}
	watchCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-watchCtx.Done():
				return
			case <-ticker.C:
				take(watchCtx)
			}
		}
	}()
	return func() *EngineMemory {
		cancel()
		<-done
		take(ctx)
		mu.Lock()
		defer mu.Unlock()
		return peak
	}
}
