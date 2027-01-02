package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/ollama/ollama/api"
	"math"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/inference"
	"modelpuddle.com/puddle/internal/ollama"
	"modelpuddle.com/puddle/internal/tools"
	"modelpuddle.com/puddle/internal/trace"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// CLIVersion names this puddle build in run.start; main sets it.
var CLIVersion = "dev"

type Agent struct {
	Challenge challenge.Challenge
	Config    harness.Config
	Client    *ollama.Client
	Tools     tools.Runner
	Trace     *trace.Writer
	RunDir    string
	Workspace string
	Messages  []api.Message
	Start     time.Time
	// PromptTokens and EvalTokens are the run's counted prompt and generated tokens: with
	// the bench rule token_count "new", each prompt token once (harness.NewPromptTokens),
	// else every reply's whole prompt_eval_count. PromptTokensReported always adds up
	// prompt_eval_count, the prompt tokens the engine reported.
	Turns, Requests, PromptTokens, EvalTokens int
	PromptTokensReported                      int
	// lastPrompt and lastEval are the last counted reply's counts; counted is whether there
	// was one.
	lastPrompt, lastEval int
	counted              bool
	InferenceMS          int64
	ThinkingTokens       int // estimated thinking tokens over the run (see thinkingEstimate)
	LastTest             *tools.TestSummary
	// EditedSinceTest is whether an edit was applied after LastTest's run (or, with no
	// LastTest, at all), so LastTest no longer says how the workspace does.
	EditedSinceTest bool
	// ThinkingCall is whether the reply that ended the last turn had no tool call but wrote
	// one inside its thinking (see thinkingCall), where the harness does not run it.
	ThinkingCall bool
	// ContextUsed is the last request's prompt plus reply, the conversation's size in the
	// window; ContextPeak is the largest so far.
	ContextUsed, ContextPeak int
	OnText                   func(string)
	OnTool                   func(string, string, string)
	OnReply                  func()
	// OnReplyCut reports a reply stopped by the reply cap (num_predict); OnContextFull a
	// reply stopped because the conversation filled the context window.
	OnReplyCut    func(int)
	OnContextFull func(int)
	edits         map[string]int // applied edit_file calls (loop guard), by request index
	// failStreak is the current run of identical failed tool calls (the bench rule
	// repeat_failure): the call and its error, how many times in a row, in every turn.
	failStreak repeatStreak
	// HarnessTurns counts the turns the harness opened itself in a benchmark run; they are
	// not human turns.
	HarnessTurns int
	// RequestTimeout ends a model request that runs longer; 0 means no limit.
	RequestTimeout time.Duration
	// Bench is set on autonomous benchmark runs.
	Bench *Bench
	// Paused is time the run spent waiting outside the model and its tools (a bench run
	// waiting for the server to grade attempt 1); run.end's wall_ms leaves it out.
	Paused time.Duration
	// Compactions counts the run's context compactions (bench harness 0.3.2-dev on, see
	// compact.go), attempt 1 and its repair round together.
	Compactions int
	// compacted is whether a compaction was made since the last reply was added; a reply that
	// fills the window then ends the run.
	compacted bool
	// ctxPrompt and ctxEval are the last counted reply's prompt and reply (ctxEval 0 when the
	// reply was dropped), ctxBytes the bytes its request was built from, replyAt where the
	// messages added after it start, and sentBytes the bytes of the request in flight.
	ctxPrompt, ctxEval, ctxBytes, replyAt, sentBytes int
	// genTokens and genTime are the generated tokens and the generation time of the replies
	// that had both: the run's own speed, for cutCause.
	genTokens int
	genTime   time.Duration
	// cutsInRow counts the replies cut off since the last tool call that worked, and
	// ToolCallCuts those of the whole run that were cut off inside a tool call.
	cutsInRow, ToolCallCuts int
	// refreshLog is what the file refresh after a summary-first compaction (harness 0.3.4-dev
	// on, refresh.go) draws from.
	refreshLog refreshLog
}

// Bench describes an autonomous benchmark run: the harness sends every message, so every
// model gets the same conversation.
type Bench struct {
	Preset harness.Preset
	Seed   int
	// EngineManaged is whether puddle started the engine itself (provider.Session.Managed),
	// recorded in run.start under the harness's run_records.
	EngineManaged bool
}

// TimeoutError ends a run that ran past a time limit: "request" (one model request, only on
// a harness with a request limit: bench harness 0.3.2-dev and older) or "run" (the run's wall
// clock).
type TimeoutError struct{ Limit string }

func (e *TimeoutError) Error() string { return e.Limit + " timeout reached" }

// ErrContextFull ends a run whose harness enforces the context window (harness 0.2.1-dev on)
// once the conversation fills num_ctx: a reply's prompt plus reply reaches num_ctx, or the
// engine refuses a prompt that no longer fits. That reply is recorded, but its tool calls are
// not run, so the run's patch is whatever was applied before it. Under the bench rule
// compaction (harness 0.3.2-dev on) the run first compacts and goes on (compact.go), and
// ErrContextFull ends it only when the window fills right after a compaction or the run has
// no compactions left.
var ErrContextFull = errors.New("context window full")

// ContextFullNotice is how the REPL and TUI tell the player that a full window ended the run.
func ContextFullNotice(numCtx int) string {
	return fmt.Sprintf("[context window full: the conversation filled the %s window, so the run ends as cap hit and the reply's tool calls are not run]", harness.Tokens(numCtx))
}

