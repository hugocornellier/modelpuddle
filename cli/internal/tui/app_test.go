package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/account"
	"modelpuddle.com/puddle/internal/agent"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/testutil"
	"modelpuddle.com/puddle/internal/tools"
	"modelpuddle.com/puddle/internal/work"
)

func newTestModel(t *testing.T, url string) *Model {
	t.Helper()
	m, err := New(Options{Home: t.TempDir(), ChallengesDir: "../../../challenges", OllamaURL: url, Model: "fake:latest"})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.entries) == 0 {
		t.Fatal("missing real challenge")
	}
	for _, e := range m.entries {
		if e.Challenge.Meta.ID == "abc-001" {
			m.entries = []entry{e}
			m.selected = 0
			return m
		}
	}
	t.Fatal("missing abc-001 challenge")
	return m
}
func press(m *Model, k rune) tea.Cmd {
	_, cmd := m.Update(tea.KeyPressMsg{Code: k, Text: string(k)})
	return cmd
}
func special(m *Model, k rune) tea.Cmd { _, cmd := m.Update(tea.KeyPressMsg{Code: k}); return cmd }

func TestListNavigationFilterAndOpen(t *testing.T) {
	m := newTestModel(t, "")
	copyEntry := m.entries[0]
	copyEntry.Challenge.Meta.ID = "xyz-002"
	copyEntry.Challenge.Meta.Title = "Another puzzle"
	m.entries = append(m.entries, copyEntry)
	press(m, 'j')
	if m.selected != 1 {
		t.Fatal("j did not move")
	}
	press(m, 'k')
	if m.selected != 0 {
		t.Fatal("k did not move")
	}
	press(m, '/')
	for _, r := range "xyz" {
		press(m, r)
	}
	special(m, tea.KeyEnter)
	if m.filter != "xyz" || m.selected != 1 || len(m.matches()) != 1 {
		t.Fatalf("filter: %q selected %d", m.filter, m.selected)
	}
	special(m, tea.KeyEnter)
	if m.screen != challengeScreen {
		t.Fatal("challenge did not open")
	}
	if !strings.Contains(m.render(), "Mode 1") && !strings.Contains(m.render(), "MODE 1") {
		t.Fatal("challenge reminder missing")
	}
}

func TestHomeWorkShortcut(t *testing.T) {
	m := newTestModel(t, "")
	if !strings.Contains(ansi.Strip(m.render()), "[w] Work mode") {
		t.Fatal("work mode is not visible on the home screen")
	}
	press(m, 'w')
	if m.screen != workScreen || m.workSession == nil || !strings.Contains(ansi.Strip(m.render()), m.workSession.ID) {
		t.Fatal("w did not open full-screen work chat")
	}
}

func TestSharedChatViewCapturesWheelAndBoundsHistory(t *testing.T) {
	m := newTestModel(t, "")
	m.screen = playScreen
	for i := 0; i < 80; i++ {
		m.items = append(m.items, transcriptItem{Kind: "user", Text: fmt.Sprintf("line %d", i)})
	}
	view := m.View()
	if !view.AltScreen || view.MouseMode != tea.MouseModeCellMotion {
		t.Fatal("chat does not keep the full-screen mouse-enabled view")
	}
	m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if m.scroll == 0 {
		t.Fatal("wheel did not scroll challenge history")
	}
	m.scroll = 100000
	_ = m.render()
	if m.scroll >= 100000 {
		t.Fatal("scroll escaped conversation history")
	}
	m.screen = workScreen
	m.scroll = 0
	m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if m.scroll == 0 {
		t.Fatal("wheel did not scroll work history")
	}
}

func TestWorkChatUsesSharedComposerAndApproval(t *testing.T) {
	m := newTestModel(t, "")
	press(m, 'w')
	if m.screen != workScreen || m.workSession == nil {
		t.Fatal("work chat did not start")
	}
	for _, r := range "hello" {
		press(m, r)
	}
	if m.input != "hello" || !strings.Contains(ansi.Strip(m.render()), "hello") {
		t.Fatal("work chat did not use the shared composer")
	}
	reply := make(chan work.Decision, 1)
	m.Update(workApprovalMsg{approval: work.Approval{Action: "command in /tmp: pwd"}, reply: reply})
	if !strings.Contains(ansi.Strip(m.render()), "APPROVAL REQUIRED") {
		t.Fatal("approval was not shown inside chat")
	}
	press(m, 'a')
	if m.workApproval == nil {
		t.Fatal("a answered an approval that offers no always option")
	}
	press(m, 'n')
	if <-reply != work.Declined {
		t.Fatal("denied command was approved")
	}
	if m.workApproval != nil {
		t.Fatal("approval overlay did not close")
	}
}

func TestWorkApprovalCanAlwaysAllowASite(t *testing.T) {
	m := newTestModel(t, "")
	press(m, 'w')
	reply := make(chan work.Decision, 1)
	m.Update(workApprovalMsg{approval: work.Approval{Action: "web_fetch https://example.com/docs", Preview: "Question for the page: what changed?", Always: "example.com"}, reply: reply})
	view := ansi.Strip(m.render())
	if !strings.Contains(view, "web_fetch https://example.com/docs") || !strings.Contains(view, "a always allow example.com") {
		t.Fatalf("site approval does not show the URL and the always option:\n%s", view)
	}
	press(m, 'a')
	if <-reply != work.AlwaysAllowed || m.workApproval != nil {
		t.Fatal("a did not always allow the site")
	}
}

func TestWorkLoadsTheModelOnOpen(t *testing.T) {
	m := newTestModel(t, "")
	if cmd := press(m, 'w'); cmd == nil || !m.workWarming {
		t.Fatal("opening work mode did not start loading the model")
	}
	if view := ansi.Strip(m.render()); !strings.Contains(view, "Loading fake:latest… you can type while it loads") {
		t.Fatalf("no loading line while the model loads:\n%s", view)
	}
	for _, r := range "hi" {
		press(m, r)
	}
	special(m, tea.KeyEnter)
	if view := ansi.Strip(m.render()); !strings.Contains(view, "Loading fake:latest…") || strings.Contains(view, "Thinking…") {
		t.Fatalf("a message sent during the load should show Loading, not Thinking:\n%s", view)
	}
	m.Update(workWarmMsg{m.warmID - 1})
	if !m.workWarming {
		t.Fatal("an older load finishing ended the current one")
	}
	m.Update(workWarmMsg{m.warmID})
	if view := ansi.Strip(m.render()); m.workWarming || strings.Contains(view, "Loading") || !strings.Contains(view, "Thinking…") {
		t.Fatalf("loading did not end:\n%s", view)
	}
}

func TestWorkModelChoiceAppliesToTheNextMessage(t *testing.T) {
	m := newTestModel(t, "")
	m.models = []api.ListModelResponse{{Name: "fake:latest"}, {Name: "other:latest"}}
	press(m, 'w')
	m.Update(workWarmMsg{m.warmID})
	m.input = ""
	press(m, 'm')
	if m.screen != modelScreen {
		t.Fatal("m did not open the model picker")
	}
	press(m, 'j')
	if cmd := special(m, tea.KeyEnter); cmd == nil || !m.workWarming || m.screen != workScreen {
		t.Fatal("choosing a model did not return to work and load it")
	}
	for _, r := range "hi" {
		press(m, r)
	}
	special(m, tea.KeyEnter)
	if m.workSession.Model != "other:latest" {
		t.Fatalf("message uses %q, want the chosen other:latest", m.workSession.Model)
	}
}

func TestWorkResumeHidesTheTimeNote(t *testing.T) {
	m := newTestModel(t, "")
	m.models = []api.ListModelResponse{{Name: "fake:latest"}}
	s, err := work.NewSession(m.opts.Home, t.TempDir(), "fake:latest")
	if err != nil {
		t.Fatal(err)
	}
	s.Messages = append(s.Messages, api.Message{Role: "user", Content: "what time is it?\n\n[Current local date and time: Wednesday, October 7, 2026, 1:45 PM ADT (UTC-03:00)]"})
	if err := work.Save(m.opts.Home, s); err != nil {
		t.Fatal(err)
	}
	press(m, 'w')
	if cmd := m.resumeWork(s.ID); cmd == nil {
		t.Fatal("resuming did not load the session's model")
	}
	if len(m.items) != 1 || m.items[0].Text != "what time is it?" {
		t.Fatalf("resumed transcript: %+v", m.items)
	}
}

