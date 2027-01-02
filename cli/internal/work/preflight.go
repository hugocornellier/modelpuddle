package work

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// What the run of the check before the model's first turn can show, other than an ordinary
// failure. The first five can end the job (see endingFault), the others never do.
const (
	faultMissingProgram = "missing_program" // a program or test tool the check needs is not installed
	faultNotExecutable  = "not_executable"  // the check starts a file that may not be executed
	faultWrongFolder    = "wrong_folder"    // what the check names is in a project below the folder it runs in
	faultOtherFolder    = "other_folder"    // the check runs in, or reads, the user's repository instead of the copy
	faultMissingFolder  = "missing_folder"  // the folder the check changes to does not exist
	faultNoManifest     = "no_manifest"     // no go.mod, Cargo.toml, package.json or pubspec.yaml where it runs
	faultMissingTarget  = "missing_target"  // a file, package, test target or script does not exist
	faultNoTests        = "no_tests"        // the test tool ran no test
	faultAlreadyPasses  = "already_passes"  // the check passes before any change
)

// Preflight is what was wrong with the check when it ran before the model's first turn. With
// the status bad_check it is why the job ended, with any other status it is a warning.
type Preflight struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
	Output string `json:"output,omitempty"` // the first lines the check printed
}

const (
	reasonBytes     = 300
	preflightLines  = 6
	preflightOutput = 500
)

// errBadCheck ends a job whose check cannot pass, whatever the model does.
var errBadCheck = errors.New("the check cannot work")

// preflight judges the run of the check before the model's first turn. It returns nil for an
// ordinary failure: the work is not done yet. end says that the check cannot pass whatever
// the model does. That needs proof: in all other cases the job goes on, with a warning.
func (r *jobRun) preflight(o outcome) (p *Preflight, end bool) {
	if o.stopped {
		return nil, false
	}
	c := readCheck(r.Check, r.w)
	kind, reason := "", ""
	if !o.ok {
		kind, reason = c.endingFault(o, r.Brief)
		end = kind != ""
	}
	if !end {
		kind, reason = c.warning(o)
	}
	if kind == "" {
		return nil, false
	}
	return &Preflight{Kind: kind, Reason: cutText(reason, reasonBytes), Output: firstLines(o.output)}, end
}

// firstLines is the start of a command's output, without empty lines.
func firstLines(text string) string {
	var lines []string
	for line := range strings.Lines(text) {
		if line = strings.TrimRight(line, " \t\r\n"); line != "" {
			lines = append(lines, line)
		}
		if len(lines) == preflightLines {
			break
		}
	}
	return cutWhole(strings.Join(lines, "\n"), preflightOutput)
}

// cutWhole is at most the first limit bytes of text, on a whole character.
func cutWhole(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit]
}

// checkCommand is what can be read from the check without running it.
type checkCommand struct {
	w *workcopy
	// simple is false when the check uses more of the shell than words, quotes and &&. Then
	// dir and first say nothing, and the check never ends a job.
	simple   bool
	commands [][]string // the commands between &&, without leading assignments and env
	first    []string   // the first command after the leading cd commands; empty when there is none
	dir      string     // the folder that one runs in, an absolute path
	dirWord  string     // the last folder the check changes to before it, as written
}

