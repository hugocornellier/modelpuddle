package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/ollama"
	"modelpuddle.com/puddle/internal/testutil"
	"modelpuddle.com/puddle/internal/tools"
	"modelpuddle.com/puddle/internal/trace"
)

func TestStatusUsesSingularTurn(t *testing.T) {
	a := &Agent{Turns: 1, PromptTokens: 8433, EvalTokens: 1203, Start: time.Now()}
	status := a.Status()
	if !strings.Contains(status, "total 9636 tokens | inference 0.0 s | 1 turn |") || strings.Contains(status, "1 turns") {
		t.Fatalf("singular status: %q", status)
	}
	a.Turns = 2
	if status = a.Status(); !strings.Contains(status, "| 2 turns |") {
		t.Fatalf("plural status: %q", status)
	}
}

func TestDurationMillisecondsRoundAndMissing(t *testing.T) {
	if durationMS(0) != nil || durationMS(-time.Millisecond) != nil {
		t.Fatal("missing duration must be null")
	}
	if durationMS(1500*time.Microsecond) != int64(2) || durationMS(1200*time.Microsecond) != int64(1) {
		t.Fatalf("duration rounding: %v, %v", durationMS(1500*time.Microsecond), durationMS(1200*time.Microsecond))
	}
}

func TestFakeOllamaSolvesABC001(t *testing.T) {
	c, e := challenge.Load(testutil.PatientChallenge(t, "../../../challenges/abc-001"))
	if e != nil {
		t.Fatal(e)
	}
	cfg, e := harness.LoadDefault()
	if e != nil {
		t.Fatal(e)
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/generate":
			var req map[string]any
			json.NewDecoder(r.Body).Decode(&req)
			if req["keep_alive"] != "0s" {
				t.Errorf("cache reset keep_alive: %v", req["keep_alive"])
			}
			fmt.Fprint(w, `{"done":true}`)
		case "/api/version":
			fmt.Fprint(w, `{"version":"0.40.18"}`)
		case "/api/tags":
			fmt.Fprint(w, `{"models":[{"name":"fake:latest","model":"fake:latest","digest":"abc","details":{"family":"fake","parameter_size":"1B","quantization_level":"Q4"}}]}`)
		case "/api/show":
			fmt.Fprint(w, `{"details":{"family":"fake","parameter_size":"1B","quantization_level":"Q4"}}`)
		case "/api/chat":
			request, e := testutil.ValidateChatRequest(r.Body)
			if e != nil {
				t.Error(e)
				http.Error(w, e.Error(), http.StatusBadRequest)
				return
			}
			if request["stream"] != true {
				t.Error("not streaming")
			}
			if request["think"] != false {
				t.Errorf("think: %v", request["think"])
			}
			if ts, ok := request["tools"].([]any); !ok || len(ts) != 5 {
				t.Errorf("tools: %v", request["tools"])
			}
			opts := request["options"].(map[string]any)
			if opts["num_ctx"] != float64(16384) || opts["num_predict"] != float64(2048) || opts["seed"] != float64(42) || opts["temperature"] != float64(0) || opts["top_k"] != float64(1) || opts["top_p"] != float64(1) {
				t.Errorf("options: %v", opts)
			}
			i := calls.Add(1)
			var msg string
			switch i {
			case 1:
				msg = `{"role":"assistant","tool_calls":[{"function":{"name":"read_file","arguments":{"path":"src/useProfile.ts"}}}]}`
			case 2:
				msg = `{"role":"assistant","tool_calls":[{"function":{"name":"edit_file","arguments":{"path":"src/useProfile.ts","old_text":"[options]","new_text":"[userId]"}}}]}`
			case 3:
				msg = `{"role":"assistant","tool_calls":[{"function":{"name":"run_tests","arguments":{}}}]}`
			default:
				msg = `{"role":"assistant","content":"Fixed and tested."}`
			}
			fmt.Fprintf(w, `{"model":"fake:latest","message":%s,"done":true,"done_reason":"stop","prompt_eval_count":%d,"eval_count":%d,"prompt_eval_duration":%d,"eval_duration":%d,"load_duration":60000000000,"total_duration":62000000000}`+"\n", msg, i*10, i, i*10_000_000, i*20_000_000)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, e := ollama.New(server.URL, "fake:latest", cfg)
	if e != nil {
		t.Fatal(e)
	}
	a, e := New(c, cfg, client, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	a.OnTool = func(string, string, string) { time.Sleep(20 * time.Millisecond) }
	if e = a.Turn(context.Background(), "Please fix the repeated requests and test."); e != nil {
		t.Fatal(e)
	}
	patch, e := a.End("done")
	if e != nil {
		t.Fatal(e)
	}
	if a.LastTest == nil || a.LastTest.Failed != 0 || a.LastTest.Passed != 3 {
		t.Fatalf("tests: %+v", a.LastTest)
	}
	if a.PromptTokens != 100 || a.EvalTokens != 10 || a.Total() != 110 {
		t.Fatalf("tokens: %d/%d", a.PromptTokens, a.EvalTokens)
	}
	if a.InferenceMS != 300 {
		t.Fatalf("inference time includes load or tool time: %d ms", a.InferenceMS)
	}
	if _, e = os.Stat(patch); e != nil {
		t.Fatal(e)
	}
	f, e := os.Open(filepath.Join(a.RunDir, "trace.jsonl"))
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	var events []string
	var responseCount, durationSum int
	s := bufio.NewScanner(f)
	for s.Scan() {
		var row struct {
			Event          string         `json:"event"`
			HarnessVersion string         `json:"harness_version"`
			EngineVersion  *string        `json:"engine_version"`
			CLIVersion     *string        `json:"cli_version"`
			Hardware       map[string]any `json:"hardware"`
			PromptDuration *int           `json:"prompt_eval_duration_ms"`
			EvalDuration   *int           `json:"eval_duration_ms"`
			LoadDuration   *int           `json:"load_duration_ms"`
			TotalDuration  *int           `json:"total_duration_ms"`
			Totals         struct {
				Inference int `json:"inference_ms"`
			} `json:"totals"`
		}
		if e := json.Unmarshal(s.Bytes(), &row); e != nil {
			t.Fatal(e)
		}
		events = append(events, row.Event)
		if row.Event == "run.start" {
			if row.HarnessVersion != "0.1.2-dev" || len(row.Hardware) != 2 {
				t.Fatalf("trace start: version %q, hardware %+v", row.HarnessVersion, row.Hardware)
			}
			if _, ok := row.Hardware["chip"]; !ok {
				t.Fatal("chip field missing")
			}
			if _, ok := row.Hardware["memory_gb"]; !ok {
				t.Fatal("memory field missing")
			}
			if row.EngineVersion == nil || *row.EngineVersion != "0.40.18" || row.CLIVersion == nil || *row.CLIVersion != CLIVersion {
				t.Fatalf("trace start: engine %v, cli %v", row.EngineVersion, row.CLIVersion)
			}
		}
		if row.Event == "llm.response" {
			responseCount++
			if row.PromptDuration == nil || row.EvalDuration == nil || *row.PromptDuration != responseCount*10 || *row.EvalDuration != responseCount*20 || row.LoadDuration == nil || *row.LoadDuration != 60_000 || row.TotalDuration == nil || *row.TotalDuration != 62_000 {
				t.Fatalf("reply %d durations: %+v", responseCount, row)
			}
			durationSum += *row.PromptDuration + *row.EvalDuration
		}
		if row.Event == "run.end" && row.Totals.Inference != durationSum {
			t.Fatalf("run inference = %d, replies = %d", row.Totals.Inference, durationSum)
		}
	}
	want := []string{"schema", "run.start", "user.msg", "llm.request", "llm.response", "tool.call", "tool.result", "llm.request", "llm.response", "tool.call", "tool.result", "fs.diff", "llm.request", "llm.response", "tool.call", "tool.result", "test.run", "llm.request", "llm.response", "test.run", "run.end"}
	if strings.Join(events, ",") != strings.Join(want, ",") {
		t.Fatalf("events: %v", events)
	}
	t.Logf("public tests: %s; token total: %d; events: %d", a.LastTest.String(), a.Total(), len(events))
}
func TestMalformedCallText(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		{`<tool_call>{"name":"run_tests","arguments":{}}</tool_call>`, true},
		{`<function-call>{"name":"run_tests","arguments":{}}</function-call>`, true},
		{`<function_call>{"name":"run_tests","arguments":{}}</function_call>`, true},
		{`{"name":"run_tests","arguments":{}}`, true},
		{"```json\n{\"name\":\"run_tests\",\"arguments\":{}}\n```", true},
		{`{"name":"run_tests","arguments":{}}</arg_value></tool_call>`, true},
		{"edit_file<arg_key>path</arg_key><arg_value>lib/a.dart</arg_value></tool_call>", true},
		{`{"name":"edit_file","arguments</arg_key><arg_value>{"path":"lib/a.dart"}`, true},
		{`{"name": "edit_file", "parameters": {"path": "src/a.ts", "old_text": "a", "new_text": "b"}}`, true},
		{"I will make the change.\n\n{\"name\": \"edit_file\", \"parameters\": {\"new_text\":\"cut off", true},
		{"```\n{\"name\": \"list_files\", \"parameters\": {\"path\": \"src\"}}\n```", true},
		{"I would like to call a tool, but have not done so.", false},
		{`{"name":"run_tests"}`, false},
		{"Fixed: `formatDuration` now pads minutes. All tests pass.", false},
		{`The config is {"name": "app", "version": 2}.`, false},
		{"Use `<tool>` tags in HTML? No, the bug was in arg parsing.", false},
	}
	for _, tc := range cases {
		if got := malformedCallText(tc.text); got != tc.want {
			t.Errorf("%q: got %v", tc.text, got)
		}
	}
}
func TestMalformedFeedbackAndLengthCap(t *testing.T) {
	c, e := challenge.Load("../../../challenges/abc-001")
	if e != nil {
		t.Fatal(e)
	}
	cfg, e := harness.LoadDefault()
	if e != nil {
		t.Fatal(e)
	}
	var chats atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			fmt.Fprint(w, `{"models":[{"name":"fake:latest","model":"fake:latest"}]}`)
		case "/api/show":
			fmt.Fprint(w, `{"template":"fake template","capabilities":["tools"]}`)
		case "/api/generate":
			fmt.Fprint(w, `{"done":true}`)
		case "/api/chat":
			req, e := testutil.ValidateChatRequest(r.Body)
			if e != nil {
				t.Error(e)
				http.Error(w, e.Error(), http.StatusBadRequest)
				return
			}
			i := chats.Add(1)
			if i == 1 {
				fmt.Fprint(w, `{"message":{"role":"assistant","content":"<function-call>{\"name\":\"run_tests\",\"arguments\":{}}</function-call>"},"done":true,"done_reason":"length","prompt_eval_count":5,"eval_count":2048}`+"\n")
				return
			}
			found := false
			for _, raw := range req["messages"].([]any) {
				m := raw.(map[string]any)
				if m["role"] == "user" && strings.Contains(fmt.Sprint(m["content"]), "native tool-calling interface") {
					found = true
				}
			}
			if !found {
				t.Error("malformed feedback missing from second request")
			}
			fmt.Fprint(w, `{"message":{"role":"assistant","content":"done"},"done":true,"done_reason":"stop","prompt_eval_count":6,"eval_count":1}`+"\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, e := ollama.New(server.URL, "fake:latest", cfg)
	if e != nil {
		t.Fatal(e)
	}
	a, e := New(c, cfg, client, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	cut := 0
	a.OnReplyCut = func(n int) { cut = n }
	if e = a.Turn(context.Background(), "fix"); e != nil {
		t.Fatal(e)
	}
	if cut != 2048 || chats.Load() != 2 {
		t.Fatalf("cut=%d requests=%d", cut, chats.Load())
	}
	_, e = a.End("abandoned")
	if e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(filepath.Join(a.RunDir, "trace.jsonl"))
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(b), `"event":"llm.malformed"`) || !strings.Contains(string(b), `"done_reason":"length"`) {
		t.Fatalf("trace missing length/malformed: %s", b)
	}
}

// Harness 0.2.1-dev turns off the engine's truncate and shift and ends the turn with
// ErrContextFull when a reply fills num_ctx, without running its tool calls; 0.2.0-dev keeps
// today's requests and runs on.
func TestContextWindowRuleOnlyFromHarness021(t *testing.T) {
	c, e := challenge.Load("../../../challenges/abc-001")
	if e != nil {
		t.Fatal(e)
	}
	for version, enforced := range map[string]bool{"0.2.0-dev": false, "0.2.1-dev": true} {
		cfg, e := harness.Load(version)
		if e != nil {
			t.Fatal(e)
		}
		var bodies []map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/tags":
				fmt.Fprint(w, `{"models":[{"name":"fake:latest","model":"fake:latest"}]}`)
			case "/api/show":
				fmt.Fprint(w, `{"template":"fake template","capabilities":["tools"]}`)
			case "/api/generate":
				fmt.Fprint(w, `{"done":true}`)
			case "/api/chat":
				req, e := testutil.ValidateChatRequest(r.Body)
				if e != nil {
					t.Error(e)
					http.Error(w, e.Error(), http.StatusBadRequest)
					return
				}
				bodies = append(bodies, req)
				if len(bodies) == 1 {
					fmt.Fprint(w, `{"message":{"role":"assistant","tool_calls":[{"function":{"name":"read_file","arguments":{"path":"src/useProfile.ts"}}}]},"done":true,"done_reason":"length","prompt_eval_count":16000,"eval_count":384}`+"\n")
					return
				}
				fmt.Fprint(w, `{"message":{"role":"assistant","content":"done"},"done":true,"done_reason":"stop","prompt_eval_count":6,"eval_count":1}`+"\n")
			default:
				http.NotFound(w, r)
			}
		}))
		client, e := ollama.New(server.URL, "fake:latest", cfg)
		if e != nil {
			t.Fatal(e)
		}
		a, e := New(c, cfg, client, t.TempDir())
		if e != nil {
			t.Fatal(e)
		}
		full := 0
		a.OnContextFull = func(n int) { full = n }
		e = a.Turn(context.Background(), "fix")
		server.Close()
		a.End("abandoned")
		b, _ := os.ReadFile(filepath.Join(a.RunDir, "trace.jsonl"))
		ran := strings.Contains(string(b), `"event":"tool.result"`)
		marked := strings.Contains(string(b), `"context_full":true`)
		if enforced {
			if !errors.Is(e, ErrContextFull) || len(bodies) != 1 || ran || !marked || full != 16384 {
				t.Fatalf("%s: err %v, %d requests, tool ran %v, marked %v, full %d", version, e, len(bodies), ran, marked, full)
			}
			if bodies[0]["truncate"] != false || bodies[0]["shift"] != false {
				t.Fatalf("%s request: truncate %v, shift %v", version, bodies[0]["truncate"], bodies[0]["shift"])
			}
			continue
		}
		if e != nil || len(bodies) != 2 || !ran || marked || full != 16384 {
			t.Fatalf("%s: err %v, %d requests, tool ran %v, marked %v, full %d", version, e, len(bodies), ran, marked, full)
		}
		for i, req := range bodies {
			_, truncate := req["truncate"]
			_, shift := req["shift"]
			if truncate || shift {
				t.Fatalf("%s request %d sends truncate or shift: %v", version, i+1, req)
			}
		}
	}
}

