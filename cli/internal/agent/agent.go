package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/inference"
	"modelpuddle.com/puddle/internal/ollama"
	"modelpuddle.com/puddle/internal/tools"
	"modelpuddle.com/puddle/internal/trace"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

type Agent struct {
	Challenge                                 challenge.Challenge
	Config                                    harness.Config
	Client                                    *ollama.Client
	Tools                                     tools.Runner
	Trace                                     *trace.Writer
	RunDir                                    string
	Workspace                                 string
	Messages                                  []api.Message
	Start                                     time.Time
	Turns, Requests, PromptTokens, EvalTokens int
	InferenceMS                               int64
	LastTest                                  *tools.TestSummary
	OnText                                    func(string)
	OnTool                                    func(string, string, string)
	OnReply                                   func()
	OnReplyCut                                func(int)
}

func New(c challenge.Challenge, cfg harness.Config, client *ollama.Client, home string) (*Agent, error) {
	return NewContext(context.Background(), c, cfg, client, home)
}

func NewContext(ctx context.Context, c challenge.Challenge, cfg harness.Config, client *ollama.Client, home string) (*Agent, error) {
	run, ws, e := c.CreateRun(home)
	if e != nil {
		return nil, e
	}
	tree, e := challenge.Tree(ws)
	if e != nil {
		return nil, e
	}
	tw, e := trace.New(filepath.Join(run, "trace.jsonl"))
	if e != nil {
		return nil, e
	}
	makePrompt := strings.ReplaceAll(strings.ReplaceAll(cfg.SystemPromptTemplate, "{{description}}", c.Description), "{{file_tree}}", tree)
	a := &Agent{Challenge: c, Config: cfg, Client: client, Tools: tools.Runner{Challenge: c, Workspace: ws, RunDir: run, Config: cfg}, Trace: tw, RunDir: run, Workspace: ws, Start: time.Now(), Messages: []api.Message{{Role: "system", Content: makePrompt}}}
	identity, e := client.Identity(ctx)
	if e != nil {
		tw.Close()
		return nil, e
	}
	resetCtx, cancelReset := context.WithTimeout(ctx, time.Duration(cfg.Caps.CommandTimeoutSeconds)*time.Second)
	e = client.ResetCache(resetCtx)
	cancelReset()
	if e != nil {
		tw.Close()
		return nil, fmt.Errorf("reset model cache: %w", e)
	}
	nodeCommand := "node"
	if c.RuntimeBin != "" {
		nodeCommand = filepath.Join(c.RuntimeBin, "node")
	}
	node, nodeErr := exec.Command(nodeCommand, "--version").Output()
	var nodeVersion any
	if nodeErr == nil {
		nodeVersion = strings.TrimSpace(string(node))
	}
	promptHash := sha256.Sum256([]byte(makePrompt))
	e = tw.Event("run.start", map[string]any{"run_id": filepath.Base(run), "challenge_id": c.Meta.ID, "harness_version": cfg.Version, "model_identity": identity, "sampler": cfg.Sampler, "num_ctx": cfg.NumCtx, "num_predict": cfg.NumPredict, "think": cfg.Think, "cache_reset": true, "system_prompt": makePrompt, "system_prompt_sha256": hex.EncodeToString(promptHash[:]), "os": runtime.GOOS, "arch": runtime.GOARCH, "node_version": nodeVersion, "hardware": hardware()})
	return a, e
}
func (a *Agent) Total() int { return a.PromptTokens + a.EvalTokens }
func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
func nullableCount(n int) any {
	if n == 0 {
		return nil
	}
	return n
}
func durationMS(d time.Duration) any {
	if d <= 0 {
		return nil
	}
	return int64((d + time.Millisecond/2) / time.Millisecond)
}
func countedDurationMS(d time.Duration) int64 {
	if d <= 0 {
		return 0
	}
	return int64((d + time.Millisecond/2) / time.Millisecond)
}
func (a *Agent) Status() string {
	test := "tests not run"
	if a.LastTest != nil {
		test = fmt.Sprintf("tests %d/%d", a.LastTest.Passed, a.LastTest.Total)
	}
	turnWord := "turns"
	if a.Turns == 1 {
		turnWord = "turn"
	}
	return fmt.Sprintf("prompt %d / completion %d / total %d tokens | inference %s | %d %s | %s | %s", a.PromptTokens, a.EvalTokens, a.Total(), inference.Format(a.InferenceMS), a.Turns, turnWord, time.Since(a.Start).Round(time.Second), test)
}
func (a *Agent) Turn(ctx context.Context, input string) error {
	if a.Turns >= a.Config.Caps.MaxTurns {
		return fmt.Errorf("turn cap reached")
	}
	a.Turns++
	a.Messages = append(a.Messages, api.Message{Role: "user", Content: input})
	a.Trace.Event("user.msg", map[string]any{"text": input, "turn": a.Turns})
	for n := 0; n < a.Config.Caps.MaxModelRequestsPerTurn; n++ {
		if a.Total() >= a.Config.Caps.MaxTotalTokens {
			return fmt.Errorf("token cap reached")
		}
		req, serialized, e := a.Client.Request(a.Messages)
		if e != nil {
			return e
		}
		a.Requests++
		h := sha256.Sum256([]byte(serialized))
		a.Trace.Event("llm.request", map[string]any{"index": a.Requests, "sha256": hex.EncodeToString(h[:])})
		resp, latency, chunks, e := a.Client.Chat(ctx, req, a.OnText)
		if e != nil {
			if ctx.Err() != nil {
				a.Trace.Event("llm.response", map[string]any{"text": nullableString(resp.Message.Content), "thinking": nullableString(resp.Message.Thinking), "tool_calls": resp.Message.ToolCalls, "prompt_eval_count": nil, "eval_count": nil, "prompt_eval_duration_ms": nil, "eval_duration_ms": nil, "load_duration_ms": nil, "total_duration_ms": nil, "done_reason": nil, "latency_ms": latency.Milliseconds(), "streamed_chunks": chunks, "cancelled": true})
				a.Trace.Event("user.interrupt", map[string]any{"turn": a.Turns, "streamed_chunks": chunks})
				return ctx.Err()
			}
			return e
		}
		for i := range resp.Message.ToolCalls {
			resp.Message.ToolCalls[i].ID = fmt.Sprintf("call_%d_%d", a.Requests, i+1)
		}
		a.PromptTokens += resp.PromptEvalCount
		a.EvalTokens += resp.EvalCount
		a.InferenceMS += countedDurationMS(resp.PromptEvalDuration) + countedDurationMS(resp.EvalDuration)
		a.Trace.Event("llm.response", map[string]any{"text": nullableString(resp.Message.Content), "thinking": nullableString(resp.Message.Thinking), "tool_calls": resp.Message.ToolCalls, "prompt_eval_count": nullableCount(resp.PromptEvalCount), "eval_count": nullableCount(resp.EvalCount), "prompt_eval_duration_ms": durationMS(resp.PromptEvalDuration), "eval_duration_ms": durationMS(resp.EvalDuration), "load_duration_ms": durationMS(resp.LoadDuration), "total_duration_ms": durationMS(resp.TotalDuration), "done_reason": nullableString(resp.DoneReason), "latency_ms": latency.Milliseconds(), "streamed_chunks": chunks})
		a.Messages = append(a.Messages, resp.Message)
		if resp.DoneReason == "length" && a.OnReplyCut != nil {
			a.OnReplyCut(a.Config.NumPredict)
		}
		if a.OnReply != nil {
			a.OnReply()
		}
		calls := resp.Message.ToolCalls
		if len(calls) == 0 && malformedCallText(resp.Message.Content) {
			a.Trace.Event("llm.malformed", map[string]any{"text": resp.Message.Content})
			a.Messages = append(a.Messages, api.Message{Role: "user", Content: "Malformed tool call. Use the native tool-calling interface."})
			continue
		}
		if len(calls) == 0 {
			return nil
		}
		for _, call := range calls {
			args := call.Function.Arguments.ToMap()
			a.Trace.Event("tool.call", map[string]any{"name": call.Function.Name, "arguments": args})
			result, e := a.Tools.Call(ctx, call.Function.Name, args)
			if e != nil {
				result = a.Tools.ErrorResult(e)
			}
			a.Trace.Event("tool.result", map[string]any{"name": call.Function.Name, "output": result.Output, "bytes": len(result.Output), "truncated": result.Truncated})
			if result.Edited {
				patch, _ := a.Patch()
				a.Trace.Event("fs.diff", map[string]any{"patch": patch})
			}
			if result.Test != nil {
				a.LastTest = result.Test
				a.Trace.Event("test.run", map[string]any{"summary": result.Test.String(), "passed": result.Test.Passed, "failed": result.Test.Failed, "total": result.Test.Total})
			}
			a.Messages = append(a.Messages, api.Message{Role: "tool", ToolName: call.Function.Name, ToolCallID: call.ID, Content: result.Output})
			if a.OnTool != nil {
				path, _ := args["path"].(string)
				a.OnTool(call.Function.Name, path, result.Summary)
			}
		}
	}
	return fmt.Errorf("model request cap reached")
}
func malformedCallText(s string) bool {
	lower := strings.ToLower(s)
	for _, tag := range []string{"<tool_call>", "<function-call>", "<function_call>"} {
		if strings.Contains(lower, tag) {
			return true
		}
	}
	if callJSON(s) {
		return true
	}
	for rest := s; ; {
		start := strings.Index(rest, "```")
		if start < 0 {
			break
		}
		rest = rest[start+3:]
		end := strings.Index(rest, "```")
		if end < 0 {
			break
		}
		block := strings.TrimSpace(rest[:end])
		if i := strings.Index(block, "\n"); i >= 0 && !strings.HasPrefix(block, "{") {
			block = strings.TrimSpace(block[i+1:])
		}
		if callJSON(block) {
			return true
		}
		rest = rest[end+3:]
	}
	return false
}
func callJSON(s string) bool {
	var obj map[string]json.RawMessage
	if json.Unmarshal([]byte(strings.TrimSpace(s)), &obj) != nil {
		return false
	}
	_, name := obj["name"]
	_, args := obj["arguments"]
	return name && args
}
func (a *Agent) Patch() (string, error) {
	var names []string
	for _, prefix := range a.Challenge.Meta.AllowedPaths {
		root := filepath.Join(a.Workspace, prefix)
		filepath.WalkDir(root, func(p string, d os.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if !d.IsDir() {
				rel, _ := filepath.Rel(a.Workspace, p)
				names = append(names, filepath.ToSlash(rel))
			}
			return nil
		})
	}
	sort.Strings(names)
	var out strings.Builder
	for _, rel := range names {
		orig := filepath.Join(a.Challenge.Dir, "repo", rel)
		current := filepath.Join(a.Workspace, rel)
		b1, e := os.ReadFile(orig)
		if e != nil {
			return "", e
		}
		b2, e := os.ReadFile(current)
		if e != nil {
			return "", e
		}
		if string(b1) == string(b2) {
			continue
		}
		cmd := exec.Command("diff", "-u", "--label", "a/"+rel, "--label", "b/"+rel, orig, current)
		b, e := cmd.Output()
		if e != nil {
			if ex, ok := e.(*exec.ExitError); !ok || ex.ExitCode() != 1 {
				return "", e
			}
		}
		out.Write(b)
	}
	return out.String(), nil
}
func (a *Agent) End(reason string) (string, error) {
	if reason == "done" {
		sum, e := a.Tools.RunTests(context.Background())
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
		} else {
			a.LastTest = &sum
			a.Trace.Event("test.run", map[string]any{"summary": sum.String(), "passed": sum.Passed, "failed": sum.Failed, "total": sum.Total})
		}
	}
	patch, e := a.Patch()
	if e != nil {
		return "", e
	}
	path := filepath.Join(a.RunDir, "final.patch")
	if e = os.WriteFile(path, []byte(patch), 0644); e != nil {
		return "", e
	}
	h := sha256.Sum256([]byte(patch))
	a.Trace.Event("run.end", map[string]any{"reason": reason, "totals": map[string]any{"prompt_tokens": a.PromptTokens, "completion_tokens": a.EvalTokens, "total_tokens": a.Total(), "human_turns": a.Turns, "inference_ms": a.InferenceMS}, "final_patch_sha256": hex.EncodeToString(h[:])})
	return path, a.Trace.Close()
}
func DecodeArgs(raw []byte) (map[string]any, error) {
	var m map[string]any
	e := json.Unmarshal(raw, &m)
	return m, e
}
