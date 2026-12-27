package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/compaction"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/ollama"
	"modelpuddle.com/puddle/internal/tools"
	"modelpuddle.com/puddle/internal/trace"
)

// Tests of the summary-first compaction of bench harness 0.3.4-dev (refresh.go).

// op034 is one tool round of a test conversation: read_file and edit_file write text to path
// in the workspace first (read_file's result is then what the tool returns), run_tests and
// list_files return text.
type op034 struct{ tool, path, text string }

func read034(path, text string) op034 { return op034{"read_file", path, text} }
func edit034(path, text string) op034 { return op034{"edit_file", path, text} }
func tests034(output string) op034    { return op034{"run_tests", "", output} }
func filler034(n int) op034           { return op034{"list_files", "", strings.Repeat("f", n)} }
func source034(tag string, n int) string {
	var b strings.Builder
	for i := 0; b.Len() < n; i++ {
		fmt.Fprintf(&b, "export const %s%d = %d\n", tag, i, i)
	}
	return b.String()
}

// agent034 is a 0.3.4-dev bench agent on a workspace of its own, with the conversation of
// ops after the system prompt and the task, recorded as the agent records real tool calls.
// The engine's counts make the rate exactly one token a byte, with eval more tokens on top
// (no message has thinking, so every estimate is exact).
func agent034(t *testing.T, numCtx, eval int, f *fakeEngine, ops ...op034) *Agent {
	t.Helper()
	a := manualAgentAt(t, 0, 0, numCtx, 1<<30, f, "0.3.4-dev")
	if !a.Config.Bench.Compaction.SummaryFirst {
		t.Fatal("0.3.4-dev rules without summary_first")
	}
	ws := t.TempDir()
	a.Tools = tools.Runner{Workspace: ws, RunDir: a.RunDir, Config: a.Config}
	for i, o := range ops {
		id := fmt.Sprintf("call_%d_1", i+1)
		args := map[string]any{}
		if o.path != "" {
			args["path"] = o.path
			if err := os.MkdirAll(filepath.Dir(filepath.Join(ws, o.path)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(ws, o.path), []byte(o.text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		res := tools.Result{Output: o.text}
		switch o.tool {
		case "read_file":
			var err error
			if res, err = a.Tools.Call(context.Background(), "read_file", args); err != nil {
				t.Fatal(err)
			}
		case "edit_file":
			res = tools.Result{Output: "Edited " + o.path + ".", Edited: true}
		}
		a.Messages = append(a.Messages,
			api.Message{Role: "assistant", ToolCalls: []api.ToolCall{{ID: id, Function: api.ToolCallFunction{Name: o.tool}}}},
			api.Message{Role: "tool", ToolName: o.tool, ToolCallID: id, Content: res.Output})
		a.noteTool(o.tool, id, args, res, res.Output, nil)
	}
	a.noteSent()
	a.noteCounted(a.sentBytes, eval, true)
	a.replyAt = len(a.Messages)
	return a
}

// summaryEngine answers every request with the summary text.
func summaryEngine(text string) *fakeEngine {
	return &fakeEngine{reply: func(n int, req map[string]any, size int) (string, int) {
		return chatLine(text, "", size, 40, "stop"), 0
	}}
}

// compact034 makes one threshold compaction of a's conversation as it stands and returns its
// context.compact event (the trace is closed after it).
func compact034(t *testing.T, a *Agent) map[string]any {
	t.Helper()
	now := a.contextNow()
	if err := a.compact(context.Background(), "threshold", now, now, nil); err != nil {
		t.Fatal(err)
	}
	pairingValid(t, a)
	a.Trace.Close()
	events := eventsOf(readTrace(t, a), "context.compact")
	if len(events) != 1 {
		t.Fatalf("%d context.compact events", len(events))
	}
	return events[0]
}

// current is path's contents as read_file gives them now.
func current(t *testing.T, a *Agent, path string) string {
	t.Helper()
	res, err := a.Tools.Call(context.Background(), "read_file", map[string]any{"path": path})
	if err != nil {
		t.Fatal(err)
	}
	return res.Output
}

// refreshFiles is a context.compact event's refresh_files as "path:bytes".
func refreshFiles(e map[string]any) []string {
	var out []string
	for _, f := range e["refresh_files"].([]any) {
		m := f.(map[string]any)
		out = append(out, fmt.Sprintf("%s:%v", m["path"], m["bytes"]))
	}
	return out
}

func roles(ms []api.Message) string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Role)
	}
	return strings.Join(out, ",")
}

// 1. Under 0.3.4-dev the summary comes first: its request holds every old tool result whole
// and the earlier replies' thinking. Under 0.3.3-dev the same conversation is stubbed first
// and the summary request holds the stubs, without the thinking stubbing dropped.
func TestCompaction034SummaryFirst(t *testing.T) {
	const numCtx, size = 120000, 15000
	sent := func(version string) (map[string]any, []map[string]any) {
		f := summaryEngine("Root cause in src/api.ts; nothing changed yet.")
		a := manualAgentAt(t, 6, size, numCtx, 90*numCtx/100, f, version)
		if err := a.maybeCompact(context.Background()); err != nil || a.Compactions != 1 || len(f.bodies) != 1 {
			t.Fatalf("%s: err %v, %d compactions, %d requests", version, err, a.Compactions, len(f.bodies))
		}
		var msgs []map[string]any
		for _, m := range f.bodies[0]["messages"].([]any) {
			msgs = append(msgs, m.(map[string]any))
		}
		a.Trace.Close()
		return eventsOf(readTrace(t, a), "context.compact")[0], msgs
	}
	e, msgs := sent("0.3.4-dev")
	if e["step"] != "summarize" || e["prestubbed"] != float64(0) || e["stubbed"] != float64(0) || e["thinking_dropped"] != float64(0) {
		t.Fatalf("0.3.4-dev context.compact: %v", e)
	}
	results, thinking := 0, 0
	for _, m := range msgs {
		if m["role"] == "tool" {
			if len(m["content"].(string)) != size {
				t.Fatalf("0.3.4-dev summary request holds a stub: %q", m["content"])
			}
			results++
		}
		if m["role"] == "assistant" && m["thinking"] != nil && m["thinking"] != "" {
			thinking++
		}
	}
	if results != 4 || thinking != 4 {
		t.Fatalf("0.3.4-dev summary request: %d whole results and %d replies with thinking, want 4 and 4", results, thinking)
	}
	e, msgs = sent("0.3.3-dev")
	if e["step"] != "summarize" || e["stubbed"] != float64(2) {
		t.Fatalf("0.3.3-dev context.compact: %v", e)
	}
	stubs := 0
	for _, m := range msgs {
		if m["role"] == "tool" && benchRules033Stub(m["content"].(string)) {
			stubs++
		}
	}
	if stubs != 2 {
		t.Fatalf("0.3.3-dev summary request holds %d stubs, want 2", stubs)
	}
}

func benchRules033Stub(s string) bool {
	return strings.HasPrefix(s, "[output dropped to save context: ")
}

// 2. After a summary the conversation is the system prompt, the task, the summary, the kept
// replies and then the refresh: the files edited (newest edit first) then those only read
// (newest read first), each once, with their current contents.
func TestCompaction034RefreshAfterSummary(t *testing.T) {
	const numCtx = 100000
	f := summaryEngine("Fixed a and b.")
	a := agent034(t, numCtx, 0, f,
		read034("src/a.ts", source034("a", 2000)), read034("src/b.ts", source034("b", 2000)),
		read034("src/c.ts", source034("c", 2000)), read034("src/d.ts", source034("d", 2000)),
		read034("src/a.ts", source034("a", 2000)),
		edit034("src/a.ts", source034("aEdited", 2100)), edit034("src/b.ts", source034("bEdited", 2100)),
		filler034(25000), filler034(25000), filler034(500), filler034(500))
	r := a.Config.Bench.Compaction
	tail := append([]api.Message{}, a.Messages[len(a.Messages)-4:]...)
	e := compact034(t, a)
	if got := roles(a.Messages); got != "system,user,user,assistant,tool,assistant,tool,user" {
		t.Fatalf("rebuilt conversation: %s", got)
	}
	if a.Messages[1].Content != "Fix the bug." || a.Messages[2].Content != r.SummaryIntro+"Fixed a and b." {
		t.Fatalf("task %q, carrier %q", a.Messages[1].Content, a.Messages[2].Content)
	}
	for i, m := range a.Messages[3:7] {
		if m.ToolCallID != tail[i].ToolCallID || m.Content != tail[i].Content {
			t.Fatalf("kept message %d changed", i)
		}
	}
	var want []string
	for _, p := range []string{"src/b.ts", "src/a.ts", "src/d.ts", "src/c.ts"} {
		want = append(want, "=== "+p+" ===\n"+current(t, a, p))
	}
	refresh := a.Messages[7].Content
	if refresh != r.RefreshIntro+"\n\n"+strings.Join(want, "\n\n") {
		t.Fatalf("refresh message:\n%s", refresh)
	}
	if !strings.Contains(refresh, "aEdited0") || strings.Contains(refresh, "export const a0 ") || strings.Count(refresh, "=== src/a.ts ===") != 1 {
		t.Fatal("src/a.ts is not in the refresh once, with its edited contents")
	}
	files := refreshFiles(e)
	if len(files) != 4 || !strings.HasPrefix(files[0], "src/b.ts:") || !strings.HasPrefix(files[3], "src/c.ts:") || files[1] != fmt.Sprintf("src/a.ts:%d", len(current(t, a, "src/a.ts"))) {
		t.Fatalf("refresh_files %v", files)
	}
	if e["step"] != "summarize" || e["prestubbed"] != float64(0) || e["refresh_bytes"] != float64(len(refresh)) || e["refresh_tests"] != false || len(e["refresh_omitted"].([]any)) != 0 {
		t.Fatalf("context.compact: %v", e)
	}
}

// 3. The budget: a file that does not fit within refresh_percent of the window is named on
// the omitted line and a later, smaller one still goes in; and with the estimate near the
// ceiling, files go in only while the estimate after the refresh stays under it.
func TestCompaction034RefreshBudget(t *testing.T) {
	const numCtx = 60000 // refresh limit 15,000 tokens, ceiling 39,000
	limit, ceiling := 25*numCtx/100, 65*numCtx/100
	a := agent034(t, numCtx, 0, summaryEngine("Summary."),
		read034("src/small.ts", source034("s", 1500)), read034("src/other.ts", source034("o", 1500)),
		read034("src/big.ts", source034("b", 15000)), edit034("src/big.ts", source034("big", 16500)),
		filler034(12000), filler034(300), filler034(300))
	r := a.Config.Bench.Compaction
	if n := len(current(t, a, "src/big.ts")); n <= limit {
		t.Fatalf("src/big.ts reads as %d bytes, not over the limit", n)
	}
	e := compact034(t, a)
	refresh := a.Messages[len(a.Messages)-1].Content
	if files := refreshFiles(e); len(files) != 2 || !strings.HasPrefix(files[0], "src/other.ts:") || !strings.HasPrefix(files[1], "src/small.ts:") {
		t.Fatalf("refresh_files %v", files)
	}
	if omitted := e["refresh_omitted"].([]any); len(omitted) != 1 || omitted[0] != "src/big.ts" {
		t.Fatalf("refresh_omitted %v", omitted)
	}
	if !strings.HasSuffix(refresh, "\n\n"+r.OmittedText([]string{"src/big.ts"})) || strings.Contains(refresh, "=== src/big.ts ===") {
		t.Fatalf("refresh message ends %q", refresh[max(0, len(refresh)-200):])
	}
	if est := int(e["tokens_after_est"].(float64)); est > ceiling || len(refresh) > limit {
		t.Fatalf("estimate %d (ceiling %d), refresh %d bytes (limit %d)", est, ceiling, len(refresh), limit)
	}

	// Near the ceiling: 26,000 tokens the compaction cannot remove (the last reply) leave
	// room for one of the three 6,000-byte files, though the limit would take two.
	a = agent034(t, numCtx, 26000, summaryEngine("Summary."),
		read034("src/f1.ts", source034("p", 6000)), read034("src/f2.ts", source034("q", 6000)),
		read034("src/f3.ts", source034("r", 6000)), filler034(300), filler034(300))
	e = compact034(t, a)
	est := int(e["tokens_after_est"].(float64))
	files, omitted := refreshFiles(e), e["refresh_omitted"].([]any)
	if len(files) != 1 || !strings.HasPrefix(files[0], "src/f3.ts:") || len(omitted) != 2 || omitted[0] != "src/f2.ts" || omitted[1] != "src/f1.ts" {
		t.Fatalf("near the ceiling: refresh_files %v, omitted %v (estimate %d)", files, omitted, est)
	}
	next := len("=== src/f2.ts ===\n" + current(t, a, "src/f2.ts"))
	if est > ceiling || est+next <= ceiling || int(e["refresh_bytes"].(float64))+next > limit {
		t.Fatalf("estimate %d with the refresh, %d more for the next file: the ceiling %d, not the limit %d, must be what left it out", est, next, ceiling, limit)
	}
}

// 4. The tests part: the last run_tests output under refresh_tests, or refresh_tests_stale
// when a file was edited after it; none when its result is still in the conversation or
// run_tests never ran.
func TestCompaction034RefreshTests(t *testing.T) {
	const numCtx = 100000
	a0 := "export const a = 1\n"
	for _, tc := range []struct {
		name  string
		ops   []op034
		tests string // the tests part's header, "" for none
		file  string // src/a.ts's contents in the refresh
	}{
		{"present", []op034{read034("src/a.ts", a0), tests034("3 passed"), filler034(60000), filler034(200), filler034(200)}, "Output of your last run_tests call:", "1: export const a = 1"},
		{"stale", []op034{read034("src/a.ts", a0), tests034("3 passed"), edit034("src/a.ts", "export const a = 2\n"), filler034(60000), filler034(200), filler034(200)}, "Output of your last run_tests call (you edited files after it):", "1: export const a = 2"},
		{"still in the conversation", []op034{read034("src/a.ts", a0), filler034(60000), tests034("3 passed"), filler034(200)}, "", "1: export const a = 1"},
		{"never ran", []op034{read034("src/a.ts", a0), filler034(60000), filler034(200), filler034(200)}, "", "1: export const a = 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := agent034(t, numCtx, 0, summaryEngine("Summary."), tc.ops...)
			r := a.Config.Bench.Compaction
			e := compact034(t, a)
			want := r.RefreshIntro + "\n\n=== src/a.ts ===\n" + tc.file
			if tc.tests != "" {
				want += "\n\n" + tc.tests + "\n3 passed"
			}
			if got := a.Messages[len(a.Messages)-1].Content; got != want {
				t.Fatalf("refresh message:\n%s\nwant:\n%s", got, want)
			} else if tc.name == "present" {
				t.Logf("refresh message (%d bytes):\n%s", len(got), got)
			}
			if e["refresh_tests"] != (tc.tests != "") {
				t.Fatalf("refresh_tests %v", e["refresh_tests"])
			}
		})
	}
}

