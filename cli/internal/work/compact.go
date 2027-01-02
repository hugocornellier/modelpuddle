package work

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/compaction"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/ollama"
)

// Context compaction in work mode. Work mode sends truncate:false and shift:false, so the
// engine never drops old messages on its own. Instead, before a request, when the
// conversation is estimated at ThresholdPercent of the window or more, Turn makes room down
// to about TargetPercent with the benchmark's three steps (internal/agent/compact.go), using
// the same shared code (internal/compaction):
//
//  1. elide: the oldest tool results, all but the most recent KeepToolResults, become a short
//     stub until the estimate is under the target. No model call.
//  2. summarize: when that is not enough, one request with no tools asks the model for a
//     summary, and the older messages are replaced by it. The system message, the user's
//     latest message and everything after it, and the last SummaryKeepReplies replies are
//     always kept.
//  3. elide_all: when the summary fails, every tool result before the last reply is stubbed.
//
// Unlike a benchmark run, a work session has no limit on its compactions, and its rules are
// work mode's own (workRules), so that the benchmark's frozen rules never change with it.
// When the engine still refuses a prompt as too long, or a reply fills the window, Turn
// compacts once and tries again; when that is not enough it tells the user to start a new
// session. Compacting never destroys the conversation: Session.History keeps all of it.

// workRules are work mode's compaction rules. The numbers are the benchmark's, except the
// threshold: 85% of the 64K window leaves room for one full reply (8,192 tokens), where the
// benchmark's 90% would leave less (owner, 2026-12-16). The summary prompt asks about any
// task, not a coding challenge. MaxCompactions and Notice are not used.
var workRules = harness.CompactionRules{
	ThresholdPercent:   85,
	TargetPercent:      50,
	KeepToolResults:    4,
	Stub:               "[output dropped to save context: {{bytes}} bytes]",
	SummaryPrompt:      "The conversation is too long for the context window, so its older part will be replaced by your summary. Do not call any tools now. Write the summary you will continue from: what the user asked for, what you found (files, commands, web pages and the facts that matter), every change you made (file and what changed), decisions the user made and preferences they stated, and what is left to do.",
	SummaryReplyCap:    8192,
	SummaryKeepReplies: 2,
	SummaryIntro:       "The older part of this conversation was dropped to save context. Your summary of it:\n\n",
}

// windowFullError is the message when the conversation does not fit the window even after a
// compaction.
func windowFullError(numCtx int) error {
	return fmt.Errorf("This conversation no longer fits the model's %s context window, even after compacting it. Type /new to start a fresh session.", harness.Tokens(numCtx))
}

// compactionNote is the line shown to the user after a compaction.
func compactionNote(c CompactionRecord, numCtx int) string {
	what := "older tool results trimmed"
	switch c.Step {
	case "summarize":
		what = "older messages summarized"
	case "elide_all":
		what = "earlier tool results trimmed"
	}
	return fmt.Sprintf("Context compacted: %s (now about %s of %s).", what, harness.Tokens(c.TokensAfter), harness.Tokens(numCtx))
}

// CompactionNote is the line shown for a compaction recorded in a session, for a window of
// the work mode's size.
func CompactionNote(c CompactionRecord) string { return compactionNote(c, NumCtx) }

// window is a turn's view of the context window: the client that sends requests and whether
// a compaction was made since the last reply was added (another one waits for a reply).
type window struct {
	client    *ollama.Client
	s         *Session
	hooks     Hooks
	compacted bool
	tools     int // the size of the tools a request sends when they are not work mode's own
}

func (w *window) numCtx() int { return w.client.Config.NumCtx }

func (w *window) counts() compaction.Counts {
	if w.s.Context == nil {
		return compaction.Counts{}
	}
	return *w.s.Context
}

// now estimates the conversation's size in tokens as the next request would send it.
func (w *window) now() int {
	size := w.tools
	if size == 0 {
		size = toolsBytes()
	}
	return w.counts().Now(w.s.Messages, size)
}

// counted records a reply's counts; appended says whether the reply was added to the
// conversation (a reply that filled the window is dropped). sent is the bytes its request
// was built from.
func (w *window) counted(resp api.ChatResponse, sent int, appended bool) {
	if resp.PromptEvalCount <= 0 {
		return
	}
	c := compaction.Counts{Prompt: resp.PromptEvalCount, Eval: resp.EvalCount, Bytes: sent, ReplyAt: len(w.s.Messages)}
	if !appended {
		c.Eval = 0
	}
	w.s.Context = &c
	w.showContext()
}

func (w *window) showContext() {
	if w.hooks.OnContext != nil {
		w.hooks.OnContext(w.s.ContextUsed(), w.numCtx())
	}
}