func New(c challenge.Challenge, cfg harness.Config, client *ollama.Client, home string) (*Agent, error) {
	return NewContext(context.Background(), c, cfg, client, home)
}

func NewContext(ctx context.Context, c challenge.Challenge, cfg harness.Config, client *ollama.Client, home string) (*Agent, error) {
	return newAgent(ctx, c, cfg, client, home, nil)
}

// NewBench starts a benchmark run: the model's own default sampler plus the run's seed,
// the bench rules' request timeout, and the preset and seed recorded in run.start.
func NewBench(ctx context.Context, c challenge.Challenge, cfg harness.Config, client *ollama.Client, home string, bench Bench) (*Agent, error) {
	if cfg.Bench == nil {
		return nil, fmt.Errorf("harness %s has no bench rules", cfg.Version)
	}
	return newAgent(ctx, c, cfg, client, home, &bench)
}

func newAgent(ctx context.Context, c challenge.Challenge, cfg harness.Config, client *ollama.Client, home string, bench *Bench) (*Agent, error) {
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
	if e = client.ResolveThink(); e != nil {
		tw.Close()
		return nil, e
	}
	if e = client.ResolveEffort(ctx); e != nil {
		tw.Close()
		return nil, e
	}
	if bench != nil {
		client.Sampler = ollama.ModelDefaults(client.Parameters, bench.Seed)
		a.Bench = bench
		a.RequestTimeout = time.Duration(cfg.Bench.RequestTimeoutSeconds) * time.Second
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
	start := map[string]any{"run_id": filepath.Base(run), "challenge_id": c.Meta.ID, "harness_version": cfg.Version, "model_identity": identity, "sampler": client.EffectiveSampler(), "num_ctx": cfg.NumCtx, "num_predict": cfg.NumPredict, "think": client.Think, "think_setting": string(client.Setting), "think_effort": client.Effort, "reply_cap": client.ReplyCap(), "caps": cfg.Caps, "loop_guard": cfg.LoopGuard, "cache_reset": true, "system_prompt": makePrompt, "system_prompt_sha256": hex.EncodeToString(promptHash[:]), "os": runtime.GOOS, "arch": runtime.GOARCH, "node_version": nodeVersion, "hardware": hardware(), "engine_version": client.EngineVersion(ctx), "cli_version": CLIVersion}
	if cfg.WorkspaceAlias != "" {
		start["workspace_alias"] = cfg.WorkspaceAlias
	}
	if client.Effort != "" {
		// The level as sent stands for the player's choice, and the model's own default
		// lets the server tell a run at the default level from one at another level.
		start["think_setting"] = client.Effort
		if client.EffortDefault != "" {
			start["think_default"] = client.EffortDefault
		}
	}
	if bench != nil {
		start["bench"] = true
		start["preset"] = bench.Preset
		start["seed"] = bench.Seed
		start["sampler_source"] = cfg.Bench.SamplerSource
		rules := map[string]any{"nudge": cfg.Bench.Nudge, "max_nudges": cfg.Bench.MaxNudges, "run_timeout_seconds": cfg.Bench.RunTimeoutSeconds, "request_timeout_seconds": cfg.Bench.RequestTimeoutSeconds}
		if cfg.Bench.TokenCount != "" {
			rules["token_count"] = cfg.Bench.TokenCount
		}
		if cfg.Bench.ReplyCutThinkingChars > 0 {
			rules["reply_cut_thinking_chars"] = cfg.Bench.ReplyCutThinkingChars
		}
		if cfg.Bench.NudgeUntested != "" {
			rules["nudge_untested"] = cfg.Bench.NudgeUntested
		}
		if cfg.Bench.NudgeEdited != "" {
			rules["nudge_edited"] = cfg.Bench.NudgeEdited
		}
		if cfg.Bench.NudgeThinkingCall != "" {
			rules["nudge_thinking_call"] = cfg.Bench.NudgeThinkingCall
		}
		if cfg.Bench.Repair != nil {
			rules["repair"] = cfg.Bench.Repair
		}
		if cfg.Bench.RepeatFailure != nil {
			rules["repeat_failure"] = cfg.Bench.RepeatFailure
		}
		if cfg.Bench.Compaction != nil {
			rules["compaction"] = cfg.Bench.Compaction
		}
		start["bench_rules"] = rules
		if cfg.RunRecords {
			// runner is only known once the model is loaded: the bench writes it into this
			// run.start after attempt 1 (trace.UpdateStart), and "" stays when the engine
			// never said.
			start["engine_managed"] = bench.EngineManaged
			start["runner"] = ""
		}
		start["challenge_harness_version"] = c.Meta.HarnessVersion
	}
	e = tw.Event("run.start", start)
	return a, e
}
func (a *Agent) Total() int { return a.PromptTokens + a.EvalTokens }

// countNew is whether the run counts each prompt token once (bench rule token_count "new").
func (a *Agent) countNew() bool {
	return a.Config.Bench != nil && a.Config.Bench.TokenCount == harness.TokenCountNew
}

// countReply adds a reply's token counts to the run's totals. Under token_count "new" only a
// reply with both counts (the trace records 0 as null) is counted, as the server recounts.
func (a *Agent) countReply(prompt, eval int) {
	a.PromptTokensReported += prompt
	if !a.countNew() {
		a.PromptTokens += prompt
		a.EvalTokens += eval
		return
	}
	if prompt <= 0 || eval <= 0 {
		return
	}
	a.PromptTokens += harness.NewPromptTokens(!a.counted, prompt, a.lastPrompt, a.lastEval)
	a.EvalTokens += eval
	a.lastPrompt, a.lastEval, a.counted = prompt, eval, true
}

// thinkingEstimate splits a reply's generated tokens between its thinking and its answer in
// proportion to their text lengths: Ollama reports one token count for both, and the
// streamed chunks are not one token each, so an exact split is not available. The answer is
// the text and the tool calls (each one's name and JSON arguments), which are generated
// tokens too.
func thinkingEstimate(resp api.ChatResponse) int {
	think, answer := len(resp.Message.Thinking), len(resp.Message.Content)
	if think == 0 || resp.EvalCount == 0 {
		return 0
	}
	for _, call := range resp.Message.ToolCalls {
		args, _ := json.Marshal(call.Function.Arguments)
		answer += len(call.Function.Name) + len(args)
	}
	return int(math.Round(float64(resp.EvalCount) * float64(think) / float64(think+answer)))
}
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
	return fmt.Sprintf("prompt %d / completion %d / total %d tokens | inference %s | %d %s | %s | context %s | %s", a.PromptTokens, a.EvalTokens, a.Total(), inference.Format(a.InferenceMS), a.Turns, turnWord, time.Since(a.Start).Round(time.Second), a.ContextLabel(), test)
}

