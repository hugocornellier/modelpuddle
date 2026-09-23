package tui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// physicalLines expands tabs and wraps ANSI-styled text by terminal display cells.
// We leave the terminal's last column unused to avoid auto-wrap during redraws.
func physicalLines(s string, width int) []string {
	limit := max(1, width-1)
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r", ""), "\t", "    ")
	var out []string
	for _, raw := range strings.Split(s, "\n") {
		if ansi.StringWidth(raw) <= limit {
			out = append(out, raw)
			continue
		}
		for _, line := range strings.Split(ansi.Wrap(raw, limit, ""), "\n") {
			if ansi.StringWidth(line) > limit {
				line = ansi.Truncate(line, limit, "")
			}
			out = append(out, line)
		}
	}
	return out
}
func oneLine(s string, width int) string {
	lines := physicalLines(s, width)
	if len(lines) == 0 {
		return ""
	}
	line := lines[0]
	return line + strings.Repeat(" ", max(0, width-1-ansi.StringWidth(line)))
}
func exactFrame(header string, body []string, footer string, width, height int, play bool, colours theme) string {
	if height < 1 {
		return ""
	}
	all := make([]string, 0, height)
	all = append(all, oneLine(header, width))
	if height == 1 {
		return all[0]
	}
	var flat []string
	bodyWidth := width
	if play {
		bodyWidth -= 2
	}
	for _, line := range body {
		flat = append(flat, physicalLines(line, width)...)
	}
	room := max(0, height-2)
	if len(flat) > room {
		flat = flat[:room]
	}
	for _, line := range flat {
		row := len(all)
		formatted := oneLine(line, bodyWidth)
		if play {
			formatted += colours.rowMarker(row)
		}
		all = append(all, formatted)
	}
	for len(all) < height-1 {
		row := len(all)
		formatted := oneLine("", bodyWidth)
		if play {
			formatted += colours.rowMarker(row)
		}
		all = append(all, formatted)
	}
	all = append(all, oneLine(footer, width))
	return strings.Join(all, "\n")
}
func grouped(n int) string {
	if n < 0 {
		return "-" + grouped(-n)
	}
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