func TestContextUsageAndWindowFullCut(t *testing.T) {
	a := &Agent{Config: harness.Config{NumCtx: 16384, NumPredict: 2048}, Start: time.Now()}
	var full, cut []int
	a.OnContextFull = func(n int) { full = append(full, n) }
	a.OnReplyCut = func(n int) { cut = append(cut, n) }
	reply := func(prompt, eval int, reason string) api.ChatResponse {
		return api.ChatResponse{DoneReason: reason, Metrics: api.Metrics{PromptEvalCount: prompt, EvalCount: eval}}
	}
	a.noteContext(reply(7482, 565, "stop"))
	if a.ContextUsed != 8047 || len(full)+len(cut) != 0 {
		t.Fatalf("plain reply: used %d, full %v, cut %v", a.ContextUsed, full, cut)
	}
	if status := a.Status(); !strings.Contains(status, "| context 7.9K / 16K |") {
		t.Fatalf("status: %q", status)
	}
	a.noteContext(reply(15755, 629, "length"))
	if len(full) != 1 || full[0] != 16384 || len(cut) != 0 {
		t.Fatalf("window-full reply: full %v, cut %v", full, cut)
	}
	a.noteContext(reply(3000, 2048, "length"))
	if len(cut) != 1 || cut[0] != 2048 || len(full) != 1 {
		t.Fatalf("reply-cap reply: full %v, cut %v", full, cut)
	}
	if a.ContextUsed != 5048 || a.ContextPeak != 16384 {
		t.Fatalf("used %d, peak %d", a.ContextUsed, a.ContextPeak)
	}
}