// 5. The read_file results of the files the refresh holds are stubbed, kept replies' too;
// a file left out keeps its result, and other results stay as they are.
func TestCompaction034StubsRefreshedReads(t *testing.T) {
	const numCtx = 64000 // refresh limit 16,000
	a := agent034(t, numCtx, 0, summaryEngine("Summary."),
		read034("src/a.ts", source034("a", 1500)), filler034(18000),
		read034("src/big.ts", source034("b", 16500)), read034("src/a.ts", source034("a", 1500)))
	r := a.Config.Bench.Compaction
	big := current(t, a, "src/big.ts")
	e := compact034(t, a)
	if files := refreshFiles(e); len(files) != 1 || !strings.HasPrefix(files[0], "src/a.ts:") || e["refresh_omitted"].([]any)[0] != "src/big.ts" {
		t.Fatalf("refresh_files %v, omitted %v", files, e["refresh_omitted"])
	}
	kept := toolContents(a)
	if len(kept) != 2 || kept[0] != big || kept[1] != r.StubText(len(current(t, a, "src/a.ts"))) {
		t.Fatalf("kept results: %d bytes and %q", len(kept[0]), kept[1][:min(len(kept[1]), 80)])
	}
	if e["stubbed"] != float64(1) {
		t.Fatalf("context.compact: %v", e)
	}
}