func TestWorkResumePickerStaysInChat(t *testing.T) {
	m := newTestModel(t, "")
	press(m, 'w')
	m.input = "/resume"
	special(m, tea.KeyEnter)
	if m.screen != workScreen || !m.workChoosingResume || !strings.Contains(ansi.Strip(m.render()), "RESUME A WORK SESSION") {
		t.Fatal("resume picker left the shared chat")
	}
	special(m, tea.KeyEscape)
	if m.workChoosingResume {
		t.Fatal("resume picker did not close")
	}
}

func TestOptionBackspaceDeletesWordLikeClaudeCode(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", ""},
		{"hello", ""},
		{"hello world", "hello "},
		{"hello world  ", "hello "},
		{"fix the bug.", "fix the "},
		{"path/to/file.go", "path/to/file."},
		{"foo_bar", "foo_"},
		{"run npm test --watch", "run npm test --"},
		{"line one\n", "line "},
		{"see 3.14", "see 3."},
		{"café au lait", "café au "},
		{"cafe\u0301", ""},
		{"...  ", ""},
	} {
		if got := deleteWordBefore(tc.in); got != tc.want {
			t.Errorf("deleteWordBefore(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	optionBackspace := tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModAlt}
	if optionBackspace.String() != "alt+backspace" {
		t.Fatalf("option+backspace arrives as %q", optionBackspace.String())
	}
	m := newTestModel(t, "")
	press(m, '/')
	m.filterDraft = "abc 001"
	m.Update(optionBackspace)
	if m.filterDraft != "abc " {
		t.Fatalf("filter after option+backspace: %q", m.filterDraft)
	}
	special(m, tea.KeyEscape)
	press(m, 'w')
	m.input = "list my files"
	m.Update(optionBackspace)
	if m.input != "list my " {
		t.Fatalf("work input after option+backspace: %q", m.input)
	}
	m.screen = playScreen
	m.input = "fix the bug"
	m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModCtrl})
	if m.input != "fix the " {
		t.Fatalf("challenge input after ctrl+backspace: %q", m.input)
	}
}

func TestChatMessagesUseBackgroundInsteadOfSpeakerLabels(t *testing.T) {
	m := newTestModel(t, "")
	m.modelName = "qwen3:4b-instruct"
	m.items = []transcriptItem{{Kind: "user", Text: "first line\nsecond line"}, {Kind: "assistant", Text: "A plain reply."}}
	for _, screen := range []screen{playScreen, workScreen} {
		m.screen = screen
		body, _ := m.chatView()
		joined := strings.Join(body, "\n")
		plain := ansi.Strip(joined)
		if strings.Contains(plain, "YOU") || strings.Contains(plain, "◆ qwen3:4b-instruct") {
			t.Fatalf("speaker label repeated in %v: %q", screen, plain)
		}
		if !strings.Contains(joined, "48;2;65;68;75") || !strings.Contains(plain, "› first line") || !strings.Contains(plain, "second line") {
			t.Fatalf("user message lacks grey background in %v: %q", screen, joined)
		}
		for _, line := range body {
			if strings.Contains(line, "› first line") {
				greyEnd := strings.Index(line, "\x1b[0m")
				if greyEnd < 0 || ansi.StringWidth(line[:greyEnd]) != m.width-3 {
					t.Fatalf("grey band does not cover the message row in %v: %q", screen, line)
				}
			}
		}
		if !strings.Contains(plain, "A plain reply.") {
			t.Fatalf("assistant reply missing in %v: %q", screen, plain)
		}
	}
	m.theme.dark = false
	m.screen = workScreen
	light, _ := m.chatView()
	if !strings.Contains(strings.Join(light, "\n"), "48;2;231;233;237") {
		t.Fatal("user message has no contrasting background in light terminals")
	}
}

func TestChatComposerStaysVisibleWithMultilineToolOutput(t *testing.T) {
	m := newTestModel(t, "")
	m.width, m.height = 252, 69
	m.input = "next message"
	for i := 0; i < 40; i++ {
		m.items = append(m.items, transcriptItem{Kind: "user", Text: fmt.Sprintf("question %d", i)}, transcriptItem{Kind: "assistant", Text: "A short answer."})
	}
	m.items = append(m.items, transcriptItem{Kind: "tool", Name: "run_command", Summary: "first line\nsecond line\nthird line"})
	for _, mode := range []screen{workScreen, playScreen} {
		m.screen = mode
		rows := strings.Split(ansi.Strip(m.render()), "\n")
		if len(rows) != m.height {
			t.Fatalf("%v frame has %d rows, want %d", mode, len(rows), m.height)
		}
		if !strings.Contains(rows[m.height-3], "❯ next message▌") {
			t.Fatalf("%v composer disappeared: %q", mode, rows[m.height-5:])
		}
	}
}