func TestLoopGuardRefusesRepeatedEdit(t *testing.T) {
	dir := t.TempDir()
	ws := filepath.Join(dir, "workspace")
	if err := os.MkdirAll(filepath.Join(ws, "src"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "src", "a.txt"), []byte("alpha\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := harness.Config{LoopGuard: true, ToolOutputByteCaps: map[string]int{"edit_file": 2000, "error": 2000}}
	c := challenge.Challenge{Meta: challenge.Meta{AllowedPaths: []string{"src/"}}}
	tw, err := trace.New(filepath.Join(dir, "trace.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer tw.Close()
	a := &Agent{Config: cfg, Tools: tools.Runner{Challenge: c, Workspace: ws, RunDir: dir, Config: cfg}, Trace: tw}
	edit := func(old, replacement string) (tools.Result, error) {
		a.Requests++
		return a.guardedCall(context.Background(), "edit_file", map[string]any{"path": "src/a.txt", "old_text": old, "new_text": replacement})
	}
	if res, err := edit("alpha", "beta"); err != nil || !res.Edited {
		t.Fatalf("first edit: %v %+v", err, res)
	}
	if res, err := edit("beta", "alpha"); err != nil || !res.Edited {
		t.Fatalf("undo edit: %v %+v", err, res)
	}
	if _, err := edit("alpha", "beta"); err == nil || !strings.Contains(err.Error(), "already made earlier in this run (request 1)") {
		t.Fatalf("repeated edit must be refused: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(ws, "src", "a.txt")); string(b) != "alpha\n" {
		t.Fatalf("refused edit changed the file: %q", b)
	}
	a.Config.LoopGuard = false
	if res, err := edit("alpha", "beta"); err != nil || !res.Edited {
		t.Fatalf("guard off must apply: %v", err)
	}
}

// TestThinkingEstimateCountsToolCalls checks that a reply that thinks and then only calls tools
// does not come out as all thinking: the tool calls' names and arguments are answer tokens.
func TestThinkingEstimateCountsToolCalls(t *testing.T) {
	args := api.NewToolCallFunctionArguments()
	args.Set("path", "src/main.go")
	args.Set("content", strings.Repeat("x", 278))
	resp := api.ChatResponse{Message: api.Message{Thinking: strings.Repeat("t", 300), ToolCalls: []api.ToolCall{{Function: api.ToolCallFunction{Name: "write_file", Arguments: args}}}}, Metrics: api.Metrics{EvalCount: 1000}}
	encoded, _ := json.Marshal(args)
	answer := len("write_file") + len(encoded)
	want := int(float64(1000)*300/float64(300+answer) + 0.5)
	if got := thinkingEstimate(resp); got != want || got >= 1000 {
		t.Fatalf("thinking estimate = %d, want %d (not all of eval_count)", got, want)
	}
	resp.Message.ToolCalls = nil
	if got := thinkingEstimate(resp); got != 1000 {
		t.Fatalf("thinking-only reply = %d, want 1000", got)
	}
	resp.Message.Content = strings.Repeat("a", 100)
	if got := thinkingEstimate(resp); got != 750 {
		t.Fatalf("thinking 300 + text 100 = %d, want 750", got)
	}
}

func TestThinkingCall(t *testing.T) {
	cfg, err := harness.ForBench(harness.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		thinking string
		want     bool
	}{
		{"Let me run them.\n<tool_call>\n{\"name\": \"run_tests\", \"arguments\": {}}\n</tool_call>", true},
		{`I will read it: {"name": "read_file", "arguments": {"path": "src/a.ts"}} and then fix it.`, true},
		{`{"name": "edit_file", "parameters": {"path": "src/a.ts", "old_text": "a", "new_text": "b"}}`, true},
		{`{"arguments": {"path": "src"}, "name": "list_files"}`, true},
		{"", false},
		{"I should call run_tests, then read_file on src/a.ts and edit_file to fix it.", false},
		{"Let's run tests.", false},
		{`{"name": "deploy", "arguments": {}}`, false},
		{`{"name": "run_tests"}`, false},
		{`{"name": "run_tests", "arguments": "{}"}`, false},
		{`The config is {"name": "app", "version": 2}.`, false},
		{`{"name": "read_file", "arguments": {"path": "src/a.ts"`, false},
	}
	for _, tc := range cases {
		if got := thinkingCall(tc.thinking, cfg.Tools); got != tc.want {
			t.Errorf("%q: got %v", tc.thinking, got)
		}
	}
}