// 6. When the summary request and its reply cap do not fit the window, the oldest results
// it sends are stubbed only until they do, and prestubbed counts them; when even that cannot
// make room, the summary fails ("no room") and the fallback runs.
func TestCompaction034PrestubsOnlyWhenNoRoom(t *testing.T) {
	const numCtx, size = 40000, 6000
	f := summaryEngine("Summary.")
	a := agent034(t, numCtx, 0, f, filler034(size), filler034(size), filler034(size), filler034(size), filler034(size), filler034(200), filler034(200))
	r := a.Config.Bench.Compaction
	e := compact034(t, a)
	n := int(e["prestubbed"].(float64))
	if len(f.bodies) != 1 || e["step"] != "summarize" || n < 1 || n > 4 {
		t.Fatalf("%d requests, context.compact: %v", len(f.bodies), e)
	}
	var results []string
	for _, m := range f.bodies[0]["messages"].([]any) {
		if m := m.(map[string]any); m["role"] == "tool" {
			results = append(results, m["content"].(string))
		}
	}
	for i, c := range results {
		if (i < n) != (c == r.StubText(size)) {
			t.Fatalf("summary request result %d: %q (prestubbed %d)", i+1, c[:min(len(c), 60)], n)
		}
	}
	// The request fits with n stubs and would not with one fewer.
	sendEst := requestBytes(f.bodies[0]) + a.toolsBytes()
	if sendEst+r.SummaryReplyCap > numCtx || sendEst+size-len(r.StubText(size))+r.SummaryReplyCap <= numCtx {
		t.Fatalf("summary request %d tokens with %d stubs: not the fewest that fit", sendEst, n)
	}

	// 38,000 tokens nothing can remove: the request never fits.
	f = summaryEngine("Summary.")
	a = agent034(t, 48000, 38000, f, filler034(1000), filler034(1000), filler034(1000), filler034(200), filler034(200))
	e = compact034(t, a)
	if len(f.bodies) != 0 || e["summary_failed"] != "no room" || e["prestubbed"] != float64(3) || e["step"] != "elide_all" {
		t.Fatalf("%d requests, context.compact: %v", len(f.bodies), e)
	}
}

