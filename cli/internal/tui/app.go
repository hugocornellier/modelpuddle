package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/account"
	"modelpuddle.com/puddle/internal/agent"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/ollama"
	"modelpuddle.com/puddle/internal/trace"
	"modelpuddle.com/puddle/internal/work"
)

type screen uint8

const (
	homeScreen screen = iota
	challengeScreen
	modelScreen
	playScreen
	workScreen
	resultsScreen
	helpScreen
)

type Options struct {
	Home             string
	ChallengesDir    string
	OllamaURL        string
	Model            string
	Think            string // the player's thinking choice from the command line; "" uses the saved one
	Server           string
	UpdateNotice     string
	ModelWarning     string // set when the saved model folder cannot be reached; models stay off until setup
	InitialChallenge *challenge.Challenge
	InitialRemote    *challenge.Remote
	Store            *challenge.Store
	InitialWork      bool
}
type transcriptItem struct {
	Kind, Text, Name, Path, Summary string
	Complete                        bool
	TestPassed                      bool
}
type Model struct {
	opts                 Options
	theme                theme
	screen, returnScreen screen
	width, height        int
	entries              []entry
	store                challenge.Store
	offline              bool
	setupRequested       bool
	preparingChallenge   bool
	records              []runRecord
	selected             int
	filter, filterDraft  string
	filtering            bool
	models               []api.ListModelResponse
	modelIndex           int
	modelError           string
	modelName            string
	think                harness.ThinkSetting
	identity             *account.Identity
	identityErr          error
	accountClient        *account.Client
	submitBusy           bool
	submitted            bool
	choosingMode         bool
	submitVerdict        *account.Verdict
	submitErr            string
	submissionIssue      error
	agent                *agent.Agent
	items                []transcriptItem
	input                string
	queued               []string
	pendingDone          bool
	pendingQuit          bool
	previousInput        string
	scroll               int
	busy                 bool
	loading              bool
	cancel               context.CancelFunc
	connectCancel        context.CancelFunc
	connectID            int
	lastCtrlC            time.Time
	notice               string
	updateNotice         string
	spinner              int
	patch                string
	previousBest         int
	promptTokens         int
	evalTokens           int
	inferenceMS          int64
	contextUsed          int
	turns                int
	lastTest             string
	runStarted           time.Time
	deliver              func(tea.Msg)
	workSession          *work.Session
	workContext          int // estimate of how full work mode's window is, 0 until known
	workWindow           int
	workDirectory        string
	workResume           []work.Session
	workResumeIndex      int
	workChoosingResume   bool
	workApproval         chan work.Decision
	workApprovalAction   string
	workApprovalPreview  string
	workApprovalAlways   string
	workApprovalDiff     bool
	workWarming          bool
	warmID               int
}

type modelsMsg struct {
	models []api.ListModelResponse
	err    error
}

func modelSupportsTools(model api.ListModelResponse) bool {
	if len(model.Capabilities) == 0 {
		return true // Older Ollama versions may omit capabilities from /api/tags.
	}
	for _, capability := range model.Capabilities {
		if capability == "tools" {
			return true
		}
	}
	return false
}

type readyMsg struct {
	connectID int
	a         *agent.Agent
	challenge challenge.Challenge
	err       error
}
type setupProgressMsg string
type setupDoneMsg struct {
	index     int
	challenge challenge.Challenge
	err       error
}
type streamMsg string
type toolMsg struct {
	name, path, summary string
	passed, total       int
	testPassed          bool
}
type replyMsg struct {
	prompt, eval, turns int
	inferenceMS         int64
	context             int
}
type cutMsg int
type contextFullMsg int
type turnDoneMsg struct{ err error }
type endMsg struct {
	patch  string
	err    error
	reason string
}
type workApprovalMsg struct {
	approval work.Approval
	reply    chan work.Decision
}
type workToolMsg struct{ name, result string }
type workDoneMsg struct{ err error }
type workCompactMsg string
type workContextMsg struct{ used, window int }
type workWarmMsg struct{ id int }
type tickMsg time.Time
type identityMsg struct {
	id  account.Identity
	err error
}
type submitMsg struct {
	verdict account.Verdict
	err     error
}

