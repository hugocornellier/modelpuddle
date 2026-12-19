package agent

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/compaction"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/tools"
)

// Summary-first compaction (bench harness 0.3.4-dev on, CompactionRules.SummaryFirst). The
// triggers, the compaction limit and the end of a run whose window fills right after a
// compaction are those of compact.go; what a compaction does differs:
//
//  1. summarize: the summary is asked for first, before any tool result is stubbed or any
//     thinking dropped. Only when the summary request and its reply cap do not fit the window
//     are the oldest tool results it would send stubbed, one at a time ("prestubbed").
//  2. elide, elide_all: when the summary fails, all but the last KeepToolResults tool results
//     are stubbed until the estimate is under the target, and when that is not enough every
//     result before the last reply.
//  3. refresh: then one message gives the current workspace contents of the files the run
//     edited and read (most recent first, each as a full read_file returns it) and the last
//     run_tests output, within RefreshPercent of the window and with the estimate after it
//     within RefreshCeilingPercent; the read_file results it makes redundant are stubbed.

// refreshLog is what the refresh draws from, over the run's whole history: the last
// successful edit_file and read_file of each workspace file (by a sequence number), which
// read_file call read which file, and the last run_tests output with its call.
type refreshLog struct {
	seq       int
	edited    map[string]int
	read      map[string]int
	readCalls map[string]string
	lastEdit  int
	tests     string
	testsCall string
	testsSeq  int
}

// noteTool records a tool call whose result, content, was just added to the conversation.
func (a *Agent) noteTool(name, id string, args map[string]any, res tools.Result, content string, err error) {
	if err != nil {
		return
	}
	l := &a.refreshLog
	switch name {
	case "read_file", "edit_file":
		raw, _ := args["path"].(string)
		path, e := a.Tools.WorkspacePath(raw)
		if e != nil || name == "edit_file" && !res.Edited {
			return
		}
		if l.edited == nil {
			l.edited, l.read, l.readCalls = map[string]int{}, map[string]int{}, map[string]string{}
		}
		l.seq++
		if name == "read_file" {
			l.read[path], l.readCalls[id] = l.seq, path
		} else {
			l.edited[path], l.lastEdit = l.seq, l.seq
		}
	case "run_tests":
		l.seq++
		l.tests, l.testsCall, l.testsSeq = content, id, l.seq
	}
}

// compactSummaryFirst is compact for rules with SummaryFirst: the summary, the fallback when
// it fails, then the refresh. base is the estimate of a.Messages as they are now; the
// estimate after it (with the refresh) is where the next one goes on from.
func (a *Agent) compactSummaryFirst(ctx context.Context, r *harness.CompactionRules, base, target int, rate float64, event map[string]any, start time.Time) error {
	est := base
	event["prestubbed"] = 0
	ok, summaryEvent, e := a.summarize(ctx, r, target, rate, &est)
	for k, v := range summaryEvent {
		event[k] = v
	}
	if e != nil {
		return e
	}
	step, stubbed, thinking := "summarize", 0, 0
	if ok {
		if est > target {
			// The kept replies alone are over the target: stub their results too, all but the
			// last reply's.
			stubbed, thinking = a.elide(r, 0, target, rate, &est)
		}
	} else {
		step = "elide"
		stubbed, thinking = a.elide(r, r.KeepToolResults, target, rate, &est)
		if est > target {
			step = "elide_all"
			s, t := a.elide(r, 0, 0, rate, &est)
			stubbed, thinking = stubbed+s, thinking+t
		}
	}
	fields, refreshed := a.refresh(ctx, r, rate, &est)
	for k, v := range fields {
		event[k] = v
	}
	a.Compactions++
	a.compacted = true
	if a.ctxPrompt > 0 {
		// The estimate goes on from est, at the same rate: the next estimate is est plus
		// what is added after this point, the refresh included in est.
		a.ctxEval, a.replyAt = est-a.ctxPrompt, len(a.Messages)
	}
	event["step"], event["tokens_after_est"], event["stubbed"], event["thinking_dropped"] = step, est, stubbed+refreshed, thinking
	event["duration_ms"] = time.Since(start).Milliseconds()
	return a.Trace.Event("context.compact", event)
}

// refreshFile is a file in the refresh: its path, its contents as read_file gives them, and
// what stubbing its read_file results in the conversation saves.
type refreshFile struct {
	path, text string
	saving     int
}