// 7. A failed summary (cut, empty, or a prompt the engine refuses) falls back to stubbing,
// elide or elide_all, and the refresh message is still added.
func TestCompaction034FailedSummaryFallsBackThenRefreshes(t *testing.T) {
	const numCtx = 100000
	for _, tc := range []struct {
		name, line, reason, step string
		status, kept             int
	}{
		{"cut", chatLine("Root cause", "", 30000, 8192, "length"), "cut", "elide", 0, 1000},
		{"empty", chatLine("  ", "", 30000, 12, "stop"), "empty", "elide", 0, 1000},
		{"refused", `{"error":"the prompt is longer than the context length"}`, "no room", "elide", http.StatusBadRequest, 1000},
		{"cut, the kept results over the target", chatLine("Root cause", "", 30000, 8192, "length"), "cut", "elide_all", 0, 15000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeEngine{reply: func(int, map[string]any, int) (string, int) { return tc.line, tc.status }}
			a := agent034(t, numCtx, 0, f,
				read034("src/a.ts", source034("a", 2000)), read034("src/b.ts", source034("b", 2000)), filler034(40000),
				filler034(tc.kept), filler034(tc.kept), filler034(tc.kept), filler034(tc.kept))
			r := a.Config.Bench.Compaction
			e := compact034(t, a)
			if len(f.bodies) != 1 || e["summary_failed"] != tc.reason || e["step"] != tc.step {
				t.Fatalf("%d requests, context.compact: %v", len(f.bodies), e)
			}
			if got := roles(a.Messages); got != "system,user"+strings.Repeat(",assistant,tool", 7)+",user" {
				t.Fatalf("conversation after the fallback: %s", got)
			}
			want := r.RefreshIntro + "\n\n=== src/b.ts ===\n" + current(t, a, "src/b.ts") + "\n\n=== src/a.ts ===\n" + current(t, a, "src/a.ts")
			if got := a.Messages[len(a.Messages)-1].Content; got != want {
				t.Fatalf("refresh message starts %q", got[:min(len(got), 200)])
			}
			if files := refreshFiles(e); len(files) != 2 || e["refresh_bytes"] != float64(len(want)) {
				t.Fatalf("context.compact: %v", e)
			}
			if est := int(e["tokens_after_est"].(float64)); est != compaction.MessagesBytes(a.Messages)+a.toolsBytes() {
				t.Fatalf("estimate %d, conversation %d", est, compaction.MessagesBytes(a.Messages)+a.toolsBytes())
			}
		})
	}
}

