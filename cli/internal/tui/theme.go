package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/x/ansi"
)

// All colours and styles used by the terminal UI live here.
const (
	navy          = "#2d3044"
	navyRaised    = "#36384d"
	teal          = "#4da5c6"
	tealDeep      = "#4698b9"
	green         = "#48b987"
	red           = "#e76e78"
	amber         = "#e5af58"
	white         = "#f4f7fa"
	ink           = "#273044"
	mutedDark     = "#aab8c8"
	mutedLight    = "#647184"
	selectedLight = "#d9eef5"
	borderDark    = "#526071"
	borderLight   = "#b9cdd8"
	railDark      = "#384052"
	railLight     = "#e9f0f4"
)

type theme struct{ dark bool }

func (t theme) fg() string {
	if t.dark {
		return white
	}
	return ink
}
func (t theme) muted() string {
	if t.dark {
		return mutedDark
	}
	return mutedLight
}
func (t theme) border() string {
	if t.dark {
		return borderDark
	}
	return borderLight
}
func (t theme) selectedBG() string {
	if t.dark {
		return navyRaised
	}
	return selectedLight
}
func (t theme) text(s string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(t.fg())).Render(s)
}
func (t theme) subtle(s string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(t.muted())).Render(s)
}
func (t theme) accent(s string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(tealDeep)).Bold(true).Render(s)
}
func (t theme) good(s string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(green)).Bold(true).Render(s)
}
func (t theme) bad(s string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(red)).Bold(true).Render(s)
}
func (t theme) warn(s string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(amber)).Bold(true).Render(s)
}
func (t theme) badge(s string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(white)).Background(lipgloss.Color(tealDeep)).Bold(true).Padding(0, 1).Render(s)
}
func (t theme) header(nav, model, user, serverTag string, width int) string {
	brand := "≋ modelpuddle"
	model = ansi.Truncate(model, max(10, width/4), "…")
	user = ansi.Truncate(user, max(28, width/3), "…")
	badge := t.badge("◆ " + model)
	if width < 100 && serverTag != "" {
		serverTag = "DEV"
	}
	tag := ""
	if serverTag != "" {
		tag = lipgloss.NewStyle().Foreground(lipgloss.Color(amber)).Background(lipgloss.Color(navy)).Bold(true).Render("  " + serverTag)
	}
	userPart := lipgloss.NewStyle().Foreground(lipgloss.Color(mutedDark)).Background(lipgloss.Color(navy)).Render(user)
	right := userPart + "  " + badge
	spaceForNav := max(0, width-ansi.StringWidth(brand)-ansi.StringWidth(tag)-ansi.StringWidth(right)-8)
	nav = ansi.Truncate(nav, spaceForNav, "…")
	left := lipgloss.NewStyle().Foreground(lipgloss.Color(teal)).Background(lipgloss.Color(navy)).Bold(true).Render(" " + brand)
	left += lipgloss.NewStyle().Foreground(lipgloss.Color(white)).Background(lipgloss.Color(navy)).Render("  /  " + nav)
	left += tag
	gap := max(1, width-ansi.StringWidth(left)-ansi.StringWidth(right))
	spacer := lipgloss.NewStyle().Background(lipgloss.Color(navy)).Render(strings.Repeat(" ", gap))
	return left + spacer + right
}
func (t theme) navLine(nav string, width int) string {
	nav = ansi.Truncate(nav, max(1, width-4), "…")
	return lipgloss.NewStyle().Foreground(lipgloss.Color(white)).Background(lipgloss.Color(navyRaised)).Width(width).Render("  " + nav)
}
func (t theme) rule(width int) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(t.border())).Render(strings.Repeat("─", max(0, width)))
}
func (t theme) selected(s string, width int) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(t.fg())).Background(lipgloss.Color(t.selectedBG())).Bold(true).Width(width).Render(s)
}
func (t theme) userMessage(s string, width int) string {
	s += strings.Repeat(" ", max(0, width-ansi.StringWidth(s)))
	// Keep the padding inside the background escape. Lipgloss styles the text
	// but emits its width padding after the reset, leaving a broken grey band.
	if t.dark {
		return "\x1b[38;2;244;247;250;48;2;65;68;75m" + s + "\x1b[0m"
	}
	return "\x1b[38;2;39;48;68;48;2;231;233;237m" + s + "\x1b[0m"
}
func (t theme) selectedStatus(prefix, status, suffix string, width int) string {
	used := ansi.StringWidth(prefix + status + suffix)
	if used < width {
		suffix += strings.Repeat(" ", width-used)
	}
	base := lipgloss.NewStyle().Foreground(lipgloss.Color(t.fg())).Background(lipgloss.Color(t.selectedBG())).Bold(true)
	good := base.Foreground(lipgloss.Color(green))
	return base.Render(prefix) + good.Render(status) + base.Render(suffix)
}
func (t theme) box(s string, width int) string {
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(t.border())).Padding(0, 1).Width(width).Render(s)
}
func (t theme) difficulty(s string) string {
	switch strings.ToLower(s) {
	case "easy":
		return t.good("EASY")
	case "medium":
		return t.warn("MEDIUM")
	case "hard":
		return t.bad("HARD")
	}
	return t.subtle(strings.ToUpper(s))
}
func (t theme) banner(pass bool, width int) string {
	bg := red
	word := "✗   INCLUDED TESTS DID NOT PASS"
	if pass {
		bg = green
		word = "✓   INCLUDED TESTS PASSED"
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(navy)).Background(lipgloss.Color(bg)).Bold(true).Width(width).Render("  " + word)
}
func (t theme) verdictBanner(status, verdictLine string, width int) string {
	pass := status == "passed"
	bg := red
	word := "✗   SERVER VERDICT: " + verdictLine
	if pass {
		bg = green
		word = "✓   SERVER VERDICT: " + verdictLine
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(navy)).Background(lipgloss.Color(bg)).Bold(true).Width(width).Render("  " + word)
}
func (t theme) prompt() string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(teal)).Bold(true).Render("❯ ")
}