func New(opts Options) (*Model, error) {
	server, err := account.ResolveServer(opts.Server)
	if err != nil {
		return nil, err
	}
	opts.Server = server
	if opts.OllamaURL == "" {
		opts.OllamaURL = "http://localhost:11434"
	}
	if opts.Home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		opts.Home = h + "/.puddle"
	}
	store := challenge.Store{Home: opts.Home, Server: opts.Server}
	if opts.Store != nil {
		store = *opts.Store
		store.Home, store.Server = opts.Home, opts.Server
	}
	var entries []entry
	var offline bool
	if opts.InitialRemote == nil {
		if opts.ChallengesDir != "" {
			entries, err = scanChallenges(opts.ChallengesDir)
		} else if opts.InitialChallenge == nil && !opts.InitialWork {
			entries, offline, err = scanRemoteChallenges(store)
		}
		if err != nil && opts.InitialChallenge == nil {
			return nil, err
		}
	}
	if opts.InitialChallenge != nil {
		found := false
		for _, e := range entries {
			if e.Challenge.Meta.ID == opts.InitialChallenge.Meta.ID {
				found = true
				break
			}
		}
		if !found {
			entries = append(entries, entry{Challenge: *opts.InitialChallenge, PublicCount: countPublicTests(*opts.InitialChallenge)})
		}
	}
	if opts.InitialRemote != nil {
		r := *opts.InitialRemote
		e := entry{Challenge: challenge.Challenge{Meta: challenge.Meta{ID: r.ID, Title: r.Title, Difficulty: r.Difficulty, NodeVersion: r.NodeVersion}}, Remote: &r}
		if c, err := store.LoadReady(r); err == nil {
			e.Challenge = c
			e.PublicCount = countPublicTests(c)
		}
		entries = append(entries, e)
	}
	records := scanHistory(opts.Home)
	applyHistory(entries, records)
	model := opts.Model
	if model == "" {
		model = loadSettings(opts.Home).Model
	}
	if model == "" {
		model = "choose model"
	}
	m := &Model{opts: opts, theme: theme{dark: true}, screen: homeScreen, width: 100, height: 30, entries: entries, records: records, modelName: model, updateNotice: opts.UpdateNotice, store: store, offline: offline, deliver: func(tea.Msg) {}}
	if opts.InitialChallenge != nil || opts.InitialRemote != nil {
		id := ""
		if opts.InitialChallenge != nil {
			id = opts.InitialChallenge.Meta.ID
		} else {
			id = opts.InitialRemote.ID
		}
		for i, e := range entries {
			if e.Challenge.Meta.ID == id {
				m.selected = i
				break
			}
		}
		m.screen = playScreen
		m.loading = true
	}
	if opts.InitialWork {
		m.screen = workScreen
		m.loading = true
	}
	if opts.ModelWarning != "" {
		m.modelError = opts.ModelWarning
		if m.screen == playScreen {
			m.screen = challengeScreen
		}
		m.loading = false
	}
	return m, nil
}

// ErrSetupRequested is returned by Run when the player pressed s to choose a
// new model folder; the caller runs puddle setup and opens Puddle again.
var ErrSetupRequested = errors.New("model setup requested")

func Run(opts Options) error {
	m, err := New(opts)
	if err != nil {
		return err
	}
	p := tea.NewProgram(m)
	m.deliver = p.Send
	_, err = p.Run()
	if err == nil && m.setupRequested {
		return ErrSetupRequested
	}
	return err
}
func (m *Model) Init() tea.Cmd {
	if m.opts.ModelWarning != "" {
		// Never fall back to another engine's models while the saved folder is missing.
		return tea.Batch(tea.RequestBackgroundColor, m.loadIdentity())
	}
	return tea.Batch(tea.RequestBackgroundColor, m.loadIdentity(), m.loadModels())
}