func TestAssistantMarkdownDoesNotAddExtraBlankRow(t *testing.T) {
	m := newTestModel(t, "")
	m.screen = workScreen
	m.items = []transcriptItem{{Kind: "user", Text: "hello"}, {Kind: "assistant", Text: "Hello back."}}
	body, _ := m.chatView()
	var answer int = -1
	for i, line := range body {
		if strings.Contains(ansi.Strip(line), "Hello back.") {
			answer = i
			break
		}
	}
	if answer < 1 || strings.TrimSpace(ansi.Strip(body[answer-1])) != "" || (answer >= 2 && strings.TrimSpace(ansi.Strip(body[answer-2])) == "") {
		t.Fatalf("assistant has extra blank rows: %q", body)
	}
}
func TestModelPickerPersistsAndHeader(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"models":[{"name":"fake:latest","size":1000000000,"details":{"parameter_size":"1B","quantization_level":"Q4"},"capabilities":["completion","tools"]},{"name":"small:latest","size":2000000000,"details":{"parameter_size":"2B","quantization_level":"Q8"},"capabilities":["completion"]}]}`)
	}))
	defer server.Close()
	m := newTestModel(t, server.URL)
	cmd := press(m, 'm')
	if cmd == nil {
		t.Fatal("no model fetch")
	}
	_, _ = m.Update(cmd())
	if m.screen != modelScreen || len(m.models) != 2 {
		t.Fatalf("picker: %v %d", m.screen, len(m.models))
	}
	press(m, 'j')
	special(m, tea.KeyEnter)
	if m.screen != modelScreen || !strings.Contains(m.modelError, "does not support tools") {
		t.Fatalf("model without tools was accepted: %s", m.modelName)
	}
	press(m, 'k')
	special(m, tea.KeyEnter)
	if m.modelName != "fake:latest" || m.screen != homeScreen {
		t.Fatalf("selection: %s", m.modelName)
	}
	if loadSettings(m.opts.Home).Model != "fake:latest" {
		t.Fatal("selection not persisted")
	}
	if !strings.Contains(m.render(), "fake:latest") {
		t.Fatal("header badge missing")
	}
}

func TestModelFromPreviousProviderIsNotSilentlyReused(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tags" {
			fmt.Fprint(w, `{"models":[{"name":"new:latest","capabilities":["tools"]}]}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	home := t.TempDir()
	if err := RememberModel(home, "old:latest"); err != nil {
		t.Fatal(err)
	}
	m, err := New(Options{Home: home, ChallengesDir: "../../../challenges", OllamaURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	m.Update(m.loadModels()())
	if m.modelName != "choose model" || !strings.Contains(m.notice, "previous model") {
		t.Fatalf("previous model was silently replaced: %q, %q", m.modelName, m.notice)
	}
	m.screen = challengeScreen
	special(m, tea.KeyEnter)
	if m.screen != modelScreen {
		t.Fatalf("challenge started without selecting a model: %d", m.screen)
	}
}

func TestInitialChallengeConnectionFailureReturnsToChallenge(t *testing.T) {
	m := newTestModel(t, "http://127.0.0.1:1")
	m.loading = true
	m.screen = playScreen
	m.modelName = "previous:latest"
	m.Update(modelsMsg{err: errors.New("connection refused")})
	if m.loading || m.screen != challengeScreen || m.notice == "" {
		t.Fatalf("connection failure left Puddle loading: %+v", m)
	}
}
func TestModelChoiceIgnoresChallengeFeaturedModel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"models":[{"name":"zeta:latest"},{"name":"alpha:latest"}]}`)
	}))
	defer server.Close()
	home := t.TempDir()
	m, err := New(Options{Home: home, ChallengesDir: "../../../challenges", OllamaURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	m.Update(m.loadModels()())
	if m.modelName != "alpha:latest" {
		t.Fatalf("first installed model should be alphabetical: %q", m.modelName)
	}
	c := m.entries[0].Challenge
	direct, err := New(Options{Home: t.TempDir(), ChallengesDir: "../../../challenges", OllamaURL: server.URL, InitialChallenge: &c})
	if err != nil {
		t.Fatal(err)
	}
	_, start := direct.Update(direct.loadModels()())
	if direct.modelName != "alpha:latest" || direct.screen != playScreen || start == nil {
		t.Fatalf("direct play did not choose alphabetical model: %q screen %d", direct.modelName, direct.screen)
	}
	cmd := m.openModels()
	m.Update(cmd())
	if m.modelIndex != 0 || strings.Contains(ansi.Strip(m.render()), "featured") {
		t.Fatalf("picker recommended a challenge model: index %d", m.modelIndex)
	}
	if err := RememberModel(home, "zeta:latest"); err != nil {
		t.Fatal(err)
	}
	m, err = New(Options{Home: home, ChallengesDir: "../../../challenges", OllamaURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	cmd = m.openModels()
	m.Update(cmd())
	if m.modelName != "zeta:latest" || m.modelIndex != 1 {
		t.Fatalf("last-used model not selected: %q index %d", m.modelName, m.modelIndex)
	}
}
func TestModelPickerUnavailable(t *testing.T) {
	m := newTestModel(t, "http://127.0.0.1:1")
	cmd := press(m, 'm')
	_, _ = m.Update(cmd())
	view := ansiPattern.ReplaceAllString(m.render(), "")
	if m.screen != modelScreen || !strings.Contains(view, "Puddle cannot reach the selected model source") || !strings.Contains(view, "puddle setup") {
		t.Fatal("missing connection error")
	}
}
func TestMissingModelFolderOpensWithWarningAndSetupKey(t *testing.T) {
	warning := "Model folder unavailable: /Volumes/Gone/models. press s to choose a new model folder."
	m, err := New(Options{Home: t.TempDir(), ChallengesDir: "../../../challenges", OllamaURL: "http://127.0.0.1:1", Model: "fake:latest", ModelWarning: warning})
	if err != nil {
		t.Fatal(err)
	}
	red := m.theme.bad("⚠")
	if red == "⚠" || !strings.Contains(m.render(), red[:strings.Index(red, "⚠")]+"  ⚠ Model folder unavailable:") {
		t.Fatalf("home has no red warning: %q", m.render())
	}
	if !strings.Contains(ansi.Strip(m.render()), "s new model folder") {
		t.Fatal("home footer does not offer the setup key")
	}
	special(m, tea.KeyEnter)
	if cmd := special(m, tea.KeyEnter); cmd != nil || m.screen != challengeScreen || m.loading || !strings.Contains(ansi.Strip(m.render()), "/Volumes/Gone/models") {
		t.Fatalf("a challenge started without a model folder: screen %d, loading %v", m.screen, m.loading)
	}
	if cmd := press(m, 'm'); cmd != nil || m.modelError != warning {
		t.Fatal("the model list probed an engine while the folder is missing")
	}
	special(m, tea.KeyEscape)
	m.screen = homeScreen
	if cmd := press(m, 's'); cmd == nil || !m.setupRequested {
		t.Fatal("s did not request setup")
	}
	plain, err := New(Options{Home: t.TempDir(), ChallengesDir: "../../../challenges", Model: "fake:latest"})
	if err != nil {
		t.Fatal(err)
	}
	if cmd := press(plain, 's'); cmd != nil || plain.setupRequested {
		t.Fatal("s quit Puddle with a working model folder")
	}
	c, err := challenge.Load("../../../challenges/abc-001")
	if err != nil {
		t.Fatal(err)
	}
	direct, err := New(Options{Home: t.TempDir(), ChallengesDir: "../../../challenges", Model: "fake:latest", InitialChallenge: &c, ModelWarning: warning})
	if err != nil || direct.screen != challengeScreen || direct.loading {
		t.Fatalf("play opened without a model folder: %v", err)
	}
	unchosen, err := New(Options{Home: t.TempDir(), ChallengesDir: "../../../challenges", ModelWarning: warning})
	if err != nil {
		t.Fatal(err)
	}
	special(unchosen, tea.KeyEnter)
	special(unchosen, tea.KeyEnter)
	if unchosen.screen != challengeScreen || !strings.Contains(unchosen.notice, "Press s") {
		t.Fatalf("enter without a model left the challenge screen: %d %q", unchosen.screen, unchosen.notice)
	}
	work, err := New(Options{Home: t.TempDir(), ChallengesDir: "../../../challenges", Model: "fake:latest", InitialWork: true, ModelWarning: warning})
	if err != nil || work.loading || !strings.Contains(ansi.Strip(work.render()), "/Volumes/Gone/models") {
		t.Fatalf("work mode without a model folder: %v", err)
	}
	if cmd := press(work, 's'); cmd == nil || !work.setupRequested {
		t.Fatal("s on the work screen did not request setup")
	}
}
func TestBrowserShowsModelSourceSetupMessage(t *testing.T) {
	m, err := New(Options{Home: t.TempDir(), ChallengesDir: "../../../challenges", OllamaURL: "http://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	m.Update(m.loadModels()())
	view := ansi.Strip(m.render())
	if !strings.Contains(view, "Puddle cannot reach the selected model source") || !strings.Contains(view, "puddle setup") || strings.Contains(strings.ToLower(view), "qwen") {
		t.Fatalf("browser Ollama message: %q", view)
	}
}
func TestUpdateNoticeVisibleOnInteractiveScreens(t *testing.T) {
	notice := "puddle 1.2.4 is available. Run: puddle update"
	m, err := New(Options{Home: t.TempDir(), ChallengesDir: "../../../challenges", Model: "fake:latest", UpdateNotice: notice})
	if err != nil {
		t.Fatal(err)
	}
	for _, screen := range []screen{homeScreen, challengeScreen, playScreen} {
		m.screen = screen
		if !strings.Contains(ansi.Strip(m.render()), notice) {
			t.Fatalf("notice missing on screen %d", screen)
		}
	}
}
func TestTestToolStylingUsesResultNotWording(t *testing.T) {
	theme := theme{dark: true}
	passing := ansi.Strip(theme.tool("run_tests", "", "display wording can change", true, 80))
	failing := ansi.Strip(theme.tool("run_tests", "", "All 3 included tests passed", false, 80))
	if !strings.Contains(passing, "✓ display wording can change") || !strings.Contains(failing, "✗ All 3 included tests passed") {
		t.Fatalf("tool styling must follow counts: pass %q, fail %q", passing, failing)
	}
}
func TestSmallWindowAndIdleCtrlC(t *testing.T) {
	m := newTestModel(t, "")
	m.width = 79
	m.height = 23
	if !strings.Contains(ansiPattern.ReplaceAllString(m.render(), ""), "Make the window bigger") {
		t.Fatal("small-window message missing")
	}
	m.width = 100
	m.height = 30
	m.screen = playScreen
	m.agent = &agent.Agent{}
	press(m, 'a')
	press(m, ' ')
	press(m, 'b')
	if m.input != "a b" {
		t.Fatalf("space was lost from input: %q", m.input)
	}
	m.key("ctrl+j")
	if m.input != "a b\n" {
		t.Fatalf("newline was lost: %q", m.input)
	}
	_, cmd := m.key("ctrl+c")
	if cmd != nil || !strings.Contains(m.notice, "again") {
		t.Fatal("first ctrl+c must only warn")
	}
	_, cmd = m.key("ctrl+c")
	if cmd == nil {
		t.Fatal("second ctrl+c must quit")
	}
}

// A full context window ends the run: the TUI says so plainly and ends it as cap_hit, even
// with messages queued.
func TestPlayContextWindowFullEndsTheRun(t *testing.T) {
	m := newTestModel(t, "")
	m.screen = playScreen
	m.width, m.height = 100, 30
	m.agent = &agent.Agent{Config: harness.Config{Version: "0.2.1-dev", NumCtx: 16384}}
	m.busy, m.queued = true, []string{"keep going"}
	_, cmd := m.Update(turnDoneMsg{agent.ErrContextFull})
	if cmd == nil || !m.busy || len(m.queued) != 0 || m.notice != "Running tests…" {
		t.Fatalf("the run did not end: cmd %v, busy %v, queued %q, notice %q", cmd != nil, m.busy, m.queued, m.notice)
	}
	last := m.items[len(m.items)-1]
	if last.Kind != "marker" || !strings.Contains(last.Text, "context window full") || !strings.Contains(last.Text, "16K window") || !strings.Contains(last.Text, "cap hit") {
		t.Fatalf("marker: %+v", last)
	}
	for _, item := range m.items {
		if item.Kind == "error" {
			t.Fatalf("a full window shown as an error: %+v", item)
		}
	}
}

func TestPlayInferenceDoesNotGrowWhileTyping(t *testing.T) {
	m := newTestModel(t, "")
	m.screen = playScreen
	m.width, m.height = 100, 30
	m.agent = &agent.Agent{Config: harness.Config{Version: "0.1.2-dev"}}
	m.runStarted = time.Now()
	m.Update(replyMsg{prompt: 10, eval: 2, turns: 1, inferenceMS: 12_400})
	before := ansi.Strip(m.render())
	if !strings.Contains(before, "12.4 s inference") {
		t.Fatalf("initial inference missing: %q", before)
	}
	m.width = 80
	if compact := ansi.Strip(m.render()); !strings.Contains(compact, "12.4 s inference") {
		t.Fatalf("80-column inference missing: %q", compact)
	}
	m.width = 100
	m.runStarted = m.runStarted.Add(-5 * time.Minute)
	m.input = "Thinking about the next prompt"
	m.Update(tickMsg(time.Now()))
	after := ansi.Strip(m.render())
	if !strings.Contains(after, "12.4 s inference") || m.inferenceMS != 12_400 {
		t.Fatalf("inference advanced while typing: %q", after)
	}
	m.Update(replyMsg{prompt: 20, eval: 4, turns: 2, inferenceMS: 15_100})
	if !strings.Contains(ansi.Strip(m.render()), "15.1 s inference") {
		t.Fatal("completed reply did not update inference")
	}
}

func TestPlayFooterKeepsStopHintAcrossWidths(t *testing.T) {
	for _, tc := range []struct {
		width        int
		prompt, eval int
		inferenceMS  int64
		turns        int
		wantSplit    bool
	}{
		{80, 8433, 1203, 12_400, 1, false},
		{100, 8433, 1203, 12_400, 1, false},
		{120, 8433, 1203, 12_400, 1, true},
		{80, 116331, 4640, 65_000, 3, false},
		{100, 116331, 4640, 65_000, 3, false},
		{120, 116331, 4640, 65_000, 3, true},
	} {
		m := newTestModel(t, "")
		m.screen = playScreen
		m.width, m.height = tc.width, 30
		m.agent = &agent.Agent{Config: harness.Config{Version: "0.1.2-dev"}}
		m.promptTokens, m.evalTokens, m.turns, m.inferenceMS = tc.prompt, tc.eval, tc.turns, tc.inferenceMS
		m.runStarted = time.Now()
		m.lastTest = "tests 3/3"
		_, styled := m.playView()
		footer := ansi.Strip(styled)
		if !strings.Contains(footer, "esc stop") || ansi.StringWidth(styled) > tc.width-3 {
			t.Fatalf("%d columns, %d tokens: footer does not fit with stop hint: %q", tc.width, tc.prompt+tc.eval, footer)
		}
		hasSplit := strings.Contains(footer, " in / ")
		if hasSplit != tc.wantSplit {
			t.Fatalf("%d columns, %d tokens: split=%v, footer=%q", tc.width, tc.prompt+tc.eval, hasSplit, footer)
		}
		if tc.width == 100 && tc.prompt == 8433 && !strings.Contains(footer, "^J newline") {
			t.Fatalf("100-column play footer lost long hint: %q", footer)
		}
		if tc.inferenceMS == 65_000 && (!strings.Contains(footer, "1 m 05 s") || !strings.Contains(footer, "3 turns")) {
			t.Fatalf("long score missing: %q", footer)
		}
	}
}

func TestPlayStreamingToolsStatusAndResults(t *testing.T) {
	const paragraph = "The settings page asks for the profile repeatedly because the effect depends on a fresh options object each render. I will inspect the hook and keep its dependency stable before running tests."
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			fmt.Fprint(w, `{"models":[{"name":"fake:latest","model":"fake:latest"}]}`)
		case "/api/show":
			fmt.Fprint(w, `{"template":"fake","capabilities":["tools"]}`)
		case "/api/generate":
			fmt.Fprint(w, `{"done":true}`)
		case "/api/chat":
			if _, err := testutil.ValidateChatRequest(r.Body); err != nil {
				t.Error(err)
				http.Error(w, err.Error(), 400)
				return
			}
			i := requests.Add(1)
			switch i {
			case 1:
				fmt.Fprintf(w, "{\"message\":{\"role\":\"assistant\",\"content\":%q},\"done\":false}\n", paragraph)
				fmt.Fprint(w, `{"message":{"role":"assistant","tool_calls":[{"function":{"name":"read_file","arguments":{"path":"src/useProfile.ts"}}}]},"done":true,"done_reason":"stop","prompt_eval_count":10,"eval_count":2}`+"\n")
			case 2:
				fmt.Fprint(w, `{"message":{"role":"assistant","tool_calls":[{"function":{"name":"edit_file","arguments":{"path":"src/useProfile.ts","old_text":"[options]","new_text":"[userId]"}}}]},"done":true,"done_reason":"stop","prompt_eval_count":10,"eval_count":2}`+"\n")
			case 3:
				fmt.Fprint(w, `{"message":{"role":"assistant","tool_calls":[{"function":{"name":"run_tests","arguments":{}}}]},"done":true,"done_reason":"stop","prompt_eval_count":10,"eval_count":2}`+"\n")
			default:
				fmt.Fprint(w, `{"message":{"role":"assistant","content":"Fixed and tested."},"done":true,"done_reason":"stop","prompt_eval_count":10,"eval_count":2}`+"\n")
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	m := newTestModel(t, server.URL)
	m.screen = challengeScreen
	cmd := special(m, tea.KeyEnter)
	_, _ = m.Update(cmd())
	if m.screen != playScreen || m.agent == nil {
		t.Fatal("play did not start")
	}
	ch := make(chan tea.Msg, 50)
	m.deliver = func(msg tea.Msg) { ch <- msg }
	turn := m.sendTurn("Fix it")
	batch, ok := turn().(tea.BatchMsg)
	if !ok {
		t.Fatal("expected batch")
	}
	done := batch[0]()
	close(ch)
	var streamed, tool bool
	var streamingLines, completedLines []string
	for msg := range ch {
		if _, ok := msg.(streamMsg); ok {
			streamed = true
		}
		if x, ok := msg.(toolMsg); ok && x.name == "run_tests" {
			tool = true
		}
		m.Update(msg)
		if _, ok := msg.(streamMsg); ok && streamingLines == nil {
			streamingLines = paragraphLines(m)
		}
		if _, ok := msg.(replyMsg); ok && completedLines == nil {
			completedLines = paragraphLines(m)
		}
	}
	m.Update(done)
	if len(streamingLines) < 2 || !reflect.DeepEqual(streamingLines, completedLines) || !strings.HasPrefix(streamingLines[0], "    ") {
		t.Fatalf("reply shifted or rewrapped:\nstreaming: %q\ncomplete: %q", streamingLines, completedLines)
	}
	t.Logf("mid-stream frame:\n%s\ncompleted frame:\n%s", strings.Join(streamingLines, "\n"), strings.Join(completedLines, "\n"))
	if !streamed || !tool || m.agent.Total() != 48 || m.agent.LastTest == nil || m.agent.LastTest.Passed != 3 {
		t.Fatalf("play: stream %v tool %v tokens %d test %+v", streamed, tool, m.agent.Total(), m.agent.LastTest)
	}
	var styledTest bool
	for _, item := range m.items {
		if item.Kind == "tool" && item.Name == "run_tests" && item.TestPassed && item.Summary == "All 3 included tests passed" {
			styledTest = true
		}
	}
	if !styledTest {
		t.Fatalf("test counts did not reach the tool line: %+v", m.items)
	}
	view := ansiPattern.ReplaceAllString(m.render(), "")
	if !strings.Contains(view, "Fixed and tested.") || !strings.Contains(view, "run_tests") || !strings.Contains(view, "48 tokens") {
		t.Fatalf("play view missing content/status:\n%s", view)
	}
	m.input = "/done"
	end := special(m, tea.KeyEnter)
	_, _ = m.Update(end())
	if m.screen != resultsScreen || m.agent.LastTest.Failed != 0 || !strings.Contains(m.render(), "INCLUDED TESTS PASSED") || !strings.Contains(ansi.Strip(m.render()), "All 3 included tests passed") {
		t.Fatal("results screen wrong")
	}
	if m.entries[0].Status != "Solved" || m.entries[0].Best != 48 {
		t.Fatalf("history: %+v", m.entries[0])
	}
	if requests.Load() != 4 {
		t.Fatalf("requests %d", requests.Load())
	}
	m.agent.LastTest.Failed = 1
	m.agent.LastTest.Passed = 2
	if !strings.Contains(ansiPattern.ReplaceAllString(m.render(), ""), "INCLUDED TESTS DID NOT PASS") || !strings.Contains(ansi.Strip(m.render()), "2 of 3 included tests passed") {
		t.Fatal("failure banner missing")
	}
	if !strings.Contains(ansiPattern.ReplaceAllString(m.render(), ""), "No score") {
		t.Fatal("failed run should not be compared as a score")
	}
}

func paragraphLines(m *Model) []string {
	body, _ := m.playView()
	var lines []string
	for _, styled := range body {
		line := ansi.Strip(styled)
		if strings.Contains(line, "The settings page asks for the profile") {
			lines = append(lines, line)
			continue
		}
		if len(lines) > 0 {
			if strings.TrimSpace(line) == "" || strings.Contains(line, "Thinking…") {
				break
			}
			lines = append(lines, line)
		}
	}
	return lines
}

func TestEscapeInterruptsGeneration(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			fmt.Fprint(w, `{"models":[{"name":"fake:latest","model":"fake:latest"}]}`)
		case "/api/show":
			fmt.Fprint(w, `{"template":"fake"}`)
		case "/api/generate":
			fmt.Fprint(w, `{"done":true}`)
		case "/api/chat":
			if _, err := testutil.ValidateChatRequest(r.Body); err != nil {
				t.Error(err)
				http.Error(w, err.Error(), 400)
				return
			}
			fmt.Fprint(w, `{"message":{"role":"assistant","content":"working"},"done":false}`+"\n")
			w.(http.Flusher).Flush()
			close(started)
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	m := newTestModel(t, server.URL)
	m.screen = challengeScreen
	cmd := special(m, tea.KeyEnter)
	_, _ = m.Update(cmd())
	ch := make(chan tea.Msg, 20)
	m.deliver = func(msg tea.Msg) { ch <- msg }
	turn := m.sendTurn("Slow reply")
	batch := turn().(tea.BatchMsg)
	finished := make(chan tea.Msg, 1)
	go func() { finished <- batch[0]() }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("stream did not start")
	}
	start := time.Now()
	special(m, tea.KeyEsc)
	select {
	case msg := <-finished:
		m.Update(msg)
	case <-time.After(time.Second):
		t.Fatal("esc did not cancel within one second")
	}
	for len(ch) > 0 {
		m.Update(<-ch)
	}
	if m.busy || time.Since(start) >= time.Second {
		t.Fatal("still generating")
	}
	b, err := os.ReadFile(filepath.Join(m.agent.RunDir, "trace.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"event":"user.interrupt"`) {
		t.Fatal("interrupt not traced")
	}
	_, _ = m.agent.End("abandoned")
}