// 8. A reply that fills the window is dropped; the compaction summarizes, adds the refresh,
// and the notice (with its 0.3.4-dev text) comes last, right before the next request.
func TestCompaction034FullReplySummaryRefreshNotice(t *testing.T) {
	const numCtx = 60000
	f := &fakeEngine{reply: func(n int, req map[string]any, size int) (string, int) {
		if _, tools := req["tools"]; !tools {
			return chatLine("Read src/api.ts three times.", "", size, 40, "stop"), 0
		}
		if n <= 3 {
			return chatLine("", readCall, size, 20, "stop"), 0
		}
		return chatLine("", readCall, size, numCtx-size, "length"), 0
	}}
	a := benchAgentAt(t, f, numCtx, "0.3.4-dev")
	err := a.HarnessTurn(context.Background(), "preset", "Fix the bug.")
	if !errors.Is(err, ErrContextFull) || a.Compactions != 1 || len(f.bodies) != 6 {
		t.Fatalf("err %v, %d compactions, %d requests", err, a.Compactions, len(f.bodies))
	}
	r := a.Config.Bench.Compaction
	notice := r.NoticeText(numCtx)
	if !strings.Contains(notice, "Room was made by shortening the older part of the conversation.") {
		t.Fatalf("notice %q", notice)
	}
	msgs := f.bodies[5]["messages"].([]any)
	at := func(i int) map[string]any { return msgs[(i+len(msgs))%len(msgs)].(map[string]any) }
	if at(-1)["role"] != "user" || at(-1)["content"] != notice {
		t.Fatalf("the request after the compaction ends with %v", at(-1))
	}
	refresh, _ := at(-2)["content"].(string)
	if at(-2)["role"] != "user" || !strings.HasPrefix(refresh, r.RefreshIntro+"\n\n=== src/api.ts ===\n1: ") || strings.Count(refresh, "===") != 2 {
		t.Fatalf("the refresh is not right before the notice: %v", at(-2))
	}
	if at(2)["content"] != r.SummaryIntro+"Read src/api.ts three times." {
		t.Fatalf("message 3 is %v, want the summary", at(2))
	}
	for _, m := range msgs {
		if m := m.(map[string]any); m["role"] == "tool" && !r.IsStub(m["content"].(string)) {
			t.Fatalf("a read of src/api.ts is still whole after the refresh: %v", m)
		}
	}
	events := traceEvents(t, a)
	e := eventsOf(events, "context.compact")[0]
	if e["trigger"] != "context_full" || e["step"] != "summarize" || e["notice"] != notice || len(refreshFiles(e)) != 1 || e["refresh_bytes"] != float64(len(refresh)) {
		t.Fatalf("context.compact: %v", e)
	}
}

