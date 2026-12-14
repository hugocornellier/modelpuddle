package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/ollama"
)

// Context compaction (bench harness 0.3.2-dev on, harness.CompactionRules). Before a request,
// when the conversation fills the rules' threshold of num_ctx, the harness makes room instead
// of letting the window fill and end the run:
//
//  1. elide: the oldest tool results, all but the most recent KeepToolResults, are replaced by
//     a short stub, oldest first, until the estimate is under the target; the thinking of the
//     replies before the kept results is dropped too. No model call.
//  2. summarize: when that is not enough, one request with no tools asks the model for a
//     summary, and the conversation becomes the system prompt, the task message, the summary
//     and the last SummaryKeepReplies replies with what followed them.
//  3. elide_all: when the summary fails (an error, a cut or empty reply, or no room for it),
//     every tool result before the last reply is stubbed instead.
//
// A reply that fills the window anyway is dropped (its tool calls are not run) and the run
// compacts and goes on, unless it came right after a compaction or the run has made
// MaxCompactions: then ErrContextFull ends it as before. Messages are only ever stubbed or
// dropped whole from a reply on, so every tool result still follows the reply that called it.
//
// The estimate needs no tokenizer: the engine's last prompt_eval_count over the bytes sent
// with that request gives the run's own tokens per byte. Bytes counted include thinking,
// which chat templates often leave out, so the rate errs low and the harness drops more,
// never less, than it needs; savings from dropped thinking are not counted at all.

// compaction is the run's compaction rules, or nil when it has none: interactive runs and
// bench harnesses before 0.3.2-dev, or a harness that does not enforce the window.
func (a *Agent) compaction() *harness.CompactionRules {
	if a.Bench == nil || a.Config.Bench == nil || !a.Config.EnforceContextWindow || a.Config.NumCtx <= 0 {
		return nil
	}
	return a.Config.Bench.Compaction
}

// messageBytes is a message's size as the estimate counts it: its text, thinking and tool
// calls.
func messageBytes(m api.Message) int {
	n := len(m.Content) + len(m.Thinking) + len(m.ToolName)
	if len(m.ToolCalls) > 0 {
		b, _ := json.Marshal(m.ToolCalls)
		n += len(b)
	}
	return n
}

func messagesBytes(ms []api.Message) int {
	n := 0
	for _, m := range ms {
		n += messageBytes(m)
	}
	return n
}

// toolsBytes is the size of the tool definitions sent with every request.
func (a *Agent) toolsBytes() int {
	if len(a.Config.Tools) == 0 {
		return 0
	}
	b, _ := json.Marshal(a.Config.Tools)
	return len(b)
}

// fallbackTokensPerByte is the rate before the engine has reported a prompt: about 3 bytes a
// token, more tokens than code and English usually take.
const fallbackTokensPerByte = 1.0 / 3

// tokensPerByte is the run's own rate: the last counted prompt over the bytes it was built
// from.
func (a *Agent) tokensPerByte() float64 {
	if a.ctxBytes <= 0 || a.ctxPrompt <= 0 {
		return fallbackTokensPerByte
	}
	return float64(a.ctxPrompt) / float64(a.ctxBytes)
}

func tokensFor(bytes int, rate float64) int { return int(math.Ceil(float64(bytes) * rate)) }

// contextNow estimates the conversation's size in tokens as the next request would send it:
// the last counted reply's prompt and reply, plus what was added after that reply.
func (a *Agent) contextNow() int {
	if a.ctxPrompt <= 0 {
		return tokensFor(messagesBytes(a.Messages)+a.toolsBytes(), a.tokensPerByte())
	}
	added := 0
	if a.replyAt <= len(a.Messages) {
		added = messagesBytes(a.Messages[a.replyAt:])
	}
	return a.ctxPrompt + a.ctxEval + tokensFor(added, a.tokensPerByte())
}

// noteSent records the bytes of a request about to be sent, for the rate.
func (a *Agent) noteSent() { a.sentBytes = messagesBytes(a.Messages) + a.toolsBytes() }

// noteCounted records a reply with counts that was added to the conversation (or, with
// appended false, dropped from it).
func (a *Agent) noteCounted(prompt, eval int, appended bool) {
	if prompt <= 0 {
		return
	}
	a.ctxPrompt, a.ctxEval, a.ctxBytes = prompt, eval, a.sentBytes
	a.replyAt = len(a.Messages)
	if !appended {
		a.ctxEval = 0
	}
}