func TestAllScreensFitTerminalCells(t *testing.T) {
	m := newTestModel(t, "")
	m.modelName = "qwen3:4b-instruct"
	m.agent = (agentForGolden{c: m.entries[0].Challenge}).Agent()
	m.promptTokens, m.evalTokens, m.turns = 8433, 1203, 1
	m.lastTest = "tests 3/3"
	m.runStarted = time.Now()
	longCode := "Here is the code:\n```typescript\n" + strings.Repeat("const profile🙂\t= fetchProfile(userId); // long source line ", 5) + "\n```"
	states := []struct {
		name       string
		screen     screen
		items      []transcriptItem
		busy       bool
		input      string
		submitting bool
		choosing   bool
		verdict    *account.Verdict
		submitErr  string
	}{
		{name: "home", screen: homeScreen},
		{name: "challenge", screen: challengeScreen},
		{name: "models", screen: modelScreen},
		{name: "help", screen: helpScreen},
		{name: "play idle", screen: playScreen},
		{name: "play streaming", screen: playScreen, items: []transcriptItem{{Kind: "user", Text: "Fix it"}, {Kind: "assistant", Text: strings.Repeat("The profile🙂\trequest is repeated because options changes. ", 8)}}, busy: true, input: "/done"},
		{name: "play tools", screen: playScreen, items: []transcriptItem{{Kind: "assistant", Text: "Checking files", Complete: true}, {Kind: "tool", Name: "read_file", Path: "src/useProfile.ts", Summary: "38 lines"}, {Kind: "tool", Name: "run_tests", Summary: "All 3 included tests passed", TestPassed: true}}, busy: true, input: "next message"},
		{name: "play long code", screen: playScreen, items: []transcriptItem{{Kind: "assistant", Text: longCode, Complete: true}}, input: "line one\nline two"},
		{name: "results", screen: resultsScreen},
		{name: "results mode choice", screen: resultsScreen, choosing: true},
		{name: "results submitting", screen: resultsScreen, submitting: true},
		{name: "results unsigned", screen: resultsScreen, submitErr: "run: puddle login"},
		{name: "results verdict", screen: resultsScreen, verdict: &account.Verdict{Status: "failed", Mode: account.ModeBlind, Permalink: "https://modelpuddle.com/r/remote1", PublicResult: &account.Counts{Passed: 3, Total: 3}, HiddenResult: &account.Counts{Passed: 4, Total: 6}, Score: account.Score{PromptTokens: 8433, CompletionTokens: 1203, TotalTokens: 9636, HumanTurns: 1}}},
	}
	m.patch = "/Users/example/" + strings.Repeat("very-long-workspace-name/", 7) + "final.patch"
	for _, size := range []struct{ w, h int }{{80, 24}, {100, 30}, {160, 50}} {
		m.width, m.height = size.w, size.h
		for _, state := range states {
			m.screen, m.items, m.busy, m.input = state.screen, state.items, state.busy, state.input
			m.submitBusy, m.submitVerdict, m.submitErr = state.submitting, state.verdict, state.submitErr
			m.choosingMode = state.choosing
			if m.busy {
				m.cancel = func() {}
			} else {
				m.cancel = nil
			}
			got := m.render()
			lines := strings.Split(got, "\n")
			if len(lines) != size.h {
				t.Fatalf("%s %dx%d: %d lines, want %d", state.name, size.w, size.h, len(lines), size.h)
			}
			for i, line := range lines {
				if strings.Contains(line, "\t") || ansi.StringWidth(line) > size.w {
					t.Fatalf("%s %dx%d line %d: %d cells: %q", state.name, size.w, size.h, i+1, ansi.StringWidth(line), ansi.Strip(line))
				}
			}
			if state.screen == playScreen {
				if !strings.Contains(ansi.Strip(lines[size.h-2]), "─") || !strings.Contains(ansi.Strip(lines[size.h-1]), "tokens") {
					t.Fatalf("%s %dx%d lost input bottom rule or status", state.name, size.w, size.h)
				}
			}
		}
	}
}