// ThinkLabel is the run's thinking for status lines: "on", "off", "on (auto)" when the
// player left the choice to the model's capabilities, or "on (effort xhigh)" for a run at a
// reasoning effort level.
func (a *Agent) ThinkLabel() string {
	if a.Client == nil {
		return "off"
	}
	label := "off"
	if a.Client.Think {
		label = "on"
	}
	if a.Client.Effort != "" {
		return label + " (effort " + a.Client.Effort + ")"
	}
	if a.Client.Setting == "" || a.Client.Setting == harness.ThinkAuto {
		return label + " (auto)"
	}
	return label
}

// ContextLabel is the window usage for status lines, e.g. "15.4K / 64K".
func (a *Agent) ContextLabel() string {
	return harness.Tokens(a.ContextUsed) + " / " + harness.Tokens(a.Config.NumCtx)
}

// noteContext records the window usage of one reply and reports why a reply stopped at its
// length limit: prompt plus reply reaching num_ctx means the window is full, anything else
// is the reply cap.
func (a *Agent) noteContext(resp api.ChatResponse) {
	a.ContextUsed = resp.PromptEvalCount + resp.EvalCount
	if a.ContextUsed > a.ContextPeak {
		a.ContextPeak = a.ContextUsed
	}
	if resp.DoneReason != "length" {
		return
	}
	if a.Config.NumCtx > 0 && a.ContextUsed >= a.Config.NumCtx {
		if a.OnContextFull != nil {
			a.OnContextFull(a.Config.NumCtx)
		}
	} else if a.OnReplyCut != nil {
		a.OnReplyCut(a.replyCap())
	}
}

// replyCap is the run's cap on one reply's generated tokens (num_predict, raised when the
// model thinks).
func (a *Agent) replyCap() int {
	if a.Client != nil {
		return a.Client.ReplyCap()
	}
	return a.Config.NumPredict
}

// ReplyCutText is what a harness with ReplyCutNotice tells the model when a reply reached
// the reply cap before any tool call.
func ReplyCutText(replyCap int) string {
	return fmt.Sprintf("Your reply reached the %d-token limit before any tool call. Call a tool now.", replyCap)
}

// ReplyCutThinkingText is the reply-cut notice under the bench rule reply_cut_thinking_chars,
// for a reply that had no text: it quotes the last chars characters of the reply's thinking
// ("..." first when that is not all of it), so the model can go on from where it was cut. The
// chat template drops that thinking once this user message follows it, so without the quote
// the model starts its thinking over. With no thinking it is ReplyCutText.
func ReplyCutThinkingText(replyCap int, thinking string, chars int) string {
	tail := []rune(strings.TrimSpace(thinking))
	if len(tail) == 0 || chars <= 0 {
		return ReplyCutText(replyCap)
	}
	quote := string(tail)
	if len(tail) > chars {
		quote = "..." + strings.TrimLeft(string(tail[len(tail)-chars:]), " \t\n")
	}
	return fmt.Sprintf("Your reply reached the %d-token limit before any tool call, so it was cut off. Your thinking ended with:\n\n%s\n\nGo on from there, keep it short, and call a tool now.", replyCap, quote)
}

// Why a reply was cut off inside a tool call (cutCause).
const (
	cutUnknown = ""               // nothing shows that the reply ran into a limit
	cutLimit   = "limit"          // it ran into the reply cap or the full window, too close to say which
	cutReply   = "reply_cap"      // it ran into the reply cap
	cutWindow  = "context_window" // it filled the context window
)

