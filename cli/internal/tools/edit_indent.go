package tools

import (
	"fmt"
	"strings"
)

// Indentation fallback for edit_file: a model often writes old_text with spaces where the
// file indents with tabs (Go), or with another number of spaces. When old_text's lines match
// one run of the file's lines exactly once with leading whitespace ignored, and every line's
// indentation differs by the same number of levels, the edit applies there and new_text is
// re-indented the same way, in the file's own style.

// indentLine is one line split into its leading whitespace and the rest.
type indentLine struct{ indent, body string }

func splitIndent(line string) indentLine {
	body := strings.TrimLeft(line, " \t")
	return indentLine{line[:len(line)-len(body)], body}
}

// textLines splits text into lines, without the final newline's empty part.
func textLines(text string) []string {
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// spaceUnit is the indentation step of space-indented lines: the greatest common divisor of
// their leading space counts, or def when no line is indented with spaces.
func spaceUnit(lines []string, def int) int {
	unit := 0
	for _, line := range lines {
		indent := splitIndent(line).indent
		body := strings.TrimSpace(line)
		// A block comment's " * " lines sit one space off the code's indentation.
		if body == "" || indent == "" || strings.Contains(indent, "\t") || strings.HasPrefix(body, "*") {
			continue
		}
		unit = gcd(unit, len(indent))
	}
	if unit == 0 {
		return def
	}
	return unit
}

// indentStyle is how a text indents: with tabs, or with unit spaces per level.
type indentStyle struct {
	tabs bool
	unit int
}

func (s indentStyle) String() string {
	if s.tabs {
		return "tabs"
	}
	return fmt.Sprintf("%d spaces per level", s.unit)
}

// level is the indentation's depth in this style, and the spaces left over after whole
// levels. A tab is one level in either style.
func (s indentStyle) level(indent string) (int, int) {
	tabs := strings.Count(indent, "\t")
	spaces := len(indent) - tabs
	return tabs + spaces/s.unit, spaces % s.unit
}

func (s indentStyle) render(level, extra int) string {
	if level < 0 {
		level = 0
	}
	if s.tabs {
		return strings.Repeat("\t", level) + strings.Repeat(" ", extra)
	}
	return strings.Repeat(" ", level*s.unit+extra)
}

// fileIndentStyle is the file's indentation: tabs when more of its indented lines start with
// a tab than with a space, else spaces in steps of spaceUnit (4 when nothing is indented).
func fileIndentStyle(lines []string) indentStyle {
	tabs, spaces := 0, 0
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, "\t"):
			tabs++
		case strings.HasPrefix(line, " "):
			spaces++
		}
	}
	if tabs > spaces {
		return indentStyle{tabs: true, unit: 4}
	}
	return indentStyle{unit: spaceUnit(lines, 4)}
}

// modelIndentStyle is the indentation the model wrote in old_text and new_text: spaces in
// steps of spaceUnit (4 when no line is indented with spaces), reduced to 4 or 2 when the
// step is a larger multiple of them. Tabs count as one level each. ok is false when the step
// is odd: 1 or 3 spaces per level is no style but a slip (a line one space off), and the
// fallback then leaves the edit to the exact-match errors.
func modelIndentStyle(old, replacement []string) (indentStyle, bool) {
	unit := spaceUnit(append(append([]string(nil), old...), replacement...), 0)
	switch {
	case unit == 0:
		unit = 4
	case unit%2 == 1:
		return indentStyle{}, false
	case unit%4 == 0:
		unit = 4
	default:
		unit = 2
	}
	return indentStyle{unit: unit}, true
}

// indentMatches lists the file line indexes where old's lines start a run of file lines that
// match them with leading whitespace ignored (blank lines match blank lines).
func indentMatches(fileLines []string, old []indentLine) []int {
	var starts []int
	for start := 0; start+len(old) <= len(fileLines); start++ {
		ok := true
		for i, o := range old {
			if splitIndent(fileLines[start+i]).body != o.body {
				ok = false
				break
			}
		}
		if ok {
			starts = append(starts, start)
		}
	}
	return starts
}

// indentShift is the number of levels the file's lines are deeper than old_text's, the same
// on every non-blank line, or ok false when they differ.
func indentShift(fileLines []string, start int, old []indentLine, file, model indentStyle) (int, bool) {
	shift, seen := 0, false
	for i, o := range old {
		if o.body == "" {
			continue
		}
		fileLevel, fileExtra := file.level(splitIndent(fileLines[start+i]).indent)
		oldLevel, oldExtra := model.level(o.indent)
		if fileExtra != oldExtra {
			return 0, false
		}
		if !seen {
			shift, seen = fileLevel-oldLevel, true
		} else if fileLevel-oldLevel != shift {
			return 0, false
		}
	}
	return shift, seen
}

// indentEdit applies the edit with old_text's indentation ignored. It returns ok false when
// old_text matches no run of lines that way (or matches with uneven indentation), and an error
// when it matches more than one.
func indentEdit(file []byte, old, replacement string) ([]byte, string, bool, error) {
	if strings.TrimSpace(old) == "" {
		return nil, "", false, nil
	}
	text := string(file)
	fileLines := textLines(text)
	oldRaw := textLines(old)
	oldLines := make([]indentLine, len(oldRaw))
	for i, line := range oldRaw {
		oldLines[i] = splitIndent(line)
	}
	starts := indentMatches(fileLines, oldLines)
	if len(starts) == 0 {
		return nil, "", false, nil
	}
	fileStyle := fileIndentStyle(fileLines)
	modelStyle, ok := modelIndentStyle(oldRaw, textLines(replacement))
	if !ok {
		return nil, "", false, nil
	}
	if len(starts) > 1 {
		return nil, "", false, Kinded(KindMultiMatch, fmt.Errorf("old_text occurs 0 times exactly and %d times when indentation is ignored; include more surrounding lines to make it unique. The file indents with %s", len(starts), fileStyle))
	}
	start := starts[0]
	shift, ok := indentShift(fileLines, start, oldLines, fileStyle, modelStyle)
	if !ok {
		return nil, "", false, nil
	}
	// The matched run's byte span: from its first line's start to its last line's end, and
	// the newline after it when old_text ends with one.
	offsets := make([]int, len(fileLines)+1)
	for i, line := range fileLines {
		offsets[i+1] = offsets[i] + len(line) + 1
	}
	from, to := offsets[start], offsets[start+len(oldLines)]-1
	if strings.HasSuffix(old, "\n") && to < len(text) {
		to++
	}
	newLines := strings.Split(replacement, "\n")
	for i, line := range newLines {
		if strings.TrimSpace(line) == "" {
			newLines[i] = ""
			continue
		}
		split := splitIndent(line)
		level, extra := modelStyle.level(split.indent)
		newLines[i] = fileStyle.render(level+shift, extra) + split.body
	}
	updated := text[:from] + strings.Join(newLines, "\n") + text[to:]
	return []byte(updated), fmt.Sprintf("1 edit (matched after ignoring indentation; new_text indented with %s like the file)", fileStyle), true, nil
}

// indentHint names a tabs-versus-spaces mismatch between old_text and the file, or "".
func indentHint(file []byte, old string) string {
	fileLines := textLines(string(file))
	if !fileIndentStyle(fileLines).tabs {
		return ""
	}
	for _, line := range textLines(old) {
		if strings.HasPrefix(line, " ") && strings.TrimSpace(line) != "" {
			return "The file indents with tabs, but old_text indents with spaces; copy the tabs."
		}
	}
	return ""
}