var assignment = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)=`)

func readCheck(check string, w *workcopy) checkCommand {
	c := checkCommand{w: w, dir: w.dir}
	commands, ok := splitShell(check)
	if !ok || os.Getenv("CDPATH") != "" {
		return c
	}
	for i, words := range commands {
		for len(words) > 0 {
			if m := assignment.FindStringSubmatch(words[0]); m != nil {
				if m[1] == "PATH" || m[1] == "CDPATH" {
					return c
				}
			} else if words[0] != "env" {
				break
			} else if len(words) > 1 && strings.HasPrefix(words[1], "-") {
				return c
			}
			words = words[1:]
		}
		if len(words) == 0 {
			return c
		}
		commands[i] = words
	}
	for i, words := range commands {
		if words[0] != "cd" {
			c.first = commands[i]
			break
		}
		if len(words) != 2 || words[1] == "" || strings.HasPrefix(words[1], "-") {
			return c
		}
		c.enter(words[1])
	}
	if len(c.first) > 2 && c.first[0] == "go" && c.first[1] == "-C" {
		c.enter(c.first[2])
	}
	c.simple, c.commands = true, commands
	return c
}

func (c *checkCommand) enter(folder string) {
	c.dirWord = folder
	if filepath.IsAbs(folder) {
		c.dir = filepath.Clean(folder)
	} else {
		c.dir = filepath.Join(c.dir, folder)
	}
}

// splitShell splits a shell command into the words of its commands. It knows words, quotes,
// && and 2>&1, and returns false for everything else the shell can do.
func splitShell(text string) (commands [][]string, ok bool) {
	var words []string
	var word strings.Builder
	in := false // a word has begun; it can be empty, as in ''
	end := func() {
		if in {
			words = append(words, word.String())
			word.Reset()
			in = false
		}
	}
	for i := 0; i < len(text); i++ {
		switch ch := text[i]; {
		case ch == ' ' || ch == '\t':
			end()
		case ch == '\'':
			n := strings.IndexByte(text[i+1:], '\'')
			if n < 0 {
				return nil, false
			}
			word.WriteString(text[i+1 : i+1+n])
			in, i = true, i+1+n
		case ch == '"':
			n, inner, ok := doubleQuoted(text[i+1:])
			if !ok {
				return nil, false
			}
			word.WriteString(inner)
			in, i = true, i+1+n
		case ch == '\\':
			if i++; i == len(text) || text[i] == '\n' {
				return nil, false
			}
			word.WriteByte(text[i])
			in = true
		case ch == '&':
			if end(); !strings.HasPrefix(text[i:], "&&") || len(words) == 0 {
				return nil, false
			}
			commands, words = append(commands, words), nil
			i++
		case ch == '>' && in && word.String() == "2" && (text[i:] == ">&1" || strings.HasPrefix(text[i:], ">&1 ")):
			word.Reset()
			in, i = false, i+2
		case strings.IndexByte("\n\r;|()<>`$*?[]{}~#!", ch) >= 0:
			return nil, false
		default:
			word.WriteByte(ch)
			in = true
		}
	}
	if end(); len(words) == 0 {
		return nil, false
	}
	return append(commands, words), true
}

// doubleQuoted reads up to the closing quote, whose position it returns.
func doubleQuoted(text string) (n int, inner string, ok bool) {
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		switch ch := text[i]; ch {
		case '"':
			return i, b.String(), true
		case '`':
			return 0, "", false
		case '$':
			// A dollar sign that starts nothing stands for itself, as in -run "^TestA$".
			if i+1 < len(text) && strings.IndexByte(`"|) /.`, text[i+1]) < 0 {
				return 0, "", false
			}
			b.WriteByte(ch)
		case '\\':
			if i++; i == len(text) || text[i] == '\n' {
				return 0, "", false
			}
			if strings.IndexByte("$`\"\\", text[i]) < 0 {
				b.WriteByte('\\')
			}
			b.WriteByte(text[i])
		default:
			b.WriteByte(ch)
		}
	}
	return 0, "", false
}

// manifest is the file that makes a folder a project for a test tool.
type manifest struct {
	file    string
	what    string
	tools   []string
	missing *regexp.Regexp // what the tools print when there is none
}