// maybeCompact compacts before a request when the conversation has reached the threshold,
// the run has compactions left and none was made since the last reply.
func (a *Agent) maybeCompact(ctx context.Context) error {
	r := a.compaction()
	if r == nil || a.compacted || a.Compactions >= r.MaxCompactions || a.ctxPrompt <= 0 {
		return nil
	}
	before := a.contextNow()
	if before*100 < r.ThresholdPercent*a.Config.NumCtx {
		return nil
	}
	return a.compact(ctx, "threshold", before, before, nil)
}

// canCompactFull says whether a reply (or a prompt) that filled the window may be compacted
// away instead of ending the run.
func (a *Agent) canCompactFull() bool {
	r := a.compaction()
	return r != nil && !a.compacted && a.Compactions < r.MaxCompactions
}

// compact makes one compaction. before is the size that triggered it (for a reply that filled
// the window, its prompt plus reply), base the estimate of a.Messages as they are now. fields
// go into the context.compact event.
func (a *Agent) compact(ctx context.Context, trigger string, before, base int, fields map[string]any) error {
	r := a.compaction()
	start := time.Now()
	rate := a.tokensPerByte()
	target := r.TargetPercent * a.Config.NumCtx / 100
	event := map[string]any{"compaction": a.Compactions + 1, "trigger": trigger, "tokens_before": before, "target_tokens": target}
	for k, v := range fields {
		event[k] = v
	}
	est := base
	step := "elide"
	stubbed, thinking := a.elide(r, r.KeepToolResults, target, rate, &est)
	if est > target {
		ok, summaryEvent, e := a.summarize(ctx, r, target, rate, &est)
		for k, v := range summaryEvent {
			event[k] = v
		}
		if e != nil {
			return e
		}
		if ok {
			step = "summarize"
			if est > target {
				// The kept replies alone are over the target: stub their results too, all but
				// the last reply's.
				s, t := a.elide(r, 0, target, rate, &est)
				stubbed, thinking = stubbed+s, thinking+t
			}
		} else {
			step = "elide_all"
			s, t := a.elide(r, 0, 0, rate, &est)
			stubbed, thinking = stubbed+s, thinking+t
		}
	}
	a.Compactions++
	a.compacted = true
	event["step"], event["tokens_after_est"], event["stubbed"], event["thinking_dropped"] = step, est, stubbed, thinking
	event["duration_ms"] = time.Since(start).Milliseconds()
	return a.Trace.Event("context.compact", event)
}

// elide stubs tool results, oldest first, while est is over target: all but the most recent
// keep results, and with keep 0 all but those after the last reply. It drops the thinking of
// the replies before the first result it keeps, and lowers est by the stubs' savings.
func (a *Agent) elide(r *harness.CompactionRules, keep, target int, rate float64, est *int) (stubbed, thinking int) {
	var results []int
	last := -1
	for i, m := range a.Messages {
		switch m.Role {
		case "tool":
			results = append(results, i)
		case "assistant":
			last = i
		}
	}
	limit := len(a.Messages)
	if keep > 0 {
		if len(results) <= keep {
			return 0, 0
		}
		limit = results[len(results)-keep]
	} else if last >= 0 {
		limit = last
	}
	for i := range a.Messages[:limit] {
		m := &a.Messages[i]
		if *est <= target {
			break
		}
		switch m.Role {
		case "assistant":
			if m.Thinking != "" {
				m.Thinking = ""
				thinking++
			}
		case "tool":
			if r.IsStub(m.Content) {
				continue
			}
			stub := r.StubText(len(m.Content))
			if len(stub) >= len(m.Content) {
				continue
			}
			*est -= tokensFor(len(m.Content)-len(stub), rate)
			m.Content = stub
			stubbed++
		}
	}
	return stubbed, thinking
}