// cutCause is why a reply the engine sent no counts for ended inside a tool call, from what
// the run has measured: at its own speed so far, the time the request took is enough for the
// tokens up to the nearer limit (the reply cap, or the room left in the window), or it is
// not. The size of the conversation is an estimate, so the two limits are told apart only
// when they are more than a sixteenth of the window apart. It is asked before the reply or
// anything after it is added to the conversation. replyCap is the cap the request was sent with.
func (a *Agent) cutCause(latency time.Duration, replyCap int) string {
	limit := replyCap
	if limit <= 0 || a.genTokens <= 0 || a.genTime <= 0 {
		return cutUnknown
	}
	cause := cutReply
	if a.Config.NumCtx > 0 {
		room, margin := max(a.Config.NumCtx-a.contextNow(), 0), a.Config.NumCtx/16
		if room < limit+margin {
			cause = cutLimit
			if room < limit-margin {
				cause = cutWindow
			}
			limit = min(limit, room)
		}
	}
	// The time includes reading the prompt, so it is at most this many tokens; a fifth is
	// left for a slower reply.
	if float64(a.genTokens)*float64(latency)/float64(a.genTime) < 0.8*float64(limit) {
		return cutUnknown
	}
	return cause
}

// maxCutText is how much of the text, and of the thinking, of a reply cut off inside a tool
// call its trace events keep. A whole reply of 32768 tokens is about 130 KB, so only a runaway
// one is shortened; the server refuses a trace over 5 MiB.
const maxCutText = 256 << 10

// keepEnds is s, or its first and last halves of limit bytes with a mark between them that
// says how much was left out.
func keepEnds(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	head, tail := limit/2, len(s)-limit/2
	for head > 0 && !utf8.RuneStart(s[head]) {
		head--
	}
	for tail < len(s) && !utf8.RuneStart(s[tail]) {
		tail++
	}
	return fmt.Sprintf("%s\n[%d bytes left out]\n%s", s[:head], tail-head, s[tail:])
}

// CutCallText is what the model is told when its reply was cut off inside a tool call (to
// tool, "" when the engine did not name it) for the inARow-th time in a row. The limit is
// named only when cause says the reply ran into it. ranEarlier says that calls before the cut
// one in the same reply were run. The way to split the call is the one the tools have:
// edit_file only changes text that is already in an existing file.
func CutCallText(tool, cause string, replyCap int, ranEarlier bool, inARow int) string {
	call := "the tool call"
	if tool != "" {
		call = "the " + tool + " call"
	}
	var b strings.Builder
	if inARow > 1 {
		fmt.Fprintf(&b, "This is cut number %d in a row. You must change your approach. ", inARow)
	}
	switch cause {
	case cutReply:
		fmt.Fprintf(&b, "Your last reply hit the output limit (%d tokens) before %s was complete. ", replyCap, call)
	case cutWindow:
		fmt.Fprintf(&b, "Your last reply ran out of context room before %s was complete. ", call)
	default:
		fmt.Fprintf(&b, "Your last reply was cut off before %s was complete. ", call)
	}
	if ranEarlier {
		b.WriteString("The call was NOT run; the calls before it in the same reply were run. ")
	} else {
		b.WriteString("The call was NOT run and nothing was written. ")
	}
	b.WriteString("Do not send the same large content again. ")
	if cause == cutWindow {
		b.WriteString("Keep your next reply short: one edit_file call of at most about 100 lines.")
	} else {
		b.WriteString("Split it: first use edit_file to put in a short skeleton with a different placeholder comment for each section, then use edit_file to replace one placeholder per reply, at most about 100 lines each.")
	}
	return b.String()
}

func (a *Agent) Turn(ctx context.Context, input string) error {
	if a.Turns+a.HarnessTurns >= a.Config.Caps.MaxTurns {
		return fmt.Errorf("turn cap reached")
	}
	a.Turns++
	a.Messages = append(a.Messages, api.Message{Role: "user", Content: input})
	a.Trace.Event("user.msg", map[string]any{"text": input, "turn": a.Turns})
	return a.work(ctx)
}

// HarnessTurn opens a turn with a message the harness sends itself (kind "preset" or
// "nudge"); it is recorded as harness.msg and never counts as a human turn.
// Wall is the run's wall clock so far, without Paused.
func (a *Agent) Wall() time.Duration { return time.Since(a.Start) - a.Paused }

// BeginRepair reopens the finished trace of a bench run for its repair round (harness
// 0.3.0-dev on) and records repair.start with fields; the round then goes on with
// HarnessTurn("repair", report) in the same conversation, and ends with EndWith.
func (a *Agent) BeginRepair(fields map[string]any) error {
	if a.Bench == nil || a.Config.Bench == nil || a.Config.Bench.Repair == nil {
		return errors.New("this run has no repair round")
	}
	tw, e := trace.Append(filepath.Join(a.RunDir, "trace.jsonl"))
	if e != nil {
		return e
	}
	a.Trace = tw
	if e = tw.Event("repair.start", fields); e != nil {
		tw.Close()
	}
	return e
}

func (a *Agent) HarnessTurn(ctx context.Context, kind, input string) error {
	if a.Turns+a.HarnessTurns >= a.Config.Caps.MaxTurns {
		return fmt.Errorf("turn cap reached")
	}
	a.HarnessTurns++
	a.Messages = append(a.Messages, api.Message{Role: "user", Content: input})
	a.Trace.Event("harness.msg", map[string]any{"kind": kind, "text": input, "turn": a.Turns + a.HarnessTurns})
	return a.work(ctx)
}

