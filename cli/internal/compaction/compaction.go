// Package compaction holds the pure parts of context compaction that the benchmark agent
// (internal/agent, compact.go) and work mode (internal/work) share: the size estimate of a
// conversation, the stubbing of old tool results and the rebuild of a conversation around a
// summary. Neither makes a model call; each caller sends its own summary request and records
// what happened its own way.
//
// The estimate needs no tokenizer: the engine's last prompt_eval_count over the bytes sent
// with that request gives the conversation's own tokens per byte. Bytes counted include
// thinking, which chat templates often leave out, so the rate errs low and compaction drops
// more, never less, than it needs; savings from dropped thinking are not counted at all.
package compaction

import (
	"encoding/json"
	"math"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/harness"
)

// MessageBytes is a message's size as the estimate counts it: its text, thinking and tool
// calls.
func MessageBytes(m api.Message) int {
	n := len(m.Content) + len(m.Thinking) + len(m.ToolName)
	if len(m.ToolCalls) > 0 {
		b, _ := json.Marshal(m.ToolCalls)
		n += len(b)
	}
	return n
}

// MessagesBytes is the sum of MessageBytes over ms.
func MessagesBytes(ms []api.Message) int {
	n := 0
	for _, m := range ms {
		n += MessageBytes(m)
	}
	return n
}

// NonThinkingBytes is MessagesBytes without thinking, which the prompt may not have held: a
// saving counted from it is never more than the real one.
func NonThinkingBytes(ms []api.Message) int {
	n := 0
	for _, m := range ms {
		n += MessageBytes(m) - len(m.Thinking)
	}
	return n
}

// ToolsBytes is the size of the tool definitions sent with every request.
func ToolsBytes(tools api.Tools) int {
	if len(tools) == 0 {
		return 0
	}
	b, _ := json.Marshal(tools)
	return len(b)
}

// FallbackTokensPerByte is the rate before the engine has reported a prompt: about 3 bytes a
// token, more tokens than code and English usually take.
const FallbackTokensPerByte = 1.0 / 3

// TokensFor is bytes in tokens at rate, rounded up.
func TokensFor(bytes int, rate float64) int { return int(math.Ceil(float64(bytes) * rate)) }

// Counts is the last counted reply of a conversation: its prompt and reply tokens as the
// engine reported them (Eval 0 when the reply was dropped), the bytes its request was built
// from, and ReplyAt, where the messages added after it start.
type Counts struct {
	Prompt  int `json:"prompt"`
	Eval    int `json:"eval"`
	Bytes   int `json:"bytes"`
	ReplyAt int `json:"reply_at"`
}

// Rate is the conversation's own tokens per byte: the last counted prompt over the bytes it
// was built from, or FallbackTokensPerByte before there is one.
func (c Counts) Rate() float64 {
	if c.Bytes <= 0 || c.Prompt <= 0 {
		return FallbackTokensPerByte
	}
	return float64(c.Prompt) / float64(c.Bytes)
}

// Now estimates the conversation ms in tokens as the next request would send it, with
// toolsBytes of tool definitions: the last counted reply's prompt and reply, plus what was
// added after that reply. With no counted reply it is all of ms at the fallback rate.
func (c Counts) Now(ms []api.Message, toolsBytes int) int {
	if c.Prompt <= 0 {
		return TokensFor(MessagesBytes(ms)+toolsBytes, c.Rate())
	}
	added := 0
	if c.ReplyAt <= len(ms) {
		added = MessagesBytes(ms[c.ReplyAt:])
	}
	return c.Prompt + c.Eval + TokensFor(added, c.Rate())
}

// Elide stubs tool results in ms, oldest first, while est is over target: all but the most
// recent keep results, and with keep 0 all but those after the last reply. It drops the
// thinking of the replies before the first result it keeps, and lowers est by the stubs'
// savings. It changes ms in place and reports how many results it stubbed and how many
// replies lost their thinking.
func Elide(ms []api.Message, r *harness.CompactionRules, keep, target int, rate float64, est *int) (stubbed, thinking int) {
	var results []int
	last := -1
	for i, m := range ms {
		switch m.Role {
		case "tool":
			results = append(results, i)
		case "assistant":
			last = i
		}
	}
	limit := len(ms)
	if keep > 0 {
		if len(results) <= keep {
			return 0, 0
		}
		limit = results[len(results)-keep]
	} else if last >= 0 {
		limit = last
	}
	for i := range ms[:limit] {
		m := &ms[i]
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
			*est -= TokensFor(len(m.Content)-len(stub), rate)
			m.Content = stub
			stubbed++
		}
	}
	return stubbed, thinking
}

// SummaryTail is where the kept part of a conversation starts when it is summarized: the
// keepReplies-th reply from the end, counting only replies after head, the last message
// that stays before the summary. It is -1 when head is below 0 or there are fewer replies.
func SummaryTail(ms []api.Message, head, keepReplies int) int {
	tail, replies := -1, 0
	for i := len(ms) - 1; i > head && head >= 0; i-- {
		if ms[i].Role == "assistant" {
			replies++
			if replies == keepReplies {
				tail = i
				break
			}
		}
	}
	return tail
}

// Rebuild is ms with the messages after head and before tail replaced by carrier, the
// message that holds their summary. ms is not changed.
func Rebuild(ms []api.Message, head, tail int, carrier api.Message) []api.Message {
	return append(append(append([]api.Message{}, ms[:head+1]...), carrier), ms[tail:]...)
}

// StubOldest stubs tool results in ms, oldest first and one at a time, while est is over
// limit, and lowers est by each stub's saving. Unlike Elide it drops no thinking and keeps no
// recent results: it is how bench harness 0.3.4-dev makes room for a summary request before
// anything else is dropped. It changes ms in place and reports how many results it stubbed.
func StubOldest(ms []api.Message, r *harness.CompactionRules, limit int, rate float64, est *int) int {
	stubbed := 0
	for i := range ms {
		if *est <= limit {
			break
		}
		m := &ms[i]
		if m.Role != "tool" || r.IsStub(m.Content) {
			continue
		}
		stub := r.StubText(len(m.Content))
		if len(stub) >= len(m.Content) {
			continue
		}
		*est -= TokensFor(len(m.Content)-len(stub), rate)
		m.Content = stub
		stubbed++
	}
	return stubbed
}

// StubSaving is what stubbing a tool result of content saves at rate, in tokens: 0 when it
// is already a stub or its stub would not be shorter.
func StubSaving(r *harness.CompactionRules, content string, rate float64) int {
	stub := r.StubText(len(content))
	if r.IsStub(content) || len(stub) >= len(content) {
		return 0
	}
	return TokensFor(len(content)-len(stub), rate)
}
