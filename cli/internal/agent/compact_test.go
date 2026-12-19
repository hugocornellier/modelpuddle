package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/ollama"
	"modelpuddle.com/puddle/internal/testutil"
	"modelpuddle.com/puddle/internal/trace"
)

// fakeEngine is an Ollama stand-in for compaction tests. Every chat request must pass the
// pairing check; reply gets the request's number (from 1), the decoded request and its size
// in bytes as the agent counts them, and returns the response line, or "" with status set to
// answer with an error.
type fakeEngine struct {
	t      *testing.T
	mu     sync.Mutex
	bodies []map[string]any
	reply  func(n int, req map[string]any, size int) (line string, status int)
	show   string
}

func (f *fakeEngine) handler(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/tags":
		fmt.Fprint(w, `{"models":[{"name":"fake:latest","model":"fake:latest"}]}`)
	case "/api/show":
		show := f.show
		if show == "" {
			show = `{"template":"fake template","capabilities":["tools"]}`
		}
		fmt.Fprint(w, show)
	case "/api/generate":
		fmt.Fprint(w, `{"done":true}`)
	case "/api/version":
		fmt.Fprint(w, `{"version":"0.40.21"}`)
	case "/api/chat":
		req, err := testutil.ValidateChatRequest(r.Body)
		if err != nil {
			f.t.Error(err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.bodies = append(f.bodies, req)
		n := len(f.bodies)
		f.mu.Unlock()
		line, status := f.reply(n, req, requestBytes(req))
		if status != 0 {
			w.WriteHeader(status)
		}
		fmt.Fprint(w, line+"\n")
	default:
		http.NotFound(w, r)
	}
}

// requestBytes is a decoded request's size as messageBytes and toolsBytes count it, so a
// fake prompt_eval_count of requestBytes gives a rate of about one token a byte.
func requestBytes(req map[string]any) int {
	n := 0
	msgs, _ := req["messages"].([]any)
	for _, raw := range msgs {
		m, _ := raw.(map[string]any)
		for _, k := range []string{"content", "thinking", "tool_name"} {
			s, _ := m[k].(string)
			n += len(s)
		}
		if calls, ok := m["tool_calls"]; ok {
			b, _ := json.Marshal(calls)
			n += len(b)
		}
	}
	if tools, ok := req["tools"]; ok {
		b, _ := json.Marshal(tools)
		n += len(b)
	}
	return n
}

func chatLine(content string, calls string, prompt, eval int, reason string) string {
	msg := map[string]any{"role": "assistant", "content": content}
	if calls != "" {
		msg["tool_calls"] = json.RawMessage(calls)
	}
	b, _ := json.Marshal(map[string]any{"message": msg, "done": true, "done_reason": reason, "prompt_eval_count": prompt, "eval_count": eval})
	return string(b)
}

const readCall = `[{"function":{"name":"read_file","arguments":{"path":"src/api.ts"}}}]`

// benchAgent starts a bench run (0.3.3-dev: 0.3.2-dev's rules on engine v0.40.22) on abc-001
// against a fake engine, with numCtx as the window the harness enforces.
func benchAgent(t *testing.T, f *fakeEngine, numCtx int) *Agent {
	t.Helper()
	return benchAgentAt(t, f, numCtx, "0.3.3-dev")
}

// benchAgentAt is benchAgent on bench harness version.
func benchAgentAt(t *testing.T, f *fakeEngine, numCtx int, version string) *Agent {
	t.Helper()
	c, err := challenge.Load("../../../challenges/abc-001")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := harness.ForBenchVersion(version, c.Meta.HarnessOverrides())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Version != version || cfg.Bench.Compaction == nil {
		t.Fatalf("bench harness %s has no compaction rules", cfg.Version)
	}
	f.t = t
	server := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(server.Close)
	client, err := ollama.New(server.URL, "fake:latest", cfg)
	if err != nil {
		t.Fatal(err)
	}
	a, err := NewBench(context.Background(), c, cfg, client, t.TempDir(), Bench{Seed: 7})
	if err != nil {
		t.Fatal(err)
	}
	a.Config.NumCtx = numCtx
	return a
}

func traceEvents(t *testing.T, a *Agent) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(a.RunDir, "trace.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var events []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var e map[string]any
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		events = append(events, e)
	}
	return events
}

func eventsOf(events []map[string]any, kind string) []map[string]any {
	var out []map[string]any
	for _, e := range events {
		if e["event"] == kind {
			out = append(out, e)
		}
	}
	return out
}

