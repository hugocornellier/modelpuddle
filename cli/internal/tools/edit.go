package tools

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
)

var readFileLinePrefix = regexp.MustCompile(`^[0-9]+:(?: |$)`)

func mapEditLines(text string, transform func(string) (string, bool)) (string, bool) {
	lines := strings.Split(text, "\n")
	last := len(lines)
	if strings.HasSuffix(text, "\n") {
		last-- // The final empty part is the newline, not another displayed line.
	}
	for i := 0; i < last; i++ {
		mapped, ok := transform(lines[i])
		if !ok {
			return "", false
		}
		lines[i] = mapped
	}
	return strings.Join(lines, "\n"), true
}

func stripReadFileNumbers(text string) (string, bool) {
	return mapEditLines(text, func(line string) (string, bool) {
		prefix := readFileLinePrefix.FindString(line)
		if prefix == "" {
			return "", false
		}
		return line[len(prefix):], true
	})
}

func stripExtraLeadingSpace(text string) (string, bool) {
	return mapEditLines(text, func(line string) (string, bool) {
		if line == "" {
			return "", true
		}
		if strings.TrimSpace(line) == "" && line != " " {
			return "", false
		}
		if !strings.HasPrefix(line, " ") {
			return "", false
		}
		return line[1:], true
	})
}

func stripFirstLineIndent(text string) (string, bool) {
	first, rest, _ := strings.Cut(text, "\n")
	indent := len(first) - len(strings.TrimLeft(first, " \t"))
	if indent == 0 || indent == len(first) {
		return "", false
	}
	return first[indent:] + restWithNewline(text, rest), true
}

func restWithNewline(text, rest string) string {
	if strings.Contains(text, "\n") {
		return "\n" + rest
	}
	return ""
}

func stripMatchingFirstLineIndent(old, replacement string) string {
	first, _, _ := strings.Cut(old, "\n")
	indent := first[:len(first)-len(strings.TrimLeft(first, " \t"))]
	newFirst, rest, _ := strings.Cut(replacement, "\n")
	if indent == "" || !strings.HasPrefix(newFirst, indent) {
		return replacement
	}
	return newFirst[len(indent):] + restWithNewline(replacement, rest)
}

func firstLineMatches(file []byte, candidate string) (count, first int) {
	first = -1
	for scan := 0; scan <= len(file)-len(candidate); {
		relative := bytes.Index(file[scan:], []byte(candidate))
		if relative < 0 {
			break
		}
		start := scan + relative
		lineStart := bytes.LastIndexByte(file[:start], '\n') + 1
		if len(bytes.Trim(file[lineStart:start], " \t")) == 0 {
			count++
			if first < 0 {
				first = start
			}
		}
		scan = start + 1
	}
	return count, first
}

func editMatch(file []byte, old, replacement string) ([]byte, string, error) {
	count := bytes.Count(file, []byte(old))
	if count == 1 {
		return bytes.Replace(file, []byte(old), []byte(replacement), 1), "1 edit", nil
	}
	if count > 1 {
		return nil, "", Kinded(KindMultiMatch, fmt.Errorf("old_text occurs %d times; expected exactly 1. Include more surrounding lines to make it unique", count))
	}
	type fallback struct {
		transform func(string) (string, bool)
		label     string
	}
	methods := []fallback{
		{stripReadFileNumbers, "removing read_file line numbers"},
		{stripExtraLeadingSpace, "removing one leading space from each line"},
	}
	duplicateCount, duplicateLabel := 0, ""
	for _, method := range methods {
		candidate, shapeOK := method.transform(old)
		if !shapeOK || candidate == "" {
			continue
		}
		candidateCount := bytes.Count(file, []byte(candidate))
		if candidateCount == 1 {
			if transformedNew, sameShape := method.transform(replacement); sameShape {
				replacement = transformedNew
			}
			return bytes.Replace(file, []byte(candidate), []byte(replacement), 1), "1 edit (matched after " + method.label + ")", nil
		}
		if candidateCount > 1 && duplicateCount == 0 {
			duplicateCount, duplicateLabel = candidateCount, method.label
		}
	}
	if candidate, shapeOK := stripFirstLineIndent(old); shapeOK && candidate != "" {
		candidateCount, start := firstLineMatches(file, candidate)
		if candidateCount == 1 {
			newText := stripMatchingFirstLineIndent(old, replacement)
			updated := make([]byte, 0, len(file)-len(candidate)+len(newText))
			updated = append(updated, file[:start]...)
			updated = append(updated, newText...)
			updated = append(updated, file[start+len(candidate):]...)
			return updated, "1 edit (matched after ignoring the first line's indentation)", nil
		}
		if candidateCount > 1 && duplicateCount == 0 {
			duplicateCount, duplicateLabel = candidateCount, "ignoring the first line's indentation"
		}
	}
	if duplicateCount > 1 {
		return nil, "", Kinded(KindMultiMatch, fmt.Errorf("old_text occurs %d times after %s; include more surrounding lines to make it unique", duplicateCount, duplicateLabel))
	}
	if updated, label, ok, e := indentEdit(file, old, replacement); e != nil || ok {
		return updated, label, e
	}
	return nil, "", Kinded(KindNoMatch, noEditMatchError(file, old))
}

