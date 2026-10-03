package tui

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"modelpuddle.com/puddle/internal/work"
)

func (m *Model) enterWork() {
	m.screen = workScreen
	m.loading = false
	m.busy = false
	m.notice = ""
	if m.modelName == "choose model" {
		m.notice = "Choose a model with m before starting work."
		return
	}
	directory, err := os.Getwd()
	if err != nil {
		m.notice = err.Error()
		return
	}
	m.newWorkSession(directory)
}

func (m *Model) newWorkSession(directory string) {
	s, err := work.NewSession(m.opts.Home, directory, m.modelName)
	if err != nil {
		m.notice = "Could not create work session: " + err.Error()
		return
	}
	m.workSession = s
	m.workDirectory = s.Directory
	m.workChoosingResume = false
	m.items = nil
	m.input = ""
	m.queued = nil
	m.scroll = 0
	m.turns = 0
	m.notice = "New session " + s.ID
}

func (m *Model) resumeWork(id string) {
	s, err := work.Load(m.opts.Home, id)
	if err != nil {
		m.notice = "Could not resume: " + err.Error()
		return
	}
	if info, err := os.Stat(s.Directory); err != nil || !info.IsDir() {
		m.notice = "Session directory is unavailable: " + s.Directory
		return
	}
	available := false
	for _, model := range m.models {
		if (model.Name == s.Model || model.Model == s.Model) && modelSupportsTools(model) {
			available = true
			break
		}
	}
	if !available {
		m.notice = "Session model " + s.Model + " is not installed. Download it with puddle models pull."
		return
	}
	m.workSession = s
	m.workDirectory = s.Directory
	m.modelName = s.Model
	m.workChoosingResume = false
	m.input = ""
	m.queued = nil
	m.scroll = 0
	m.items = nil
	m.turns = 0
	for _, message := range s.Messages {
		switch message.Role {
		case "user":
			m.items = append(m.items, transcriptItem{Kind: "user", Text: message.Content})
			m.turns++
		case "assistant":
			if message.Content != "" {
				m.items = append(m.items, transcriptItem{Kind: "assistant", Text: message.Content, Complete: true})
			}
		case "tool":
			m.items = append(m.items, transcriptItem{Kind: "tool", Name: message.ToolName, Summary: short(message.Content, 140)})
		}
	}
	m.notice = "Resumed " + s.ID
}

func (m *Model) sendWork(raw string) tea.Cmd {
	if m.workSession == nil {
		m.notice = "Work session is unavailable. Press /new to start one."
		return nil
	}
	m.previousInput = raw
	m.turns++
	m.input = ""
	m.notice = ""
	m.scroll = 0
	m.items = append(m.items, transcriptItem{Kind: "user", Text: raw}, transcriptItem{Kind: "assistant"})
	m.busy = true
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	s := m.workSession
	home, url := m.opts.Home, m.opts.OllamaURL
	return tea.Batch(func() tea.Msg {
		err := work.Turn(ctx, home, url, s, raw, work.Hooks{
			OnText: func(chunk string) { m.deliver(streamMsg(chunk)) },
			OnTool: func(name, result string) { m.deliver(workToolMsg{name, result}) },
			Approve: func(action, preview string) bool {
				reply := make(chan bool, 1)
				m.deliver(workApprovalMsg{action, preview, reply})
				select {
				case accepted := <-reply:
					return accepted
				case <-ctx.Done():
					return false
				}
			},
		})
		return workDoneMsg{err}
	}, m.tick())
}