var manifests = []manifest{
	{"go.mod", "Go module", []string{"go"}, regexp.MustCompile(`(?m)^.*(?:cannot find main module|go\.mod file not found in current directory or any parent|directory prefix \S+ does not contain main module).*$`)},
	{"Cargo.toml", "Cargo package", []string{"cargo"}, regexp.MustCompile("(?m)^.*could not find `Cargo\\.toml` in .*$")},
	{"package.json", "Node package", []string{"npm", "pnpm", "yarn"}, regexp.MustCompile(`(?m)^.*(?:Could not read package\.json: Error: ENOENT|ENOENT: no such file or directory, open '\S*package\.json'|Couldn't find a package\.json file in|No package\.json (?:\(.*\) )?(?:was )?found (?:in|for)).*$`)},
	{"pubspec.yaml", "Dart package", []string{"dart", "flutter"}, regexp.MustCompile(`(?mi)^.*\bno .?pubspec\.yaml.? file (?:found|in)\b.*$`)},
}

// goOtherModule is what go prints for a folder that is in another module than the one it runs in.
var goOtherModule = regexp.MustCompile(`(?m)^.*main module \(\S+\) does not contain package .*$`)

var (
	notFound = regexp.MustCompile(`(?m)^.*: (?:command )?not found$|^env: .*: No such file or directory$`)
	noPytest = regexp.MustCompile(`(?mi)^\S*python\S*: No module named pytest$`)
	python   = regexp.MustCompile(`^python[0-9.]*$`)
	unquote  = strings.NewReplacer("'", "", "‘", "", "’", "") // env on Linux quotes the name
)

// endingFault says why the check can never pass, whatever the model writes: it cannot
// install a program, make a file executable, or write outside the copy. An empty kind means
// that this is not proved. Only the first command counts, after the leading cd: what comes
// before a later one could be what the model's change makes work.
func (c checkCommand) endingFault(o outcome, brief string) (kind, reason string) {
	if !c.simple {
		return "", ""
	}
	if kind, reason := c.folderFault(); kind != "" {
		return kind, reason
	}
	if len(c.first) == 0 {
		return "", ""
	}
	program := c.first[0]
	slash := strings.Contains(program, "/")
	switch {
	case o.code == 127 && !slash && strings.Contains(unquote.Replace(notFound.FindString(o.output)), ": "+program+": ") && !inPath(program):
		return faultMissingProgram, fmt.Sprintf("the program %s is not installed, or not in the PATH that puddle was started with", program)
	case len(c.first) > 2 && python.MatchString(path.Base(program)) && c.first[1] == "-m" && c.first[2] == "pytest" && noPytest.MatchString(o.output):
		return faultMissingProgram, fmt.Sprintf("pytest is not installed for %s", program)
	case o.code == 126 && slash:
		file := program
		if !filepath.IsAbs(file) {
			file = filepath.Join(c.dir, file)
		}
		if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 == 0 {
			return faultNotExecutable, fmt.Sprintf("the file %s may not be executed; start it with its interpreter, for example sh %s", program, program)
		}
	}
	return c.wrongFolder(o, brief)
}

// inPath says whether the program is in the PATH of the check. A PATH with a folder that
// depends on where the check runs counts as having every program.
func inPath(program string) bool {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !filepath.IsAbs(dir) {
			return true
		}
		if info, err := os.Stat(filepath.Join(dir, program)); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

// inside says whether the path name is the folder root or below it.
func inside(root, name string) bool {
	rel, err := filepath.Rel(root, name)
	return err == nil && filepath.IsLocal(rel)
}

// inSource says whether an absolute path is in the user's repository. A path that does not
// exist is judged by its nearest folder that does.
func (c checkCommand) inSource(name string) bool {
	for dir := name; ; dir = filepath.Dir(dir) {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			src, err := filepath.EvalSymlinks(c.w.src)
			return err == nil && inside(src, real) && !inside(c.w.dir, real)
		}
		if dir == filepath.Dir(dir) {
			return false
		}
	}
}