// maybeCompact compacts before a request when the conversation has reached the threshold and
// no compaction was made since the last reply.
// It reports whether the conversation changed.
func (w *window) maybeCompact(ctx context.Context) (bool, error) {
	if w.compacted {
		return false, nil
	}
	before := w.now()
	if before*100 < workRules.ThresholdPercent*w.numCtx() {
		return false, nil
	}
	return w.compact(ctx, "threshold", before, before, "")
}

// compact makes one compaction. before is the size that triggered it, base the estimate of
// the messages as they are now; lead opens the note shown to the user. It reports whether
// anything changed, and an error only when the turn was stopped.
func (w *window) compact(ctx context.Context, trigger string, before, base int, lead string) (bool, error) {
	r := &workRules
	s := w.s
	rate := w.counts().Rate()
	target := r.TargetPercent * w.numCtx() / 100
	original := append([]api.Message{}, s.Messages...)
	est := base
	step := "elide"
	stubbed, thinking := compaction.Elide(s.Messages, r, r.KeepToolResults, target, rate, &est)
	summarized := false
	if est > target {
		ok, err := w.summarize(ctx, r, target, rate, &est)
		if err != nil {
			s.Messages = original
			return false, err
		}
		if ok {
			step, summarized = "summarize", true
			if est > target {
				st, th := compaction.Elide(s.Messages, r, 0, target, rate, &est)
				stubbed, thinking = stubbed+st, thinking+th
			}
		} else {
			step = "elide_all"
			st, th := compaction.Elide(s.Messages, r, 0, 0, rate, &est)
			stubbed, thinking = stubbed+st, thinking+th
		}
	}
	w.compacted = true
	if stubbed == 0 && thinking == 0 && !summarized {
		return false, nil
	}
	if s.History == nil {
		// The first compaction: keep the conversation as it was before it.
		s.History = original
	}
	est = max(est, 1)
	record := CompactionRecord{At: len(s.History), Time: time.Now().UTC(), Trigger: trigger, Step: step, TokensBefore: before, TokensAfter: est}
	s.Compactions = append(s.Compactions, record)
	// The estimate stands in for the next reply's counts, at the same rate.
	s.Context = &compaction.Counts{Prompt: est, Bytes: max(1, int(float64(est)/rate)), ReplyAt: len(s.Messages)}
	if w.hooks.OnCompact != nil {
		w.hooks.OnCompact(lead + compactionNote(record, w.numCtx()))
	}
	w.showContext()
	return true, nil
}

// summarize asks the model for a summary of the older conversation and rebuilds it around
// the summary. It reports false when there is no summary to use, and an error only when the
// turn was stopped.
func (w *window) summarize(ctx context.Context, r *harness.CompactionRules, target int, rate float64, est *int) (bool, error) {
	ms := w.s.Messages
	head := 0
	if len(ms) == 0 || ms[0].Role != "system" {
		return false, nil
	}
	lastUser := -1
	for i := len(ms) - 1; i > head; i-- {
		if ms[i].Role == "user" {
			lastUser = i
			break
		}
	}
	tail := compaction.SummaryTail(ms, head, r.SummaryKeepReplies)
	if lastUser > 0 && (tail < 0 || tail > lastUser) {
		// The user's latest message and everything after it are always kept.
		tail = lastUser
	}
	if tail <= head+1 {
		return false, nil
	}
	prompt := api.Message{Role: "user", Content: r.SummaryPrompt}
	msgs := append(append([]api.Message{}, ms[:tail]...), prompt)
	sendEst := *est - compaction.TokensFor(compaction.NonThinkingBytes(ms[tail:]), rate) + compaction.TokensFor(compaction.MessageBytes(prompt), rate)
	if sendEst+r.SummaryReplyCap > w.numCtx() {
		return false, nil
	}
	req, _, err := w.client.SummaryRequest(msgs, r.SummaryReplyCap)
	if err != nil {
		return false, nil
	}
	req.KeepAlive = keepAlive
	resp, _, _, err := w.client.Chat(ctx, req, nil)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if err != nil {
		// The engine refused or failed the summary: fall back to stubbing. A failure that
		// is not about the summary shows on the next request.
		return false, nil
	}
	summary := strings.TrimSpace(StripEmoji(resp.Message.Content))
	if resp.DoneReason == "length" || summary == "" {
		return false, nil
	}
	carrier := api.Message{Role: "user", Content: r.SummaryIntro + summary}
	*est += compaction.TokensFor(compaction.MessageBytes(carrier), rate) - compaction.TokensFor(compaction.NonThinkingBytes(ms[head+1:tail]), rate)
	w.s.Messages = compaction.Rebuild(ms, head, tail, carrier)
	return true, nil
}
