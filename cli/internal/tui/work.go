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

func (m *Model) enterWork() tea.Cmd {
	m.screen = workScreen
	m.loading = false
	m.busy = false
	m.notice = ""
	if m.opts.ModelWarning != "" {
		return nil
	}
	if m.modelName == "choose model" {
		m.notice = "Choose a model with m before starting work."
		return nil
	}
	directory, err := os.Getwd()
	if err != nil {
		m.notice = err.Error()
		return nil
	}
	m.newWorkSession(directory)
	return m.warmWork()
}

// warmWork loads the model in the background, so the first message does not
// wait for a load from disk. Errors are left to the first message to report.
func (m *Model) warmWork() tea.Cmd {
	if m.workSession == nil || m.modelName == "choose model" {
		return nil
	}
	ticking := m.busy || m.workWarming
	m.warmID++
	m.workWarming = true
	id, url, model := m.warmID, m.opts.OllamaURL, m.modelName
	warm := func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		_ = work.Warm(ctx, url, model)
		return workWarmMsg{id}
	}
	if ticking {
		return warm
	}
	return tea.Batch(warm, m.tick())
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
	m.workContext, m.workWindow = 0, 0
	m.notice = "New session " + s.ID
}

func (m *Model) resumeWork(id string) tea.Cmd {
	s, err := work.Load(m.opts.Home, id)
	if err != nil {
		m.notice = "Could not resume: " + err.Error()
		return nil
	}
	if info, err := os.Stat(s.Directory); err != nil || !info.IsDir() {
		m.notice = "Session directory is unavailable: " + s.Directory
		return nil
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
		return nil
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
	// The transcript is the whole conversation, with a marker where it was compacted; the
	// model goes on from the compacted form (Session.Messages).
	compactions := s.Compactions
	for i, message := range s.Transcript() {
		for len(compactions) > 0 && compactions[0].At <= i {
			m.items = appendWorkMarker(m.items, work.CompactionNote(compactions[0]))
			compactions = compactions[1:]
		}
		switch message.Role {
		case "user":
			m.items = append(m.items, transcriptItem{Kind: "user", Text: work.StripTime(message.Content)})
			m.turns++
		case "assistant":
			if message.Content != "" {
				m.items = append(m.items, transcriptItem{Kind: "assistant", Text: work.StripEmoji(message.Content), Complete: true})
			}
		case "tool":
			m.items = append(m.items, transcriptItem{Kind: "tool", Name: message.ToolName, Summary: short(message.Content, 140)})
		}
	}
	for _, c := range compactions {
		m.items = appendWorkMarker(m.items, work.CompactionNote(c))
	}
	m.workContext, m.workWindow = s.ContextUsed(), work.NumCtx
	m.notice = "Resumed " + s.ID
	return m.warmWork()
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
	// A model chosen with m applies from the next message. The session is
	// changed only here, while no turn is using it.
	s.Model = m.modelName
	home, url := m.opts.Home, m.opts.OllamaURL
	tick := m.tick()
	if m.workWarming {
		tick = nil
	}
	return tea.Batch(func() tea.Msg {
		err := work.Turn(ctx, home, url, s, raw, work.Hooks{
			OnText:    func(chunk string) { m.deliver(streamMsg(chunk)) },
			OnTool:    func(name, result string) { m.deliver(workToolMsg{name, result}) },
			OnCompact: func(note string) { m.deliver(workCompactMsg(note)) },
			OnContext: func(used, window int) { m.deliver(workContextMsg{used, window}) },
			Approve: func(a work.Approval) work.Decision {
				reply := make(chan work.Decision, 1)
				m.deliver(workApprovalMsg{a, reply})
				select {
				case decision := <-reply:
					return decision
				case <-ctx.Done():
					return work.Declined
				}
			},
		})
		return workDoneMsg{err}
	}, tick)
}

func (m *Model) workKey(k string) (tea.Model, tea.Cmd) {
	if m.opts.ModelWarning != "" && m.input == "" && k == "s" {
		return m.requestSetup()
	}
	if m.workApproval != nil {
		decision := work.Declined
		switch k {
		case "y", "Y":
			decision = work.Allowed
		case "a", "A":
			if m.workApprovalAlways == "" {
				return m, nil
			}
			decision = work.AlwaysAllowed
		case "n", "N", "enter", "esc":
		default:
			return m, nil
		}
		m.workApproval <- decision
		m.workApproval = nil
		m.workApprovalAction, m.workApprovalPreview, m.workApprovalAlways, m.workApprovalDiff = "", "", "", false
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
				return m, m.resumeWork(m.workResume[m.workResumeIndex].ID)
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
			return m, m.resumeWork(strings.TrimSpace(strings.TrimPrefix(raw, "/resume ")))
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

// appendWorkMarker adds a marker line to the transcript. While a reply is awaited its empty
// item stays last, so that the reply streams in below the marker.
func appendWorkMarker(items []transcriptItem, text string) []transcriptItem {
	marker := transcriptItem{Kind: "marker", Text: text}
	if n := len(items); n > 0 && items[n-1].Kind == "assistant" && items[n-1].Text == "" && !items[n-1].Complete {
		return append(items[:n-1], marker, items[n-1])
	}
	return append(items, marker)
}
