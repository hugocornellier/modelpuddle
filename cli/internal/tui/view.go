package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"modelpuddle.com/puddle/internal/account"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/inference"
)

func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}
func (m *Model) accountLabel() string {
	if m.identity != nil && m.identity.Name != "" {
		return m.identity.Name
	}
	if m.identityErr != nil && !errors.Is(m.identityErr, account.ErrNotSignedIn) && !errors.Is(m.identityErr, account.ErrRevoked) {
		return "account unavailable"
	}
	return "not signed in · puddle login"
}
func (m *Model) render() string {
	if m.width < 80 || m.height < 24 {
		return exactFrame(m.theme.header("", m.modelName, m.accountLabel(), account.ServerBanner(m.opts.Server), max(1, m.width-1)), []string{"", "  Make the window bigger · minimum 80 × 24"}, "", m.width, m.height, false, m.theme)
	}
	var left string
	switch m.screen {
	case homeScreen:
		left = "CHALLENGES"
	case challengeScreen:
		left = "CHALLENGE"
	case modelScreen:
		left = "MODELS"
	case playScreen:
		left = "PLAY"
	case workScreen:
		left = "WORK"
	case resultsScreen:
		left = "RESULTS"
	case helpScreen:
		left = "HELP"
	}
	if (m.screen == playScreen || m.screen == resultsScreen) && m.current() != nil {
		left = fmt.Sprintf("%s · %s", m.current().Challenge.Meta.ID, m.current().Challenge.Meta.Title)
	}
	if m.screen == playScreen && m.agent != nil && m.width >= 100 {
		left += "  ·  harness " + m.agent.Config.Version
	}
	if m.screen == workScreen && m.workSession != nil {
		left = "WORK · " + m.workSession.ID
	}
	headerNav := left
	if m.width < 100 {
		headerNav = ""
	}
	header := m.theme.header(headerNav, m.modelName, m.accountLabel(), account.ServerBanner(m.opts.Server), m.width-1)
	var body []string
	footer := ""
	switch m.screen {
	case homeScreen:
		body, footer = m.homeView()
	case challengeScreen:
		body, footer = m.challengeView()
	case modelScreen:
		body, footer = m.modelsView()
	case playScreen, workScreen:
		body, footer = m.chatView()
	case resultsScreen:
		body, footer = m.resultsView()
	case helpScreen:
		body, footer = m.helpView()
	}
	if m.opts.ModelWarning != "" && m.screen != playScreen && m.screen != workScreen && m.screen != helpScreen && m.screen != modelScreen {
		body = append(m.modelWarningLines(m.width-2), body...)
	}
	if m.width < 100 {
		body = append([]string{m.theme.navLine(left, m.width-1)}, body...)
	}
	return exactFrame(header, body, footer, m.width, m.height, m.screen == playScreen || m.screen == workScreen, m.theme)
}

