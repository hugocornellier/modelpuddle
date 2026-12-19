package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

// Context compaction, bench harness 0.3.2-dev on. When the conversation nears the end of the
// context window the CLI makes room instead of ending the run: it stubs old tool results, and
// when that is not enough asks the model for a summary of the older conversation (one request
// with no tools). Each compaction is a context.compact event; a summary is an llm.request and
// an llm.response with summary: true right before it. A reply that fills the window is dropped
// (its tool calls are not run) and followed by a compaction with trigger "context_full".
// checkCompaction holds a trace to those rules; older harnesses may not compact at all.
//
// From 0.3.4-dev (summary_first) a compaction asks for the summary first, before it stubs
// anything (prestubbed counts the oldest results stubbed only to make room for the summary
// request), falls back to stubbing (elide, then elide_all) when the summary fails, and then
// sends the current contents of the files the run read or edited in one message (the
// refresh_* fields).

// compactionRules mirror the CLI config's bench.compaction block (harness.CompactionRules).
type compactionRules struct {
	ThresholdPercent   int64  `json:"threshold_percent"`
	TargetPercent      int64  `json:"target_percent"`
	KeepToolResults    int64  `json:"keep_tool_results"`
	MaxCompactions     int64  `json:"max_compactions"`
	Stub               string `json:"stub"`
	SummaryPrompt      string `json:"summary_prompt"`
	SummaryReplyCap    int64  `json:"summary_reply_cap"`
	SummaryKeepReplies int64  `json:"summary_keep_replies"`
	SummaryIntro       string `json:"summary_intro"`
	Notice             string `json:"notice"`
	// From 0.3.4-dev: the summary first, then the refresh (harness.CompactionRules).
	SummaryFirst          bool   `json:"summary_first,omitempty"`
	RefreshPercent        int64  `json:"refresh_percent,omitempty"`
	RefreshCeilingPercent int64  `json:"refresh_ceiling_percent,omitempty"`
	RefreshIntro          string `json:"refresh_intro,omitempty"`
	RefreshOmitted        string `json:"refresh_omitted,omitempty"`
	RefreshTests          string `json:"refresh_tests,omitempty"`
	RefreshTestsStale     string `json:"refresh_tests_stale,omitempty"`
}

// summaryFirstFields are the context.compact fields of a summary-first compaction (0.3.4-dev
// on), which older harnesses never write.
var summaryFirstFields = []string{"prestubbed", "refresh_files", "refresh_omitted", "refresh_bytes", "refresh_tests"}

// summaryFailures are the context.compact summary_failed reasons: why a compaction has no
// summary to use.
var summaryFailures = map[string]bool{"nothing to summarize": true, "no room": true, "cut": true, "empty": true}

// noticeText is the notice after a dropped full reply, its {{window}} the window as the CLI's
// harness.Tokens writes it ("64K").
func (r compactionRules) noticeText(numCtx int64) string {
	return strings.ReplaceAll(r.Notice, "{{window}}", windowTokens(numCtx))
}

// windowTokens is the CLI's harness.Tokens.
func windowTokens(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d", n)
	case n%1024 == 0:
		return fmt.Sprintf("%dK", n/1024)
	}
	return fmt.Sprintf("%.1fK", float64(n)/1024)
}

// Trace marks: the events of a bench trace that compaction is checked against, in order.
const (
	markReply          = "reply"           // a model reply (not a summary) that did not fill the window
	markFull           = "full"            // a model reply, or a refused prompt, with context_full
	markSummaryRequest = "summary_request" // llm.request summary: true
	markSummary        = "summary"         // llm.response summary: true
	markCompact        = "compact"         // context.compact
	markTool           = "tool"            // tool.call or tool.result
	markMessage        = "message"         // a message the harness added: harness.msg, llm.reply_cut, llm.malformed, repair.start
	markEnd            = "end"             // run.end
)

type traceMark struct {
	Line int
	Kind string
}

