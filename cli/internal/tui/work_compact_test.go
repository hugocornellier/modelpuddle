package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/compaction"
	"modelpuddle.com/puddle/internal/work"
)

func TestWorkCompactionMarkerShowsAboveTheReply(t *testing.T) {
	m := newTestModel(t, "")
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	press(m, 'w')
	m.items = []transcriptItem{{Kind: "user", Text: "Which log has the error?"}, {Kind: "assistant"}}
	m.Update(workCompactMsg("Context compacted: older tool results trimmed (now about 30.1K of 64K)."))
	m.Update(streamMsg("Log 6."))
	if len(m.items) != 3 || m.items[1].Kind != "marker" || m.items[2].Kind != "assistant" || m.items[2].Text != "Log 6." {
		t.Fatalf("items: %+v", m.items)
	}
	// A reply that filled the window stays on screen; the marker follows it and the next
	// reply streams below.
	m.Update(workCompactMsg("The reply filled the context window and was dropped; asking again. Context compacted: older messages summarized (now about 20K of 64K)."))
	m.Update(streamMsg("Again."))
	if len(m.items) != 5 || m.items[3].Kind != "marker" || m.items[4].Text != "Again." || m.items[2].Text != "Log 6." {
		t.Fatalf("items: %+v", m.items)
	}
	if view := ansi.Strip(m.render()); !strings.Contains(view, "Context compacted: older tool results trimmed (now about 30.1K of 64K).") {
		t.Fatalf("marker not shown:\n%s", view)
	}
}

func TestWorkStatusShowsContextUse(t *testing.T) {
	m := newTestModel(t, "")
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	press(m, 'w')
	if view := ansi.Strip(m.render()); strings.Contains(view, "context ") {
		t.Fatalf("context shown before it is known:\n%s", view)
	}
	m.Update(workContextMsg{used: 15770, window: 65536})
	if view := ansi.Strip(m.render()); !strings.Contains(view, "0 turns · context 15.4K / 64K · /new · /resume · /exit") {
		t.Fatalf("status:\n%s", view)
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if view := ansi.Strip(m.render()); !strings.Contains(view, "context 15.4K / 64K") {
		t.Fatalf("status at the minimum width:\n%s", view)
	}
	m.newWorkSession(t.TempDir())
	if m.workContext != 0 {
		t.Fatal("a new session kept the old context use")
	}
}

func TestWorkResumeShowsTheWholeConversationWithCompactions(t *testing.T) {
	m := newTestModel(t, "")
	m.models = []api.ListModelResponse{{Name: "fake:latest"}}
	s, err := work.NewSession(m.opts.Home, t.TempDir(), "fake:latest")
	if err != nil {
		t.Fatal(err)
	}
	s.History = []api.Message{
		{Role: "system", Content: "You are Puddle Work Mode."},
		{Role: "user", Content: "Read the logs."},
		{Role: "assistant", Content: "Reading log 1."},
		{Role: "user", Content: "And now?"},
		{Role: "assistant", Content: "Log 6 holds the error."},
	}
	s.Messages = []api.Message{
		s.History[0],
		{Role: "user", Content: "The older part of this conversation was dropped to save context. Your summary of it:\n\nRead log 1."},
		s.History[3], s.History[4],
	}
	s.Context = &compaction.Counts{Prompt: 30000, Eval: 20, Bytes: 90000, ReplyAt: len(s.Messages)}
	s.Compactions = []work.CompactionRecord{{At: 4, Trigger: "threshold", Step: "summarize", TokensBefore: 60000, TokensAfter: 30822}}
	if err := work.Save(m.opts.Home, s); err != nil {
		t.Fatal(err)
	}
	press(m, 'w')
	if cmd := m.resumeWork(s.ID); cmd == nil {
		t.Fatal("resuming did not load the session's model")
	}
	var kinds []string
	for _, item := range m.items {
		kinds = append(kinds, item.Kind)
	}
	if strings.Join(kinds, " ") != "user assistant user marker assistant" || m.items[0].Text != "Read the logs." || m.items[3].Text != "Context compacted: older messages summarized (now about 30.1K of 64K)." || m.turns != 2 {
		t.Fatalf("resumed transcript: %+v", m.items)
	}
	if m.workContext != 30020 || m.workWindow != work.NumCtx {
		t.Fatalf("context %d of %d", m.workContext, m.workWindow)
	}
}
