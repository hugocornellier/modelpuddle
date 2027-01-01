package work

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Whether the model has written a first version. Until it has, an edit job keeps reminding it
// and keeps the end of its last long reply. Any change to a file used to count, and one job
// changed a comment and the imports first: the reminder went off, the next compaction dropped
// the design it had just worked out, and it worked it out twice more.

// draftLines is how many new lines of code make a first version by themselves. In twenty
// recorded edit jobs the first change added 0 or 3 such lines when it only touched comments,
// imports or one signature, and 13 or more when it was the start of the real work.
//
// A smaller change counts once the tests have run on it, so a fix of two lines is never held
// to this number.
const draftLines = 10

// measureBytes is how much of a file is measured. Nobody writes a longer one by hand.
const measureBytes = 4 << 20

// written is how the changed files differ from their start in code: lines that are not blank,
// not comments and not imports.
type written struct {
	added   int  // lines of code that were not there, moved ones not counted
	changed bool // whether any line of code is different
}

// measure compares the files the model changed with their contents at the start.
func (r *jobRun) measure(ctx context.Context) written {
	var sum written
	for file := range r.memory.edited {
		before, _ := git(ctx, r.w.dir, r.w.env, nil, "cat-file", "blob", r.w.tree+":"+file) // a new file has none
		after, _ := r.w.read(file, measureBytes)                                            // and a deleted one neither
		old, now := codeLines(file, string(before)), codeLines(file, string(after))
		sum.changed = sum.changed || !slices.Equal(old, now)
		sum.added += newLines(old, now)
	}
	return sum
}

// newLines counts the lines of now that are not in old. Lines that only moved or got another
// indentation do not count.
func newLines(old, now []string) int {
	have := map[string]int{}
	for _, line := range old {
		have[strings.TrimSpace(line)]++
	}
	n := 0
	for _, line := range now {
		if line = strings.TrimSpace(line); have[line] > 0 {
			have[line]--
		} else {
			n++
		}
	}
	return n
}

// proseFile matches files without code. Every line in them counts that is not blank.
var proseFile = regexp.MustCompile(`(?i)\.(md|markdown|rst|adoc|txt|json|jsonl|ya?ml|toml|ini|cfg|conf|csv|tsv|properties|lock)$`)

var (
	lineComment = regexp.MustCompile(`^(//|--(\s|\[|-|$)|;|%[%\s]|#)`)
	// Lines that start with # and are code: a preprocessor's and Rust's attributes.
	hashCode   = regexp.MustCompile(`^#(!?\[|\s*(define|undef|if|ifdef|ifndef|elif|else|endif|pragma|error|warning)\b)`)
	importLine = regexp.MustCompile(`^(#\s*(include|import|using)\b` +
		`|@?import\s+[^=\s]|from\s+\S+\s+import\b|export\s+(\*|\{[^}]*\})\s*from\b` +
		`|package\s+[\w.]+\s*;?$|(global\s+)?using\s+(static\s+|namespace\s+)?[\w.:]+\s*;$` +
		`|(pub(\([^)]*\))?\s+)?(use\s+[\w:\\$]|mod\s+\w+\s*;)|extern\s+crate\b` +
		`|(require|require_relative|require_once|include|include_once)\b[\s(]*['"<]` +
		`|(const|let|var|local)\s+[\w{},:\s]+=\s*require\s*\()`)
	wordChar = regexp.MustCompile(`[\pL\pN]`)
)

// The comments that go over several lines, by how they open. They are looked for at the start
// of a line only: inside one, the same characters are mostly part of a text.
var blockComments = [][2]string{{"/*", "*/"}, {"<!--", "-->"}, {"{-", "-}"}, {"(*", "*)"}, {"=begin", "=end"}, {`"""`, `"""`}, {"'''", "'''"}}

// importLines is the most lines one import goes over: brackets that do not match must not hide
// the rest of a file.
const importLines = 100