// modelWarningLines is the red banner shown while the saved model folder is unreachable.
func (m *Model) modelWarningLines(width int) []string {
	lines := []string{""}
	for i, line := range strings.Split(ansi.Wordwrap(m.opts.ModelWarning, max(20, width-6), ""), "\n") {
		prefix := "    "
		if i == 0 {
			prefix = "  ⚠ "
		}
		lines = append(lines, m.theme.bad(prefix+line))
	}
	return lines
}
func (m *Model) homeView() ([]string, string) {
	t := m.theme
	w := m.width - 1
	titleWidth := 44
	if m.width < 100 {
		titleWidth = 27
	}
	if m.width >= 140 {
		titleWidth = 65
	}
	lines := []string{"", "  " + t.accent("FIND YOUR NEXT CHALLENGE"), "  " + t.subtle("Pick a problem, choose a local model, and solve it through chat."), "  " + t.accent("[w] Work mode") + "  " + t.subtle("Use your local model for anything on this computer."), "", t.rule(w), ""}
	idWidth := m.idWidth()
	lines = append(lines, "  "+t.subtle(fmt.Sprintf("%-*s %-*s %-9s %-12s %s", idWidth, "ID", titleWidth, "TITLE", "DIFFICULTY", "STATUS", "BEST")), "")
	head := len(lines)
	selectedRow := 0
	ids := m.matches()
	if len(ids) == 0 {
		message := "No challenges match your filter."
		if len(m.entries) == 0 && m.offline {
			message = "Offline: no challenges are set up yet."
		} else if len(m.entries) == 0 {
			message = "No challenges are available yet."
		}
		lines = append(lines, "  "+t.subtle(message))
	}
	for _, i := range ids {
		e := m.entries[i]
		meta := e.Challenge.Meta
		best := "-"
		if e.Best > 0 {
			best = grouped(e.Best)
		}
		status := e.Status
		if status == "Solved" {
			status = "✓ Solved"
		}
		if i == m.selected {
			selectedRow = len(lines) - head
			prefix := fmt.Sprintf("❯ %-*s %-*s %-9s ", idWidth, short(meta.ID, idWidth), titleWidth, short(meta.Title, titleWidth), strings.ToUpper(meta.Difficulty))
			lines = append(lines, t.selectedStatus(prefix, fmt.Sprintf("%-12s", status), " "+best, w))
		} else {
			prefix := fmt.Sprintf("  %-*s %-*s ", idWidth, short(meta.ID, idWidth), titleWidth, short(meta.Title, titleWidth))
			diff := t.difficulty(meta.Difficulty)
			statusStyled := t.text(fmt.Sprintf("%-12s", status))
			if e.Status == "Solved" {
				statusStyled = t.good(fmt.Sprintf("%-12s", status))
			}
			row := prefix + diff + strings.Repeat(" ", max(0, 9-ansi.StringWidth(diff))) + " " + statusStyled + " " + best
			lines = append(lines, row)
		}
	}
	countWord := "challenges"
	if len(m.entries) == 1 {
		countWord = "challenge"
	}
	rows := lines[head:]
	lines = lines[:head:head]
	lines = append(lines, "", t.rule(w), "  "+t.subtle(fmt.Sprintf("%d %s  ·  local progress", len(m.entries), countWord)))
	if m.offline && len(m.entries) > 0 {
		lines = append(lines, "  "+t.warn("Offline. Showing challenges already set up."))
	}
	if m.updateNotice != "" {
		lines = append(lines, "  "+t.warn(m.updateNotice))
	}
	if m.notice != "" {
		lines = append(lines, physicalLines("  "+t.warn(m.notice), m.width-2)...)
	}
	if m.filtering {
		lines = append(lines, "  "+t.accent("Filter: "+m.filterDraft+"▌"))
	} else if m.filter != "" {
		lines = append(lines, "  "+t.subtle("Filter: "+m.filter))
	}
	tail := lines[head:]
	lines = append(append(append([]string{}, lines[:head]...), fitRows(rows, selectedRow, m.height-2-head-physicalCount(tail, m.width), t)...), tail...)
	if m.opts.ModelWarning != "" {
		return lines, "  " + t.bad("s new model folder") + t.subtle("    ↑↓ / j k move    enter open    / filter    ? help    q quit")
	}
	return lines, t.subtle("  ↑↓ / j k move    enter open    w work    / filter    m models    ? help    q quit")
}

// idWidth is the challenge list's ID column: as wide as the longest ID, so that IDs which differ
// only in their number stay apart. 16 (rust-rewrite-001) is the most an 80 column screen has
// room for.
func (m *Model) idWidth() int {
	width := 10
	for _, e := range m.entries {
		width = max(width, len(e.Challenge.Meta.ID))
	}
	return min(width, 16)
}

// fitRows keeps the challenge list within room lines so the notices under it stay on screen:
// a window of rows around the selected one, with a line saying how many are above and below.
func fitRows(rows []string, selected, room int, t theme) []string {
	if len(rows) <= room || room < 2 {
		return rows
	}
	shown := room - 1
	start := min(max(0, selected-shown/2), len(rows)-shown)
	out := append([]string{}, rows[start:start+shown]...)
	return append(out, "  "+t.subtle(fmt.Sprintf("%d above · %d below · ↑↓ to scroll", start, len(rows)-start-shown)))
}