// refresh adds the refresh message, when there is anything to put in it, stubs the read_file
// results of the files it holds and adds its size to est. It reports the context.compact
// fields of the refresh and how many results it stubbed.
func (a *Agent) refresh(ctx context.Context, r *harness.CompactionRules, rate float64, est *int) (map[string]any, int) {
	l := &a.refreshLog
	var files []refreshFile
	for _, path := range refreshCandidates(l) {
		res, e := a.Tools.Call(ctx, "read_file", map[string]any{"path": path})
		if e != nil {
			continue // missing or unreadable now
		}
		f := refreshFile{path: path, text: res.Output}
		for _, m := range a.Messages {
			if m.Role == "tool" && l.readCalls[m.ToolCallID] == path {
				f.saving += compaction.StubSaving(r, m.Content, rate)
			}
		}
		files = append(files, f)
	}
	tests := ""
	if l.testsCall != "" && !a.unstubbedResult(r, l.testsCall) {
		head := r.RefreshTests
		if l.lastEdit > l.testsSeq {
			head = r.RefreshTestsStale
		}
		tests = head + "\n" + l.tests
	}
	limit := r.RefreshPercent * a.Config.NumCtx / 100
	ceiling := r.RefreshCeilingPercent * a.Config.NumCtx / 100
	fits := func(chosen []refreshFile, omitted []string, tests string) bool {
		n := compaction.TokensFor(len(refreshText(r, chosen, omitted, tests)), rate)
		saved := 0
		for _, f := range chosen {
			saved += f.saving
		}
		return n <= limit && *est+n-saved <= ceiling
	}
	// The omitted line is not known until every file is tried, so each try counts it as if
	// every file not taken so far were left out: the message only gets shorter from there.
	if tests != "" && !fits(nil, refreshPaths(files), tests) {
		tests = ""
	}
	var chosen []refreshFile
	omitted := []string{}
	for i, f := range files {
		try := append(chosen[:len(chosen):len(chosen)], f)
		if fits(try, append(append([]string{}, omitted...), refreshPaths(files[i+1:])...), tests) {
			chosen = try
		} else {
			omitted = append(omitted, f.path)
		}
	}
	listed := []map[string]any{}
	for _, f := range chosen {
		listed = append(listed, map[string]any{"path": f.path, "bytes": len(f.text)})
	}
	fields := map[string]any{"refresh_files": listed, "refresh_omitted": omitted, "refresh_bytes": 0, "refresh_tests": tests != ""}
	if len(chosen) == 0 && tests == "" {
		return fields, 0
	}
	in := map[string]bool{}
	saved := 0
	for _, f := range chosen {
		in[f.path] = true
		saved += f.saving
	}
	stubbed := 0
	for i := range a.Messages {
		m := &a.Messages[i]
		if p, ok := l.readCalls[m.ToolCallID]; m.Role == "tool" && ok && in[p] && compaction.StubSaving(r, m.Content, rate) > 0 {
			m.Content = r.StubText(len(m.Content))
			stubbed++
		}
	}
	msg := api.Message{Role: "user", Content: refreshText(r, chosen, omitted, tests)}
	a.Messages = append(a.Messages, msg)
	*est += compaction.TokensFor(compaction.MessageBytes(msg), rate) - saved
	fields["refresh_bytes"] = len(msg.Content)
	return fields, stubbed
}

// refreshCandidates are the files the refresh may hold, each once: those edited, most
// recently edited first, then those only read, most recently read first.
func refreshCandidates(l *refreshLog) []string {
	byLast := func(m map[string]int, skip map[string]int) []string {
		var paths []string
		for p := range m {
			if _, ok := skip[p]; !ok {
				paths = append(paths, p)
			}
		}
		sort.Slice(paths, func(i, j int) bool { return m[paths[i]] > m[paths[j]] })
		return paths
	}
	return append(byLast(l.edited, nil), byLast(l.read, l.edited)...)
}

// refreshPaths are the paths of files.
func refreshPaths(files []refreshFile) []string {
	paths := []string{}
	for _, f := range files {
		paths = append(paths, f.path)
	}
	return paths
}

// refreshText is the refresh message: the intro, a blank line, each file under its
// "=== path ===" line, the omitted line if any, then the tests part, a blank line apart.
func refreshText(r *harness.CompactionRules, files []refreshFile, omitted []string, tests string) string {
	parts := []string{r.RefreshIntro}
	for _, f := range files {
		parts = append(parts, "=== "+f.path+" ===\n"+f.text)
	}
	if len(omitted) > 0 {
		parts = append(parts, r.OmittedText(omitted))
	}
	if tests != "" {
		parts = append(parts, tests)
	}
	return strings.Join(parts, "\n\n")
}

// unstubbedResult says whether the tool result of call id is still in the conversation whole.
func (a *Agent) unstubbedResult(r *harness.CompactionRules, id string) bool {
	for _, m := range a.Messages {
		if m.Role == "tool" && m.ToolCallID == id && !r.IsStub(m.Content) {
			return true
		}
	}
	return false
}