// repeatAborted is the llm.response of a benchmark reply the engine stopped because the model
// repeated one token (ollama.RepeatAbort), which ends the run. The engine measured nothing, so
// the reply has no counts, and the time the request took counts as inference time.
func (a *Agent) repeatAborted(resp api.ChatResponse, latency time.Duration, chunks int, e error) map[string]any {
	a.InferenceMS += latency.Milliseconds()
	return map[string]any{"text": nullableString(resp.Message.Content), "thinking": nullableString(resp.Message.Thinking), "tool_calls": resp.Message.ToolCalls, "prompt_eval_count": nil, "eval_count": nil, "prompt_eval_duration_ms": nil, "eval_duration_ms": nil, "load_duration_ms": nil, "total_duration_ms": nil, "done_reason": nil, "latency_ms": latency.Milliseconds(), "inference_wall_ms": latency.Milliseconds(), "streamed_chunks": chunks, "repeat_abort": true, "engine_error": e.Error()}
}

// work runs model requests and their tool calls until the model ends its turn.
func (a *Agent) work(ctx context.Context) error {
	a.ThinkingCall = false
	for n := 0; n < a.Config.Caps.MaxModelRequestsPerTurn; n++ {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return &TimeoutError{Limit: "run"}
		}
		if a.Total() >= a.Config.Caps.MaxTotalTokens {
			return fmt.Errorf("token cap reached")
		}
		if e := a.maybeCompact(ctx); e != nil {
			return e
		}
		a.noteSent()
		req, serialized, e := a.Client.Request(a.Messages)
		if e != nil {
			return e
		}
		a.Requests++
		h := sha256.Sum256([]byte(serialized))
		a.Trace.Event("llm.request", map[string]any{"index": a.Requests, "sha256": hex.EncodeToString(h[:])})
		reqCtx, cancelReq := ctx, context.CancelFunc(func() {})
		if a.RequestTimeout > 0 {
			reqCtx, cancelReq = context.WithTimeout(ctx, a.RequestTimeout)
		}
		sentCap := a.replyCap() // a reply that shows thinking can raise the cap of the next one
		resp, latency, chunks, e := a.Client.Chat(reqCtx, req, a.OnText)
		var parseErr error
		var cutNotice, cutCause string // set for a reply cut off inside a tool call
		timedOut := errors.Is(reqCtx.Err(), context.DeadlineExceeded)
		cancelReq()
		if a.Bench != nil && !a.Client.Think && resp.Message.Thinking != "" {
			a.Client.ThinkingSeen = true
		}
		if e != nil {
			if timedOut {
				limit := "request"
				if errors.Is(ctx.Err(), context.DeadlineExceeded) {
					limit = "run"
				}
				a.Trace.Event("llm.response", map[string]any{"text": nullableString(resp.Message.Content), "thinking": nullableString(resp.Message.Thinking), "tool_calls": resp.Message.ToolCalls, "prompt_eval_count": nil, "eval_count": nil, "prompt_eval_duration_ms": nil, "eval_duration_ms": nil, "load_duration_ms": nil, "total_duration_ms": nil, "done_reason": nil, "latency_ms": latency.Milliseconds(), "streamed_chunks": chunks, "cancelled": true, "timed_out": limit})
				return &TimeoutError{Limit: limit}
			}
			if ctx.Err() != nil {
				a.Trace.Event("llm.response", map[string]any{"text": nullableString(resp.Message.Content), "thinking": nullableString(resp.Message.Thinking), "tool_calls": resp.Message.ToolCalls, "prompt_eval_count": nil, "eval_count": nil, "prompt_eval_duration_ms": nil, "eval_duration_ms": nil, "load_duration_ms": nil, "total_duration_ms": nil, "done_reason": nil, "latency_ms": latency.Milliseconds(), "streamed_chunks": chunks, "cancelled": true})
				if a.Bench == nil {
					// A benchmark run has no user; the server accepts user.interrupt there
					// only on a timeout, so an abandoned sweep records just the cut reply.
					a.Trace.Event("user.interrupt", map[string]any{"turn": a.Turns, "streamed_chunks": chunks})
				}
				return ctx.Err()
			}
			if a.Config.EnforceContextWindow && ollama.PromptTooLong(e) {
				// The prompt alone no longer fits the window: the engine sent no reply.
				a.Trace.Event("llm.response", map[string]any{"text": nil, "thinking": nil, "tool_calls": nil, "prompt_eval_count": nil, "eval_count": nil, "prompt_eval_duration_ms": nil, "eval_duration_ms": nil, "load_duration_ms": nil, "total_duration_ms": nil, "done_reason": nil, "latency_ms": latency.Milliseconds(), "streamed_chunks": chunks, "context_full": true, "engine_error": e.Error()})
				if !a.canCompactFull() {
					return ErrContextFull
				}
				size := max(a.contextNow(), a.Config.NumCtx)
				if e := a.compact(ctx, "context_full", size, size, nil); e != nil {
					return e
				}
				continue
			}
			if a.Bench != nil && ollama.RepeatAbort(e) {
				a.Trace.Event("llm.response", a.repeatAborted(resp, latency, chunks, e))
				return e
			}
			if !ollama.ToolCallParseError(e) {
				return e
			}
			// The engine could not parse the model's tool call, or the call named a tool the
			// request does not have or left out a required argument: the model's mistake,
			// not the harness's (ollama.ToolCallParseError lists each form). The reply has no
			// counts (the stream ended without done); any calls parsed before the bad one
			// still run, and the model is told and goes on.
			parseErr = e
			// A call the end of the reply cut off gets its own message. When the engine's words
			// do not settle it, the time the reply took must show that it ran into a limit.
			if tool, cut := ollama.ToolCallCut(e); cut != ollama.CallUnreadable {
				cutCause = a.cutCause(latency, sentCap)
				if cut == ollama.CallCut || cutCause != cutUnknown {
					a.cutsInRow++
					a.ToolCallCuts++
					cutNotice = CutCallText(tool, cutCause, sentCap, len(resp.Message.ToolCalls) > 0, a.cutsInRow)
				}
			}
		}
		for i := range resp.Message.ToolCalls {
			resp.Message.ToolCalls[i].ID = fmt.Sprintf("call_%d_%d", a.Requests, i+1)
		}
		a.countReply(resp.PromptEvalCount, resp.EvalCount)
		a.InferenceMS += countedDurationMS(resp.PromptEvalDuration) + countedDurationMS(resp.EvalDuration)
		if resp.EvalCount > 0 && resp.EvalDuration > 0 {
			a.genTokens += resp.EvalCount
			a.genTime += resp.EvalDuration
		}
		thinking := thinkingEstimate(resp)
		a.ThinkingTokens += thinking
		reply := map[string]any{"text": nullableString(resp.Message.Content), "thinking": nullableString(resp.Message.Thinking), "tool_calls": resp.Message.ToolCalls, "prompt_eval_count": nullableCount(resp.PromptEvalCount), "eval_count": nullableCount(resp.EvalCount), "thinking_tokens_est": nullableCount(thinking), "prompt_eval_duration_ms": durationMS(resp.PromptEvalDuration), "eval_duration_ms": durationMS(resp.EvalDuration), "load_duration_ms": durationMS(resp.LoadDuration), "total_duration_ms": durationMS(resp.TotalDuration), "done_reason": nullableString(resp.DoneReason), "latency_ms": latency.Milliseconds(), "streamed_chunks": chunks}
		if parseErr != nil {
			reply["tool_call_error"] = parseErr.Error()
			// The engine measured nothing, but the model did work for this long: the time the
			// request took counts as inference time, so a run is not faster for it.
			a.InferenceMS += latency.Milliseconds()
			reply["inference_wall_ms"] = latency.Milliseconds()
			if cutNotice != "" {
				// The engine never sends the text of the call it could not finish, only what came
				// before it.
				reply["reply_cut"] = true
				reply["text"], reply["thinking"] = nullableString(keepEnds(resp.Message.Content, maxCutText)), nullableString(keepEnds(resp.Message.Thinking, maxCutText))
			}
		}
		// In a harness that enforces the window, a reply that fills it ends the run before
		// its tool calls run.
		full := parseErr == nil && a.Config.EnforceContextWindow && a.Config.NumCtx > 0 && resp.PromptEvalCount+resp.EvalCount >= a.Config.NumCtx
		if full {
			reply["context_full"] = true
		}
		a.Trace.Event("llm.response", reply)
		if full && a.canCompactFull() {
			// Drop the reply that filled the window, make room and go on: its tool calls are
			// not run, and the model is told.
			a.noteCounted(resp.PromptEvalCount, resp.EvalCount, false)
			a.noteContext(resp)
			notice := a.Config.Bench.Compaction.NoticeText(a.Config.NumCtx)
			if e := a.compact(ctx, "context_full", resp.PromptEvalCount+resp.EvalCount, resp.PromptEvalCount, map[string]any{"notice": notice}); e != nil {
				return e
			}
			a.Messages = append(a.Messages, api.Message{Role: "user", Content: notice})
			if a.OnReply != nil {
				a.OnReply()
			}
			continue
		}
		if cutNotice == "" {
			a.Messages = append(a.Messages, resp.Message)
		} else if len(resp.Message.ToolCalls) > 0 {
			// What a cut reply wrote stays out of the conversation, where it could fill half
			// the window; the calls that will run stay, for their results.
			a.Messages = append(a.Messages, api.Message{Role: "assistant", ToolCalls: resp.Message.ToolCalls})
		}
		a.noteCounted(resp.PromptEvalCount, resp.EvalCount, true)
		if !full {
			a.compacted = false
		}
		if parseErr == nil {
			a.noteContext(resp)
		}
		if a.OnReply != nil {
			a.OnReply()
		}
		if full {
			return ErrContextFull
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return &TimeoutError{Limit: "run"}
		}
		calls := resp.Message.ToolCalls
		if parseErr != nil {
			malformed := map[string]any{"text": resp.Message.Content, "tool_call_error": parseErr.Error()}
			if cutNotice != "" {
				malformed["text"] = keepEnds(resp.Message.Content, maxCutText)
				malformed["reply_cut"], malformed["notice"], malformed["reply_cap"], malformed["cuts_in_row"] = true, cutNotice, sentCap, a.cutsInRow
				malformed["cut_cause"] = nullableString(cutCause)
			}
			a.Trace.Event("llm.malformed", malformed)
		} else if len(calls) == 0 && malformedCallText(resp.Message.Content) {
			a.Trace.Event("llm.malformed", map[string]any{"text": resp.Message.Content})
			a.Messages = append(a.Messages, api.Message{Role: "user", Content: "Malformed tool call. Use the native tool-calling interface."})
			continue
		} else if len(calls) == 0 && a.Config.ReplyCutNotice && resp.DoneReason == "length" && !(a.Config.NumCtx > 0 && resp.PromptEvalCount+resp.EvalCount >= a.Config.NumCtx) {
			// The reply cap stopped the model mid-reply (often mid-thought): it did not choose
			// to end its turn, so tell it and let the turn go on, within the request cap.
			notice := ReplyCutText(a.replyCap())
			if a.Config.Bench != nil && a.Config.Bench.ReplyCutThinkingChars > 0 && strings.TrimSpace(resp.Message.Content) == "" {
				notice = ReplyCutThinkingText(a.replyCap(), resp.Message.Thinking, a.Config.Bench.ReplyCutThinkingChars)
			}
			a.cutsInRow++
			a.Trace.Event("llm.reply_cut", map[string]any{"text": notice, "reply_cap": a.replyCap()})
			a.Messages = append(a.Messages, api.Message{Role: "user", Content: notice})
			continue
		} else if len(calls) == 0 {
			a.ThinkingCall = thinkingCall(resp.Message.Thinking, a.Config.Tools)
			return nil
		}
		for _, call := range calls {
			args := call.Function.Arguments.ToMap()
			a.Trace.Event("tool.call", map[string]any{"name": call.Function.Name, "arguments": args})
			result, e := a.guardedCall(ctx, call.Function.Name, args)
			fields := map[string]any{}
			if e == nil && cutNotice == "" {
				a.cutsInRow = 0
			}
			if e != nil {
				result = a.Tools.ErrorResult(e)
				if a.Config.RunRecords {
					fields["error_kind"] = tools.ErrorKind(e)
				}
			}
			if notice := a.repeatFailure(call.Function.Name, args, result.Output, e); notice != "" {
				// After the error's own cap, so the notice is never cut.
				result.Output += "\n" + notice
				fields["repeat_notice"] = true
			}
			fields["name"], fields["output"], fields["bytes"], fields["truncated"] = call.Function.Name, result.Output, len(result.Output), result.Truncated
			a.Trace.Event("tool.result", fields)
			if result.Edited {
				a.EditedSinceTest = true
				patch, _ := a.Patch()
				a.Trace.Event("fs.diff", map[string]any{"patch": patch})
			}
			if result.Test != nil {
				a.LastTest, a.EditedSinceTest = result.Test, false
				a.Trace.Event("test.run", map[string]any{"summary": result.Test.String(), "passed": result.Test.Passed, "failed": result.Test.Failed, "total": result.Test.Total})
			}
			a.Messages = append(a.Messages, api.Message{Role: "tool", ToolName: call.Function.Name, ToolCallID: call.ID, Content: result.Output})
			a.noteTool(call.Function.Name, call.ID, args, result, result.Output, e)
			if a.OnTool != nil {
				path, _ := args["path"].(string)
				a.OnTool(call.Function.Name, path, result.Summary)
			}
		}
		if cutNotice != "" {
			a.Messages = append(a.Messages, api.Message{Role: "user", Content: cutNotice})
		} else if parseErr != nil {
			a.Messages = append(a.Messages, api.Message{Role: "user", Content: "Malformed tool call: the engine could not parse it (" + parseErr.Error() + "). Call the tool again with well-formed arguments."})
		}
	}
	return fmt.Errorf("model request cap reached")
}