// folderFault is for a check that starts with a change to a folder outside the copy: the
// user's own repository, which the model's change never reaches, or a folder that is not there.
func (c checkCommand) folderFault() (kind, reason string) {
	if c.dirWord == "" || inside(c.w.dir, c.dir) && !c.inSource(c.dir) {
		return "", ""
	}
	if c.inSource(c.dir) {
		return faultOtherFolder, fmt.Sprintf("the check changes to %s, which is your own repository: the model's change is made in a copy, where the check starts; use a path relative to the top folder of the repository", c.dirWord)
	}
	if _, err := os.Stat(c.dir); errors.Is(err, fs.ErrNotExist) {
		return faultMissingFolder, fmt.Sprintf("the folder %s does not exist; the check starts in the top folder of a copy of the repository, and the folders next to the repository are not there", c.dirWord)
	}
	return "", ""
}

// rel is the folder the first command runs in, relative to the top of the copy and with
// slashes; false when it is outside.
func (c checkCommand) rel() (string, bool) {
	rel, err := filepath.Rel(c.w.dir, c.dir)
	return filepath.ToSlash(rel), err == nil && filepath.IsLocal(rel)
}

// reorganizes finds a brief that asks to move code between projects, or to set one up.
const reorganizes = `(?i)\b(?:merg|mov|combin|join|convert|turn|split|renam|restructur|reorgani[sz])\w*\b[^.\n]*\b(?:modules?|packages?|crates?|projects?|%s)\b|\b(?:set(?:ting)?[ -]?up|init\w*|bootstrap\w*|scaffold\w*)\b[^.\n]*\b(?:modules?|packages?|crates?|projects?|go|cargo|npm|pnpm|yarn|node|dart|flutter)\b|\bworkspaces?\b|\bmonorepo\b`

// wrongFolder is for a check that runs above the project it means. The proof has three
// parts: the tool says so, a file, folder, package or test that the check names is in a
// project further down, and the brief does not ask for a change to how the projects are laid out.
func (c checkCommand) wrongFolder(o outcome, brief string) (kind, reason string) {
	dir, ok := c.rel()
	if !ok {
		return "", ""
	}
	for _, m := range manifests {
		if !slices.Contains(m.tools, c.first[0]) {
			continue
		}
		above := false // the first command runs in a project
		for d := dir; ; d = path.Dir(d) {
			above = above || c.has(path.Join(d, m.file))
			if m.file == "go.mod" && c.has(path.Join(d, "go.work")) {
				return "", ""
			}
			if d == "." {
				break
			}
		}
		if !(m.missing.MatchString(o.output) && !above) && !(m.file == "go.mod" && above && goOtherModule.MatchString(o.output)) {
			return "", ""
		}
		target, project := c.target(m, dir)
		if target == "" || strings.Contains(brief, m.file) || strings.Contains(brief, "go.work") ||
			regexp.MustCompile(fmt.Sprintf(reorganizes, regexp.QuoteMeta(path.Base(project)))).MatchString(brief) {
			return "", ""
		}
		return faultWrongFolder, fmt.Sprintf("the check runs %s in %s, but %s belongs to the %s in %s; run it in that folder", c.first[0], folderName(dir), target, m.what, folderName(project))
	}
	return "", ""
}

func folderName(rel string) string {
	if rel == "." {
		return "the top folder of the repository"
	}
	return rel + "/"
}

// has says whether the repository had this file at the start.
func (c checkCommand) has(file string) bool {
	_, found := slices.BinarySearch(c.w.start, file)
	return found
}

// projectOf is the folder of the nearest manifest at or above rel, when that is below dir.
func (c checkCommand) projectOf(m manifest, dir, rel string) string {
	for d := rel; d != dir && d != "." && d != "/"; d = path.Dir(d) {
		if c.has(path.Join(d, m.file)) {
			return d
		}
	}
	return ""
}

var goTestName = regexp.MustCompile(`\b(?:Test|Example|Benchmark|Fuzz)\w*`)

