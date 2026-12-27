package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/work"
)

func TestWorkEditApprovalAndResultShowInChat(t *testing.T) {
	m := newTestModel(t, "")
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	press(m, 'w')
	reply := make(chan work.Decision, 1)
	preview := "Proposed edit to /home/me/config.ini at line 2 (1 line removed, 1 line added):\n  [server]\n- port = 80\n+ port = 8080"
	m.Update(workApprovalMsg{approval: work.Approval{Action: "editing /home/me/config.ini", Preview: preview, Diff: true}, reply: reply})
	view := ansi.Strip(m.render())
	for _, want := range []string{"APPROVAL REQUIRED", "editing /home/me/config.ini", "Proposed edit to /home/me/config.ini at line 2 (1 line removed, 1 line added):", "  [server]", "- port = 80", "+ port = 8080", "y approve · n / enter deny"} {
		if !strings.Contains(view, want) {
			t.Fatalf("edit approval does not show %q:\n%s", want, view)
		}
	}
	if !m.workApprovalDiff {
		t.Fatal("the edit preview was not marked as a diff")
	}
	press(m, 'a')
	if m.workApproval == nil {
		t.Fatal("a answered an edit approval, which offers no always option")
	}
	press(m, 'y')
	if <-reply != work.Allowed || m.workApproval != nil || m.workApprovalDiff {
		t.Fatal("y did not allow the edit and close the approval")
	}
	m.Update(workToolMsg{"edit_file", "edited /home/me/config.ini at line 2: 1 line removed, 1 line added"})
	m.Update(workToolMsg{"write_file", "wrote 12 bytes to /home/me/new.txt"})
	view = ansi.Strip(m.render())
	if !strings.Contains(view, "✎ edit_file") || !strings.Contains(view, "edited /home/me/config.ini at line 2: 1 line removed, 1 line added") {
		t.Fatalf("edit_file result not shown:\n%s", view)
	}
	if !strings.Contains(view, "◆ write_file") || !strings.Contains(view, "wrote 12 bytes to /home/me/new.txt") {
		t.Fatalf("write_file result not shown:\n%s", view)
	}
}

func TestWorkResumeShowsEditFileResults(t *testing.T) {
	m := newTestModel(t, "")
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.models = []api.ListModelResponse{{Name: "fake:latest"}}
	s, err := work.NewSession(m.opts.Home, t.TempDir(), "fake:latest")
	if err != nil {
		t.Fatal(err)
	}
	call := api.ToolCall{ID: "work_1_1", Function: api.ToolCallFunction{Name: "edit_file"}}
	s.Messages = []api.Message{
		{Role: "system", Content: "You are Puddle Work Mode."},
		{Role: "user", Content: "Use port 8080."},
		{Role: "assistant", ToolCalls: []api.ToolCall{call}},
		{Role: "tool", ToolName: "edit_file", ToolCallID: "work_1_1", Content: "edited /home/me/config.ini at line 2: 1 line removed, 1 line added"},
		{Role: "assistant", Content: "Done."},
	}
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
	if strings.Join(kinds, " ") != "user tool assistant" || m.items[1].Name != "edit_file" {
		t.Fatalf("resumed transcript: %+v", m.items)
	}
	if view := ansi.Strip(m.render()); !strings.Contains(view, "✎ edit_file") || !strings.Contains(view, "edited /home/me/config.ini at line 2") {
		t.Fatalf("resumed edit not shown:\n%s", view)
	}
}