// A reply that fills the window is dropped and the run compacts and goes on, with the model
// told, until the run has made MaxCompactions: the next full reply ends it as before. The
// run.end totals count the compactions.
func TestCompactionOnFullReplyUpToTheLimit(t *testing.T) {
	// Small enough that five full replies stay under the run's token cap.
	const numCtx = 60000
	f := &fakeEngine{reply: func(n int, req map[string]any, size int) (string, int) {
		if n%2 == 1 {
			return chatLine("", readCall, size, numCtx-size, "length"), 0
		}
		return chatLine("", readCall, size, 20, "stop"), 0
	}}
	a := benchAgent(t, f, numCtx)
	err := a.HarnessTurn(context.Background(), "preset", "Fix the bug.")
	if !errors.Is(err, ErrContextFull) {
		t.Fatalf("err %v, want ErrContextFull", err)
	}
	if _, err := a.End("cap_hit"); err != nil {
		t.Fatal(err)
	}
	max := a.Config.Bench.Compaction.MaxCompactions
	if a.Compactions != max || len(f.bodies) != 2*max+1 {
		t.Fatalf("%d compactions, %d requests; want %d and %d", a.Compactions, len(f.bodies), max, 2*max+1)
	}
	notice := a.Config.Bench.Compaction.NoticeText(numCtx)
	for i := 1; i < len(f.bodies); i += 2 {
		msgs := f.bodies[i]["messages"].([]any)
		last := msgs[len(msgs)-1].(map[string]any)
		if last["role"] != "user" || last["content"] != notice {
			t.Fatalf("request %d does not end with the notice: %v", i+1, last)
		}
	}
	events := traceEvents(t, a)
	compacts := eventsOf(events, "context.compact")
	if len(compacts) != max {
		t.Fatalf("%d context.compact events, want %d", len(compacts), max)
	}
	for i, e := range compacts {
		if e["compaction"] != float64(i+1) || e["trigger"] != "context_full" || e["step"] != "elide" || e["notice"] != notice || e["tokens_before"] != float64(numCtx) {
			t.Fatalf("compaction %d: %v", i+1, e)
		}
	}
	if results := eventsOf(events, "tool.result"); len(results) != max {
		t.Fatalf("%d tool results ran, want %d (a full reply's calls never run)", len(results), max)
	}
	responses := eventsOf(events, "llm.response")
	if last := responses[len(responses)-1]; last["context_full"] != true {
		t.Fatalf("last reply not marked full: %v", last)
	}
	end := events[len(events)-1]
	if end["event"] != "run.end" || end["totals"].(map[string]any)["compactions"] != float64(max) {
		t.Fatalf("run.end: %v", end)
	}
	// The order the server checks: each context.compact right after the full reply it made
	// room for.
	for i, e := range events {
		if e["event"] == "context.compact" && (events[i-1]["event"] != "llm.response" || events[i-1]["context_full"] != true) {
			t.Fatalf("context.compact at %d does not follow a full reply: %v", i, events[i-1])
		}
	}
}

// A reply that fills the window right after a compaction ends the run: compaction could not
// save it.
func TestFullReplyRightAfterCompactionEndsTheRun(t *testing.T) {
	const numCtx = 60000
	f := &fakeEngine{reply: func(n int, req map[string]any, size int) (string, int) {
		return chatLine("", readCall, size, numCtx-size, "length"), 0
	}}
	a := benchAgent(t, f, numCtx)
	err := a.HarnessTurn(context.Background(), "preset", "Fix the bug.")
	if !errors.Is(err, ErrContextFull) || a.Compactions != 1 || len(f.bodies) != 2 {
		t.Fatalf("err %v, %d compactions, %d requests", err, a.Compactions, len(f.bodies))
	}
	events := traceEvents(t, a)
	if len(eventsOf(events, "tool.result")) != 0 || len(eventsOf(events, "context.compact")) != 1 {
		t.Fatalf("events: %d tool results, %d compactions", len(eventsOf(events, "tool.result")), len(eventsOf(events, "context.compact")))
	}
}

// An interactive run of the same harness never compacts: a full reply ends it as before.
func TestInteractiveRunNeverCompacts(t *testing.T) {
	const numCtx = 60000
	f := &fakeEngine{reply: func(n int, req map[string]any, size int) (string, int) {
		return chatLine("", readCall, size, numCtx-size, "length"), 0
	}}
	a := benchAgent(t, f, numCtx)
	a.Bench = nil
	err := a.Turn(context.Background(), "fix")
	if !errors.Is(err, ErrContextFull) || a.Compactions != 0 || len(f.bodies) != 1 {
		t.Fatalf("err %v, %d compactions, %d requests", err, a.Compactions, len(f.bodies))
	}
}