func TestPlayRowsHaveDistinctInvisibleMarkers(t *testing.T) {
	m := newTestModel(t, "")
	m.screen = playScreen
	for _, size := range []struct{ w, h int }{{80, 24}, {100, 30}, {160, 50}} {
		m.width, m.height = size.w, size.h
		lines := strings.Split(ansi.Strip(m.render()), "\n")
		seen := map[string]bool{}
		for row := 1; row < size.h-1; row++ {
			runes := []rune(lines[row])
			if len(runes) < 2 {
				t.Fatalf("%dx%d row %d has no marker", size.w, size.h, row)
			}
			marker := string(runes[len(runes)-2:])
			if seen[marker] || ansi.StringWidth(marker) != 2 || strings.TrimSpace(marker) != "" {
				t.Fatalf("%dx%d row %d bad marker %q", size.w, size.h, row, marker)
			}
			seen[marker] = true
		}
	}
}

func TestStreamingReplyKeepsIndentAfterWrap(t *testing.T) {
	m := newTestModel(t, "")
	m.screen = playScreen
	m.width, m.height = 80, 24
	m.items = []transcriptItem{{Kind: "assistant", Text: strings.Repeat("profile request repeats because options changes; ", 9)}}
	lines, _ := m.playView()
	wrapped := 0
	for _, line := range lines {
		plain := ansi.Strip(line)
		if strings.Contains(plain, "profile request") || strings.Contains(plain, "options changes") {
			wrapped++
			if !strings.HasPrefix(plain, "  ") {
				t.Fatalf("streaming continuation lost indent: %q", plain)
			}
		}
	}
	if wrapped < 2 {
		t.Fatalf("expected multiple streamed lines, got %d", wrapped)
	}
}