// target finds something the first command names that is in a project below dir, the folder
// it runs in: what it is called in the check, and the project's folder.
func (c checkCommand) target(m manifest, dir string) (name, project string) {
	words := c.first[1:]
	if len(words) > 1 && c.first[0] == "go" && words[0] == "-C" {
		words = words[2:]
	}
	subcommand, flag := true, ""
	for _, word := range words {
		if strings.HasPrefix(word, "-") {
			f, value, joined := strings.Cut(strings.TrimLeft(word, "-"), "=")
			if flag = f; !joined {
				continue
			}
			word = value
		} else if flag == "" && subcommand {
			// test, or run test
			subcommand = word == "run"
			continue
		}
		of := flag
		flag = ""
		switch {
		case m.file == "go.mod" && of == "run":
			for _, test := range goTestName.FindAllString(word, 20) {
				if project = c.goTest(m, dir, test); project != "" {
					return test, project
				}
			}
			continue
		case m.file == "Cargo.toml" && (of == "p" || of == "package"):
			if project = c.cargoPackage(dir, word); project != "" {
				return "the package " + word, project
			}
			continue
		case m.file == "Cargo.toml" && of == "test":
			for _, file := range c.w.start {
				if d, ok := strings.CutSuffix(file, "/tests/"+word+".rs"); ok && below(dir, d) && c.has(path.Join(d, m.file)) {
					return "the test target " + word, d
				}
			}
			continue
		case of != "" && !(m.file == "go.mod" && strings.HasPrefix(word, "./")):
			continue // the value of another flag, or it may be one
		case m.file == "go.mod" && !strings.HasPrefix(word, "./"):
			continue // an import path
		case filepath.IsAbs(word):
			continue
		}
		rel := path.Join(dir, strings.TrimSuffix(strings.TrimSuffix(word, "..."), "/"))
		if !below(dir, rel) {
			continue
		}
		if _, err := os.Stat(filepath.Join(c.w.dir, filepath.FromSlash(rel))); err != nil {
			continue
		}
		if project = c.projectOf(m, dir, rel); project != "" {
			return word, project
		}
	}
	return "", ""
}

// below says whether rel is further down than dir; both are relative to the repository.
func below(dir, rel string) bool {
	return rel != dir && rel != "." && !strings.HasPrefix(rel, "../") && rel != ".." && (dir == "." || strings.HasPrefix(rel, dir+"/"))
}

// Reading files for a name stops after this many, and leaves out larger ones.
const (
	preflightFiles     = 2000
	preflightFileBytes = 1 << 20
)

// find is the first of the repository's files below dir that ends in suffix, is in a project
// of its own further down and has text that matches; it returns that project.
func (c checkCommand) find(m manifest, dir, suffix string, text *regexp.Regexp) string {
	read := 0
	for _, file := range c.w.start {
		if !strings.HasSuffix(file, suffix) || !below(dir, file) {
			continue
		}
		project := c.projectOf(m, dir, path.Dir(file))
		if project == "" {
			continue
		}
		name := filepath.Join(c.w.dir, filepath.FromSlash(file))
		if info, err := os.Lstat(name); err != nil || !info.Mode().IsRegular() || info.Size() > preflightFileBytes {
			continue
		}
		if read++; read > preflightFiles {
			break
		}
		if b, err := os.ReadFile(name); err == nil && text.Match(b) {
			return project
		}
	}
	return ""
}

func (c checkCommand) goTest(m manifest, dir, test string) string {
	return c.find(m, dir, "_test.go", regexp.MustCompile(`(?m)^func `+regexp.QuoteMeta(test)+`\(`))
}

func (c checkCommand) cargoPackage(dir, name string) string {
	return c.find(manifests[1], dir, "Cargo.toml", regexp.MustCompile(`(?m)^\s*name\s*=\s*"`+regexp.QuoteMeta(name)+`"`))
}