// physicalCount is how many screen lines lines take at width.
func physicalCount(lines []string, width int) int {
	n := 0
	for _, line := range lines {
		n += len(physicalLines(line, width))
	}
	return n
}

func (m *Model) challengeView() ([]string, string) {
	t := m.theme
	e := m.current()
	if e == nil {
		return []string{"  No challenge selected"}, ""
	}
	meta := e.Challenge.Meta
	best := "No solved run yet"
	if e.Best > 0 {
		best = fmt.Sprintf("%s tokens with %s", grouped(e.Best), e.BestModel)
	}
	lines := []string{"", "  " + t.accent(meta.ID), "  " + t.text(meta.Title) + "  " + t.difficulty(meta.Difficulty), "", t.rule(m.width - 1), ""}
	if m.preparingChallenge {
		progress := m.notice
		if progress == "" {
			progress = "Setting up challenge…"
		}
		lines = append(lines, physicalLines("  "+t.accent(progress), m.width-2)...)
		lines = append(lines, "  "+t.subtle("First time only."))
	} else {
		description := e.Challenge.Description
		if description == "" {
			description = "Setting up this challenge to show its description…"
		}
		for _, line := range strings.Split(t.markdown(description, m.width-8), "\n") {
			lines = append(lines, "  "+line)
		}
	}
	lines = append(lines, "", t.rule(m.width-1), "  "+t.warn("MODE 1")+"  "+t.subtle("You see code only when the model shows it."), "")
	if m.preparingChallenge {
		lines = append(lines, "  Included tests  -", "  Context window  -", "  Thinking        "+m.thinkSetting().Label(), "  Your best       "+best, "", "  "+t.accent("Setting up…")+"    "+t.subtle("m models · t thinking · esc back"))
	} else {
		lines = append(lines, fmt.Sprintf("  Included tests  %d", e.PublicCount), "  Context window  "+contextWindowLabel(e.Challenge.Meta), "  Thinking        "+m.thinkSetting().Label(), "  Your best       "+best, "", "  "+t.accent("↵  Start challenge")+"    "+t.subtle("m models · t thinking · esc back"))
	}
	if m.updateNotice != "" {
		lines = append(lines, "  "+t.warn(m.updateNotice))
	}
	if m.notice != "" && !m.preparingChallenge {
		lines = append(lines, "")
		lines = append(lines, physicalLines("  "+t.bad(m.notice), m.width-2)...)
	}
	return lines, ""
}
func (m *Model) modelsView() ([]string, string) {
	t := m.theme
	lines := []string{"", "  " + t.accent("CHOOSE A LOCAL MODEL"), "  " + t.subtle("Your selection is saved for future runs."), "", t.rule(m.width - 1), ""}
	if m.modelError != "" {
		lines = append(lines, physicalLines("  "+t.bad(m.modelError), m.width-2)...)
	}
	if m.modelError == "" && len(m.models) == 0 {
		lines = append(lines, "  "+t.subtle("No models yet? Run puddle setup to download one or switch sources."))
	}
	for i, model := range m.models {
		caps := make([]string, len(model.Capabilities))
		for j, c := range model.Capabilities {
			caps[j] = string(c)
		}
		row := ansi.Truncate(fmt.Sprintf("  %-25s %-7s %-8s %4.1f GB  %s", short(model.Name, 24), model.Details.ParameterSize, model.Details.QuantizationLevel, float64(model.Size)/1e9, strings.Join(caps, ", ")), m.width-2, "…")
		if i == m.modelIndex {
			lines = append(lines, t.selected("❯"+row[1:], m.width-1))
		} else {
			lines = append(lines, t.text(row))
		}
		if !modelSupportsTools(model) {
			lines = append(lines, "    "+t.warn("This model cannot run Puddle tools."))
		}
	}
	lines = append(lines, "", t.rule(m.width-1))
	return lines, t.subtle("  ↑↓ / j k move    enter choose    esc back")
}
func (m *Model) playView() ([]string, string) { return m.chatView() }