// guardedCall runs a tool call. With the harness's loop guard on, an edit_file call that
// repeats an earlier applied edit of this run exactly (same path, old_text and new_text) is
// refused with an explanation: re-applying an edit that another edit undid is how small
// models loop until a cap ends the run.
func (a *Agent) guardedCall(ctx context.Context, name string, args map[string]any) (tools.Result, error) {
	if !a.Config.LoopGuard || name != "edit_file" {
		return a.Tools.Call(ctx, name, args)
	}
	path, _ := args["path"].(string)
	old, _ := args["old_text"].(string)
	replacement, _ := args["new_text"].(string)
	key := path + "\x00" + old + "\x00" + replacement
	if a.edits == nil {
		a.edits = map[string]int{}
	}
	if first, seen := a.edits[key]; seen {
		a.Trace.Event("edit.repeated", map[string]any{"first_request": first, "request": a.Requests})
		return tools.Result{}, tools.Kinded(tools.KindRepeatedEdit, fmt.Errorf("this exact edit was already made earlier in this run (request %d) and the file has changed since. Read the file again and make a different edit", first))
	}
	res, e := a.Tools.Call(ctx, name, args)
	if e == nil && res.Edited {
		a.edits[key] = a.Requests
	}
	return res, e
}

// repeatStreak is a run of identical failed tool calls: key is the call (tool name and
// arguments) with its error output, n how many times in a row it failed so.
type repeatStreak struct {
	key string
	n   int
}