// An engine that refuses the prompt as too long gets one compaction, then the run ends if
// it refuses again.
func TestPromptTooLongCompactsOnce(t *testing.T) {
	f := &fakeEngine{reply: func(n int, req map[string]any, size int) (string, int) {
		return `{"error":"the prompt is longer than the context length"}`, http.StatusBadRequest
	}}
	a := benchAgent(t, f, 60000)
	err := a.HarnessTurn(context.Background(), "preset", "Fix the bug.")
	if !errors.Is(err, ErrContextFull) || a.Compactions != 1 || len(f.bodies) != 2 {
		t.Fatalf("err %v, %d compactions, %d requests", err, a.Compactions, len(f.bodies))
	}
	compacts := eventsOf(traceEvents(t, a), "context.compact")
	if len(compacts) != 1 || compacts[0]["trigger"] != "context_full" {
		t.Fatalf("compactions: %v", compacts)
	}
}

// manualAgent is a bench agent (0.3.3-dev, 0.3.2-dev's rules) with a conversation of n tool
// rounds whose results are size bytes each, and the engine's counts set so that the rate is
// one token a byte and the conversation stands at before tokens. engine may be nil when no request is expected.
func manualAgent(t *testing.T, n, size, numCtx, before int, f *fakeEngine) *Agent {
	t.Helper()
	return manualAgentAt(t, n, size, numCtx, before, f, "0.3.3-dev")
}