// compactEvent is one context.compact event.
type compactEvent struct {
	Line                                             int
	Number, TokensBefore, TargetTokens, SummaryBytes int64
	Trigger, Step, Notice                            string
	HasNotice, HasSummaryBytes                       bool
	Valid                                            bool // its number fields are integers
	// SummaryFailed is its summary_failed ("" when absent), and SummaryFirst the fields of
	// summaryFirstFields it has.
	SummaryFailed string
	SummaryFirst  map[string]json.RawMessage
}

// summaryReply is one llm.response with summary: true; Counted when it has both counts.
type summaryReply struct {
	Line    int
	Counted bool
	Eval    int64
	Text    string
}

// compactionTrace is what parseTraceTrack keeps of a trace for checkCompaction.
type compactionTrace struct {
	Marks     []traceMark
	Compacts  []compactEvent
	Summaries []summaryReply
	// Total is run.end totals.compactions (nil when absent).
	Total *int64
}

// note records an event of the trace at line for checkCompaction.
func (c *compactionTrace) note(event string, v map[string]json.RawMessage, line int) {
	switch event {
	case "llm.request":
		if summaryFlag(v) {
			c.Marks = append(c.Marks, traceMark{line, markSummaryRequest})
		}
	case "llm.response":
		switch {
		case summaryFlag(v):
			s := summaryReply{Line: line, Text: field(v, "text")}
			var in int64
			s.Counted = !jsonNull(v["prompt_eval_count"]) && !jsonNull(v["eval_count"]) && json.Unmarshal(v["prompt_eval_count"], &in) == nil && json.Unmarshal(v["eval_count"], &s.Eval) == nil
			c.Summaries = append(c.Summaries, s)
			c.Marks = append(c.Marks, traceMark{line, markSummary})
		case string(v["context_full"]) == "true":
			c.Marks = append(c.Marks, traceMark{line, markFull})
		default:
			c.Marks = append(c.Marks, traceMark{line, markReply})
		}
	case "context.compact":
		e := compactEvent{Line: line, Trigger: field(v, "trigger"), Step: field(v, "step"), Notice: field(v, "notice")}
		_, e.HasNotice = v["notice"]
		_, e.HasSummaryBytes = v["summary_bytes"]
		e.SummaryFailed = field(v, "summary_failed")
		for _, k := range summaryFirstFields {
			if raw, ok := v[k]; ok {
				if e.SummaryFirst == nil {
					e.SummaryFirst = map[string]json.RawMessage{}
				}
				e.SummaryFirst[k] = raw
			}
		}
		var err error
		e.Number, err = count(v, "compaction")
		e.Valid = err == nil
		if e.TokensBefore, err = count(v, "tokens_before"); err != nil {
			e.Valid = false
		}
		if e.TargetTokens, err = count(v, "target_tokens"); err != nil {
			e.Valid = false
		}
		if e.HasSummaryBytes {
			if e.SummaryBytes, err = count(v, "summary_bytes"); err != nil {
				e.Valid = false
			}
		}
		c.Compacts = append(c.Compacts, e)
		c.Marks = append(c.Marks, traceMark{line, markCompact})
	case "tool.call", "tool.result":
		c.Marks = append(c.Marks, traceMark{line, markTool})
	case "harness.msg", "llm.reply_cut", "llm.malformed", "repair.start", "user.msg":
		c.Marks = append(c.Marks, traceMark{line, markMessage})
	case "run.end":
		c.Marks = append(c.Marks, traceMark{line, markEnd})
	}
}

// summaryFlag is an event's summary: true.
func summaryFlag(v map[string]json.RawMessage) bool {
	return string(bytes.TrimSpace(v["summary"])) == "true"
}

// compactionTotal reads run.end totals.compactions: nil when absent.
func compactionTotal(totals map[string]json.RawMessage) (*int64, error) {
	if _, present := totals["compactions"]; !present {
		return nil, nil
	}
	n, e := count(totals, "compactions")
	if e != nil {
		return nil, errors.New("invalid compactions total")
	}
	return &n, nil
}

// count is integer, but a missing key or null is an error too.
func count(raw map[string]json.RawMessage, key string) (int64, error) {
	if jsonNull(raw[key]) {
		return 0, errors.New("invalid " + key)
	}
	return integer(raw, key)
}