// requestSetup quits so the caller can run puddle setup, when the model folder is missing.
func (m *Model) requestSetup() (tea.Model, tea.Cmd) {
	if m.opts.ModelWarning == "" {
		return m, nil
	}
	m.setupRequested = true
	return m, tea.Quit
}
func (m *Model) loadModels() tea.Cmd {
	url := m.opts.OllamaURL
	return func() tea.Msg { models, err := fetchModels(url); return modelsMsg{models, err} }
}
func (m *Model) loadIdentity() tea.Cmd {
	server := m.opts.Server
	client := m.accountClient
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		var id account.Identity
		var err error
		if client != nil {
			id, err = client.WhoAmI(ctx, server)
		} else {
			id, err = account.WhoAmI(ctx, server)
		}
		return identityMsg{id, err}
	}
}
func (m *Model) submitRun(mode account.SubmissionMode) tea.Cmd {
	if m.agent == nil || m.submitBusy || m.submitted {
		return nil
	}
	if err := trace.CheckSubmission(m.agent.RunDir); err != nil {
		m.submitErr = ""
		return nil
	}
	m.submitBusy = true
	m.submitErr = ""
	server, runDir, client := m.opts.Server, m.agent.RunDir, m.accountClient
	return tea.Batch(func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		var verdict account.Verdict
		var err error
		if client != nil {
			verdict, err = client.Submit(ctx, server, runDir, mode)
		} else {
			verdict, err = account.Submit(ctx, server, runDir, mode)
		}
		return submitMsg{verdict, err}
	}, m.tick())
}

func (m *Model) enterResults() {
	m.choosingMode = false
	m.submissionIssue = nil
	if m.agent != nil && m.agent.RunDir != "" {
		m.submissionIssue = trace.CheckSubmission(m.agent.RunDir)
	}
	m.screen = resultsScreen
}
func (m *Model) current() *entry {
	if len(m.entries) == 0 || m.selected < 0 || m.selected >= len(m.entries) {
		return nil
	}
	return &m.entries[m.selected]
}
func (m *Model) matches() []int {
	var ids []int
	for i, e := range m.entries {
		s := strings.ToLower(e.Challenge.Meta.ID + " " + e.Challenge.Meta.Title + " " + e.Challenge.Meta.Difficulty)
		if strings.Contains(s, strings.ToLower(m.filter)) {
			ids = append(ids, i)
		}
	}
	return ids
}
func (m *Model) refreshHistory() {
	m.records = scanHistory(m.opts.Home)
	for i := range m.entries {
		m.entries[i].Status = ""
		m.entries[i].Best = 0
		m.entries[i].BestModel = ""
	}
	applyHistory(m.entries, m.records)
}
func (m *Model) openModels() tea.Cmd {
	m.returnScreen = m.screen
	m.screen = modelScreen
	if m.opts.ModelWarning != "" {
		m.modelError = m.opts.ModelWarning
		return nil
	}
	m.modelError = ""
	return m.loadModels()
}
func (m *Model) setupChallenge() tea.Cmd {
	cur := m.current()
	if cur == nil || cur.Remote == nil || cur.Challenge.Dir != "" {
		return nil
	}
	index, remote, store := m.selected, *cur.Remote, m.store
	m.preparingChallenge = true
	m.notice = "Downloading challenge " + remote.ID + "…"
	return func() tea.Msg {
		c, err := store.Ensure(context.Background(), remote, func(message string) { m.deliver(setupProgressMsg(message)) })
		return setupDoneMsg{index: index, challenge: c, err: err}
	}
}
func (m *Model) preparePlay() tea.Cmd {
	cur := m.current()
	if cur == nil {
		return nil
	}
	if m.opts.ModelWarning != "" {
		m.screen = challengeScreen
		m.notice = "Models cannot run without a model folder. Press s to choose one."
		return nil
	}
	c := cur.Challenge
	remote := cur.Remote
	store := m.store
	name := m.modelName
	think := m.thinkSetting()
	home := m.opts.Home
	url := m.opts.OllamaURL
	m.previousBest = bestFor(m.records, c.Meta.ID, name)
	m.screen = playScreen
	m.loading = true
	m.busy = true
	m.notice = ""
	m.connectID++
	connectID := m.connectID
	ctx, cancel := context.WithCancel(context.Background())
	m.connectCancel = cancel
	m.items = nil
	m.input = ""
	m.queued = nil
	m.pendingDone = false
	m.pendingQuit = false
	m.scroll = 0
	m.patch = ""
	m.submitBusy = false
	m.submitted = false
	m.choosingMode = false
	m.submitVerdict = nil
	m.submitErr = ""
	m.submissionIssue = nil
	m.agent = nil
	m.promptTokens, m.evalTokens, m.turns = 0, 0, 0
	m.contextUsed = 0
	m.inferenceMS = 0
	m.lastTest = "not run"
	return func() tea.Msg {
		if remote != nil && c.Dir == "" {
			ready, err := store.Ensure(ctx, *remote, func(message string) { m.deliver(setupProgressMsg(message)) })
			if err != nil {
				return readyMsg{connectID: connectID, err: err}
			}
			c = ready
		}
		if err := RememberModel(home, name); err != nil {
			return readyMsg{connectID: connectID, err: err}
		}
		var cfg harness.Config
		var err error
		cfg, err = harness.ForChallenge(c.Meta.HarnessVersion, c.Meta.HarnessOverrides())
		if err != nil {
			return readyMsg{connectID: connectID, err: err}
		}
		client, err := ollama.New(url, name, cfg)
		if err != nil {
			return readyMsg{connectID: connectID, err: err}
		}
		client.Setting = think
		a, err := agent.NewContext(ctx, c, cfg, client, home)
		return readyMsg{connectID: connectID, a: a, challenge: c, err: err}
	}
}

