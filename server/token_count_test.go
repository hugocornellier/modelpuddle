package main

import (
	"html"
	"strings"
	"testing"
)

// countedTokens counts each prompt token once: the first reply's whole prompt, then what each
// reply's prompt adds to the previous reply's prompt and reply, never below 0.
func TestCountedTokens(t *testing.T) {
	for _, tc := range []struct {
		name    string
		replies []replyWindow
		in, out int64
	}{
		{"none", nil, 0, 0},
		{"one", []replyWindow{{Prompt: 900, Eval: 100}}, 900, 100},
		{"template keeps replies", []replyWindow{{Prompt: 900, Eval: 100}, {Prompt: 1300, Eval: 50}, {Prompt: 1500, Eval: 20}}, 900 + 300 + 150, 170},
		{"template drops thinking", []replyWindow{{Prompt: 900, Eval: 100}, {Prompt: 1300, Eval: 50}, {Prompt: 1200, Eval: 20}}, 900 + 300, 170},
	} {
		if in, out := countedTokens(tc.replies); in != tc.in || out != tc.out {
			t.Errorf("%s: counted %d in, %d out; want %d, %d", tc.name, in, out, tc.in, tc.out)
		}
	}
	if newPromptTokens(true, 500, 7, 7) != 500 || newPromptTokens(false, 500, 300, 100) != 100 || newPromptTokens(false, 300, 300, 100) != 0 {
		t.Fatal("newPromptTokens")
	}
}

// A 0.3.0-dev run's totals must be its replies' counted tokens: the plain sum of
// prompt_eval_count is refused, and a reply cut off by a time limit (null counts) is left out.
// The run page's ledger counts the same way.
func TestNewTokenCountTotalsChecked(t *testing.T) {
	env := newBenchEnv(t)
	// benchTrace's own reply is 900 in, 100 out; these follow it.
	late := []map[string]any{
		{"event": "llm.response", "text": "More.", "prompt_eval_count": 1300, "eval_count": 50, "prompt_eval_duration_ms": 10, "eval_duration_ms": 10},
		{"event": "llm.response", "text": "", "prompt_eval_count": nil, "eval_count": nil, "cancelled": true, "timed_out": "request"},
		{"event": "llm.response", "text": "Last.", "prompt_eval_count": 1200, "eval_count": 20, "prompt_eval_duration_ms": 10, "eval_duration_ms": 10},
	}
	raw := on030(benchOpts{patch: []byte(fixPatch), ms: 1000, late: late, end: map[string]any{"prompt_tokens": 900 + 1300 + 1200, "completion_tokens": 170, "total_tokens": 3400 + 170, "inference_ms": 1040}})
	status, v := env.post(env.alice, "abc-001", benchTrace(raw), raw.patch, "bench", "1")
	if e, _ := v["error"].(map[string]any); status != 400 || e["code"] != "invalid_bench_run" || !strings.Contains(e["message"].(string), "counted tokens 1200 and 170") {
		t.Fatalf("plain-sum totals: %d %v", status, v)
	}
	counted := on030(benchOpts{patch: []byte(fixPatch), ms: 1000, late: late, end: map[string]any{"prompt_tokens": 1200, "completion_tokens": 170, "total_tokens": 1370, "inference_ms": 1040}})
	status, v = env.post(env.alice, "abc-001", benchTrace(counted), counted.patch, "bench", "1")
	if status != 202 {
		t.Fatalf("counted totals: %d %v", status, v)
	}
	id := v["run_id"].(string)
	env.drain()
	var in, total int64
	env.db.QueryRow("SELECT tokens_in,tokens_total FROM runs WHERE id=?", id).Scan(&in, &total)
	if in != 1200 || total != 1370 {
		t.Fatalf("stored %d in, %d total", in, total)
	}
	page := env.get("/r/" + id)
	for _, want := range []string{"prompt 1,300 <span", "(300 new)", "prompt 1,200 <span", "(0 new)", "total so far 1,370", "1,370 tokens"} {
		if !strings.Contains(page, want) && !strings.Contains(page, html.EscapeString(want)) {
			t.Errorf("run page lacks %q", want)
		}
	}
	// An older harness keeps the plain sum, and its ledger has no "new" part.
	old := benchOpts{patch: []byte(fixPatch), ms: 1000, late: late[:1], end: map[string]any{"prompt_tokens": 2200, "completion_tokens": 150, "total_tokens": 2350, "inference_ms": 1020}}
	status, v = env.post(env.alice, "abc-001", benchTrace(old), old.patch, "bench", "1")
	if status != 202 {
		t.Fatalf("0.2.0-dev plain sum: %d %v", status, v)
	}
	env.drain()
	if page := env.get("/r/" + v["run_id"].(string)); strings.Contains(page, " new)") || !strings.Contains(page, "total so far 2,350") {
		t.Error("an older harness's ledger changed")
	}
}