// A faint, unique cell per row keeps Bubble Tea's hard-scroll optimization
// from moving partially painted transcript rows in terminals without sync.
func (t theme) rowMarker(row int) string {
	colour := railDark
	if !t.dark {
		colour = railLight
	}
	spaces := []rune{'\u00a0', '\u2000', '\u2001', '\u2002', '\u2003', '\u2004', '\u2005', '\u2006', '\u2007', '\u2008', '\u2009', '\u200a', '\u202f', '\u205f'}
	marker := string([]rune{spaces[(row/len(spaces))%len(spaces)], spaces[row%len(spaces)]})
	return lipgloss.NewStyle().Foreground(lipgloss.Color(colour)).Render(marker)
}
func (t theme) tool(name, path, summary string, testPassed bool, width int) string {
	// Tool rows are compact single-line events. A multi-line command result
	// must not expand the row after the chat viewport has been sized.
	path = strings.Join(strings.Fields(path), " ")
	summary = strings.Join(strings.Fields(summary), " ")
	icon := "◆"
	if name == "edit_file" {
		icon = "✎"
	}
	if name == "run_tests" {
		icon = "▶"
	}
	if name == "read_file" {
		icon = "▤"
	}
	if name == "search" {
		icon = "⌕"
	}
	if name == "list_files" {
		icon = "☷"
	}
	if name == "run_tests" {
		if testPassed {
			summary = "✓ " + summary
		} else {
			summary = "✗ " + summary
		}
	}
	line := fmt.Sprintf("  %s %-12s %-25s %s", icon, name, path, summary)
	line = ansi.Truncate(line, max(1, width-1), "…")
	if name == "run_tests" {
		if !testPassed {
			return t.bad(line)
		}
		return t.good(line)
	}
	return t.accent(line)
}
func (t theme) markdown(input string, width int) string {
	style := "dark"
	if !t.dark {
		style = "light"
	}
	r, err := glamour.NewTermRenderer(glamour.WithStandardStyle(style), glamour.WithWordWrap(max(40, width)))
	if err != nil {
		return t.text(input)
	}
	out, err := r.Render(input)
	if err != nil {
		return t.text(input)
	}
	return strings.TrimRight(out, "\n")
}
