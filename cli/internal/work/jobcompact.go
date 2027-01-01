package work

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/compaction"
	"modelpuddle.com/puddle/internal/harness"
)

// Context compaction in an edit job. It follows the benchmark's summary-first compaction
// (harness 0.3.4-dev on, internal/agent/refresh.go), with its rules and the same shared code
// (internal/compaction), not the chat's (compact.go):
//
//  1. summarize: the model is asked for a summary while the tool results are still whole.
//     Only when that request does not fit are the oldest results stubbed first.
//  2. elide, elide_all: when there is no summary to trust, old tool results are stubbed.
//  3. Then one message gives the task again, the files changed so far, the current contents
//     of the files the model edited and read, and the last output of the check.
//
// Two things differ from the benchmark. A summary is not used when most of what it would be
// made from is stubs, or when it holds tool calls: such a summary was invented in a real run.
// And a job has no limit on its compactions.

// againIntro opens the message that follows a compaction. Only the latest one is kept.
const againIntro = "Older parts of this conversation were removed to save context. This is what you need to go on."

// memory is what a job keeps of the model's tool calls, whatever a compaction removes.
type memory struct {
	seq     int
	edited  map[string]int            // by path: when it was last changed
	deleted map[string]bool           // the changed files that are gone
	read    map[string]int            // by path: when it was last read
	calls   map[string]string         // by the id of a read_file call: its path
	last    map[string]map[string]any // by path: the arguments of its last read_file call
	lastID  map[string]string         // and the call's id
}

// note records a tool call that worked.
func (m *memory) note(name, path, id string, args map[string]any, changed bool) {
	if m.edited == nil {
		*m = memory{edited: map[string]int{}, deleted: map[string]bool{}, read: map[string]int{}, calls: map[string]string{}, last: map[string]map[string]any{}, lastID: map[string]string{}}
	}
	m.seq++
	switch {
	case changed:
		m.edited[path], m.deleted[path] = m.seq, name == "delete_file"
	case name == "read_file":
		m.read[path], m.calls[id], m.last[path], m.lastID[path] = m.seq, path, args, id
	}
}

// latest are the keys of m, the latest first.
func latest(m map[string]int) []string {
	var paths []string
	for p := range m {
		paths = append(paths, p)
	}
	slices.SortFunc(paths, func(a, b string) int { return cmp.Compare(m[b], m[a]) })
	return paths
}

// maybeCompact compacts before a request when the conversation has reached the threshold.
func (r *jobRun) maybeCompact(ctx context.Context) error {
	before := r.win.now()
	if r.win.compacted || before*100 < r.rules.Compaction.ThresholdPercent*r.win.numCtx() {
		return nil
	}
	_, err := r.compact(ctx, "threshold", before, before)
	return err
}

// compact makes one compaction. before is the size that triggered it and base the estimate
// of the messages as they are now. It reports whether there is more room, and an error only
// when the job was stopped.
func (r *jobRun) compact(ctx context.Context, trigger string, before, base int) (bool, error) {
	rules, s := r.rules.Compaction, r.s
	rate := r.win.counts().Rate()
	target := rules.TargetPercent * r.win.numCtx() / 100
	original := slices.Clone(s.Messages)
	est, step := base, "summarize"
	summary, why, err := r.summarize(ctx, rules, rate, &est)
	if err != nil {
		s.Messages = original
		return false, err
	}
	changed := summary != nil
	if !changed {
		step = "elide"
		r.logf("compaction: no summary (%s)", why)
		changed = r.forget(rate, &est)
		stubbed, thinking := compaction.Elide(s.Messages, rules, rules.KeepToolResults, target, rate, &est)
		changed = changed || stubbed+thinking > 0 || est < base
	}
	if est > target {
		to := target
		if summary == nil {
			step, to = "elide_all", 0
		}
		stubbed, thinking := compaction.Elide(s.Messages, rules, 0, to, rate, &est)
		changed = changed || stubbed+thinking > 0
	}
	r.win.compacted = true
	if !changed {
		return false, nil
	}
	if s.History == nil {
		s.History = original
	}
	at := len(s.History)
	if summary != nil {
		s.History = append(s.History, *summary)
	}
	r.forget(rate, &est)
	given := r.giveAgain(ctx, rules, rate, &est)
	est = max(est, 1)
	s.Compactions = append(s.Compactions, CompactionRecord{At: at, Time: time.Now().UTC(), Trigger: trigger, Step: step, TokensBefore: before, TokensAfter: est})
	// The estimate stands in for the next reply's counts, at the same rate.
	s.Context = &compaction.Counts{Prompt: est, Bytes: max(1, int(float64(est)/rate)), ReplyAt: len(s.Messages)}
	r.logf("compaction (%s): from about %d to %d tokens; given again: %s", step, before, est, given)
	return true, nil
}