// chatView is the shared full-screen transcript, composer, scrolling, and status
// frame for challenge and work conversations.
func (m *Model) chatView() ([]string, string) {
	t := m.theme
	w := m.width - 2
	reminder := "Mode 1 · code only when model writes it"
	if m.screen == workScreen {
		reminder = m.workStatus()
	} else if m.agent != nil {
		reminder += "  ·  harness " + m.agent.Config.Version
	}
	top := []string{ansi.Truncate("  "+t.subtle(reminder), w-1, "…"), t.rule(w - 1)}
	if m.updateNotice != "" {
		top = append(top, ansi.Truncate("  "+t.warn(m.updateNotice), w-1, "…"))
	}
	if m.opts.ModelWarning != "" {
		top = append(top, m.modelWarningLines(w)[1:]...)
	}
	var content []string
	if m.loading {
		content = append(content, "")
		content = append(content, physicalLines("  "+t.accent("◐ Loading "+m.modelName+"… A first load can take a few minutes."), w)...)
	}
	for _, item := range m.items {
		switch item.Kind {
		case "user":
			content = append(content, "")
			for i, line := range physicalLines(item.Text, w-5) {
				prefix := "    "
				if i == 0 {
					prefix = "  › "
				}
				content = append(content, t.userMessage(prefix+line, w-1))
			}
		case "assistant":
			content = append(content, "")
			if item.Text != "" {
				out := t.markdown(item.Text, m.width-8)
				for _, line := range compactMarkdownLines(out) {
					for _, wrapped := range physicalLines(line, w-2) {
						content = append(content, "  "+wrapped)
					}
				}
			}
		case "tool":
			content = append(content, t.tool(item.Name, item.Path, item.Summary, item.TestPassed, w))
		case "marker":
			content = append(content, physicalLines("  "+t.warn(item.Text), w)...)
		case "error":
			content = append(content, physicalLines("  "+t.bad(item.Text), w)...)
		}
	}
	for _, q := range m.queued {
		content = append(content, physicalLines("  "+t.subtle("↳ queued: "+q), w)...)
	}
	if m.pendingDone {
		content = append(content, "  "+t.subtle("↳ queued: /done"))
	}
	if m.pendingQuit {
		content = append(content, "  "+t.subtle("↳ queued: /quit"))
	}
	frames := []string{"◐", "◓", "◑", "◒"}
	warming := m.screen == workScreen && m.workWarming
	if m.busy && !m.loading {
		label := " Thinking…"
		if warming {
			label = " Loading " + m.modelName + "…"
		}
		if m.cancel != nil {
			content = append(content, "  "+t.accent(frames[m.spinner%len(frames)]+label))
		}
	} else if warming {
		content = append(content, physicalLines("  "+t.subtle(frames[m.spinner%len(frames)]+" Loading "+m.modelName+"… you can type while it loads"), w)...)
	}
	if m.notice != "" {
		content = append(content, physicalLines("  "+t.warn(m.notice), w)...)
	}
	if m.screen == workScreen && m.workChoosingResume {
		content = []string{"", "  " + t.accent("RESUME A WORK SESSION"), ""}
		if len(m.workResume) == 0 {
			content = append(content, "  "+t.subtle("No saved work sessions yet."))
		}
		for i, session := range m.workResume {
			row := fmt.Sprintf("%s  %s  %s", session.ID, session.UpdatedAt.Local().Format("Jan 2 15:04"), session.Directory)
			if i == m.workResumeIndex {
				content = append(content, t.selected("❯ "+row, w-1))
			} else {
				content = append(content, "  "+t.text(row))
			}
		}
		content = append(content, "", "  "+t.subtle("↑↓ select · enter resume · esc cancel"))
	}
	if m.screen == workScreen && m.workApproval != nil {
		content = append(content, "", "  "+t.warn("APPROVAL REQUIRED"))
		for _, line := range physicalLines("  "+t.text(m.workApprovalAction), w) {
			content = append(content, line)
		}
		if m.workApprovalPreview != "" {
			for _, line := range strings.Split(m.workApprovalPreview, "\n") {
				style := t.subtle
				// An edit's preview marks removed and added lines.
				if m.workApprovalDiff && strings.HasPrefix(line, "- ") {
					style = t.bad
				} else if m.workApprovalDiff && strings.HasPrefix(line, "+ ") {
					style = t.good
				}
				content = append(content, physicalLines("  "+style(line), w)...)
			}
		}
		hint := "y approve · n / enter deny"
		if m.workApprovalAlways != "" {
			hint = "y allow once · a always allow " + m.workApprovalAlways + " · n / enter deny"
		}
		content = append(content, "  "+t.accent(hint))
	}
	// Size the viewport in physical terminal rows. A styled item can still
	// contain a newline (for example, a command summary), and counting it as
	// one logical row can push the fixed composer below the visible frame.
	var physicalContent []string
	for _, line := range content {
		physicalContent = append(physicalContent, physicalLines(line, w)...)
	}
	content = physicalContent
	var inputLines []string
	if m.screen == workScreen && m.workApproval != nil && m.workApprovalAlways != "" {
		inputLines = []string{"  " + t.prompt() + t.warn("Approve this action? y / a / n")}
	} else if m.screen == workScreen && m.workApproval != nil {
		inputLines = []string{"  " + t.prompt() + t.warn("Approve this action? y / n")}
	} else if m.screen == workScreen && m.workChoosingResume {
		inputLines = []string{"  " + t.prompt() + t.subtle("Choose a saved session above…")}
	} else if m.input == "" {
		inputLines = []string{"  " + t.prompt() + t.subtle("Tell the model what to do…")}
	} else {
		inputParts := strings.Split(m.input, "\n")
		for i, line := range inputParts {
			prefix := "    "
			if i == 0 {
				prefix = "  " + t.prompt()
			}
			if i == len(inputParts)-1 {
				line += "▌"
			}
			inputLines = append(inputLines, physicalLines(prefix+line, w)...)
		}
	}
	if len(inputLines) > 3 {
		inputLines = inputLines[len(inputLines)-3:]
	}
	bottom := append([]string{t.rule(w - 1)}, inputLines...)
	bottom = append(bottom, t.rule(w-1))
	extraHeader := 0
	if m.width < 100 {
		extraHeader = 1
	}
	visible := max(1, m.height-2-extraHeader-len(top)-len(bottom))
	m.scroll = min(max(0, m.scroll), max(0, len(content)-visible))
	start := max(0, len(content)-visible-m.scroll)
	end := min(len(content), start+visible)
	body := append([]string{}, top...)
	body = append(body, content[start:end]...)
	for len(body) < m.height-2-extraHeader-len(bottom) {
		body = append(body, "")
	}
	body = append(body, bottom...)
	status := "0 tokens · 0 turns · tests not run"
	shortHint := "  ·  ↵ send  esc stop"
	if m.screen == workScreen {
		status = fmt.Sprintf("%d turns · /new · /resume · /exit", m.turns)
		shortHint = "  ·  ↵ send  ^J newline  esc stop"
		// Context use shows once it is known. It fits the minimum width (80 columns).
		if m.workContext > 0 && m.workWindow > 0 {
			status = fmt.Sprintf("%d turns · context %s / %s · /new · /resume · /exit", m.turns, harness.Tokens(m.workContext), harness.Tokens(m.workWindow))
		}
	} else if m.agent != nil {
		last := m.lastTest
		turnsLabel := "turns"
		if m.turns == 1 {
			turnsLabel = "turn"
		}
		elapsed := time.Since(m.runStarted).Round(time.Second)
		// The context segment shows how full the window is; it is the first thing dropped
		// when the footer is too narrow, so the stop hint always fits.
		context, ctx := "", ""
		if m.agent.Config.NumCtx > 0 {
			context = " · context " + harness.Tokens(m.contextUsed) + " / " + harness.Tokens(m.agent.Config.NumCtx)
			ctx = " · ctx " + harness.Tokens(m.contextUsed) + "/" + harness.Tokens(m.agent.Config.NumCtx)
		}
		longStatus := fmt.Sprintf("%s tokens (%s in / %s out) · %s inference · %d %s · %s%s · %s", grouped(m.promptTokens+m.evalTokens), grouped(m.promptTokens), grouped(m.evalTokens), inference.Format(m.inferenceMS), m.turns, turnsLabel, elapsed, context, last)
		compactWithContext := fmt.Sprintf("%s tokens · %s inference · %d %s · %s%s · %s", grouped(m.promptTokens+m.evalTokens), inference.Format(m.inferenceMS), m.turns, turnsLabel, elapsed, ctx, last)
		if ansi.StringWidth("  "+longStatus+shortHint) <= w-1 {
			status = longStatus
		} else if ansi.StringWidth("  "+compactWithContext+"  ·  esc stop") <= w-1 {
			status = compactWithContext
		} else {
			status = fmt.Sprintf("%s tokens · %s inference · %d %s · %s · %s", grouped(m.promptTokens+m.evalTokens), inference.Format(m.inferenceMS), m.turns, turnsLabel, elapsed, last)
		}
	}
	footer := "  " + status
	for _, hint := range []string{"  ·  ↵ send  ^J newline  esc stop", shortHint, "  ·  esc stop"} {
		if ansi.StringWidth(footer+hint) <= w-1 {
			footer += hint
			break
		}
	}
	return body, t.subtle(footer)
}