// checkCompaction checks a bench trace's compactions against the harness's rules. A harness
// without compaction rules may not compact, summarize or report a compaction count. On one
// with them:
//   - bench_rules.compaction is the harness's, exactly;
//   - totals.compactions is the number of context.compact events, at most max_compactions,
//     numbered 1, 2, ... in order, and never two without a reply that fit the window between;
//   - a "threshold" compaction claims tokens_before at or over the threshold, a
//     "context_full" one follows a reply (or a refused prompt) that filled the window with
//     nothing in between but a summary, and carries the frozen notice exactly when that reply
//     was dropped;
//   - a summary request is followed by its reply, a summary reply by its compaction (or, cut
//     off by a time limit, the end of the run), within summary_reply_cap; step "summarize"
//     follows a counted summary and its summary_bytes are the summary intro plus its text;
//   - a reply's prompt_eval_count is never below the previous reply's unless a compaction or
//     a message the harness added came between (templates may drop older thinking at a new
//     message);
//   - with summary_first (0.3.4-dev on), every compaction has the summary-first fields, well
//     formed (checkRefresh), and a step elide or elide_all says why the summary failed
//     (summary_failed), so it may follow a summary reply; without it, no compaction has them.
func checkCompaction(s score, rules benchRules, numCtx int64) error {
	c := s.Compaction
	var reported struct {
		Compaction json.RawMessage `json:"compaction"`
	}
	json.Unmarshal(s.Start["bench_rules"], &reported)
	r := rules.Compaction
	if r == nil {
		if len(reported.Compaction) != 0 || len(c.Compacts) != 0 || len(c.Summaries) != 0 || c.Total != nil || hasMark(c.Marks, markSummaryRequest) {
			return fmt.Errorf("bench run: harness %s has no context compaction", s.Harness)
		}
		return nil
	}
	var got compactionRules
	dec := json.NewDecoder(bytes.NewReader(reported.Compaction))
	dec.DisallowUnknownFields()
	if len(reported.Compaction) == 0 || dec.Decode(&got) != nil || !reflect.DeepEqual(got, *r) {
		return fmt.Errorf("bench run: bench_rules.compaction does not match harness %s", s.Harness)
	}
	n := int64(len(c.Compacts))
	if c.Total == nil || *c.Total != n {
		return fmt.Errorf("bench run: totals.compactions %s does not match the trace's %d context.compact events", optionalCount(c.Total), n)
	}
	if n > r.MaxCompactions {
		return fmt.Errorf("bench run: %d compactions, harness %s allows %d", n, s.Harness, r.MaxCompactions)
	}
	target := r.TargetPercent * numCtx / 100
	summaries := map[int]summaryReply{}
	for _, sr := range c.Summaries {
		if sr.Counted && sr.Eval > r.SummaryReplyCap {
			return fmt.Errorf("bench run: a summary's eval_count %d is over summary_reply_cap %d", sr.Eval, r.SummaryReplyCap)
		}
		summaries[sr.Line] = sr
	}
	compacts := map[int]compactEvent{}
	for i, e := range c.Compacts {
		if !e.Valid || e.Number != int64(i+1) {
			return fmt.Errorf("bench run: context.compact %d is not numbered %d or has a count that is not a whole number", i+1, i+1)
		}
		if e.TargetTokens != target {
			return fmt.Errorf("bench run: context.compact %d target_tokens %d is not %d", e.Number, e.TargetTokens, target)
		}
		if e.Step != "elide" && e.Step != "summarize" && e.Step != "elide_all" {
			return fmt.Errorf("bench run: context.compact %d step %q is not elide, summarize or elide_all", e.Number, e.Step)
		}
		if err := checkRefresh(e, r); err != nil {
			return err
		}
		switch e.Trigger {
		case "threshold":
			if e.TokensBefore*100 < r.ThresholdPercent*numCtx {
				return fmt.Errorf("bench run: context.compact %d at %d tokens is under the threshold of %d%% of %d", e.Number, e.TokensBefore, r.ThresholdPercent, numCtx)
			}
		case "context_full":
		default:
			return fmt.Errorf("bench run: context.compact %d trigger %q is not threshold or context_full", e.Number, e.Trigger)
		}
		compacts[e.Line] = e
	}
	// Walk the marks in order. replied: a reply that fit the window came since the last
	// compaction (or the run's start); last: the latest mark that is not part of a summary.
	replied := true
	last := traceMark{}
	for i, m := range c.Marks {
		next := traceMark{Kind: markEnd}
		if i+1 < len(c.Marks) {
			next = c.Marks[i+1]
		}
		switch m.Kind {
		case markSummaryRequest:
			if next.Kind != markSummary || next.Line != m.Line+1 {
				return errors.New("bench run: a summary request is not followed by its reply")
			}
			continue
		case markSummary:
			if i == 0 || c.Marks[i-1].Kind != markSummaryRequest {
				return errors.New("bench run: a summary reply has no summary request")
			}
			if next.Kind == markCompact && next.Line == m.Line+1 {
				continue
			}
			if !summaries[m.Line].Counted && next.Kind == markEnd {
				continue
			}
			return errors.New("bench run: a summary reply is not followed by its compaction")
		case markCompact:
			e := compacts[m.Line]
			if !replied {
				return fmt.Errorf("bench run: context.compact %d comes with no reply since the last one", e.Number)
			}
			prev := traceMark{}
			if i > 0 {
				prev = c.Marks[i-1]
			}
			summarized := prev.Kind == markSummary && prev.Line == m.Line-1
			if e.Step == "summarize" && (!summarized || !summaries[prev.Line].Counted) {
				return fmt.Errorf("bench run: context.compact %d step summarize has no summary reply", e.Number)
			}
			if e.Step == "elide" && summarized && !r.SummaryFirst {
				return fmt.Errorf("bench run: context.compact %d step elide follows a summary", e.Number)
			}
			if e.Step == "summarize" {
				want := int64(len(r.SummaryIntro + strings.TrimSpace(summaries[prev.Line].Text)))
				if !e.HasSummaryBytes || e.SummaryBytes != want {
					return fmt.Errorf("bench run: context.compact %d summary_bytes does not match the summary", e.Number)
				}
			}
			if e.Trigger == "context_full" {
				if last.Kind != markFull {
					return fmt.Errorf("bench run: context.compact %d trigger context_full does not follow a full reply", e.Number)
				}
				// A counted reply that filled the window is dropped and the model told so; a
				// prompt the engine refused had no reply to drop.
				dropped := fullReplyCounted(s.Replies, last.Line)
				if dropped != e.HasNotice || (dropped && e.Notice != r.noticeText(numCtx)) {
					return fmt.Errorf("bench run: context.compact %d notice is not the harness's", e.Number)
				}
			} else if e.HasNotice {
				return fmt.Errorf("bench run: context.compact %d trigger threshold carries a notice", e.Number)
			}
			replied = false
		case markReply:
			replied = true
		}
		last = m
	}
	return checkPromptDrops(s)
}