// summarize asks the model for a summary of the conversation between the first message and
// the last replies, and puts it in their place. Without a summary to use it says why.
func (r *jobRun) summarize(ctx context.Context, rules *harness.CompactionRules, rate float64, est *int) (*api.Message, string, error) {
	const head = 1 // the system message and the first message always stay
	ms := r.s.Messages
	tail := compaction.SummaryTail(ms, head, rules.SummaryKeepReplies)
	if tail <= head+1 {
		return nil, "nothing to summarize", nil
	}
	ask := api.Message{Role: "user", Content: rules.SummaryPrompt}
	send := *est - compaction.TokensFor(compaction.NonThinkingBytes(ms[tail:]), rate) + compaction.TokensFor(compaction.MessageBytes(ask), rate)
	was := send
	compaction.StubOldest(ms[head+1:tail], rules, r.win.numCtx()-rules.SummaryReplyCap, rate, &send)
	*est -= was - send
	if send+rules.SummaryReplyCap > r.win.numCtx() {
		return nil, "no room to ask for one", nil
	}
	stubs, whole := 0, 0
	for _, m := range ms[head+1 : tail] {
		switch {
		case m.Role != "tool":
		case rules.IsStub(m.Content):
			stubs++
		default:
			whole++
		}
	}
	if stubs > whole {
		return nil, "most tool results are gone already", nil
	}
	req, _, err := r.client.SummaryRequest(append(slices.Clone(ms[:tail]), ask), rules.SummaryReplyCap)
	if err != nil {
		return nil, err.Error(), nil
	}
	req.KeepAlive = keepAlive
	r.requests++
	resp, took, chunks, err := r.client.Chat(ctx, req, nil)
	if ctx.Err() != nil {
		r.stopped(ctx, resp, chunks, took, true)
		return nil, "", ctx.Err()
	}
	if err != nil {
		// A failure that is not about the summary shows on the next request.
		return nil, err.Error(), nil
	}
	r.count(resp)
	r.logf("reply %d: %d tokens in %s (summary)", r.requests, resp.EvalCount, took.Round(100*time.Millisecond))
	text := strings.TrimSpace(resp.Message.Content)
	switch {
	case resp.DoneReason == "length":
		return nil, "it was cut", nil
	case text == "":
		return nil, "it was empty", nil
	case len(resp.Message.ToolCalls) > 0 || callText.MatchString(text):
		return nil, "it holds tool calls", nil
	}
	carrier := api.Message{Role: "user", Content: rules.SummaryIntro + text}
	*est += compaction.TokensFor(compaction.MessageBytes(carrier), rate) - compaction.TokensFor(compaction.NonThinkingBytes(ms[head+1:tail]), rate)
	r.s.Messages = compaction.Rebuild(ms, head, tail, carrier)
	return &carrier, "", nil
}

// forget removes the message an earlier compaction added: a new one takes its place.
func (r *jobRun) forget(rate float64, est *int) bool {
	before := len(r.s.Messages)
	r.s.Messages = slices.DeleteFunc(slices.Clone(r.s.Messages), func(m api.Message) bool {
		old := m.Role == "user" && strings.HasPrefix(m.Content, againIntro)
		if old {
			*est -= compaction.TokensFor(compaction.MessageBytes(m), rate)
		}
		return old
	})
	return len(r.s.Messages) < before
}

// againFile is a file given again: its path, its contents as read_file gives them, and the
// messages that this makes redundant.
type againFile struct {
	path, text string
	redundant  func(api.Message) bool
}

// again reads a file for the message after a compaction. A file too long for one read is
// given from where the model last read it.
func (r *jobRun) again(ctx context.Context, path string) (againFile, error) {
	out, _, err := r.edit.call(ctx, "read_file", map[string]any{"path": path})
	if err != nil {
		return againFile{}, err
	}
	m := &r.memory
	f := againFile{path: path, text: out, redundant: func(msg api.Message) bool { return m.calls[msg.ToolCallID] == path }}
	// Every line of a file starts with its number; a notice that the rest is missing does not.
	if notice := out[strings.LastIndex(out, "\n")+1:]; strings.HasPrefix(notice, "(") && strings.Contains(out, "\n") {
		id := m.lastID[path]
		f.redundant = func(msg api.Message) bool { return id != "" && msg.ToolCallID == id }
		if args := m.last[path]; args != nil {
			if part, _, err := r.edit.call(ctx, "read_file", args); err == nil {
				f.text = part
			}
		}
	}
	return f, nil
}