// summarize asks the model for a summary of the conversation before its last
// SummaryKeepReplies replies and rebuilds the conversation around it. It reports false, with
// the reason in the event's summary_failed, when there is no summary to use; an error when
// the run must end (its time ran out, it was stopped, or the engine failed).
func (a *Agent) summarize(ctx context.Context, r *harness.CompactionRules, target int, rate float64, est *int) (bool, map[string]any, error) {
	event := map[string]any{}
	task := -1
	for i, m := range a.Messages {
		if m.Role == "user" {
			task = i
			break
		}
	}
	tail, replies := -1, 0
	for i := len(a.Messages) - 1; i > task && task >= 0; i-- {
		if a.Messages[i].Role == "assistant" {
			replies++
			if replies == r.SummaryKeepReplies {
				tail = i
				break
			}
		}
	}
	if tail <= task+1 {
		event["summary_failed"] = "nothing to summarize"
		return false, event, nil
	}
	prompt := api.Message{Role: "user", Content: r.SummaryPrompt}
	msgs := append(append([]api.Message{}, a.Messages[:tail]...), prompt)
	sendEst := *est - tokensFor(nonThinkingBytes(a.Messages[tail:]), rate) + tokensFor(messageBytes(prompt), rate)
	if sendEst+r.SummaryReplyCap > a.Config.NumCtx {
		event["summary_failed"] = "no room"
		return false, event, nil
	}
	req, serialized, e := a.Client.SummaryRequest(msgs, r.SummaryReplyCap)
	if e != nil {
		return false, event, e
	}
	a.Requests++
	h := sha256.Sum256([]byte(serialized))
	a.Trace.Event("llm.request", map[string]any{"index": a.Requests, "sha256": hex.EncodeToString(h[:]), "summary": true})
	reqCtx, cancelReq := ctx, context.CancelFunc(func() {})
	if a.RequestTimeout > 0 {
		reqCtx, cancelReq = context.WithTimeout(ctx, a.RequestTimeout)
	}
	resp, latency, chunks, e := a.Client.Chat(reqCtx, req, nil)
	timedOut := errors.Is(reqCtx.Err(), context.DeadlineExceeded)
	cancelReq()
	if e != nil {
		// As in work: a time limit or a stop ends the run, and any other engine error too,
		// except a prompt the engine refuses as too long, which only fails the summary.
		cut := map[string]any{"text": nullableString(resp.Message.Content), "thinking": nullableString(resp.Message.Thinking), "tool_calls": resp.Message.ToolCalls, "prompt_eval_count": nil, "eval_count": nil, "prompt_eval_duration_ms": nil, "eval_duration_ms": nil, "load_duration_ms": nil, "total_duration_ms": nil, "done_reason": nil, "latency_ms": latency.Milliseconds(), "streamed_chunks": chunks, "summary": true}
		switch {
		case timedOut:
			limit := "request"
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				limit = "run"
			}
			cut["cancelled"], cut["timed_out"] = true, limit
			a.Trace.Event("llm.response", cut)
			return false, event, &TimeoutError{Limit: limit}
		case ctx.Err() != nil:
			cut["cancelled"] = true
			a.Trace.Event("llm.response", cut)
			return false, event, ctx.Err()
		case ollama.PromptTooLong(e):
			cut["context_full"], cut["engine_error"] = true, e.Error()
			a.Trace.Event("llm.response", cut)
			event["summary_failed"] = "no room"
			return false, event, nil
		}
		return false, event, e
	}
	a.countReply(resp.PromptEvalCount, resp.EvalCount)
	a.InferenceMS += countedDurationMS(resp.PromptEvalDuration) + countedDurationMS(resp.EvalDuration)
	thinking := thinkingEstimate(resp)
	a.ThinkingTokens += thinking
	a.Trace.Event("llm.response", map[string]any{"text": nullableString(resp.Message.Content), "thinking": nullableString(resp.Message.Thinking), "tool_calls": resp.Message.ToolCalls, "prompt_eval_count": nullableCount(resp.PromptEvalCount), "eval_count": nullableCount(resp.EvalCount), "thinking_tokens_est": nullableCount(thinking), "prompt_eval_duration_ms": durationMS(resp.PromptEvalDuration), "eval_duration_ms": durationMS(resp.EvalDuration), "load_duration_ms": durationMS(resp.LoadDuration), "total_duration_ms": durationMS(resp.TotalDuration), "done_reason": nullableString(resp.DoneReason), "latency_ms": latency.Milliseconds(), "streamed_chunks": chunks, "summary": true})
	summary := strings.TrimSpace(resp.Message.Content)
	switch {
	case resp.DoneReason == "length":
		event["summary_failed"] = "cut"
		return false, event, nil
	case summary == "":
		event["summary_failed"] = "empty"
		return false, event, nil
	}
	carrier := api.Message{Role: "user", Content: r.SummaryIntro + summary}
	dropped := a.Messages[task+1 : tail]
	*est += tokensFor(messageBytes(carrier), rate) - tokensFor(nonThinkingBytes(dropped), rate)
	rebuilt := append(append(append([]api.Message{}, a.Messages[:task+1]...), carrier), a.Messages[tail:]...)
	event["messages_dropped"], event["summary_bytes"] = len(dropped), len(carrier.Content)
	a.Messages = rebuilt
	return true, event, nil
}

// nonThinkingBytes is messagesBytes without thinking, which the prompt may not have held: a
// saving counted from it is never more than the real one.
func nonThinkingBytes(ms []api.Message) int {
	n := 0
	for _, m := range ms {
		n += messageBytes(m) - len(m.Thinking)
	}
	return n
}