// 9. Under 0.3.4-dev compaction starts at 80% of the window, not one token below; under
// 0.3.3-dev 80% is not enough, 90% is.
func TestCompaction034TriggersAt80Percent(t *testing.T) {
	const numCtx = 100000
	at := func(tokens int) *Agent {
		ops := []op034{filler034(3000), filler034(3000), filler034(3000), filler034(3000), filler034(200), filler034(200)}
		a := agent034(t, numCtx, 0, summaryEngine("Summary."), ops...)
		a.noteCounted(a.sentBytes, tokens-a.sentBytes, true)
		return a
	}
	for _, tc := range []struct {
		tokens, want int
	}{{80*numCtx/100 - 1, 0}, {80 * numCtx / 100, 1}} {
		a := at(tc.tokens)
		if err := a.maybeCompact(context.Background()); err != nil || a.Compactions != tc.want {
			t.Fatalf("0.3.4-dev at %d tokens: err %v, %d compactions", tc.tokens, err, a.Compactions)
		}
	}
	for _, tc := range []struct {
		tokens, want int
	}{{80 * numCtx / 100, 0}, {90*numCtx/100 - 1, 0}, {90 * numCtx / 100, 1}} {
		a := manualAgent(t, 10, 7000, numCtx, tc.tokens, nil)
		if err := a.maybeCompact(context.Background()); err != nil || a.Compactions != tc.want {
			t.Fatalf("0.3.3-dev at %d tokens: err %v, %d compactions", tc.tokens, err, a.Compactions)
		}
	}
}