// repeatCounts reports whether a failure of this kind may count toward a repeated-failure
// streak: those an identical call gets again while nothing else changes. A test runner timeout, a broken test
// setup or a test run without a report depend on the machine or on the workspace's code,
// not on the call, so they end a streak as a success does.
func repeatCounts(kind string) bool {
	return kind != tools.KindTimeout && kind != tools.KindEnv && kind != tools.KindTestError
}

// RepeatStreakKey is the key two tool calls share when they are the same call with the same
// error: the tool's name, its arguments and the error output the model saw before any
// notice, each as canonical JSON. The server derives the same key from the trace.
func RepeatStreakKey(name string, args map[string]any, output string) string {
	return name + "\x00" + canonicalJSON(args) + "\x00" + canonicalJSON(output)
}

// canonicalJSON is v as the server reads it back from the trace and writes it again: JSON
// with every object's keys sorted, numbers as float64 and invalid UTF-8 replaced, so two
// calls are the same call on both sides exactly when their trace records match.
func canonicalJSON(v any) string {
	b, _ := json.Marshal(v)
	var back any
	if json.Unmarshal(b, &back) == nil {
		b, _ = json.Marshal(back)
	}
	return string(b)
}

// repeatFailure tracks the bench rule repeat_failure (harness 0.3.1-dev on) over every tool
// call of the run and returns the notice for the call that makes the same failure the
// Count-th time in a row, else "". Each streak gets the notice once; a success, a different
// call or a different error starts over. It never ends the run.
func (a *Agent) repeatFailure(name string, args map[string]any, output string, err error) string {
	if a.Config.Bench == nil || a.Config.Bench.RepeatFailure == nil {
		return ""
	}
	rule := a.Config.Bench.RepeatFailure
	if err == nil || !repeatCounts(tools.ErrorKind(err)) {
		a.failStreak = repeatStreak{}
		return ""
	}
	key := RepeatStreakKey(name, args, output)
	if key != a.failStreak.key {
		a.failStreak = repeatStreak{key: key}
	}
	a.failStreak.n++
	if a.failStreak.n != rule.Count {
		return ""
	}
	return rule.Text(tools.MissingArgName(err))
}