// manualAgentAt is manualAgent on bench harness version.
func manualAgentAt(t *testing.T, n, size, numCtx, before int, f *fakeEngine, version string) *Agent {
	t.Helper()
	cfg, err := harness.ForBenchVersion(version, harness.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	cfg.NumCtx = numCtx
	url := "http://127.0.0.1:1"
	if f != nil {
		f.t = t
		server := httptest.NewServer(http.HandlerFunc(f.handler))
		t.Cleanup(server.Close)
		url = server.URL
	}
	client, err := ollama.New(url, "fake:latest", cfg)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	tw, err := trace.New(filepath.Join(dir, "trace.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tw.Close() })
	if err := tw.Event("run.start", map[string]any{"harness_version": cfg.Version}); err != nil {
		t.Fatal(err)
	}
	a := &Agent{Config: cfg, Client: client, Trace: tw, Bench: &Bench{Seed: 1}, RunDir: dir}
	a.Messages = []api.Message{{Role: "system", Content: "system prompt"}, {Role: "user", Content: "Fix the bug."}}
	for i := 1; i <= n; i++ {
		id := fmt.Sprintf("call_%d_1", i)
		a.Messages = append(a.Messages,
			api.Message{Role: "assistant", Thinking: fmt.Sprintf("thinking %d", i), ToolCalls: []api.ToolCall{{ID: id, Function: api.ToolCallFunction{Name: "read_file"}}}},
			api.Message{Role: "tool", ToolName: "read_file", ToolCallID: id, Content: strings.Repeat(fmt.Sprint(i%10), size)})
	}
	a.noteSent()
	if a.sentBytes >= before {
		t.Fatalf("conversation of %d bytes is already over %d", a.sentBytes, before)
	}
	a.noteCounted(a.sentBytes, before-a.sentBytes, true)
	a.replyAt = len(a.Messages)
	return a
}

func toolContents(a *Agent) []string {
	var out []string
	for _, m := range a.Messages {
		if m.Role == "tool" {
			out = append(out, m.Content)
		}
	}
	return out
}

// pairingValid sends the conversation through the same pairing check the fake engine runs.
func pairingValid(t *testing.T, a *Agent) {
	t.Helper()
	_, body, err := a.Client.Request(a.Messages)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testutil.ValidateChatRequest(strings.NewReader(body)); err != nil {
		t.Fatalf("conversation after compaction: %v", err)
	}
}

// Compaction starts when the conversation reaches the threshold, not one token below it, and
// stubbing old tool results (step A) is enough here: the last KeepToolResults results stay
// whole and no model request is made.
func TestCompactionThresholdAndElide(t *testing.T) {
	const numCtx, size = 100000, 8000
	threshold := 90 * numCtx / 100
	a := manualAgent(t, 10, size, numCtx, threshold-1, nil)
	before := append([]api.Message{}, a.Messages...)
	if err := a.maybeCompact(context.Background()); err != nil || a.Compactions != 0 || len(a.Messages) != len(before) || a.Messages[3].Content != before[3].Content {
		t.Fatalf("below the threshold: err %v, %d compactions", err, a.Compactions)
	}
	a = manualAgent(t, 10, size, numCtx, threshold, nil)
	if err := a.maybeCompact(context.Background()); err != nil || a.Compactions != 1 {
		t.Fatalf("at the threshold: err %v, %d compactions", err, a.Compactions)
	}
	r := a.Config.Bench.Compaction
	contents := toolContents(a)
	if len(contents) != 10 || len(a.Messages) != 22 {
		t.Fatalf("elide must keep every message: %d messages, %d results", len(a.Messages), len(contents))
	}
	// 90,000 tokens down to the 50,000 target at about 7,956 a stub takes six stubs, and the
	// last KeepToolResults (4) stay whole.
	stub := r.StubText(size)
	for i, c := range contents {
		if (i < 6) != (c == stub) || c != stub && len(c) != size {
			t.Fatalf("result %d: %q", i+1, c[:min(len(c), 60)])
		}
	}
	if a.Requests != 0 {
		t.Fatalf("step A made %d requests", a.Requests)
	}
	pairingValid(t, a)
	a.Trace.Close()
	events := readTrace(t, a)
	if len(events) != 1 || events[0]["event"] != "context.compact" {
		t.Fatalf("events: %v", events)
	}
	e := events[0]
	if e["step"] != "elide" || e["trigger"] != "threshold" || e["tokens_before"] != float64(threshold) || e["target_tokens"] != float64(50000) || e["stubbed"] != float64(6) || e["tokens_after_est"].(float64) > 50000 || e["compaction"] != float64(1) {
		t.Fatalf("context.compact: %v", e)
	}
	// One compaction until the next reply, and none once the limit is reached.
	if err := a.maybeCompact(context.Background()); err != nil || a.Compactions != 1 {
		t.Fatalf("compacted twice before a reply: %v %d", err, a.Compactions)
	}
	a = manualAgent(t, 10, size, numCtx, threshold, nil)
	a.Compactions = r.MaxCompactions
	if err := a.maybeCompact(context.Background()); err != nil || a.Compactions != r.MaxCompactions || a.canCompactFull() || toolContents(a)[0] == stub {
		t.Fatalf("over the limit: err %v, %d compactions", err, a.Compactions)
	}
}

func readTrace(t *testing.T, a *Agent) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(a.RunDir, "trace.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var events []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" || strings.Contains(line, `"event":"run.start"`) || strings.Contains(line, `"event":"schema"`) {
			continue
		}
		var e map[string]any
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		events = append(events, e)
	}
	return events
}

// When stubbing is not enough (the kept results alone are over the target), the model writes
// a summary with no tools and its own reply cap, and the conversation becomes the system
// prompt, the task, the summary and the last SummaryKeepReplies rounds.
func TestCompactionSummarizes(t *testing.T) {
	const numCtx, size = 120000, 15000
	f := &fakeEngine{reply: func(n int, req map[string]any, sz int) (string, int) {
		return chatLine("Root cause in src/api.ts; nothing changed yet.", "", sz, 40, "stop"), 0
	}}
	a := manualAgent(t, 6, size, numCtx, 90*numCtx/100, f)
	r := a.Config.Bench.Compaction
	tail := append([]api.Message{}, a.Messages[len(a.Messages)-2*r.SummaryKeepReplies:]...)
	if err := a.maybeCompact(context.Background()); err != nil || a.Compactions != 1 {
		t.Fatalf("err %v, %d compactions", err, a.Compactions)
	}
	if len(f.bodies) != 1 || a.Requests != 1 {
		t.Fatalf("%d summary requests (%d counted), want 1", len(f.bodies), a.Requests)
	}
	req := f.bodies[0]
	if _, ok := req["tools"]; ok {
		t.Fatalf("summary request sends tools")
	}
	if opts := req["options"].(map[string]any); opts["num_predict"] != float64(r.SummaryReplyCap) || opts["num_ctx"] != float64(numCtx) {
		t.Fatalf("summary options: %v", opts)
	}
	msgs := req["messages"].([]any)
	if last := msgs[len(msgs)-1].(map[string]any); last["role"] != "user" || last["content"] != r.SummaryPrompt {
		t.Fatalf("summary request ends with %v", last)
	}
	if len(msgs) != 2+2*(6-r.SummaryKeepReplies)+1 {
		t.Fatalf("summary request has %d messages", len(msgs))
	}
	want := []string{"system", "user", "user", "assistant", "tool", "assistant", "tool"}
	if len(a.Messages) != len(want) {
		t.Fatalf("rebuilt conversation has %d messages, want %d", len(a.Messages), len(want))
	}
	for i, role := range want {
		if a.Messages[i].Role != role {
			t.Fatalf("message %d is %s, want %s", i, a.Messages[i].Role, role)
		}
	}
	if a.Messages[1].Content != "Fix the bug." || a.Messages[2].Content != r.SummaryIntro+"Root cause in src/api.ts; nothing changed yet." {
		t.Fatalf("task %q, summary %q", a.Messages[1].Content, a.Messages[2].Content)
	}
	for i, m := range a.Messages[3:] {
		if m.Role != tail[i].Role || m.ToolCallID != tail[i].ToolCallID || m.Role == "tool" && m.Content != tail[i].Content {
			t.Fatalf("kept message %d changed", i)
		}
	}
	pairingValid(t, a)
	a.Trace.Close()
	events := readTrace(t, a)
	kinds := []string{}
	for _, e := range events {
		kinds = append(kinds, e["event"].(string))
	}
	if strings.Join(kinds, ",") != "llm.request,llm.response,context.compact" {
		t.Fatalf("events %v", kinds)
	}
	if events[0]["summary"] != true || events[1]["summary"] != true || events[1]["eval_count"] != float64(40) {
		t.Fatalf("summary request/response not marked: %v %v", events[0], events[1])
	}
	e := events[2]
	if e["step"] != "summarize" || e["messages_dropped"] != float64(2*(6-r.SummaryKeepReplies)) || e["summary_bytes"] != float64(len(a.Messages[2].Content)) || e["tokens_after_est"].(float64) > float64(r.TargetPercent*numCtx/100) {
		t.Fatalf("context.compact: %v", e)
	}
	if _, failed := e["summary_failed"]; failed {
		t.Fatalf("summary marked failed: %v", e)
	}
	if a.PromptTokensReported == 0 && a.PromptTokens == 0 {
		t.Fatalf("summary reply not counted in the run's tokens")
	}
}

// A summary that fails falls back to stubbing every tool result before the last reply; an
// engine error other than a full window ends the run.
func TestCompactionSummaryFailureFallsBack(t *testing.T) {
	const numCtx, size = 120000, 15000
	for _, tc := range []struct {
		name   string
		line   string
		status int
		reason string
	}{
		{"cut", chatLine("Root cause", "", 30000, 8192, "length"), 0, "cut"},
		{"empty", chatLine("  ", "", 30000, 12, "stop"), 0, "empty"},
		{"too long", `{"error":"the prompt is longer than the context length"}`, http.StatusBadRequest, "no room"},
		{"engine", `{"error":"model runner crashed"}`, http.StatusInternalServerError, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeEngine{reply: func(int, map[string]any, int) (string, int) { return tc.line, tc.status }}
			a := manualAgent(t, 6, size, numCtx, 90*numCtx/100, f)
			r := a.Config.Bench.Compaction
			err := a.maybeCompact(context.Background())
			if tc.reason == "" {
				if err == nil || a.Compactions != 0 {
					t.Fatalf("engine error: err %v, %d compactions", err, a.Compactions)
				}
				return
			}
			if err != nil || a.Compactions != 1 || len(f.bodies) != 1 {
				t.Fatalf("err %v, %d compactions, %d requests", err, a.Compactions, len(f.bodies))
			}
			contents := toolContents(a)
			if len(a.Messages) != 14 || len(contents) != 6 {
				t.Fatalf("fallback must keep every message: %d", len(a.Messages))
			}
			for i, c := range contents {
				if (i < 5) != (c == r.StubText(size)) {
					t.Fatalf("result %d stubbed %v: %q", i+1, c == r.StubText(size), c[:min(len(c), 80)])
				}
			}
			pairingValid(t, a)
			a.Trace.Close()
			events := readTrace(t, a)
			e := events[len(events)-1]
			if e["event"] != "context.compact" || e["step"] != "elide_all" || e["summary_failed"] != tc.reason || e["stubbed"] != float64(5) {
				t.Fatalf("context.compact: %v", e)
			}
		})
	}
}
