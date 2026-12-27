package work

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/compaction"
	"modelpuddle.com/puddle/internal/testutil"
)

// workEngine is a fake Ollama for work mode. Each chat request is checked for paired tool
// calls and results and recorded; reply answers it with a response line (or an error body)
// and a status. A summary request is one without tools.
type workEngine struct {
	mu       sync.Mutex
	requests []map[string]any
	reply    func(req map[string]any, summary bool, n int) (string, int)
}

func (e *workEngine) start(t *testing.T) string {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			http.NotFound(w, r)
			return
		}
		req, err := testutil.ValidateChatRequest(r.Body)
		if err != nil {
			t.Errorf("chat request: %v", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		e.mu.Lock()
		e.requests = append(e.requests, req)
		n := len(e.requests)
		e.mu.Unlock()
		_, hasTools := req["tools"]
		body, status := e.reply(req, !hasTools, n)
		if status != http.StatusOK {
			w.WriteHeader(status)
			fmt.Fprint(w, body)
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		fmt.Fprintln(w, body)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// answer is a finished reply line with the engine's counts.
func answer(content string, prompt, eval int) string {
	b, _ := json.Marshal(content)
	return fmt.Sprintf(`{"model":"test:latest","message":{"role":"assistant","content":%s},"done":true,"done_reason":"stop","prompt_eval_count":%d,"eval_count":%d}`, b, prompt, eval)
}

const tooLong = `{"error":"the prompt is longer than the context length"}`

// messagesOf is a request's messages.
func messagesOf(t *testing.T, req map[string]any) []api.Message {
	t.Helper()
	b, _ := json.Marshal(req["messages"])
	var ms []api.Message
	if err := json.Unmarshal(b, &ms); err != nil {
		t.Fatal(err)
	}
	return ms
}

// grownSession is a saved work session with one earlier message that made n read_file calls,
// each with a result of size bytes, and a final reply. Its counts say the conversation stood
// at prompt tokens at one token a byte when that reply was counted.
func grownSession(t *testing.T, home string, n, size, prompt int) *Session {
	t.Helper()
	s, err := NewSession(home, t.TempDir(), "test:latest")
	if err != nil {
		t.Fatal(err)
	}
	s.add(api.Message{Role: "system", Content: "You are Puddle Work Mode."})
	s.add(api.Message{Role: "user", Content: withTime("Read the logs.")})
	for i := 1; i <= n; i++ {
		id := fmt.Sprintf("work_%d_1", i)
		args := api.NewToolCallFunctionArguments()
		args.Set("path", fmt.Sprintf("log%d.txt", i))
		s.add(api.Message{Role: "assistant", ToolCalls: []api.ToolCall{{ID: id, Function: api.ToolCallFunction{Name: "read_file", Arguments: args}}}})
		s.add(api.Message{Role: "tool", ToolName: "read_file", ToolCallID: id, Content: fmt.Sprintf("log %d ", i) + strings.Repeat("x", size)})
	}
	s.add(api.Message{Role: "assistant", Content: "The logs are read."})
	bytes := compaction.MessagesBytes(s.Messages[:len(s.Messages)-1]) + toolsBytes()
	s.Context = &compaction.Counts{Prompt: prompt, Eval: 10, Bytes: bytes, ReplyAt: len(s.Messages)}
	if err := Save(home, s); err != nil {
		t.Fatal(err)
	}
	return s
}

// stubbed is how many of ms's tool results were stubbed.
func stubbed(ms []api.Message) int {
	n := 0
	for _, m := range ms {
		if m.Role == "tool" && workRules.IsStub(m.Content) {
			n++
		}
	}
	return n
}

func TestWorkRequestsKeepTheWholeWindow(t *testing.T) {
	e := &workEngine{reply: func(req map[string]any, summary bool, n int) (string, int) {
		return answer("Hello.", 900, 5), http.StatusOK
	}}
	url := e.start(t)
	home := t.TempDir()
	s, err := NewSession(home, t.TempDir(), "test:latest")
	if err != nil {
		t.Fatal(err)
	}
	var used, window int
	if err := Turn(context.Background(), home, url, s, "hello", Hooks{OnContext: func(u, w int) { used, window = u, w }}); err != nil {
		t.Fatal(err)
	}
	req := e.requests[0]
	opts, _ := req["options"].(map[string]any)
	if opts["num_ctx"] != float64(65536) || opts["num_predict"] != float64(8192) || req["truncate"] != false || req["shift"] != false || req["think"] != false {
		t.Fatalf("request settings: options %v, truncate %v, shift %v, think %v", opts, req["truncate"], req["shift"], req["think"])
	}
	if used != 905 || window != 65536 || s.Context == nil || s.ContextUsed() != 905 {
		t.Fatalf("context shown as %d of %d, session %+v", used, window, s.Context)
	}
	if s.History != nil || len(s.Compactions) != 0 {
		t.Fatalf("a small conversation was compacted: %+v", s.Compactions)
	}
}

// The threshold is 85% of the 64K window (55,706 tokens), so that one full reply of 8,192
// tokens still fits: a conversation at 86% is compacted, one at 83% is sent whole.
func TestWorkCompactsAt85PercentOfTheWindow(t *testing.T) {
	if workRules.ThresholdPercent != 85 {
		t.Fatalf("threshold %d%%", workRules.ThresholdPercent)
	}
	cfg, err := config()
	if err != nil {
		t.Fatal(err)
	}
	if room := cfg.NumCtx - cfg.NumCtx*workRules.ThresholdPercent/100; room < cfg.NumPredict {
		t.Fatalf("the threshold leaves %d tokens, less than one reply of %d", room, cfg.NumPredict)
	}
	for _, c := range []struct {
		prompt  int
		compact bool
	}{{56500, true}, {54500, false}} {
		e := &workEngine{reply: func(req map[string]any, summary bool, n int) (string, int) {
			if summary {
				t.Errorf("at %d tokens: asked for a summary", c.prompt)
			}
			return answer("Nothing else in the logs.", 31000, 6), http.StatusOK
		}}
		url := e.start(t)
		home := t.TempDir()
		s := grownSession(t, home, 10, 6000, c.prompt)
		var output bytes.Buffer
		if err := turn(context.Background(), home, url, s, "Anything else?", bufio.NewReader(strings.NewReader("")), &output); err != nil {
			t.Fatal(err)
		}
		if len(e.requests) != 1 {
			t.Fatalf("at %d tokens: %d requests", c.prompt, len(e.requests))
		}
		stubs := stubbed(messagesOf(t, e.requests[0]))
		said := strings.Contains(output.String(), "Context compacted")
		if c.compact != (stubs > 0) || c.compact != said {
			t.Fatalf("at %d tokens: %d stubs, compaction line %v, want compaction %v", c.prompt, stubs, said, c.compact)
		}
	}
}

func TestWorkCompactsOldToolResultsAtTheThreshold(t *testing.T) {
	e := &workEngine{reply: func(req map[string]any, summary bool, n int) (string, int) {
		if summary {
			t.Errorf("asked for a summary when stubbing was enough")
		}
		return answer("Nothing else in the logs.", 31000, 6), http.StatusOK
	}}
	url := e.start(t)
	home := t.TempDir()
	s := grownSession(t, home, 10, 6000, 60000)
	before := append([]api.Message{}, s.Messages...)
	var output bytes.Buffer
	if err := turn(context.Background(), home, url, s, "Anything else?", bufio.NewReader(strings.NewReader("")), &output); err != nil {
		t.Fatal(err)
	}
	if len(e.requests) != 1 {
		t.Fatalf("%d requests", len(e.requests))
	}
	sent := messagesOf(t, e.requests[0])
	if stubbed(sent) != 5 || sent[0].Role != "system" || StripTime(sent[len(sent)-1].Content) != "Anything else?" {
		t.Fatalf("sent %d stubs, first %q, last %q", stubbed(sent), sent[0].Role, sent[len(sent)-1].Content)
	}
	for i, m := range sent {
		if m.Role == "tool" && i < 12 && !strings.HasPrefix(m.Content, "[output dropped to save context: ") {
			t.Fatalf("old result %d was kept: %.40q", i, m.Content)
		}
		if m.Role == "tool" && i > 12 && workRules.IsStub(m.Content) {
			t.Fatalf("recent result %d was stubbed", i)
		}
	}
	if !strings.Contains(output.String(), "\nContext compacted: older tool results trimmed (now about ") || !strings.Contains(output.String(), " of 64K).\n") {
		t.Fatalf("output: %q", output.String())
	}
	loaded, err := Load(home, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Compactions) != 1 || loaded.Compactions[0].Step != "elide" || loaded.Compactions[0].Trigger != "threshold" || loaded.Compactions[0].At != len(before)+1 || loaded.Compactions[0].TokensBefore < 60000 {
		t.Fatalf("compactions: %+v", loaded.Compactions)
	}
	if stubbed(loaded.Messages) != 5 || len(loaded.Messages) != len(before)+2 {
		t.Fatalf("saved messages: %d stubs of %d", stubbed(loaded.Messages), len(loaded.Messages))
	}
	if h := loaded.Transcript(); len(h) != len(before)+2 || stubbed(h) != 0 || h[3].Content != before[3].Content || h[len(h)-1].Content != "Nothing else in the logs." {
		t.Fatalf("history: %d messages, %d stubs", len(h), stubbed(h))
	}
	if loaded.Context == nil || loaded.Context.Prompt != 31000 || loaded.ContextUsed() != 31006 {
		t.Fatalf("context: %+v", loaded.Context)
	}
}

func TestWorkSummarizesWhenStubsAreNotEnough(t *testing.T) {
	e := &workEngine{reply: func(req map[string]any, summary bool, n int) (string, int) {
		if summary {
			return answer("Asked to read the logs; logs 1 to 5 hold nothing unusual.", 3000, 40), http.StatusOK
		}
		return answer("Log 6 holds the error.", 20000, 6), http.StatusOK
	}}
	url := e.start(t)
	home := t.TempDir()
	s := grownSession(t, home, 6, 10000, 61000)
	var notes []string
	if err := Turn(context.Background(), home, url, s, "Which log has the error?", Hooks{OnCompact: func(n string) { notes = append(notes, n) }}); err != nil {
		t.Fatal(err)
	}
	if len(e.requests) != 2 {
		t.Fatalf("%d requests", len(e.requests))
	}
	ask := messagesOf(t, e.requests[0])
	if _, tools := e.requests[0]["tools"]; tools || ask[0].Role != "system" || ask[len(ask)-1].Content != workRules.SummaryPrompt {
		t.Fatalf("summary request: tools %v, %d messages", tools, len(ask))
	}
	for _, m := range ask {
		if strings.Contains(m.Content, "Which log has the error?") {
			t.Fatal("the user's latest message was summarized")
		}
	}
	sent := messagesOf(t, e.requests[1])
	if len(sent) != 6 || sent[0].Role != "system" || sent[1].Content != workRules.SummaryIntro+"Asked to read the logs; logs 1 to 5 hold nothing unusual." ||
		!strings.HasPrefix(sent[3].Content, "log 6 ") || StripTime(sent[5].Content) != "Which log has the error?" {
		t.Fatalf("after the summary: %+v", sent)
	}
	if len(notes) != 1 || !strings.HasPrefix(notes[0], "Context compacted: older messages summarized (now about ") {
		t.Fatalf("notes: %q", notes)
	}
	if len(s.Compactions) != 1 || s.Compactions[0].Step != "summarize" || len(s.History) != 17 || len(s.Messages) != 7 {
		t.Fatalf("session: %+v, %d history, %d messages", s.Compactions, len(s.History), len(s.Messages))
	}
}

func TestWorkStubsEveryOldResultWhenTheSummaryFails(t *testing.T) {
	e := &workEngine{reply: func(req map[string]any, summary bool, n int) (string, int) {
		if summary {
			return `{"error":"model crashed"}`, http.StatusInternalServerError
		}
		return answer("Log 6 holds the error.", 9000, 6), http.StatusOK
	}}
	url := e.start(t)
	home := t.TempDir()
	s := grownSession(t, home, 6, 10000, 61000)
	var notes []string
	if err := Turn(context.Background(), home, url, s, "Which log has the error?", Hooks{OnCompact: func(n string) { notes = append(notes, n) }}); err != nil {
		t.Fatal(err)
	}
	if len(e.requests) != 2 {
		t.Fatalf("%d requests", len(e.requests))
	}
	if sent := messagesOf(t, e.requests[1]); stubbed(sent) != 6 || len(sent) != 16 {
		t.Fatalf("sent %d stubs in %d messages", stubbed(sent), len(sent))
	}
	if len(notes) != 1 || !strings.HasPrefix(notes[0], "Context compacted: earlier tool results trimmed (now about ") || s.Compactions[0].Step != "elide_all" {
		t.Fatalf("notes %q, compactions %+v", notes, s.Compactions)
	}
}

func TestWorkCompactsAndRetriesWhenThePromptIsTooLong(t *testing.T) {
	e := &workEngine{reply: func(req map[string]any, summary bool, n int) (string, int) {
		if summary {
			return answer("Logs 1 to 5 hold nothing unusual.", 3000, 40), http.StatusOK
		}
		if n == 1 {
			return tooLong, http.StatusBadRequest
		}
		return answer("Log 6 holds the error.", 20000, 6), http.StatusOK
	}}
	url := e.start(t)
	home := t.TempDir()
	// The estimate is well under the threshold, as after a model with a denser tokenizer.
	s := grownSession(t, home, 6, 10000, 20000)
	var notes []string
	if err := Turn(context.Background(), home, url, s, "Which log has the error?", Hooks{OnCompact: func(n string) { notes = append(notes, n) }}); err != nil {
		t.Fatal(err)
	}
	if len(e.requests) != 3 || len(s.Compactions) != 1 || s.Compactions[0].Trigger != "context_full" || len(notes) != 1 {
		t.Fatalf("%d requests, compactions %+v, notes %q", len(e.requests), s.Compactions, notes)
	}
	if last := s.Messages[len(s.Messages)-1]; last.Content != "Log 6 holds the error." {
		t.Fatalf("reply: %+v", last)
	}
}

func TestWorkSaysToStartANewSessionWhenCompactingIsNotEnough(t *testing.T) {
	e := &workEngine{reply: func(req map[string]any, summary bool, n int) (string, int) {
		return tooLong, http.StatusBadRequest
	}}
	url := e.start(t)
	home := t.TempDir()
	s := grownSession(t, home, 6, 10000, 20000)
	err := Turn(context.Background(), home, url, s, "Which log has the error?", Hooks{})
	want := "This conversation no longer fits the model's 64K context window, even after compacting it. Type /new to start a fresh session."
	if err == nil || err.Error() != want {
		t.Fatalf("error: %v", err)
	}
	main := 0
	for _, req := range e.requests {
		if _, tools := req["tools"]; tools {
			main++
		}
	}
	if main != 2 || len(s.Compactions) != 1 || s.Compactions[0].Step != "elide_all" {
		t.Fatalf("%d requests (%d with tools), compactions %+v", len(e.requests), main, s.Compactions)
	}
	if loaded, err := Load(home, s.ID); err != nil || len(loaded.Compactions) != 1 || StripTime(loaded.Messages[len(loaded.Messages)-1].Content) != "Which log has the error?" {
		t.Fatalf("saved: %v", err)
	}
}

func TestWorkDropsAReplyThatFillsTheWindowAndAsksAgain(t *testing.T) {
	e := &workEngine{reply: func(req map[string]any, summary bool, n int) (string, int) {
		if summary {
			return answer("Logs 1 to 5 hold nothing unusual.", 3000, 40), http.StatusOK
		}
		if n == 1 {
			return `{"model":"test:latest","message":{"role":"assistant","content":"Let me check","tool_calls":[{"function":{"name":"run_command","arguments":{"command":"rm -r logs"}}}]},"done":true,"done_reason":"length","prompt_eval_count":60000,"eval_count":5536}`, http.StatusOK
		}
		return answer("Log 6 holds the error.", 20000, 6), http.StatusOK
	}}
	url := e.start(t)
	home := t.TempDir()
	s := grownSession(t, home, 6, 10000, 20000)
	var notes []string
	hooks := Hooks{
		OnCompact: func(n string) { notes = append(notes, n) },
		Approve:   func(a Approval) Decision { t.Errorf("ran a tool call from the dropped reply: %+v", a); return Declined },
	}
	if err := Turn(context.Background(), home, url, s, "Which log has the error?", hooks); err != nil {
		t.Fatal(err)
	}
	if len(e.requests) != 3 || len(notes) != 1 || !strings.HasPrefix(notes[0], "The reply filled the context window and was dropped; asking again. Context compacted: ") {
		t.Fatalf("%d requests, notes %q", len(e.requests), notes)
	}
	for _, m := range s.Transcript() {
		if strings.Contains(m.Content, "Let me check") || len(m.ToolCalls) > 0 && m.ToolCalls[0].Function.Name == "run_command" {
			t.Fatalf("the dropped reply was kept: %+v", m)
		}
	}
	if s.Compactions[0].Trigger != "context_full" || s.Compactions[0].TokensBefore != 65536 || s.Messages[len(s.Messages)-1].Content != "Log 6 holds the error." {
		t.Fatalf("compactions %+v", s.Compactions)
	}
}

func TestWorkResumesACompactedSession(t *testing.T) {
	e := &workEngine{reply: func(req map[string]any, summary bool, n int) (string, int) {
		return answer("Done.", 31000, 6), http.StatusOK
	}}
	url := e.start(t)
	home := t.TempDir()
	s := grownSession(t, home, 10, 6000, 60000)
	if err := Turn(context.Background(), home, url, s, "Anything else?", Hooks{}); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(home, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	history := len(loaded.History)
	if err := Turn(context.Background(), home, url, loaded, "Thanks.", Hooks{}); err != nil {
		t.Fatal(err)
	}
	if sent := messagesOf(t, e.requests[1]); stubbed(sent) != 5 || len(sent) != len(loaded.Messages)-1 {
		t.Fatalf("resumed request: %d stubs in %d messages", stubbed(sent), len(sent))
	}
	if len(loaded.History) != history+2 || stubbed(loaded.History) != 0 || len(loaded.Compactions) != 1 {
		t.Fatalf("history %d (was %d), %d stubs, %d compactions", len(loaded.History), history, stubbed(loaded.History), len(loaded.Compactions))
	}
}

func TestWorkLoadsSessionsFromBeforeCompaction(t *testing.T) {
	home := t.TempDir()
	dir := sessionDir(home)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	old := `{"id":"20261101T090000-0a1b2c3d","created_at":"2026-11-01T09:00:00Z","updated_at":"2026-11-01T09:01:00Z","directory":"/tmp","model":"test:latest","messages":[{"role":"system","content":"You are Puddle Work Mode."},{"role":"user","content":"hello"},{"role":"assistant","content":"Hello."}]}`
	if err := os.WriteFile(filepath.Join(dir, "20261101T090000-0a1b2c3d.json"), []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(home, "20261101T090000-0a1b2c3d")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Transcript()) != 3 || s.History != nil || s.Context != nil || s.ContextUsed() != 0 {
		t.Fatalf("old session: %+v", s)
	}
	e := &workEngine{reply: func(req map[string]any, summary bool, n int) (string, int) {
		return answer("Hi again.", 1200, 4), http.StatusOK
	}}
	if err := Turn(context.Background(), home, e.start(t), s, "hi", Hooks{}); err != nil {
		t.Fatal(err)
	}
	if len(s.Messages) != 5 || s.History != nil || s.ContextUsed() != 1204 {
		t.Fatalf("after a turn: %d messages, context %+v", len(s.Messages), s.Context)
	}
}

func TestCompactionNoteText(t *testing.T) {
	for step, want := range map[string]string{
		"elide":     "Context compacted: older tool results trimmed (now about 30.1K of 64K).",
		"summarize": "Context compacted: older messages summarized (now about 30.1K of 64K).",
		"elide_all": "Context compacted: earlier tool results trimmed (now about 30.1K of 64K).",
	} {
		if got := CompactionNote(CompactionRecord{Step: step, TokensAfter: 30822}); got != want {
			t.Errorf("%s: %q", step, got)
		}
	}
}
