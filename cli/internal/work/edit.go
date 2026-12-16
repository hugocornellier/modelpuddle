package work

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// edit_file replaces one exact piece of text in an existing file. It is work mode's own
// implementation: challenge mode's edit_file (internal/tools) also repairs read_file line
// numbers and indentation, which work mode's read_file does not show, and its rules are part
// of the benchmark, so the two are kept apart.

// maxEditBytes is the largest file edit_file changes.
const maxEditBytes = 10 << 20

// Preview limits: unchanged lines shown around a change, changed lines shown on each side,
// and the length of one shown line.
const (
	previewContext = 3
	previewLines   = 40
	previewWidth   = 200
)

// editPlan is a checked edit, ready for approval.
type editPlan struct {
	path     string
	original []byte
	updated  []byte
	line     int      // first changed line, 1-based
	removed  []string // changed lines before the edit
	added    []string // changed lines after the edit
	before   []string // unchanged lines just above the change
	after    []string // unchanged lines just below the change
}

// planEdit checks an edit_file call and works out its change. The error is the one-line
// result the model gets.
func planEdit(s *Session, args map[string]any) (*editPlan, error) {
	path, err := stringArg(args, "path")
	if err != nil {
		return nil, err
	}
	old, ok := args["old_text"].(string)
	if !ok {
		return nil, errors.New("old_text must be a string: the exact text to replace")
	}
	if old == "" {
		return nil, errors.New("old_text is empty; give the exact text to replace, or use write_file to create or rewrite a whole file")
	}
	replacement, ok := args["new_text"].(string)
	if !ok {
		return nil, errors.New("new_text must be a string (use \"\" to delete old_text)")
	}
	if old == replacement {
		return nil, errors.New("old_text and new_text are the same; nothing to change")
	}
	path = resolve(s, path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%s does not exist; use write_file to create a new file", path)
	}
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%s is a directory, not a file", path)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	if info.Size() > maxEditBytes {
		return nil, fmt.Errorf("%s is larger than 10 MB; edit_file does not change files this large", path)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	content := string(original)
	count := strings.Count(content, old)
	if count == 0 && strings.Contains(content, "\r\n") && !strings.Contains(old, "\r") {
		// The file has Windows line endings and old_text does not: match it with them.
		crlf := strings.ReplaceAll(old, "\n", "\r\n")
		if crlf != old {
			old, replacement = crlf, strings.ReplaceAll(strings.ReplaceAll(replacement, "\r\n", "\n"), "\n", "\r\n")
			count = strings.Count(content, old)
		}
	}
	if count == 0 {
		return nil, notFoundError(path, content, old)
	}
	if count > 1 {
		return nil, fmt.Errorf("old_text occurs %d times in %s; include more surrounding lines so it matches exactly once", count, path)
	}
	at := strings.Index(content, old)
	updated := content[:at] + replacement + content[at+len(old):]
	plan := &editPlan{path: path, original: original, updated: []byte(updated)}
	plan.diff(content, updated, at, len(old), len(replacement))
	return plan, nil
}

// notFoundError says old_text is not in the file, and where its first line is when only a
// later line or the indentation differs.
func notFoundError(path, content, old string) error {
	text := fmt.Sprintf("old_text was not found in %s; it must match the file exactly, including spaces and indentation. Read the file again and copy the text", path)
	first := ""
	for _, line := range strings.Split(old, "\n") {
		if first = strings.TrimSpace(line); first != "" {
			break
		}
	}
	if first == "" {
		return errors.New(text)
	}
	for i, line := range strings.Split(content, "\n") {
		if strings.TrimSpace(line) == first {
			return fmt.Errorf("%s (its first line matches line %d, so a later line or the indentation differs)", text, i+1)
		}
	}
	return errors.New(text)
}

// diff fills in the changed lines: the whole lines the replaced text touches, before and
// after, without the lines they share at either end.
func (p *editPlan) diff(content, updated string, at, oldLen, newLen int) {
	start := strings.LastIndexByte(content[:at], '\n') + 1
	removed := editLines(content[start:lineEnd(content, start, at+oldLen)])
	added := editLines(updated[start:lineEnd(updated, start, at+newLen)])
	same := 0
	for same < len(removed) && same < len(added) && removed[same] == added[same] {
		same++
	}
	tail := 0
	for tail < len(removed)-same && tail < len(added)-same && removed[len(removed)-1-tail] == added[len(added)-1-tail] {
		tail++
	}
	p.line = strings.Count(content[:start], "\n") + same + 1
	p.before = removed[max(0, same-previewContext):same]
	p.after = removed[len(removed)-tail : len(removed)-tail+min(tail, previewContext)]
	p.removed = removed[same : len(removed)-tail]
	p.added = added[same : len(added)-tail]
}

// lineEnd is where the line holding position end stops (after its newline), or end itself
// when the text there ends a line or is empty.
func lineEnd(text string, start, end int) int {
	if end == start || text[end-1] == '\n' {
		return end
	}
	if i := strings.IndexByte(text[end:], '\n'); i >= 0 {
		return end + i + 1
	}
	return len(text)
}

// editLines splits whole lines, without their line endings.
func editLines(text string) []string {
	if text == "" {
		return nil
	}
	text = strings.TrimSuffix(text, "\n")
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSuffix(line, "\r")
	}
	return lines
}

// preview is the change as the user approves it: the path, the first changed line and the
// removed and added lines, with a few unchanged lines around them.
func (p *editPlan) preview() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Proposed edit to %s at line %d (%s removed, %s added):", p.path, p.line, plural(len(p.removed), "line"), plural(len(p.added), "line"))
	show := func(prefix string, lines []string, limit int) {
		for i, line := range lines {
			if i == limit {
				fmt.Fprintf(&b, "\n%s… and %s more", prefix, plural(len(lines)-limit, "line"))
				return
			}
			if r := []rune(line); len(r) > previewWidth {
				line = string(r[:previewWidth-1]) + "…"
			}
			b.WriteString("\n" + prefix + line)
		}
	}
	show("  ", p.before, previewContext)
	show("- ", p.removed, previewLines)
	show("+ ", p.added, previewLines)
	show("  ", p.after, previewContext)
	return b.String()
}

// result is the tool result after the edit is written.
func (p *editPlan) result() string {
	return fmt.Sprintf("edited %s at line %d: %s removed, %s added", p.path, p.line, plural(len(p.removed), "line"), plural(len(p.added), "line"))
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// editFile runs edit_file: it checks the edit, asks the user, and writes the file.
func editFile(s *Session, args map[string]any, ask func(Approval) Decision) string {
	plan, err := planEdit(s, args)
	if err != nil {
		return "error: " + err.Error()
	}
	if ask == nil || ask(Approval{Action: "editing " + plan.path, Preview: plan.preview(), Diff: true}) == Declined {
		return "declined by user"
	}
	// The file may have changed while the user was deciding.
	if current, err := os.ReadFile(plan.path); err != nil || !bytes.Equal(current, plan.original) {
		return "error: " + plan.path + " changed while waiting for approval; read it again and retry the edit"
	}
	if err := writeFile(plan.path, plan.updated); err != nil {
		return "error: " + err.Error()
	}
	return plan.result()
}
