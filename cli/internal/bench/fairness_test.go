package bench

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"modelpuddle.com/puddle/internal/agent"
	"modelpuddle.com/puddle/internal/trace"
)

// A reply the reply cap cut while it was all thinking gets a notice that quotes the end of
// that thinking, since the chat template drops it once the notice follows.
func TestReplyCutQuotesTheCutThinking(t *testing.T) {
	thinking := strings.Repeat("I check the parser. ", 300) + "So the fix goes in parse.js"
	msg, _ := json.Marshal(map[string]any{"role": "assistant", "content": "", "thinking": thinking})
	cut := `raw:{"message":` + string(msg) + `,"done":true,"done_reason":"length","prompt_eval_count":10,"eval_count":2048,"prompt_eval_duration":2000000,"eval_duration":3000000}` + "\n"
	f := newFakeOllama(t, func(i int) string {
		return []string{cut, fixCall, testCall, stopReply}[min(i, 4)-1]
	})
	a, rules := benchAgent(t, f.URL)
	nudges, err := Converse(context.Background(), a, minimal(t), rules)
	if err != nil || nudges != 0 || !a.LastTest.AllPassed() || len(f.messages) != 4 {
		t.Fatalf("nudges %d, err %v, tests %+v, requests %d", nudges, err, a.LastTest, len(f.messages))
	}
	want := agent.ReplyCutThinkingText(a.Client.ReplyCap(), thinking, 4000)
	if got := f.messages[1]; len(got) != 2 || got[1] != want || !strings.HasSuffix(want, "So the fix goes in parse.js\n\nGo on from there, keep it short, and call a tool now.") || !strings.Contains(want, "\n\n...") {
		t.Fatalf("user messages of request 2: %q", got)
	}
	if _, err := a.EndWith("done", map[string]any{"nudges": nudges}); err != nil {
		t.Fatal(err)
	}
	if err := trace.CheckBenchSubmission(a.RunDir); err != nil {
		t.Fatal(err)
	}
}

// run.start records the 0.3.0-dev counting rules, and run.end's totals count each prompt
// token once while keeping the engine's plain sum as prompt_tokens_reported.
func TestBenchTraceRecordsTokenCount(t *testing.T) {
	f := newFakeOllama(t, func(i int) string {
		return []string{readCall, fixCall, testCall, stopReply}[min(i, 4)-1]
	})
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 2}, minimal(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	var start, end map[string]any
	for _, e := range events(t, line.RunDir) {
		switch e["event"] {
		case "run.start":
			start = e
		case "run.end":
			end = e
		}
	}
	rules, _ := start["bench_rules"].(map[string]any)
	if rules["token_count"] != "new" || rules["reply_cut_thinking_chars"] != float64(4000) {
		t.Fatalf("bench_rules: %v", rules)
	}
	totals, _ := end["totals"].(map[string]any)
	if totals["prompt_tokens"] != float64(10) || totals["completion_tokens"] != float64(8) || totals["total_tokens"] != float64(18) || totals["prompt_tokens_reported"] != float64(40) || line.TotalTokens != 18 {
		t.Fatalf("totals: %v, line %d", totals, line.TotalTokens)
	}
}
