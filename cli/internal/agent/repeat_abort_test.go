package agent

import (
	"context"
	"net/http"
	"testing"

	"modelpuddle.com/puddle/internal/ollama"
)

// A compaction summary the engine stops for repetition ends the run as any reply does: it is
// recorded with its mark and its time, and nothing is summarized or stubbed.
func TestRepeatAbortInACompactionSummary(t *testing.T) {
	const numCtx, size = 120000, 15000
	f := &fakeEngine{reply: func(int, map[string]any, int) (string, int) {
		return `{"error":"prediction aborted, token repeat limit reached"}`, http.StatusInternalServerError
	}}
	a := manualAgent(t, 6, size, numCtx, 90*numCtx/100, f)
	messages, inference, tokens := len(a.Messages), a.InferenceMS, a.PromptTokens+a.EvalTokens
	err := a.maybeCompact(context.Background())
	if !ollama.RepeatAbort(err) || a.Compactions != 0 || len(f.bodies) != 1 || len(a.Messages) != messages {
		t.Fatalf("err %v, %d compactions, %d requests, %d messages (had %d)", err, a.Compactions, len(f.bodies), len(a.Messages), messages)
	}
	a.Trace.Close()
	evs := readTrace(t, a)
	last := evs[len(evs)-1]
	if last["event"] != "llm.response" || last["summary"] != true || last["repeat_abort"] != true || last["eval_count"] != nil || last["inference_wall_ms"] != last["latency_ms"] || last["inference_wall_ms"] == nil {
		t.Fatalf("the stopped summary: %v", last)
	}
	if float64(a.InferenceMS-inference) != last["latency_ms"] || a.PromptTokens+a.EvalTokens != tokens {
		t.Fatalf("inference time %d (was %d), tokens %d (was %d), the reply took %v ms", a.InferenceMS, inference, a.PromptTokens+a.EvalTokens, tokens, last["latency_ms"])
	}
}