func TestHeaderKeepsModelBadgeWithLongName(t *testing.T) {
	m := newTestModel(t, "")
	m.width, m.height = 80, 24
	m.modelName = "qwen3:4b-instruct"
	m.identity = &account.Identity{Name: strings.Repeat("Alice", 20)}
	header := strings.Split(ansi.Strip(m.render()), "\n")[0]
	if !strings.Contains(header, "◆ qwen3:4b-instruct") || ansi.StringWidth(header) > 80 {
		t.Fatalf("long account name displaced model badge: %q", header)
	}
}

func TestDoneTypedDuringGeneration(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			fmt.Fprint(w, `{"models":[{"name":"fake:latest","model":"fake:latest"}]}`)
		case "/api/show":
			fmt.Fprint(w, `{"template":"fake"}`)
		case "/api/generate":
			fmt.Fprint(w, `{"done":true}`)
		case "/api/chat":
			if _, err := testutil.ValidateChatRequest(r.Body); err != nil {
				t.Error(err)
				http.Error(w, err.Error(), 400)
				return
			}
			fmt.Fprint(w, `{"message":{"role":"assistant","content":"Working on it"},"done":false}`+"\n")
			w.(http.Flusher).Flush()
			close(started)
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	m := newTestModel(t, server.URL)
	m.screen = challengeScreen
	cmd := special(m, tea.KeyEnter)
	_, _ = m.Update(cmd())
	ch := make(chan tea.Msg, 20)
	m.deliver = func(msg tea.Msg) { ch <- msg }
	turn := m.sendTurn("Fix it")
	batch := turn().(tea.BatchMsg)
	finished := make(chan tea.Msg, 1)
	go func() { finished <- batch[0]() }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("stream did not start")
	}
	for _, r := range "/done" {
		press(m, r)
	}
	if !strings.Contains(ansi.Strip(m.render()), "/done") {
		t.Fatal("typed /done is not visible while working")
	}
	special(m, tea.KeyEnter)
	if !m.pendingDone || !strings.Contains(ansi.Strip(m.render()), "queued: /done") {
		t.Fatal("/done was not queued")
	}
	select {
	case done := <-finished:
		for len(ch) > 0 {
			m.Update(<-ch)
		}
		_, end := m.Update(done)
		if end == nil {
			t.Fatal("no finish command")
		}
		_, _ = m.Update(end())
	case <-time.After(4 * time.Second):
		t.Fatal("/done did not cancel and finish")
	}
	if m.screen != resultsScreen {
		t.Fatalf("screen=%d, want results", m.screen)
	}
	if m.submissionIssue == nil || strings.Contains(ansi.Strip(m.render()), "Hidden tests run when you submit.") || strings.Contains(ansi.Strip(m.render()), "s submit") {
		t.Fatal("interrupted results must explain refusal without offering submission")
	}
	b, err := os.ReadFile(filepath.Join(m.agent.RunDir, "trace.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"event":"user.interrupt"`) || !strings.Contains(string(b), `"event":"run.end"`) {
		t.Fatal("interrupt or run.end missing")
	}
}

func TestMessageQueuedDuringGeneration(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var chats atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			fmt.Fprint(w, `{"models":[{"name":"fake:latest","model":"fake:latest"}]}`)
		case "/api/show":
			fmt.Fprint(w, `{"template":"fake"}`)
		case "/api/generate":
			fmt.Fprint(w, `{"done":true}`)
		case "/api/chat":
			if _, err := testutil.ValidateChatRequest(r.Body); err != nil {
				t.Error(err)
				http.Error(w, err.Error(), 400)
				return
			}
			if chats.Add(1) == 1 {
				fmt.Fprint(w, `{"message":{"role":"assistant","content":"working"},"done":false}`+"\n")
				w.(http.Flusher).Flush()
				close(started)
				<-release
				fmt.Fprint(w, `{"message":{"role":"assistant","content":" done"},"done":true,"done_reason":"stop","prompt_eval_count":5,"eval_count":2}`+"\n")
				return
			}
			fmt.Fprint(w, `{"message":{"role":"assistant","content":"second turn"},"done":true,"done_reason":"stop","prompt_eval_count":6,"eval_count":3}`+"\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	m := newTestModel(t, server.URL)
	m.screen = challengeScreen
	cmd := special(m, tea.KeyEnter)
	_, _ = m.Update(cmd())
	ch := make(chan tea.Msg, 20)
	m.deliver = func(msg tea.Msg) { ch <- msg }
	first := m.sendTurn("first")
	firstBatch := first().(tea.BatchMsg)
	firstDone := make(chan tea.Msg, 1)
	go func() { firstDone <- firstBatch[0]() }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("first stream did not start")
	}
	m.input = "second"
	special(m, tea.KeyEnter)
	if len(m.queued) != 1 || m.queued[0] != "second" || !strings.Contains(ansi.Strip(m.render()), "queued: second") {
		t.Fatal("message not shown as queued")
	}
	close(release)
	select {
	case done := <-firstDone:
		for len(ch) > 0 {
			m.Update(<-ch)
		}
		_, cmd = m.Update(done)
	case <-time.After(2 * time.Second):
		t.Fatal("first turn did not finish")
	}
	if cmd == nil || m.turns != 2 {
		t.Fatal("queued turn did not start")
	}
	secondBatch := cmd().(tea.BatchMsg)
	secondDone := secondBatch[0]()
	for len(ch) > 0 {
		m.Update(<-ch)
	}
	m.Update(secondDone)
	if chats.Load() != 2 || m.agent.Turns != 2 || m.busy {
		t.Fatalf("queued turn: chats=%d turns=%d busy=%v", chats.Load(), m.agent.Turns, m.busy)
	}
	_, _ = m.agent.End("abandoned")
}