// 10. The estimate after a compaction counts the refresh message: it is the conversation's
// exact size, it grows with what is added, and the next compaction starts exactly when the
// conversation reaches the threshold again.
func TestCompaction034EstimateCountsRefresh(t *testing.T) {
	const numCtx = 100000
	a := agent034(t, numCtx, 0, summaryEngine("Summary."),
		read034("src/a.ts", source034("a", 8000)), read034("src/b.ts", source034("b", 8000)),
		filler034(30000), filler034(200), filler034(200))
	now := a.contextNow()
	if err := a.compact(context.Background(), "threshold", now, now, nil); err != nil {
		t.Fatal(err)
	}
	size := func() int { return compaction.MessagesBytes(a.Messages) + a.toolsBytes() }
	refresh := a.Messages[len(a.Messages)-1]
	if refresh.Role != "user" || len(refresh.Content) < 16000 {
		t.Fatalf("no refresh message: %d bytes", len(refresh.Content))
	}
	if a.contextNow() != size() {
		t.Fatalf("estimate %d after the compaction, conversation %d", a.contextNow(), size())
	}
	// The next reply and enough of a tool round to stand one token under the threshold.
	a.compacted = false
	threshold := 80 * numCtx / 100
	a.Messages = append(a.Messages, api.Message{Role: "assistant", ToolCalls: []api.ToolCall{{ID: "call_9_1", Function: api.ToolCallFunction{Name: "list_files"}}}})
	pad := threshold - 1 - size() - len("list_files")
	a.Messages = append(a.Messages, api.Message{Role: "tool", ToolName: "list_files", ToolCallID: "call_9_1", Content: strings.Repeat("g", pad)})
	if a.contextNow() != threshold-1 {
		t.Fatalf("estimate %d, want %d", a.contextNow(), threshold-1)
	}
	if err := a.maybeCompact(context.Background()); err != nil || a.Compactions != 1 {
		t.Fatalf("one token under the threshold: err %v, %d compactions", err, a.Compactions)
	}
	a.Messages[len(a.Messages)-1].Content += "g"
	if err := a.maybeCompact(context.Background()); err != nil || a.Compactions != 2 {
		t.Fatalf("at the threshold: err %v, %d compactions", err, a.Compactions)
	}
	a.Trace.Close()
	events := eventsOf(readTrace(t, a), "context.compact")
	if len(events) != 2 || events[1]["tokens_before"] != float64(threshold) {
		t.Fatalf("context.compact events: %v", events)
	}
}

// 11. 0.3.3-dev's run.start bench_rules are byte for byte what they were at 753397c.
func TestBench033RunStartRulesAreFrozen(t *testing.T) {
	f := &fakeEngine{reply: func(int, map[string]any, int) (string, int) { return chatLine("Done.", "", 10, 2, "stop"), 0 }}
	a := benchAgent(t, f, 16384)
	b, err := os.ReadFile(filepath.Join(a.RunDir, "trace.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		if !strings.Contains(line, `"event":"run.start"`) {
			continue
		}
		var start map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &start); err != nil || start["bench_rules"] == nil {
			t.Fatalf("run.start has no bench_rules: %v", err)
		}
		if rules := string(start["bench_rules"]); rules != bench033Rules {
			t.Fatalf("0.3.3-dev bench_rules changed:\n%s", rules)
		}
		return
	}
	t.Fatal("no run.start")
}