// callStart matches the start of a JSON call written as text, anywhere in a reply and
// even when the rest of it is cut off or broken.
var callStart = regexp.MustCompile(`\{\s*"name"\s*:\s*"[^"]+"\s*,\s*"(arguments|parameters)"\s*:`)

// malformedCallText reports whether a reply with no native tool calls still holds a tool
// call written as text, in any of the formats models use, so every format gets the same
// notice instead of the run ending as if the model had stopped.
func malformedCallText(s string) bool {
	lower := strings.ToLower(s)
	for _, tag := range []string{"<tool_call>", "</tool_call>", "<arg_key>", "<arg_value>", "<function-call>", "<function_call>"} {
		if strings.Contains(lower, tag) {
			return true
		}
	}
	if callJSON(s) || callStart.MatchString(s) {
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
	_, params := obj["parameters"]
	return name && (args || params)
}

// callObject matches where a JSON object written as text may start with a tool call's keys.
var callObject = regexp.MustCompile(`\{\s*"(name|arguments|parameters)"\s*:`)

// thinkingCall reports whether a reply's thinking holds a tool call written as text: a JSON
// object, bare or in a <tool_call> block, whose "name" is one of the run's tools and whose
// "arguments" or "parameters" is an object. A tool only named in prose does not count.
func thinkingCall(thinking string, tools api.Tools) bool {
	if thinking == "" {
		return false
	}
	names := map[string]bool{}
	for _, tool := range tools {
		names[tool.Function.Name] = true
	}
	for _, at := range callObject.FindAllStringIndex(thinking, -1) {
		var obj map[string]json.RawMessage
		if json.NewDecoder(strings.NewReader(thinking[at[0]:])).Decode(&obj) != nil {
			continue
		}
		var name string
		if json.Unmarshal(obj["name"], &name) != nil || !names[name] {
			continue
		}
		for _, key := range []string{"arguments", "parameters"} {
			var args map[string]any
			if raw, ok := obj[key]; ok && json.Unmarshal(raw, &args) == nil && args != nil {
				return true
			}
		}
	}
	return false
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
func (a *Agent) End(reason string) (string, error) { return a.EndWith(reason, nil) }

// EndWith ends the run like End, adding extra fields to run.end. Benchmark runs also record
// their harness turns in the totals.
func (a *Agent) EndWith(reason string, extra map[string]any) (string, error) {
	if reason == "done" {
		sum, e := a.Tools.RunTests(context.Background())
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
		} else {
			a.LastTest = &sum
			a.EditedSinceTest = false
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
	totals := map[string]any{"prompt_tokens": a.PromptTokens, "completion_tokens": a.EvalTokens, "total_tokens": a.Total(), "human_turns": a.Turns, "inference_ms": a.InferenceMS}
	end := map[string]any{"reason": reason, "totals": totals, "final_patch_sha256": hex.EncodeToString(h[:])}
	if a.countNew() {
		totals["prompt_tokens_reported"] = a.PromptTokensReported
	}
	if a.Bench != nil {
		totals["harness_turns"] = a.HarnessTurns
		end["wall_ms"] = a.Wall().Milliseconds()
		if a.Config.Bench != nil && a.Config.Bench.Compaction != nil {
			totals["compactions"] = a.Compactions
		}
		if a.ToolCallCuts > 0 {
			end["tool_call_cuts"] = a.ToolCallCuts
		}
	}
	for k, v := range extra {
		end[k] = v
	}
	a.Trace.Event("run.end", end)
	if e = a.Trace.Close(); e != nil || !a.Client.ThinkingSeen {
		return path, e
	}
	// The model thought although the request said think false: record it as the thinking
	// run it was, which is what the server checks a reply's thinking text against.
	return path, trace.UpdateStart(filepath.Join(a.RunDir, "trace.jsonl"), map[string]any{"think": true, "reply_cap": a.Client.ReplyCap(), "think_seen": true})
}
func DecodeArgs(raw []byte) (map[string]any, error) {
	var m map[string]any
	e := json.Unmarshal(raw, &m)
	return m, e
}