func delayedReadyOllama(t *testing.T) (*httptest.Server, <-chan struct{}, chan struct{}, *atomic.Int32) {
	t.Helper()
	started := make(chan struct{})
	release := make(chan struct{})
	var chats atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			fmt.Fprint(w, `{"models":[{"name":"fake:latest","model":"fake:latest"}]}`)
		case "/api/show":
			close(started)
			select {
			case <-release:
				fmt.Fprint(w, `{"template":"fake"}`)
			case <-r.Context().Done():
			}
		case "/api/generate":
			fmt.Fprint(w, `{"done":true}`)
		case "/api/chat":
			request, err := testutil.ValidateChatRequest(r.Body)
			if err != nil {
				t.Error(err)
				http.Error(w, err.Error(), 400)
				return
			}
			messages := request["messages"].([]any)
			if len(messages) != 2 || messages[0].(map[string]any)["role"] != "system" {
				t.Errorf("unexpected first-turn history: %v", messages)
			}
			last := messages[len(messages)-1].(map[string]any)
			if last["role"] != "user" || last["content"] != "Fix the profile hook" {
				t.Errorf("wrong first message: %v", last)
			}
			chats.Add(1)
			fmt.Fprint(w, `{"message":{"role":"assistant","content":"Done."},"done":true,"done_reason":"stop","prompt_eval_count":5,"eval_count":2}`+"\n")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
		server.Close()
	})
	return server, started, release, &chats
}

func firstRequestHash(t *testing.T, runDir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(runDir, "trace.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		var event struct {
			Event  string `json:"event"`
			SHA256 string `json:"sha256"`
		}
		if json.Unmarshal([]byte(line), &event) == nil && event.Event == "llm.request" {
			return event.SHA256
		}
	}
	t.Fatal("first llm.request is missing")
	return ""
}

func TestConnectingQueuesFirstTurnAndShowsOneLine(t *testing.T) {
	server, started, release, chats := delayedReadyOllama(t)
	m := newTestModel(t, server.URL)
	m.screen = challengeScreen
	connect := special(m, tea.KeyEnter)
	finished := make(chan tea.Msg, 1)
	go func() { finished <- connect() }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("fake Ollama did not receive readiness request")
	}
	page := ansi.Strip(m.render())
	if strings.Count(page, "Loading fake:latest… A first load can take a few minutes.") != 1 || strings.Contains(page, "Connecting to Ollama") {
		t.Fatalf("connecting line: %q", page)
	}
	m.Update(tea.PasteMsg{Content: "Fix the profile hook"})
	special(m, tea.KeyEnter)
	if len(m.queued) != 1 || m.queued[0] != "Fix the profile hook" || m.input != "" || m.notice != "Message queued for the next turn" {
		t.Fatalf("first turn not queued: %+v", m.queued)
	}
	close(release)
	var ready tea.Msg
	select {
	case ready = <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("connection did not finish")
	}
	_, turn := m.Update(ready)
	if turn == nil || m.agent == nil || len(m.queued) != 0 {
		t.Fatal("queued first turn was not started")
	}
	batch := turn().(tea.BatchMsg)
	done := batch[0]()
	m.Update(done)
	if chats.Load() != 1 || m.agent.Turns != 1 || m.busy {
		t.Fatalf("first turn: chats=%d turns=%d busy=%v", chats.Load(), m.agent.Turns, m.busy)
	}
	trace, err := os.ReadFile(filepath.Join(m.agent.RunDir, "trace.jsonl"))
	if err != nil || !strings.Contains(string(trace), `"event":"user.msg","text":"Fix the profile hook"`) {
		t.Fatalf("queued first message trace: %v %s", err, trace)
	}
	queuedHash := firstRequestHash(t, m.agent.RunDir)
	_, _ = m.agent.End("abandoned")

	baselineServer, baselineStarted, baselineRelease, baselineChats := delayedReadyOllama(t)
	baseline := newTestModel(t, baselineServer.URL)
	baseline.screen = challengeScreen
	baselineConnect := special(baseline, tea.KeyEnter)
	baselineFinished := make(chan tea.Msg, 1)
	go func() { baselineFinished <- baselineConnect() }()
	select {
	case <-baselineStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("baseline fake Ollama did not receive readiness request")
	}
	close(baselineRelease)
	select {
	case ready := <-baselineFinished:
		baseline.Update(ready)
	case <-time.After(2 * time.Second):
		t.Fatal("baseline connection did not finish")
	}
	baseline.input = "Fix the profile hook"
	baselineTurn := special(baseline, tea.KeyEnter)
	if baselineTurn == nil {
		t.Fatal("baseline first turn did not start")
	}
	baseline.Update(baselineTurn().(tea.BatchMsg)[0]())
	baselineHash := firstRequestHash(t, baseline.agent.RunDir)
	if baselineChats.Load() != 1 || queuedHash != baselineHash {
		t.Fatalf("queued and after-ready requests differ: queued %s, after-ready %s, chats %d", queuedHash, baselineHash, baselineChats.Load())
	}
	_, _ = baseline.agent.End("abandoned")
}

func TestDoneAndEscapeDuringConnection(t *testing.T) {
	for _, action := range []string{"/done", "/quit", "esc", "ctrl+c"} {
		t.Run(action, func(t *testing.T) {
			server, started, _, chats := delayedReadyOllama(t)
			m := newTestModel(t, server.URL)
			m.screen = challengeScreen
			connect := special(m, tea.KeyEnter)
			finished := make(chan tea.Msg, 1)
			go func() { finished <- connect() }()
			select {
			case <-started:
			case <-time.After(2 * time.Second):
				t.Fatal("fake Ollama did not receive readiness request")
			}
			if action == "esc" {
				special(m, tea.KeyEsc)
			} else if action == "ctrl+c" {
				m.key("ctrl+c")
			} else {
				m.input = action
				special(m, tea.KeyEnter)
			}
			select {
			case msg := <-finished:
				m.Update(msg)
			case <-time.After(time.Second):
				t.Fatal("connection was not cancelled within one second")
			}
			if m.loading || m.busy || chats.Load() != 0 {
				t.Fatalf("connection still active: loading=%v busy=%v chats=%d", m.loading, m.busy, chats.Load())
			}
			switch action {
			case "/done":
				if m.screen != challengeScreen || !strings.Contains(m.notice, "No run started") {
					t.Fatal("/done did not leave an unstarted run")
				}
			case "/quit":
				if m.screen != homeScreen {
					t.Fatal("/quit did not leave an unstarted run")
				}
			case "esc":
				if m.screen != playScreen || !strings.Contains(ansi.Strip(m.render()), "[interrupted]") {
					t.Fatal("esc did not return to the play prompt")
				}
			case "ctrl+c":
				_, quit := m.key("ctrl+c")
				if m.screen != playScreen || !strings.Contains(m.notice, "Press ctrl+c again") || quit == nil {
					t.Fatal("two ctrl+c presses did not quit")
				}
			}
		})
	}
}