// checkRefresh checks a compaction's summary-first fields: on a harness without summary_first
// it may have none; on one with it, it has them all, with prestubbed a whole number,
// refresh_files {path, bytes} items, refresh_omitted paths (no path twice over the two),
// refresh_bytes a whole number that is 0 exactly when there are no files and no tests part
// and otherwise holds the files, and refresh_tests true or false; and summary_failed is one of
// the CLI's reasons exactly when the step is not summarize.
func checkRefresh(e compactEvent, r *compactionRules) error {
	if !r.SummaryFirst {
		if len(e.SummaryFirst) != 0 {
			return fmt.Errorf("bench run: context.compact %d has summary-first fields, which this harness does not write", e.Number)
		}
		return nil
	}
	bad := func(what string) error {
		return fmt.Errorf("bench run: context.compact %d %s", e.Number, what)
	}
	if len(e.SummaryFirst) != len(summaryFirstFields) {
		return bad("lacks a summary-first field (" + strings.Join(summaryFirstFields, ", ") + ")")
	}
	if n, err := count(e.SummaryFirst, "prestubbed"); err != nil || n < 0 {
		return bad("prestubbed is not a whole number")
	}
	var files []struct {
		Path  *string          `json:"path"`
		Bytes *json.RawMessage `json:"bytes"`
	}
	var omitted []string
	var tests bool
	if json.Unmarshal(e.SummaryFirst["refresh_files"], &files) != nil || files == nil ||
		json.Unmarshal(e.SummaryFirst["refresh_omitted"], &omitted) != nil || omitted == nil ||
		json.Unmarshal(e.SummaryFirst["refresh_tests"], &tests) != nil {
		return bad("refresh_files, refresh_omitted or refresh_tests is malformed")
	}
	total, err := count(e.SummaryFirst, "refresh_bytes")
	if err != nil || total < 0 {
		return bad("refresh_bytes is not a whole number")
	}
	seen := map[string]bool{}
	sum := int64(0)
	for _, f := range files {
		if f.Path == nil || f.Bytes == nil {
			return bad("refresh_files has an item without path or bytes")
		}
		n, err := count(map[string]json.RawMessage{"bytes": *f.Bytes}, "bytes")
		if *f.Path == "" || seen[*f.Path] || err != nil || n < 0 {
			return bad("refresh_files has an empty or repeated path or bytes that are not a whole number")
		}
		seen[*f.Path] = true
		sum += n
	}
	for _, p := range omitted {
		if p == "" || seen[p] {
			return bad("refresh_omitted has an empty or repeated path")
		}
		seen[p] = true
	}
	if (total == 0) != (len(files) == 0 && !tests) || total < sum {
		return bad("refresh_bytes does not match its files and tests part")
	}
	if failed := e.SummaryFailed != ""; failed != (e.Step != "summarize") || failed && !summaryFailures[e.SummaryFailed] {
		return bad(fmt.Sprintf("step %s with summary_failed %q", e.Step, e.SummaryFailed))
	}
	return nil
}