func (m *Model) workKey(k string) (tea.Model, tea.Cmd) {
	if m.workApproval != nil {
		switch k {
		case "y", "Y":
			m.workApproval <- true
		case "n", "N", "enter", "esc":
			m.workApproval <- false
		default:
			return m, nil
		}
		m.workApproval = nil
		m.workApprovalAction, m.workApprovalPreview = "", ""
		return m, nil
	}
	if m.workChoosingResume {
		switch k {
		case "esc":
			m.workChoosingResume = false
		case "up", "k":
			if m.workResumeIndex > 0 {
				m.workResumeIndex--
			}
		case "down", "j":
			if m.workResumeIndex+1 < len(m.workResume) {
				m.workResumeIndex++
			}
		case "enter":
			if len(m.workResume) > 0 {
				m.resumeWork(m.workResume[m.workResumeIndex].ID)
			}
		}
		return m, nil
	}
	switch k {
	case "m":
		if m.input == "" {
			return m, m.openModels()
		}
		m.editChatInput(k)
		return m, nil
	case "ctrl+c", "esc":
		if m.busy {
			if m.cancel != nil {
				m.cancel()
			}
			m.notice = "Interrupting…"
			return m, nil
		}
		if k == "ctrl+c" && time.Since(m.lastCtrlC) < 2*time.Second {
			if m.opts.InitialWork {
				return m, tea.Quit
			}
			m.screen = homeScreen
			return m, nil
		}
		m.lastCtrlC = time.Now()
		m.notice = "Type /exit to return to challenges"
		return m, nil
	case "pgup":
		m.scroll += max(1, m.height/2)
		return m, nil
	case "pgdown":
		m.scroll = max(0, m.scroll-max(1, m.height/2))
		return m, nil
	case "up":
		if m.input == "" {
			m.input = m.previousInput
		}
		return m, nil
	case "enter":
		raw := strings.TrimSpace(m.input)
		if raw == "" {
			return m, nil
		}
		m.input = ""
		if m.busy {
			m.queued = append(m.queued, raw)
			m.notice = "Message queued for the next turn"
			return m, nil
		}
		switch {
		case raw == "/exit" || raw == "/quit":
			if m.opts.InitialWork {
				return m, tea.Quit
			}
			m.screen = homeScreen
			m.notice = ""
			return m, nil
		case raw == "/new":
			m.newWorkSession(m.workDirectory)
			return m, nil
		case raw == "/resume":
			list, err := work.List(m.opts.Home)
			if err != nil {
				m.notice = err.Error()
				return m, nil
			}
			m.workResume = list
			m.workResumeIndex = 0
			m.workChoosingResume = true
			return m, nil
		case strings.HasPrefix(raw, "/resume "):
			m.resumeWork(strings.TrimSpace(strings.TrimPrefix(raw, "/resume ")))
			return m, nil
		case raw == "/help":
			m.notice = "/new fresh session · /resume choose session · /exit challenges"
			return m, nil
		default:
			return m, m.sendWork(raw)
		}
	default:
		if m.editChatInput(k) {
			return m, nil
		}
		return m, nil
	}
}

func (m *Model) editChatInput(k string) bool {
	switch k {
	case "ctrl+j":
		m.input += "\n"
	case "backspace":
		if len(m.input) > 0 {
			r := []rune(m.input)
			m.input = string(r[:len(r)-1])
		}
	case "alt+backspace", "ctrl+backspace":
		m.input = deleteWordBefore(m.input)
	default:
		if len([]rune(k)) != 1 {
			return false
		}
		m.input += k
	}
	return true
}

// A word as Claude Code's Option+Backspace sees it: letters and digits, plus
// combining marks after the first character. Underscores and punctuation split words.
var wordPattern = regexp.MustCompile(`[\p{L}\p{N}][\p{L}\p{N}\p{M}]*`)

// deleteWordBefore removes the last word and everything typed after it.
func deleteWordBefore(s string) string {
	words := wordPattern.FindAllStringIndex(s, -1)
	if len(words) == 0 {
		return ""
	}
	return s[:words[len(words)-1][0]]
}

func (m *Model) workStatus() string {
	if m.workSession == nil {
		return "Setting up work session…"
	}
	return fmt.Sprintf("session %s  ·  %s", m.workSession.ID, m.workDirectory)
}