// Lines of a failed check that say that something it names is not there. They start the
// line, so that an error in the code, which begins with a file and a line, is not one of them.
var missingTarget = regexp.MustCompile(`(?m)^(?:` + strings.Join([]string{
	// Go
	`stat .+: directory not found$`,
	`pattern .+: (?:lstat|stat|open) .+: no such file or directory$`,
	`no required module provides package .*`,
	`(?:go: )?package \S+ is not in std.*`,
	`directory \S+ is contained in a module that is not one of the workspace modules.*`,
	`main module \(\S+\) does not contain package .*`,
	// Cargo
	"error: no (?:test|bin|example|bench) target named .*",
	"error: package ID specification .* did not match any packages.*",
	"error: manifest path .* does not exist.*",
	"error: no such command: .*",
	// pytest and python
	`ERROR: (?:file or directory )?not found: .*`,
	`\S*(?i:python)\S*: (?:can't open file|No module named) .*`,
	// npm, pnpm, yarn and node
	`(?:npm (?:ERR!|error) )?.{0,40}Missing script: .*`,
	`error Command ".*" not found\.?$`,
	`Could not find '.*`,
	// Dart and Flutter
	`Failed to load ".*": Does not exist.*`,
	"Could not find file .*",
	`Test (?:directory|file) ".*" not found.*`,
	// make and the shell
	`make: \*\*\* No rule to make target .*`,
	`\S*sh: (?:\d+: )?cannot open .*`,
	`\S*sh: (?:line \d+: )?\S+: No such file or directory$`,
}, "|") + `)`)

var (
	noModule = regexp.MustCompile(`(?m)^Error: Cannot find module '(.*)'$`)
	// noTests are lines of a test tool that found nothing to run.
	noTests = regexp.MustCompile(`(?m)^(?:(?:Error: )?No test(?:s| files) found.*|No tests (?:ran|match).*|No test files were passed.*|NO TESTS RAN$|=+ (?:no tests ran|\d+ deselected) in .*)`)
	// Tools that pass when they ran nothing.
	goNoTests   = regexp.MustCompile(`(?m)^.*\[(?:no tests to run|no test files)\]$`)
	goTests     = regexp.MustCompile(`(?m)^ok\s.*[^\]\n]$|^\s*--- `)
	cargoTests  = regexp.MustCompile(`(?m)^running (\d+) tests?$`)
	nodeNoTests = regexp.MustCompile(`(?m)^(?:#|ℹ) tests 0$`)
)

// ranNothing is the line that says that no test ran.
func ranNothing(o outcome) string {
	if line := noTests.FindString(o.output); line != "" {
		return line
	}
	if !o.ok {
		return ""
	}
	if line := goNoTests.FindString(o.output); line != "" && !goTests.MatchString(o.output) {
		return line
	}
	if runs := cargoTests.FindAllStringSubmatch(o.output, -1); len(runs) > 0 && !slices.ContainsFunc(runs, func(m []string) bool { return m[1] != "0" }) {
		return runs[0][0]
	}
	return nodeNoTests.FindString(o.output)
}