// fullReplyCounted is whether the reply at line has both counts (a reply the engine sent),
// not a prompt it refused.
func fullReplyCounted(replies []replyWindow, line int) bool {
	for _, r := range replies {
		if r.Line == line {
			return true
		}
	}
	return false
}

// checkPromptDrops: a reply's prompt (summaries aside) is the previous reply's prompt plus
// what came since, so it is never smaller unless the conversation was compacted or a new
// message let the chat template drop older thinking.
func checkPromptDrops(s score) error {
	marks := s.Compaction.Marks
	var prev *replyWindow
	for i := range s.Replies {
		r := &s.Replies[i]
		if r.Summary {
			continue
		}
		if prev != nil && r.Prompt < prev.Prompt && !marksBetween(marks, prev.Line, r.Line, markCompact, markMessage) {
			return fmt.Errorf("bench run: a reply's prompt_eval_count fell from %d to %d with no compaction between", prev.Prompt, r.Prompt)
		}
		prev = r
	}
	return nil
}

// marksBetween is whether a mark of one of kinds lies strictly between lines from and to.
func marksBetween(marks []traceMark, from, to int, kinds ...string) bool {
	for _, m := range marks {
		if m.Line > from && m.Line < to {
			for _, k := range kinds {
				if m.Kind == k {
					return true
				}
			}
		}
	}
	return false
}

func hasMark(marks []traceMark, kind string) bool {
	for _, m := range marks {
		if m.Kind == kind {
			return true
		}
	}
	return false
}

func optionalCount(n *int64) string {
	if n == nil {
		return "missing"
	}
	return fmt.Sprint(*n)
}

// compactionExempt are the replies that may go over the window under compaction: summaries,
// and a reply that filled it and was dropped by the compaction right after it.
func compactionExempt(s score) map[int]bool {
	exempt := map[int]bool{}
	c := s.Compaction
	for _, sr := range c.Summaries {
		exempt[sr.Line] = true
	}
	last := traceMark{}
	for _, m := range c.Marks {
		switch m.Kind {
		case markSummaryRequest, markSummary:
			continue
		case markCompact:
			if last.Kind == markFull {
				exempt[last.Line] = true
			}
		}
		last = m
	}
	return exempt
}