func compactMarkdownLines(rendered string) []string {
	lines := strings.Split(rendered, "\n")
	blank := func(line string) bool { return strings.TrimSpace(ansi.Strip(line)) == "" }
	for len(lines) > 0 && blank(lines[0]) {
		lines = lines[1:]
	}
	for len(lines) > 0 && blank(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}
	var compact []string
	for _, line := range lines {
		if blank(line) && len(compact) > 0 && blank(compact[len(compact)-1]) {
			continue
		}
		compact = append(compact, line)
	}
	return compact
}
func (m *Model) resultsView() ([]string, string) {
	t := m.theme
	a := m.agent
	if a == nil {
		return []string{"  No result"}, ""
	}
	pass := a.LastTest != nil && a.LastTest.AllPassed()
	banner := t.banner(pass, m.width-5)
	if m.submitVerdict != nil {
		verdictLine := strings.Split(account.FormatVerdict(*m.submitVerdict), "\n")[0]
		banner = t.verdictBanner(m.submitVerdict.Status, verdictLine, m.width-5)
	}
	result := "Tests could not run"
	if a.LastTest != nil {
		result = a.LastTest.PlayerResult()
	}
	comparison := "First solved run for this challenge + model"
	if !pass {
		comparison = "No score: the tests did not pass"
	} else if m.previousBest > 0 {
		diff := a.Total() - m.previousBest
		if diff < 0 {
			comparison = fmt.Sprintf("%s fewer tokens than your previous best", grouped(-diff))
		} else if diff > 0 {
			comparison = fmt.Sprintf("%s more tokens than your previous best", grouped(diff))
		} else {
			comparison = "Matched your previous best"
		}
	}
	lines := []string{"", "  " + banner}
	if m.submitVerdict != nil {
		formatted := strings.Split(account.FormatVerdict(*m.submitVerdict), "\n")
		for _, detail := range formatted[1:] {
			if detail == "" {
				continue
			}
			for _, line := range physicalLines(detail, m.width-2) {
				lines = append(lines, "  "+t.subtle(line))
			}
		}
	} else {
		lines = append(lines, "  "+t.subtle(result))
	}
	if m.choosingMode {
		choice := "Submit as:  b Blind (no knowledge of the code or other solutions)  i Informed  esc cancel"
		if ansi.StringWidth("  "+choice) > m.width-1 {
			choice = "Submit as: b Blind (no code or solution knowledge) i Informed esc cancel"
		}
		lines = append(lines, "", "  "+t.accent(choice))
	}
	if m.submissionIssue != nil {
		for _, line := range physicalLines(m.submissionIssue.Error(), m.width-4) {
			lines = append(lines, "  "+t.bad(line))
		}
	}
	if m.submitBusy {
		frames := []string{"◐", "◓", "◑", "◒"}
		lines = append(lines, "  "+t.accent(frames[m.spinner%len(frames)]+" Submitting and waiting for the full test suite…"))
	} else if m.submitErr != "" {
		lines = append(lines, "  "+t.bad(m.submitErr))
	}
	lines = append(lines, "", t.rule(m.width-1), "", "  "+t.accent("RUN SUMMARY"), "",
		fmt.Sprintf("  Tokens          %s total  ·  %s in / %s out", grouped(a.Total()), grouped(a.PromptTokens), grouped(a.EvalTokens)),
		fmt.Sprintf("  Inference       %s", inference.Format(a.InferenceMS)),
		fmt.Sprintf("  Context peak    %s of %s", harness.Tokens(a.ContextPeak), harness.Tokens(a.Config.NumCtx)),
		fmt.Sprintf("  Thinking        %s · ~%s tokens (estimated)", a.ThinkLabel(), grouped(a.ThinkingTokens)),
		fmt.Sprintf("  Human turns     %d", a.Turns),
		fmt.Sprintf("  Time            %s", time.Since(a.Start).Round(time.Second)),
		"  Compared        "+comparison, "")
	for i, p := range chunks(m.patch, m.width-20) {
		if i == 0 {
			lines = append(lines, "  Final patch     "+p)
		} else {
			lines = append(lines, "                  "+p)
		}
	}
	if m.submitVerdict == nil && m.submissionIssue == nil {
		lines = append(lines, "", t.rule(m.width-1), "  "+t.subtle("Submit to run the full test suite."))
	}
	footer := "  enter challenges    r retry    s submit    q quit"
	if m.choosingMode {
		footer = "  b Blind    i Informed    esc cancel"
	}
	if m.submissionIssue != nil {
		footer = "  enter challenges    r retry    q quit"
	}
	if m.submitted {
		footer = "  enter challenges    r retry    submitted    q quit"
	}
	return lines, t.subtle(footer)
}
func (m *Model) helpView() ([]string, string) {
	t := m.theme
	return []string{"", "  " + t.accent("KEYBOARD SHORTCUTS"), "", "  Home       ↑↓ / j k move · / filter · enter open · w work · m models · q quit", "  Challenge  enter start · m models · esc back", "  Work       /new fresh session · /resume sessions · /exit home", "  Play       enter send · ctrl+j newline · ↑ recall previous", "             esc / ctrl+c interrupt · pgup / pgdn scroll", "             /done finish · /quit abandon", "  Results    s choose Blind or Informed · enter challenges · r retry", "", t.rule(m.width - 1), "  " + t.subtle("puddle · local model challenge harness")}, t.subtle("  esc back")
}
func short(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return "…"
	}
	return string(r[:n-1]) + "…"
}
func chunks(s string, n int) []string {
	if n < 1 {
		n = 1
	}
	r := []rune(s)
	if len(r) == 0 {
		return []string{""}
	}
	var out []string
	for len(r) > 0 {
		take := min(n, len(r))
		out = append(out, string(r[:take]))
		r = r[take:]
	}
	return out
}

// contextWindowLabel is the challenge page's "Context window" fact: the challenge's own
// window, else its harness config's; "-" until a server challenge has been set up.
func contextWindowLabel(meta challenge.Meta) string {
	if meta.HarnessVersion == "" {
		return "-"
	}
	cfg, err := harness.ForChallenge(meta.HarnessVersion, meta.HarnessOverrides())
	if err != nil {
		return "-"
	}
	return harness.Tokens(cfg.NumCtx) + " tokens"
}