func (m *Model) stopConnecting() {
	if m.connectCancel != nil {
		m.connectCancel()
	}
	m.connectCancel = nil
	m.connectID++
	m.loading = false
	m.busy = false
	m.queued = nil
	m.pendingDone = false
	m.pendingQuit = false
}
func (m *Model) sendTurn(raw string) tea.Cmd {
	if m.agent == nil {
		return nil
	}
	m.previousInput = raw
	m.turns++
	m.input = ""
	m.lastCtrlC = time.Time{}
	m.notice = ""
	m.scroll = 0
	m.items = append(m.items, transcriptItem{Kind: "user", Text: raw}, transcriptItem{Kind: "assistant"})
	m.busy = true
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	a := m.agent
	var pending strings.Builder
	lastEmit := time.Time{}
	flush := func() {
		if pending.Len() == 0 {
			return
		}
		m.deliver(streamMsg(pending.String()))
		pending.Reset()
		lastEmit = time.Now()
	}
	a.OnText = func(s string) {
		pending.WriteString(s)
		if time.Since(lastEmit) >= 150*time.Millisecond {
			flush()
		}
	}
	a.OnTool = func(n, p, s string) {
		flush()
		msg := toolMsg{name: n, path: p, summary: s}
		if n == "run_tests" && a.LastTest != nil {
			msg.passed = a.LastTest.Passed
			msg.total = a.LastTest.Total
			msg.summary = a.LastTest.PlayerResult()
			msg.testPassed = a.LastTest.AllPassed()
		}
		m.deliver(msg)
	}
	a.OnReply = func() {
		flush()
		m.deliver(replyMsg{a.PromptTokens, a.EvalTokens, a.Turns, a.InferenceMS, a.ContextUsed})
	}
	a.OnReplyCut = func(n int) { m.deliver(cutMsg(n)) }
	a.OnContextFull = func(n int) { m.deliver(contextFullMsg(n)) }
	return tea.Batch(func() tea.Msg { err := a.Turn(ctx, raw); flush(); return turnDoneMsg{err} }, m.tick())
}
func (m *Model) tick() tea.Cmd {
	return tea.Tick(650*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}
func (m *Model) finish(reason string) tea.Cmd { return m.finishWith(reason, nil) }

// finishWith is finish with extra run.end fields (a cap_hit run's cap).
func (m *Model) finishWith(reason string, extra map[string]any) tea.Cmd {
	if m.agent == nil {
		return nil
	}
	m.busy = true
	m.notice = "Running tests…"
	a := m.agent
	return func() tea.Msg { p, err := a.EndWith(reason, extra); return endMsg{p, err, reason} }
}
func (m *Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := message.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil
	case tea.BackgroundColorMsg:
		m.theme.dark = msg.IsDark()
		return m, nil
	case identityMsg:
		m.identityErr = msg.err
		if msg.err == nil {
			m.identity = &msg.id
		} else {
			m.identity = nil
		}
		return m, nil
	case submitMsg:
		m.submitBusy = false
		if msg.verdict.Status != "" {
			m.submitVerdict = &msg.verdict
		}
		if msg.err != nil {
			if errors.Is(msg.err, account.ErrNotSignedIn) || errors.Is(msg.err, account.ErrRevoked) {
				m.submitErr = "run: puddle login"
				m.identity = nil
				m.identityErr = msg.err
			} else {
				m.submitErr = msg.err.Error()
			}
		} else {
			m.submitted = true
			m.submitErr = ""
		}
		return m, nil
	case modelsMsg:
		if msg.err != nil {
			m.modelError = ollama.UnavailableMessage
			m.models = nil
			if m.loading {
				m.loading = false
				m.busy = false
				if m.screen != workScreen {
					m.screen = challengeScreen
				}
			}
			m.notice = m.modelError
			return m, nil
		} else {
			if m.notice == m.modelError {
				m.notice = ""
			}
			m.modelError = ""
			m.models = msg.models
			m.modelIndex = 0
			found := false
			for _, model := range m.models {
				if model.Name == m.modelName && modelSupportsTools(model) {
					found = true
					break
				}
			}
			if m.modelName != "choose model" && !found {
				m.modelName = "choose model"
				m.notice = "Your previous model is not available from this source. Choose a model with m."
			}
			if m.modelName == "choose model" && len(m.models) > 0 && !strings.Contains(m.notice, "previous model") {
				for _, model := range m.models {
					if modelSupportsTools(model) {
						m.modelName = model.Name
						break
					}
				}
				if m.modelName == "choose model" {
					m.notice = "No models with tool support. Run puddle setup to download one."
				}
			}
			for i, model := range m.models {
				if model.Name == m.modelName {
					m.modelIndex = i
					break
				}
			}
			if m.modelName == "choose model" {
				for i, model := range m.models {
					if modelSupportsTools(model) {
						m.modelIndex = i
						break
					}
				}
			}
			if m.screen == workScreen && m.workSession == nil && m.modelName != "choose model" {
				return m, m.enterWork()
			}
			if m.loading && m.modelName != "choose model" {
				if m.screen == workScreen {
					return m, m.enterWork()
				}
				return m, m.preparePlay()
			}
		}
		if m.loading && m.modelName == "choose model" {
			m.loading = false
			if m.screen != workScreen {
				m.screen = challengeScreen
			}
			if len(m.models) == 0 {
				m.notice = "No installed models. Run puddle setup to download one."
			}
		}
		return m, nil
	case readyMsg:
		if !m.loading || msg.connectID != m.connectID {
			return m, nil
		}
		m.loading = false
		m.busy = false
		if m.connectCancel != nil {
			m.connectCancel()
		}
		m.connectCancel = nil
		if msg.err != nil {
			friendly := ollama.FriendlyError(msg.err)
			m.notice = "Could not start: " + friendly.Error()
			if friendly.Error() == ollama.UnavailableMessage {
				m.notice = friendly.Error()
			}
			m.screen = challengeScreen
			return m, nil
		}
		if msg.challenge.Dir != "" && m.current() != nil {
			m.current().Challenge = msg.challenge
			m.current().PublicCount = countPublicTests(msg.challenge)
		}
		m.agent = msg.a
		m.runStarted = msg.a.Start
		m.notice = ""
		if len(m.queued) > 0 {
			next := m.queued[0]
			m.queued = m.queued[1:]
			return m, m.sendTurn(next)
		}
		if m.pendingDone {
			m.pendingDone = false
			return m, m.finish("done")
		}
		if m.pendingQuit {
			m.pendingQuit = false
			return m, m.finish("abandoned")
		}
		return m, nil
	case setupProgressMsg:
		m.notice = string(msg)
		return m, nil
	case setupDoneMsg:
		m.preparingChallenge = false
		if msg.err != nil {
			m.notice = "Could not set up challenge: " + msg.err.Error()
			return m, nil
		}
		if msg.index >= 0 && msg.index < len(m.entries) {
			m.entries[msg.index].Challenge = msg.challenge
			m.entries[msg.index].PublicCount = countPublicTests(msg.challenge)
		}
		m.notice = ""
		return m, nil
	case streamMsg:
		if len(m.items) > 0 && m.items[len(m.items)-1].Kind == "assistant" {
			m.items[len(m.items)-1].Text += string(msg)
		} else {
			m.items = append(m.items, transcriptItem{Kind: "assistant", Text: string(msg)})
		}
		return m, nil
	case toolMsg:
		m.items = append(m.items, transcriptItem{Kind: "tool", Name: msg.name, Path: msg.path, Summary: msg.summary, TestPassed: msg.testPassed})
		if msg.name == "run_tests" {
			m.lastTest = fmt.Sprintf("tests %d/%d", msg.passed, msg.total)
		}
		return m, nil
	case workToolMsg:
		m.items = append(m.items, transcriptItem{Kind: "tool", Name: msg.name, Summary: short(msg.result, 140)})
		return m, nil
	case workCompactMsg:
		m.items = appendWorkMarker(m.items, string(msg))
		return m, nil
	case workContextMsg:
		m.workContext, m.workWindow = msg.used, msg.window
		return m, nil
	case workApprovalMsg:
		m.workApproval = msg.reply
		m.workApprovalAction = msg.approval.Action
		m.workApprovalPreview = msg.approval.Preview
		m.workApprovalAlways = msg.approval.Always
		m.workApprovalDiff = msg.approval.Diff
		return m, nil
	case workWarmMsg:
		if msg.id == m.warmID {
			m.workWarming = false
		}
		return m, nil
	case workDoneMsg:
		m.busy = false
		m.cancel = nil
		m.workApproval = nil
		m.workApprovalAction, m.workApprovalPreview, m.workApprovalAlways, m.workApprovalDiff = "", "", "", false
		if m.workSession != nil {
			m.workDirectory = m.workSession.Directory
		}
		if errors.Is(msg.err, context.Canceled) {
			m.items = append(m.items, transcriptItem{Kind: "marker", Text: "[interrupted]"})
		} else if msg.err != nil {
			m.items = append(m.items, transcriptItem{Kind: "error", Text: msg.err.Error()})
		}
		if len(m.queued) > 0 {
			next := m.queued[0]
			m.queued = m.queued[1:]
			m.input = next
			return m.workKey("enter")
		}
		return m, nil
	case replyMsg:
		if msg.prompt+msg.eval >= m.promptTokens+m.evalTokens {
			m.promptTokens, m.evalTokens, m.turns, m.inferenceMS = msg.prompt, msg.eval, msg.turns, msg.inferenceMS
			m.contextUsed = msg.context
		}
		for i := len(m.items) - 1; i >= 0; i-- {
			if m.items[i].Kind == "assistant" && !m.items[i].Complete {
				m.items[i].Complete = true
				break
			}
		}
		return m, tea.ClearScreen
	case cutMsg:
		m.items = append(m.items, transcriptItem{Kind: "marker", Text: fmt.Sprintf("[reply cut at %d tokens]", int(msg))})
		return m, nil
	case contextFullMsg:
		m.items = append(m.items, transcriptItem{Kind: "marker", Text: fmt.Sprintf("[reply cut: the %s context window is full]", harness.Tokens(int(msg)))})
		return m, nil
	case turnDoneMsg:
		m.busy = false
		m.cancel = nil
		if m.agent != nil {
			m.promptTokens = m.agent.PromptTokens
			m.evalTokens = m.agent.EvalTokens
			m.inferenceMS = m.agent.InferenceMS
			m.turns = m.agent.Turns
			if m.agent.LastTest != nil {
				m.lastTest = fmt.Sprintf("tests %d/%d", m.agent.LastTest.Passed, m.agent.LastTest.Total)
			}
		}
		if m.agent != nil && errors.Is(msg.err, agent.ErrContextFull) {
			// No request can fit any more: the run ends here, whatever was queued.
			m.items = append(m.items, transcriptItem{Kind: "marker", Text: agent.ContextFullNotice(m.agent.Config.NumCtx)})
			m.pendingDone, m.pendingQuit, m.queued = false, false, nil
			return m, m.finishWith("cap_hit", map[string]any{"cap": msg.err.Error()})
		}
		if errors.Is(msg.err, context.Canceled) {
			m.items = append(m.items, transcriptItem{Kind: "marker", Text: "[interrupted]"})
		} else if msg.err != nil {
			m.items = append(m.items, transcriptItem{Kind: "error", Text: msg.err.Error()})
		}
		if m.pendingDone {
			m.pendingDone = false
			m.queued = nil
			return m, m.finish("done")
		}
		if m.pendingQuit {
			m.pendingQuit = false
			m.queued = nil
			return m, m.finish("abandoned")
		}
		if len(m.queued) > 0 {
			next := m.queued[0]
			m.queued = m.queued[1:]
			return m, m.sendTurn(next)
		}
		return m, nil
	case endMsg:
		m.busy = false
		m.patch = msg.patch
		if msg.err != nil {
			m.notice = msg.err.Error()
			return m, nil
		}
		m.refreshHistory()
		if msg.reason == "done" {
			m.enterResults()
		} else {
			m.screen = homeScreen
			m.agent = nil
		}
		return m, nil
	case tickMsg:
		if m.busy || m.submitBusy || m.workWarming {
			m.spinner++
			return m, m.tick()
		}
		return m, nil
	case tea.KeyPressMsg:
		return m.key(msg.String())
	case tea.MouseWheelMsg:
		if m.screen == playScreen || m.screen == workScreen {
			switch msg.Button {
			case tea.MouseWheelUp:
				m.scroll += 3
			case tea.MouseWheelDown:
				m.scroll = max(0, m.scroll-3)
			}
		}
		return m, nil
	case tea.PasteMsg:
		if m.screen == playScreen || m.screen == workScreen {
			m.input += msg.Content
		}
		if m.screen == homeScreen && m.filtering {
			m.filterDraft += msg.Content
		}
		return m, nil
	}
	return m, nil
}
func (m *Model) key(k string) (tea.Model, tea.Cmd) {
	if k == "space" {
		k = " "
	}
	if m.width < 80 || m.height < 24 {
		if k == "ctrl+c" || k == "q" {
			return m, tea.Quit
		}
		return m, nil
	}
	switch m.screen {
	case homeScreen:
		if m.filtering {
			switch k {
			case "enter":
				m.filter = m.filterDraft
				m.filtering = false
				ids := m.matches()
				if len(ids) > 0 {
					m.selected = ids[0]
				}
				return m, nil
			case "esc":
				m.filtering = false
				return m, nil
			case "backspace":
				if len(m.filterDraft) > 0 {
					m.filterDraft = m.filterDraft[:len(m.filterDraft)-1]
				}
				return m, nil
			case "alt+backspace", "ctrl+backspace":
				m.filterDraft = deleteWordBefore(m.filterDraft)
				return m, nil
			default:
				if len(k) == 1 {
					m.filterDraft += k
				}
				return m, nil
			}
		}
		switch k {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "?":
			m.returnScreen = m.screen
			m.screen = helpScreen
		case "/":
			m.filtering = true
			m.filterDraft = m.filter
		case "m":
			return m, m.openModels()
		case "w":
			return m, m.enterWork()
		case "s":
			return m.requestSetup()
		case "down", "j", "up", "k":
			ids := m.matches()
			at := 0
			for i, id := range ids {
				if id == m.selected {
					at = i
					break
				}
			}
			if k == "down" || k == "j" {
				at++
			} else {
				at--
			}
			if at >= 0 && at < len(ids) {
				m.selected = ids[at]
			}
		case "enter":
			if m.current() != nil {
				m.screen = challengeScreen
				return m, m.setupChallenge()
			}
		}
	case challengeScreen:
		switch k {
		case "esc":
			m.screen = homeScreen
		case "t":
			m.think = m.thinkSetting().Next()
			_ = RememberThink(m.opts.Home, string(m.think))
		case "m":
			return m, m.openModels()
		case "s":
			return m.requestSetup()
		case "enter":
			if m.preparingChallenge {
				return m, nil
			}
			if m.modelName == "choose model" && m.opts.ModelWarning == "" {
				return m, m.openModels()
			}
			return m, m.preparePlay()
		case "?":
			m.returnScreen = m.screen
			m.screen = helpScreen
		}
	case modelScreen:
		switch k {
		case "esc":
			m.screen = m.returnScreen
		case "down", "j":
			if m.modelIndex+1 < len(m.models) {
				m.modelIndex++
			}
		case "up", "k":
			if m.modelIndex > 0 {
				m.modelIndex--
			}
		case "enter":
			if len(m.models) > 0 {
				if !modelSupportsTools(m.models[m.modelIndex]) {
					m.modelError = "This model does not support tools. Choose a model marked tools."
					return m, nil
				}
				m.modelName = m.models[m.modelIndex].Name
				if err := saveSettings(m.opts.Home, settings{Model: m.modelName}); err != nil {
					m.notice = err.Error()
				}
				m.screen = m.returnScreen
				if m.screen == workScreen {
					if m.workSession == nil {
						return m, m.enterWork()
					}
					return m, m.warmWork()
				}
			}
		}
	case playScreen:
		switch k {
		case "ctrl+c":
			if m.loading {
				m.stopConnecting()
				m.items = append(m.items, transcriptItem{Kind: "marker", Text: "[interrupted]"})
				m.lastCtrlC = time.Now()
				m.notice = "Press ctrl+c again to quit"
				return m, nil
			}
			if m.busy {
				if m.cancel != nil {
					m.cancel()
				}
				m.notice = "Interrupting…"
				return m, nil
			}
			if time.Since(m.lastCtrlC) < 2*time.Second {
				if m.agent == nil {
					return m, tea.Quit
				}
				return m, m.finish("abandoned")
			}
			m.lastCtrlC = time.Now()
			m.notice = "Press ctrl+c again to quit"
			return m, nil
		case "esc":
			if m.loading {
				m.stopConnecting()
				m.items = append(m.items, transcriptItem{Kind: "marker", Text: "[interrupted]"})
				m.notice = "Connection interrupted. Enter a message to retry."
				return m, nil
			}
			if m.busy {
				if m.cancel != nil {
					m.cancel()
				}
				m.notice = "Interrupting…"
				return m, nil
			}
			m.notice = "Type /done to finish or /quit to leave"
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
		case "ctrl+j":
			m.editChatInput(k)
			return m, nil
		case "backspace":
			m.editChatInput(k)
			return m, nil
		case "enter":
			raw := strings.TrimSpace(m.input)
			if raw == "" {
				return m, nil
			}
			if m.busy {
				m.input = ""
				switch raw {
				case "/done":
					if m.loading && len(m.queued) == 0 {
						m.stopConnecting()
						m.screen = challengeScreen
						m.notice = "No run started."
						return m, nil
					}
					m.pendingDone = true
					m.notice = "/done queued"
					if m.cancel != nil {
						m.notice += " · interrupting reply"
						m.cancel()
					}
				case "/quit":
					if m.loading && len(m.queued) == 0 {
						m.stopConnecting()
						m.screen = homeScreen
						m.notice = "No run started."
						return m, nil
					}
					m.pendingQuit = true
					m.notice = "/quit queued"
					if m.cancel != nil {
						m.notice += " · interrupting reply"
						m.cancel()
					}
				default:
					m.queued = append(m.queued, raw)
					m.notice = "Message queued for the next turn"
				}
				return m, nil
			}
			if raw == "/done" {
				m.input = ""
				if m.agent == nil {
					m.screen = challengeScreen
					m.notice = "No run started."
					return m, nil
				}
				return m, m.finish("done")
			}
			if raw == "/quit" {
				m.input = ""
				if m.agent == nil {
					m.screen = homeScreen
					return m, nil
				}
				return m, m.finish("abandoned")
			}
			if m.agent == nil {
				cmd := m.preparePlay()
				m.queued = append(m.queued, raw)
				m.notice = "Message queued for the next turn"
				return m, cmd
			}
			return m, m.sendTurn(raw)
		default:
			m.editChatInput(k)
			return m, nil
		}
	case workScreen:
		return m.workKey(k)
	case resultsScreen:
		if m.choosingMode {
			switch k {
			case "b":
				m.choosingMode = false
				return m, m.submitRun(account.ModeBlind)
			case "i":
				m.choosingMode = false
				return m, m.submitRun(account.ModeInformed)
			case "esc":
				m.choosingMode = false
			}
			return m, nil
		}
		if m.submitBusy && (k == "enter" || k == "r") {
			return m, nil
		}
		switch k {
		case "s":
			if m.submitBusy || m.submitted || m.submissionIssue != nil {
				return m, nil
			}
			if errors.Is(m.identityErr, account.ErrNotSignedIn) || errors.Is(m.identityErr, account.ErrRevoked) {
				m.submitErr = "run: puddle login"
				return m, nil
			}
			m.submitErr = ""
			m.choosingMode = true
			return m, nil
		case "enter":
			m.screen = homeScreen
			m.agent = nil
		case "r":
			return m, m.preparePlay()
		case "q":
			return m, tea.Quit
		}
	case helpScreen:
		if k == "esc" || k == "?" || k == "enter" {
			m.screen = m.returnScreen
		}
	}
	return m, nil
}

// thinkSetting is the player's thinking choice: the command line, else the saved choice,
// else auto.
func (m *Model) thinkSetting() harness.ThinkSetting {
	if m.think == "" {
		s := m.opts.Think
		if s == "" {
			s = LastUsedThink(m.opts.Home)
		}
		m.think, _ = harness.ParseThink(s)
		if m.think == "" {
			m.think = harness.ThinkAuto
		}
	}
	return m.think
}