// 13. End to end: a 0.3.4-dev bench run on abc-001 (its 65,536-token window, as the server
// pins it) compacts with a summary, or with the fallback when the summary is cut, and writes
// a trace that passes the trace checks. With PUDDLE_COMPACT034_FIXTURES set to a folder, the
// traces are copied there: they are the server's fixtures in server/testdata, which
// TestBench034FixtureTraces checks with the server's own checks.
func TestCompaction034TraceFixtures(t *testing.T) {
	for _, tc := range []struct {
		name, summary string
		eval          int
		done, reason  string
		step          string
	}{
		{"summarize", "Read package-lock.json and src/useProfile.ts; fixed the effect's dependency to [userId].", 60, "stop", "", "summarize"},
		{"fallback", "The task", 8192, "length", "cut", "elide_all"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := []string{
				`[{"function":{"name":"read_file","arguments":{"path":"package-lock.json"}}}]`,
				`[{"function":{"name":"read_file","arguments":{"path":"src/useProfile.ts"}}}]`,
				`[{"function":{"name":"edit_file","arguments":{"path":"src/useProfile.ts","old_text":"[options]","new_text":"[userId]"}}}]`,
				`[{"function":{"name":"read_file","arguments":{"path":"package-lock.json"}}}]`,
				`[{"function":{"name":"read_file","arguments":{"path":"package-lock.json"}}}]`,
			}
			replies := 0
			f := &fakeEngine{reply: func(n int, req map[string]any, size int) (string, int) {
				if _, tools := req["tools"]; !tools {
					return timedLine(tc.summary, "", size, tc.eval, tc.done), 0
				}
				replies++
				if replies <= len(calls) {
					return timedLine("", calls[replies-1], size, 20, "stop"), 0
				}
				return timedLine("Done.", "", size, 4, "stop"), 0
			}}
			a := fixtureAgent(t, f, 65536)
			if err := a.HarnessTurn(context.Background(), "preset", "Fix the bug."); err != nil {
				t.Fatal(err)
			}
			if _, err := a.End("done"); err != nil {
				t.Fatal(err)
			}
			events := traceEvents(t, a)
			cs := eventsOf(events, "context.compact")
			if len(cs) != 1 || cs[0]["step"] != tc.step || tc.reason != "" && cs[0]["summary_failed"] != tc.reason {
				t.Fatalf("compactions: %v", cs)
			}
			if files := refreshFiles(cs[0]); len(files) != 1 || !strings.HasPrefix(files[0], "src/useProfile.ts:") || cs[0]["refresh_omitted"].([]any)[0] != "package-lock.json" {
				t.Fatalf("refresh: %v", cs[0])
			}
			if err := trace.CheckBenchSubmission(a.RunDir); err != nil {
				t.Fatal(err)
			}
			if dir := os.Getenv("PUDDLE_COMPACT034_FIXTURES"); dir != "" {
				b, err := os.ReadFile(filepath.Join(a.RunDir, "trace.jsonl"))
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "compact034-"+tc.name+".trace.jsonl"), b, 0o644); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// timedLine is chatLine with the inference times a real engine reports (a bench submission
// needs them): 1 ms of prompt evaluation and 1 ms of generation.
func timedLine(content, calls string, prompt, eval int, reason string) string {
	var v map[string]any
	json.Unmarshal([]byte(chatLine(content, calls, prompt, eval, reason)), &v)
	v["prompt_eval_duration"], v["eval_duration"] = 1000000, 1000000
	b, _ := json.Marshal(v)
	return string(b)
}

// fixtureAgent is benchAgentAt on 0.3.4-dev with numCtx as the run's own window, the one
// run.start reports.
func fixtureAgent(t *testing.T, f *fakeEngine, numCtx int) *Agent {
	t.Helper()
	c, err := challenge.Load("../../../challenges/abc-001")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := harness.ForBenchVersion("0.3.4-dev", c.Meta.HarnessOverrides())
	if err != nil {
		t.Fatal(err)
	}
	cfg.NumCtx = numCtx
	f.t = t
	server := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(server.Close)
	client, err := ollama.New(server.URL, "fake:latest", cfg)
	if err != nil {
		t.Fatal(err)
	}
	a, err := NewBench(context.Background(), c, cfg, client, t.TempDir(), Bench{Seed: 7})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// bench033Rules is 0.3.3-dev's run.start bench_rules JSON at 753397c.
const bench033Rules = `{"compaction":{"threshold_percent":90,"target_percent":50,"keep_tool_results":4,"max_compactions":4,"stub":"[output dropped to save context: {{bytes}} bytes]","summary_prompt":"The conversation is too long for the context window, so its older part will be replaced by your summary. Do not call any tools now. Write the summary you will continue from: the task, what you found in the code (files, functions, the root cause), every change you made (file and what changed), the last test results with the tests that still fail, and what is left to do.","summary_reply_cap":8192,"summary_keep_replies":2,"summary_intro":"The older part of this conversation was dropped to save context. Your summary of it:\n\n","notice":"Your last reply was cut off because the conversation filled the {{window}} context window, so it was dropped and its tool calls were not run. Older tool output was dropped to make room. Go on from where you were and keep your replies short."},"max_nudges":3,"nudge":"The tests are not passing yet. Keep working until they all pass.","nudge_edited":"You edited files after the last test run. Run the tests again and keep working until they all pass.","nudge_thinking_call":"Your tool call was inside your thinking, so it was not run. Call the tool outside your thinking.","nudge_untested":"The tests have not run yet. Run them and keep working until they all pass.","repair":{"trigger_reasons":["done"],"require_public_pass":true,"template":"A reviewer ran more tests on your work. These failed:\n{{failures}}\nFix the code so they pass. You cannot see these tests.","report_max_bytes":2048,"wall_seconds":600,"max_nudges":3,"token_cap_percent":50,"grade_wait_seconds":900},"repeat_failure":{"count":3,"notice":"This exact call has now failed 3 times in a row with the same error and will fail again, so you must change the call.","notice_missing_arg":"This exact call has now failed 3 times in a row with the same error and will fail again, so you must change the call and include the {{arg}} argument."},"reply_cut_thinking_chars":4000,"request_timeout_seconds":0,"run_timeout_seconds":1200,"token_count":"new"}`