func TestDoneQueuedDuringConnectionFinishesAfterFirstTurn(t *testing.T) {
	server, started, release, chats := delayedReadyOllama(t)
	m := newTestModel(t, server.URL)
	m.screen = challengeScreen
	connect := special(m, tea.KeyEnter)
	finished := make(chan tea.Msg, 1)
	go func() { finished <- connect() }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("fake Ollama did not receive readiness request")
	}
	m.input = "Fix the profile hook"
	special(m, tea.KeyEnter)
	m.input = "/done"
	special(m, tea.KeyEnter)
	if !m.pendingDone || len(m.queued) != 1 || m.loading == false || chats.Load() != 0 {
		t.Fatal("/done did not wait behind the queued first turn")
	}
	close(release)
	var ready tea.Msg
	select {
	case ready = <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("connection did not finish")
	}
	_, turn := m.Update(ready)
	if turn == nil {
		t.Fatal("queued first turn was not sent")
	}
	done := turn().(tea.BatchMsg)[0]()
	_, finish := m.Update(done)
	if finish == nil || chats.Load() != 1 || m.agent.Turns != 1 {
		t.Fatalf("/done skipped first turn: chats=%d turns=%d", chats.Load(), m.agent.Turns)
	}
	m.Update(finish())
	if m.screen != resultsScreen {
		t.Fatal("/done did not reach results after the queued turn")
	}
}

var ansiPattern = regexp.MustCompile(`\x1b\[[0-9;:]*[A-Za-z]`)

func TestGoldenScreens(t *testing.T) {
	c, err := challenge.Load("../../../challenges/abc-001")
	if err != nil {
		t.Fatal(err)
	}
	m := newTestModel(t, "")
	m.width = 100
	m.height = 30
	m.theme.dark = true
	m.entries[0].Status = "Solved"
	m.entries[0].Best = 9636
	m.entries[0].BestModel = "qwen3:4b-instruct"
	m.modelName = "qwen3:4b-instruct"
	c.Meta = m.entries[0].Challenge.Meta
	for _, name := range []string{"home", "challenge", "challenge_setup", "models", "play", "results", "home_empty", "results_failed"} {
		m.preparingChallenge = false
		m.notice = ""
		switch name {
		case "home":
			m.screen = homeScreen
		case "challenge":
			m.screen = challengeScreen
		case "challenge_setup":
			m.screen = challengeScreen
			m.preparingChallenge = true
			m.notice = "Setting up Node 22.20.0…"
		case "models":
			m.screen = modelScreen
			if err := json.Unmarshal([]byte(`[{"name":"qwen3:4b-instruct","size":2497293803,"details":{"parameter_size":"4.0B","quantization_level":"Q4_K_M"},"capabilities":["completion","tools"]},{"name":"qwen3:8b","size":5225388164,"details":{"parameter_size":"8.2B","quantization_level":"Q4_K_M"},"capabilities":["completion","tools","thinking"]}]`), &m.models); err != nil {
				t.Fatal(err)
			}
		case "play":
			m.screen = playScreen
			m.items = []transcriptItem{{Kind: "user", Text: "Please fix the repeated profile requests."}, {Kind: "assistant", Text: "The effect depends on a new options object each render. I'll use userId as the dependency.", Complete: true}, {Kind: "tool", Name: "read_file", Path: "src/useProfile.ts", Summary: "38 lines"}, {Kind: "tool", Name: "edit_file", Path: "src/useProfile.ts", Summary: "1 edit"}, {Kind: "tool", Name: "run_tests", Summary: "All 3 included tests passed", TestPassed: true}}
			m.input = "/done"
			m.busy = true
		case "results":
			m.screen = resultsScreen
			m.busy = false
			m.patch = "/runs/example/final.patch"
			m.previousBest = 10000
		case "home_empty":
			m.screen = homeScreen
			m.entries[0].Status = ""
			m.entries[0].Best = 0
		case "results_failed":
			m.screen = resultsScreen
		}
		if name == "play" || name == "results" || name == "results_failed" {
			m.agent = (agentForGolden{c: c}).Agent()
			if name == "results_failed" {
				m.agent.LastTest = &tools.TestSummary{Passed: 2, Failed: 1, Total: 3}
			}
			m.promptTokens = 8433
			m.evalTokens = 1203
			m.inferenceMS = 12_400
			m.turns = 1
			m.lastTest = "tests 3/3"
			m.runStarted = time.Now()
		}
		got := m.render()
		plain := ansiPattern.ReplaceAllString(got, "")
		for _, forbidden := range []string{"public", "hidden", "featured", "recommended"} {
			if strings.Contains(strings.ToLower(plain), forbidden) {
				t.Fatalf("%s screen contains %q", name, forbidden)
			}
		}
		for ext, data := range map[string]string{"ansi": got, "txt": plain} {
			path := filepath.Join("testdata", "golden", name+"."+ext)
			if os.Getenv("UPDATE_GOLDEN") == "1" {
				if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(data), 0644); err != nil {
					t.Fatal(err)
				}
				continue
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(want) != data {
				t.Fatalf("golden mismatch %s", path)
			}
		}
	}
}

// Keep golden run data fixed so snapshots do not depend on clock time or Ollama.
type agentForGolden struct{ c challenge.Challenge }

func (g agentForGolden) Agent() *agent.Agent {
	return &agent.Agent{Challenge: g.c, Config: harness.Config{Version: "0.1.2-dev", NumCtx: 16384}, PromptTokens: 8433, EvalTokens: 1203, InferenceMS: 12_400, Turns: 1, ContextUsed: 4856, ContextPeak: 4856, Start: time.Now(), LastTest: &tools.TestSummary{Passed: 3, Total: 3}}
}
func TestHomeListKeepsSelectionAndNoticesOnScreen(t *testing.T) {
	notice := "puddle 1.2.4 is available. Run: puddle update"
	m, err := New(Options{Home: t.TempDir(), ChallengesDir: "../../../challenges", Model: "fake:latest", UpdateNotice: notice})
	if err != nil {
		t.Fatal(err)
	}
	for len(m.entries) < 40 {
		e := m.entries[len(m.entries)%len(m.entries)]
		e.Challenge.Meta.ID = fmt.Sprintf("zzz-%03d", len(m.entries))
		m.entries = append(m.entries, e)
	}
	for i := range len(m.entries) {
		m.selected = i
		view := ansi.Strip(m.render())
		id := short(m.entries[i].Challenge.Meta.ID, m.idWidth())
		if len(strings.Split(view, "\n")) != m.height || !strings.Contains(view, "❯ "+id) || !strings.Contains(view, notice) || !strings.Contains(view, "40 challenges") {
			t.Fatalf("row %d (%s) of 40 at height %d:\n%s", i, id, m.height, view)
		}
		if !strings.Contains(view, "below · ↑↓ to scroll") {
			t.Fatalf("no scroll line at row %d:\n%s", i, view)
		}
	}
	m.entries = m.entries[:3]
	m.selected = 0
	if view := ansi.Strip(m.render()); strings.Contains(view, "to scroll") || !strings.Contains(view, notice) {
		t.Fatalf("short list:\n%s", view)
	}
}

// The ID column cut decompile-001 and decompile-002 to the same text, and would do the same to
// the rust-rewrite challenges.
func TestHomeListShowsWholeIDs(t *testing.T) {
	m, err := New(Options{Home: t.TempDir(), ChallengesDir: "../../../challenges", Model: "fake:latest"})
	if err != nil {
		t.Fatal(err)
	}
	first := m.entries[0]
	m.entries = nil
	ids := []string{"decompile-001", "rust-001", "rust-rewrite-001", "rust-rewrite-002"}
	for _, id := range ids {
		first.Challenge.Meta.ID = id
		m.entries = append(m.entries, first)
	}
	m.width = 80
	m.height = 24
	view := ansi.Strip(m.render())
	for _, id := range ids {
		if !strings.Contains(view, " "+id+" ") {
			t.Fatalf("%s is not whole in the list:\n%s", id, view)
		}
	}
	for _, line := range strings.Split(view, "\n") {
		if ansi.StringWidth(line) > m.width {
			t.Fatalf("line wider than the screen: %q", line)
		}
	}
	m.entries = m.entries[1:2]
	if m.idWidth() != 10 {
		t.Fatalf("short IDs: column of %d", m.idWidth())
	}
}