// giveAgain adds the message that follows a compaction and stubs the results it makes
// redundant. The message takes at most RefreshPercent of the window and the conversation
// with it at most RefreshCeilingPercent, except for the list of changed files and the repair
// text, which are always in it. It returns a line for the log.
func (r *jobRun) giveAgain(ctx context.Context, rules *harness.CompactionRules, rate float64, est *int) string {
	m, ms := &r.memory, r.s.Messages
	has := func(text string) bool {
		return slices.ContainsFunc(ms[min(2, len(ms)):], func(m api.Message) bool { return strings.Contains(m.Content, text) })
	}
	changed := "You have not changed any file yet."
	edited := latest(m.edited)
	if len(edited) > 0 {
		var names []string
		for _, p := range edited {
			if m.deleted[p] {
				p += " (deleted)"
			}
			names = append(names, p)
		}
		changed = "Files you changed so far: " + strings.Join(names, ", ")
	}
	if r.repair != "" && !has(r.repair) {
		changed += "\n\nAfter the tests passed you were told:\n" + r.repair
	}
	var files []againFile
	for _, p := range append(edited, latest(m.read)...) {
		if slices.ContainsFunc(files, func(f againFile) bool { return f.path == p }) {
			continue
		}
		if f, err := r.again(ctx, p); err == nil {
			files = append(files, f)
		}
	}
	saving := func(f againFile) int {
		n := 0
		for _, m := range ms {
			if m.Role == "tool" && f.redundant(m) {
				n += compaction.StubSaving(rules, m.Content, rate)
			}
		}
		return n
	}
	limit, ceiling := rules.RefreshPercent*r.win.numCtx()/100, rules.RefreshCeilingPercent*r.win.numCtx()/100
	tokens := func(text string) int { return compaction.TokensFor(len(text), rate) }
	fits := func(task string, files []againFile, omitted []string, check string) bool {
		n, saved := tokens(againText(rules, task, changed, files, omitted, check)), 0
		for _, f := range files {
			saved += saving(f)
		}
		return n <= limit && *est+n-saved <= ceiling
	}
	paths := func(files []againFile) []string {
		var p []string
		for _, f := range files {
			p = append(p, f.path)
		}
		return p
	}
	// As in the benchmark, each try counts the files not taken so far as left out.
	task, check := "The task again:\n"+strings.TrimSpace(r.Brief), ""
	if tokens(task) > limit/2 || !fits(task, nil, paths(files), "") {
		task = ""
	}
	if text := r.last.text(r.CheckLimit); r.checks > 1 && !has(text) {
		check = rules.RefreshTests
		if r.edited {
			check = rules.RefreshTestsStale
		}
		if check += "\n" + text; !fits(task, nil, paths(files), check) {
			check = ""
		}
	}
	var chosen []againFile
	var omitted []string
	for i, f := range files {
		if try := append(slices.Clone(chosen), f); fits(task, try, append(slices.Clone(omitted), paths(files[i+1:])...), check) {
			chosen = try
		} else {
			omitted = append(omitted, f.path)
		}
	}
	for _, f := range chosen {
		*est -= saving(f)
		for i := range ms {
			if ms[i].Role == "tool" && f.redundant(ms[i]) && compaction.StubSaving(rules, ms[i].Content, rate) > 0 {
				ms[i].Content = rules.StubText(len(ms[i].Content))
			}
		}
	}
	msg := api.Message{Role: "user", Content: againText(rules, task, changed, chosen, omitted, check)}
	*est += compaction.TokensFor(compaction.MessageBytes(msg), rate)
	r.s.add(msg)
	given := fmt.Sprintf("task %t, last test output %t, files %s", task != "", check != "", strings.Join(paths(chosen), ", "))
	if len(omitted) > 0 {
		given += "; left out: " + strings.Join(omitted, ", ")
	}
	return given
}

// againText is the message that follows a compaction.
func againText(rules *harness.CompactionRules, task, changed string, files []againFile, omitted []string, check string) string {
	parts := []string{againIntro}
	if task != "" {
		parts = append(parts, task)
	}
	parts = append(parts, changed)
	if len(files) > 0 {
		parts = append(parts, rules.RefreshIntro)
	}
	for _, f := range files {
		parts = append(parts, "=== "+f.path+" ===\n"+f.text)
	}
	if len(omitted) > 0 {
		parts = append(parts, rules.OmittedText(omitted))
	}
	if check != "" {
		parts = append(parts, check)
	}
	return strings.Join(parts, "\n\n")
}