// warning says what is odd about the check's first run when that does not prove that the
// check cannot pass: the model's change may be what is missing.
func (c checkCommand) warning(o outcome) (kind, reason string) {
	if o.ok {
		if line := ranNothing(o); line != "" {
			return faultNoTests, "the check passes before any change and says that it ran no test (" + cutText(line, 120) + "), so a pass at the end proves nothing unless the change adds the test"
		}
		if kind, reason := c.sourceWarning(); kind != "" {
			return kind, reason
		}
		return faultAlreadyPasses, "the check already passes before any change, so a pass at the end does not prove that the task is done"
	}
	if c.simple && c.dirWord != "" {
		if rel, ok := c.rel(); ok {
			if _, err := os.Stat(c.dir); errors.Is(err, fs.ErrNotExist) {
				return faultMissingFolder, fmt.Sprintf("the check changes to the folder %s, which does not exist%s", rel, c.elsewhere(c.dirWord))
			}
		}
	}
	if c.simple && len(c.first) > 0 && o.code == 127 && strings.Contains(c.first[0], "/") && !filepath.IsAbs(c.first[0]) {
		if _, err := os.Stat(filepath.Join(c.dir, c.first[0])); errors.Is(err, fs.ErrNotExist) {
			return faultMissingTarget, fmt.Sprintf("the check starts %s, which does not exist; a new file the model writes is not executable, so start it with its interpreter, for example sh %s%s", c.first[0], c.first[0], c.elsewhere(c.first[0]))
		}
	}
	for _, m := range manifests {
		if line := m.missing.FindString(o.output); line != "" {
			return faultNoManifest, fmt.Sprintf("there is no %s where the check runs (%s)%s", m.file, cutText(line, 120), c.where(m.file))
		}
	}
	if line := missingTarget.FindString(o.output); line != "" {
		kind, reason = faultMissingTarget, "the check names something that does not exist: "+cutText(line, 140)
	} else if m := noModule.FindStringSubmatch(o.output); m != nil && c.word(m[1]) {
		kind, reason = faultMissingTarget, "the check names something that does not exist: "+cutText(m[0], 140)
	}
	if kind != "" {
		return kind, reason + c.elsewhere(c.words()...)
	}
	if line := ranNothing(o); line != "" {
		return faultNoTests, "the check ran no test: " + cutText(line, 140)
	}
	switch o.code {
	case 127:
		return faultMissingProgram, strings.TrimSuffix("a command of the check was not found: "+cutText(notFound.FindString(o.output), 140), ": ")
	case 126:
		return faultNotExecutable, "a command of the check could not be executed"
	}
	return c.sourceWarning()
}

// sourceWarning is for a check that names a path in the user's repository, where the
// model's change is not made. A program may well come from there, such as one in .venv/bin.
func (c checkCommand) sourceWarning() (kind, reason string) {
	for _, words := range c.commands {
		for i, word := range words {
			if (i > 0 || word == "cd") && filepath.IsAbs(word) && c.inSource(word) {
				return faultOtherFolder, fmt.Sprintf("the check names %s, which is in your own repository: the model's change is made in a copy, where the check starts", word)
			}
		}
	}
	return "", ""
}

// words are all words of a simple check.
func (c checkCommand) words() []string { return slices.Concat(c.commands...) }

// word says whether the check names this path, in full or its end.
func (c checkCommand) word(name string) bool {
	return slices.ContainsFunc(c.words(), func(word string) bool {
		word = strings.TrimPrefix(word, "./")
		return word != "" && (name == word || strings.HasSuffix(name, "/"+word))
	})
}

// where lists the folders that have this file.
func (c checkCommand) where(file string) string {
	var dirs []string
	for _, name := range c.w.start {
		if path.Base(name) == file && !strings.Contains("/"+name, "/node_modules/") {
			dirs = append(dirs, name)
		}
	}
	if len(dirs) == 0 {
		return "; the repository has none"
	}
	slices.SortStableFunc(dirs, func(a, b string) int { return strings.Count(a, "/") - strings.Count(b, "/") })
	return "; the repository has " + strings.Join(dirs[:min(len(dirs), 3)], ", ")
}

// elsewhere looks for paths of the check that are not where it looks for them but further
// down in the repository.
func (c checkCommand) elsewhere(words ...string) string {
	dir, ok := c.rel()
	if !c.simple || !ok {
		return ""
	}
	for _, word := range words {
		word, _, _ = strings.Cut(word, "::")
		word = path.Clean(strings.TrimSuffix(word, "..."))
		if word == "." || strings.HasPrefix(word, "/") || strings.HasPrefix(word, "..") || strings.HasPrefix(word, "-") || !strings.ContainsAny(word, "/.") && word != path.Clean(c.dirWord) {
			continue
		}
		if _, err := os.Stat(filepath.Join(c.w.dir, filepath.FromSlash(path.Join(dir, word)))); err == nil {
			continue
		}
		for _, file := range c.w.start {
			if i := strings.Index("/"+file+"/", "/"+word+"/"); i > 0 {
				return "; the repository has " + file[:i+len(word)]
			}
		}
	}
	return ""
}
