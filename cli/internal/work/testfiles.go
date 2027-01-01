package work

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The visible tests after a compaction. The model reads them again each time they are missing,
// so they come right after the files it changed, and one that is too large is shortened to its
// start and the places where tests fail.

// How much of a test file its shortened form holds.
const (
	shortBytes = 8000
	shortHead  = 40  // lines of its start, in at most half of shortBytes
	shortLine  = 300 // bytes of one line
	// Lines around a place the test output gives by its number, and from a name on, which is
	// mostly the start of a test.
	placeBefore, placeAfter = 15, 10
	nameBefore, nameAfter   = 2, 25
)

// testFile matches the paths that tests have in most languages.
var testFile = regexp.MustCompile(`(?i)(^|/)(tests?|specs?|__tests__)/|(^|/)test[_-][^/]*$|[_.-](test|spec)s?\.[^/]+$`)

// inCommand says whether the check command names a file: by its path, or a test file by its name
// alone, as "cargo test --test options" names tests/options.rs.
func inCommand(command, file string) bool {
	if names(command, file) {
		return true
	}
	base := path.Base(file)
	stem := strings.TrimSuffix(base, path.Ext(base))
	return testFile.MatchString(file) && slices.Contains(strings.FieldsFunc(command, func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.IsDigit(c) && !strings.ContainsRune("_-", c)
	}), stem)
}

// visibleTest says whether a file holds the tests of the check: the command names it, or it has
// the path of a test and the last output names it.
func (r *jobRun) visibleTest(file, output string) bool {
	return inCommand(r.Check, file) || testFile.MatchString(file) && names(output, file)
}

var (
	// placeText matches a place in a file as tests print it: a.rs:12, a.cs(12), "a.py", line 12.
	placeText = regexp.MustCompile(`([\w@+./\\-]+\.\w+)(?::|\(|", line )(\d+)`)
	failText  = regexp.MustCompile(`(?i)fail|panick|error|assert`)
	nameText  = regexp.MustCompile(`[\pL_][\pL\pN_]{5,}`)
)

// shortened is a test file's start and the places the output of the check points to, with the
// line numbers of read_file. Its first line says that it is not the whole file.
func shortened(file, text, output string) string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	show := make([]bool, len(lines))
	size, shown := 0, 0
	line := func(i int) string {
		s := strings.ToValidUTF8(lines[i], "?")
		if len(s) > shortLine {
			for s = s[:shortLine]; !utf8.ValidString(s); {
				s = s[:len(s)-1]
			}
			s += "..."
		}
		return fmt.Sprintf("%d: %s\n", i+1, s)
	}
	add := func(from, to, limit int) {
		for i := max(0, from); i < min(to, len(lines)); i++ {
			if show[i] {
				continue
			}
			if n := len(line(i)); size+n <= limit {
				show[i], size, shown = true, size+n, shown+1
			} else {
				return
			}
		}
	}
	add(0, shortHead, shortBytes/2)
	for _, m := range placeText.FindAllStringSubmatch(output, -1) {
		if n, err := strconv.Atoi(m[2]); err == nil && n <= len(lines) && names(strings.ReplaceAll(m[1], "\\", "/"), file) {
			add(n-1-placeBefore, n+placeAfter, shortBytes)
		}
	}
	tried := map[string]bool{}
	for _, out := range strings.Split(output, "\n") {
		if !failText.MatchString(out) {
			continue
		}
		for _, name := range nameText.FindAllString(out, -1) {
			if tried[name] {
				continue
			}
			tried[name] = true
			first, count := 0, 0
			for i := range lines {
				if strings.Contains(lines[i], name) {
					if count++; count == 1 {
						first = i
					}
				}
			}
			// A word that is all over the file is not the name of one test.
			if count > 0 && count <= 3 {
				add(first-nameBefore, first+nameAfter, shortBytes)
			}
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "(Shortened: %d of its %s, the start and what the last test output points to. Read the rest with read_file.)\n", shown, plural(len(lines), "line"))
	for i := 0; i < len(lines); i++ {
		if show[i] {
			b.WriteString(line(i))
			continue
		}
		from := i
		for i+1 < len(lines) && !show[i+1] {
			i++
		}
		fmt.Fprintf(&b, "(lines %d to %d left out)\n", from+1, i+1)
	}
	return strings.TrimSuffix(b.String(), "\n")
}