// codeLines are the lines of a file that are code, without the space at their end. It knows no
// language: it goes by the forms of comments and imports that most of them share, and where it
// is wrong a line counts that should not or the other way round, which the distance between the
// numbers at draftLines allows for.
func codeLines(name, text string) []string {
	var code []string
	prose := proseFile.MatchString(name)
	end, comment := "", false // what ends the comment or the text over several lines
	open, left := 0, 0        // the brackets an import has open, and for how many lines at most
	for _, raw := range strings.Split(text, "\n") {
		raw = strings.TrimRight(raw, " \t\r")
		line := strings.TrimSpace(raw)
		if prose {
			if line != "" {
				code = append(code, raw)
			}
			continue
		}
		if end != "" {
			i := strings.Index(line, end)
			if i < 0 {
				if !comment && wordChar.MatchString(line) {
					code = append(code, raw)
				}
				continue
			}
			rest := line[i+len(end):]
			end = ""
			if !comment {
				if wordChar.MatchString(line) {
					code = append(code, raw)
				}
				continue
			}
			line = strings.TrimSpace(rest)
		}
		if open > 0 {
			open += brackets(line)
			if left--; left <= 0 {
				open = 0
			}
			continue
		}
		for opened := true; opened; {
			opened = false
			for _, b := range blockComments {
				if !strings.HasPrefix(line, b[0]) {
					continue
				}
				if i := strings.Index(line[len(b[0]):], b[1]); i < 0 {
					end, comment, line = b[1], true, ""
				} else {
					line, opened = strings.TrimSpace(line[len(b[0])+i+len(b[1]):]), true
				}
				break
			}
		}
		switch {
		case !wordChar.MatchString(line):
			continue
		case importLine.MatchString(line):
			open, left = max(0, brackets(line)), importLines
			continue
		case lineComment.MatchString(line) && !hashCode.MatchString(line):
			continue
		}
		code = append(code, raw)
		for _, quote := range []string{`"""`, `'''`} {
			if strings.Count(line, quote)%2 == 1 {
				end, comment = quote, false // a text, not a comment: its lines are code
				break
			}
		}
	}
	return code
}

// brackets is how many more brackets a line opens than it closes.
func brackets(line string) int {
	n := 0
	for _, c := range line {
		switch c {
		case '(', '[', '{':
			n++
		case ')', ']', '}':
			n--
		}
	}
	return n
}

// unwritten matches what stands in code for a part still to be written. A comment that says
// TODO is not one: code that works is full of them.
var unwritten = regexp.MustCompile(`\b(todo|unimplemented)!\s*\(|\bNotImplemented(Error|Exception)\b|\bTODO\(\)|\b(panic|fatalError|Error|Exception|error|die|abort)\s*\(\s*["'](?i:todo|unimplemented|not (yet )?implemented)\b`)

// stubs names the files that still hold such places, among those the model changed and those the
// brief or --files names and it may change. It is empty when there are none.
func (r *jobRun) stubs() string {
	brief := r.Brief + "\n" + strings.Join(r.Files, "\n")
	var files []string
	for file := range r.memory.edited {
		files = append(files, file)
	}
	for file := range r.memory.read {
		if _, ok := r.memory.edited[file]; !ok && !r.w.protected.match(file) && names(brief, file) {
			files = append(files, file)
		}
	}
	slices.Sort(files)
	var found []string
	for _, file := range files {
		text, err := r.w.read(file, measureBytes)
		if err != nil || proseFile.MatchString(file) {
			continue
		}
		marks := unwritten.FindAllString(strings.Join(codeLines(file, string(text)), "\n"), -1)
		if len(marks) == 0 {
			continue
		}
		mark := marks[0]
		if i := strings.LastIndexAny(mark, `"'`); i >= 0 {
			mark += mark[i : i+1]
		}
		if brackets(mark) > 0 {
			mark += ")"
		}
		found = append(found, fmt.Sprintf("%s in %s (%s)", mark, file, plural(len(marks), "place")))
		if len(found) == 5 {
			break
		}
	}
	return strings.Join(found, ", ")
}