// copiedLineNumber is the "N: " read_file line number every non-empty line of old_text starts
// with, or "" when one does not or when the file has such lines itself (a YAML file's "10: x"),
// so the numbers could be the file's own text.
func copiedLineNumber(file []byte, old string) string {
	first := ""
	for _, line := range strings.Split(old, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		prefix := readFileLinePrefix.FindString(line)
		if prefix == "" {
			return ""
		}
		if first == "" {
			first = prefix
		}
	}
	for _, line := range strings.Split(string(file), "\n") {
		if readFileLinePrefix.MatchString(line) {
			return ""
		}
	}
	return first
}

func noEditMatchError(file []byte, old string) error {
	guidance := "old_text occurs 0 times; expected exactly 1.\nold_text must be the file's exact text. read_file's line numbers and the space after ':' are not part of the file."
	if number := copiedLineNumber(file, old); number != "" {
		guidance += fmt.Sprintf("\nEvery line of your old_text starts with a line number like %q: those numbers come from read_file's display and are not part of the file.", strings.TrimSpace(number)+" ")
	}
	if hint := indentHint(file, old); hint != "" {
		guidance += "\n" + hint
	}
	fileLines := strings.Split(strings.TrimSuffix(string(file), "\n"), "\n")
	oldLines := strings.Split(strings.TrimSuffix(old, "\n"), "\n")
	firstIndex, anchor := -1, ""
	for i, line := range oldLines {
		if prefix := readFileLinePrefix.FindString(line); prefix != "" {
			line = line[len(prefix):]
		}
		if anchor = strings.TrimSpace(line); anchor != "" {
			firstIndex = i
			break
		}
	}
	if firstIndex < 0 {
		return fmt.Errorf("%s\nNo non-empty old_text line matched. Read the file again and copy its exact text", guidance)
	}
	type alignment struct {
		start, matched int
		usedSpace      bool
		usedPrefix     bool
	}
	best := alignment{matched: -1}
	for fileIndex, fileLine := range fileLines {
		if strings.TrimSpace(fileLine) != anchor {
			continue
		}
		start := fileIndex - firstIndex
		if start < 0 {
			continue
		}
		matched, usedSpace, usedPrefix := 0, false, false
		for matched < len(oldLines) && start+matched < len(fileLines) {
			kind := hintLineMatch(oldLines[matched], fileLines[start+matched], matched == 0)
			if kind == "" {
				break
			}
			usedSpace = usedSpace || kind == "space"
			usedPrefix = usedPrefix || kind == "prefix"
			matched++
		}
		if matched > best.matched {
			best = alignment{start, matched, usedSpace, usedPrefix}
		}
	}
	if best.matched < 0 {
		for fileIndex, fileLine := range fileLines {
			if fileIndex >= firstIndex && strings.Contains(fileLine, anchor) {
				best = alignment{start: fileIndex - firstIndex, matched: 0}
				break
			}
		}
	}
	if best.matched < 0 {
		return fmt.Errorf("%s\nNo file line matched old_text's first non-empty line after trimming. Read the file again and copy its exact text", guidance)
	}
	line := best.start + best.matched
	fileText, oldText := "<end of file>", "<end of old_text>"
	if line < len(fileLines) {
		fileText = fileLines[line]
	}
	if best.matched < len(oldLines) {
		oldText = oldLines[best.matched]
	}
	lineRange := fmt.Sprintf("old_text differs at file line %d.", line+1)
	if best.matched > 0 {
		lineRange = fmt.Sprintf("old_text matches file lines %d-%d, then differs at file line %d.", best.start+1, line, line+1)
	}
	if best.usedSpace || best.usedPrefix {
		switch {
		case best.usedSpace && best.usedPrefix:
			lineRange += " Some preceding lines matched only after removing one extra leading space or read_file line numbers."
		case best.usedSpace:
			lineRange += " Some preceding lines matched only after removing one extra leading space."
		case best.usedPrefix:
			lineRange += " Some preceding lines matched only after removing read_file line numbers."
		}
	}
	return fmt.Errorf("%s\n%s\nfile: %q\nold_text: %q\nold_text must copy the file exactly; put your change only in new_text", guidance, lineRange, shortEditLine(fileText), shortEditLine(oldText))
}

func hintLineMatch(oldLine, fileLine string, first bool) string {
	if oldLine == fileLine {
		return "exact"
	}
	if strings.HasPrefix(oldLine, " ") && oldLine[1:] == fileLine {
		return "space"
	}
	if prefix := readFileLinePrefix.FindString(oldLine); prefix != "" && oldLine[len(prefix):] == fileLine {
		return "prefix"
	}
	if first && strings.TrimLeft(oldLine, " \t") == strings.TrimLeft(fileLine, " \t") {
		return "first-line indentation"
	}
	return ""
}

func shortEditLine(line string) string {
	runes := []rune(line)
	if len(runes) > 120 {
		return string(runes[:120]) + "..."
	}
	return line
}
