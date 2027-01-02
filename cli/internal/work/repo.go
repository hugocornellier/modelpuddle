package work

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"modelpuddle.com/puddle/internal/tools"
)

// Edit mode (puddle work --brief) works on a real repository, not on a small challenge
// workspace, so it has its own file listing, search and read. What the model sees is what git
// sees: tracked files and new files git does not ignore. The .git folder, ignored files,
// symbolic links and submodules are never listed, and a path that is not listed cannot be read,
// searched or changed, so nothing outside the folder is reachable, also not through a link.

// Limits of what one listing, search or read puts in the conversation, in bytes. They are the
// benchmark's (tool_output_byte_caps), where the models' levels were measured.
const (
	listBytes   = 12000
	searchBytes = 16000
	readBytes   = 20000
)

// searchLine is how much of one matching line search shows, and searchFile the largest file it
// looks into.
const (
	searchLine = 400
	searchFile = 5 << 20
)

// gitVars are the variables that point git at another repository or change its settings (git
// rev-parse --local-env-vars). They are set inside a git hook, for example, and must not reach
// the git calls or the check, which work on the copy.
var gitVars = []string{"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT", "GIT_OBJECT_DIRECTORY", "GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE", "GIT_GRAFT_FILE", "GIT_INDEX_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_PREFIX", "GIT_SHALLOW_FILE", "GIT_COMMON_DIR", "GIT_NAMESPACE", "GIT_EXTERNAL_DIFF", "GIT_DIFF_OPTS", "GIT_LITERAL_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS"}

// cleanEnv is this process's environment without gitVars, plus extra.
func cleanEnv(extra ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); !slices.Contains(gitVars, name) {
			env = append(env, kv)
		}
	}
	return append(env, extra...)
}

// git runs git in dir with input on standard input and returns its output. Hooks and the file
// system monitor stay off: they would run programs the repository names. So does automatic
// maintenance, which goes on in the background after git itself has ended.
func git(ctx context.Context, dir string, env []string, input io.Reader, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "-c", "maintenance.auto=false", "-c", "gc.auto=0"}, args...)...)
	cmd.Dir, cmd.Env, cmd.Stdin = dir, cleanEnv(append([]string{"LC_ALL=C", "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0"}, env...)...), input
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New("git is not installed")
		}
		return nil, fmt.Errorf("git: %s (%w)", strings.TrimSpace(stderr.String()), err)
	}
	return stdout.Bytes(), nil
}

// repoRoot checks that dir is the top folder of a git repository and returns it with every
// link in its path resolved.
func repoRoot(ctx context.Context, dir string) (string, error) {
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	out, err := git(ctx, dir, nil, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		if ctx.Err() == nil && strings.Contains(err.Error(), "not a git repository") {
			return "", errors.New("the current folder is not a git repository")
		}
		return "", err
	}
	top, err := filepath.EvalSymlinks(strings.TrimSuffix(string(out), "\n"))
	if err != nil {
		return "", err
	}
	here, err1 := os.Stat(dir)
	there, err2 := os.Stat(top)
	if err1 != nil || err2 != nil || !os.SameFile(here, there) {
		return "", fmt.Errorf("run this in the top folder of the repository: %s", top)
	}
	return dir, nil
}

// repo is the model's view of one repository folder.
type repo struct {
	dir string
	// env points git at another git folder for dir (the copy's private one); nil uses dir's own.
	env []string
	// hidden files are never listed, so they cannot be read or searched either.
	hidden patterns
}

// files lists the files the model may see, sorted, with slashes. One odd entry (a link, a
// submodule, a file deleted since) is left out and never fails the list.
func (r *repo) files(ctx context.Context) ([]string, error) {
	out, err := git(ctx, r.dir, r.env, nil, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	names := strings.Split(string(out), "\x00")
	sort.Strings(names)
	var files []string
	for _, name := range slices.Compact(names) {
		if name == "" || !filepath.IsLocal(name) || strings.ContainsFunc(name, func(c rune) bool { return c < ' ' || c == 0x7f }) || r.hidden.match(name) {
			continue
		}
		if r.regular(name) {
			files = append(files, name)
		}
	}
	return files, nil
}

// regular says whether name is a regular file reached without passing through a link.
func (r *repo) regular(name string) bool {
	parts := strings.Split(name, "/")
	for i := range parts {
		info, err := os.Lstat(filepath.Join(r.dir, filepath.FromSlash(strings.Join(parts[:i+1], "/"))))
		if err != nil || i < len(parts)-1 && !info.IsDir() || i == len(parts)-1 && !info.Mode().IsRegular() {
			return false
		}
	}
	return true
}

// rel turns a tool's path argument into a path relative to the repository, with slashes; "."
// is the repository itself. An absolute path inside the repository is taken too.
func (r *repo) rel(arg string) (string, error) {
	p := arg
	if filepath.IsAbs(p) {
		inside, err := filepath.Rel(r.dir, p)
		if err != nil || !filepath.IsLocal(inside) {
			return "", tools.Kinded(tools.KindBadPath, errors.New("path is outside the repository; use a path relative to its top folder"))
		}
		p = inside
	}
	if p == "" {
		p = "."
	}
	if strings.ContainsRune(p, 0) || !filepath.IsLocal(p) {
		return "", tools.Kinded(tools.KindBadPath, errors.New("path is outside the repository; use a path relative to its top folder"))
	}
	return path.Clean(filepath.ToSlash(p)), nil
}

// file checks that rel is one of files, so that it may be read or changed.
func (r *repo) file(files []string, rel string) error {
	if _, ok := slices.BinarySearch(files, rel); ok {
		return nil
	}
	if rel == "." || len(under(files, rel)) > 0 {
		return tools.Kinded(tools.KindBadPath, errors.New("path is a directory; use list_files to see its files"))
	}
	return tools.Kinded(tools.KindNotFound, errors.New("file not found"))
}

// read returns a listed file's content. os.Root refuses a path that leaves the repository,
// should a link have appeared since the listing.
func (r *repo) read(rel string, limit int64) ([]byte, error) {
	root, err := os.OpenRoot(r.dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(filepath.FromSlash(rel))
	if err != nil {
		return nil, tools.Kinded(tools.KindNotFound, errors.New("file not found"))
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

// under is the part of files inside the directory dir ("." for all of them).
func under(files []string, dir string) []string {
	if dir == "." {
		return files
	}
	var in []string
	for _, f := range files {
		if strings.HasPrefix(f, dir+"/") {
			in = append(in, f)
		}
	}
	return in
}

// listText lists files one per line in at most limit bytes. A longer list is shortened by
// showing its deeper directories as one line with their number of files, as deep as fits; cut
// says so.
func listText(files []string, limit int) (text string, cut bool) {
	if text = strings.Join(files, "\n"); len(text) <= limit {
		return text, false
	}
	deepest := 0
	for _, f := range files {
		deepest = max(deepest, strings.Count(f, "/"))
	}
	for depth := deepest - 1; depth >= 0; depth-- {
		if text = strings.Join(collapse(files, depth), "\n"); len(text) <= limit {
			return text, true
		}
	}
	// Even the top level is too long: show the start of it.
	lines := collapse(files, 0)
	size, n := 0, 0
	for n < len(lines) && size+len(lines[n])+1 <= limit-40 {
		size += len(lines[n]) + 1
		n++
	}
	return strings.Join(append(lines[:n:n], fmt.Sprintf("(%d more entries)", len(lines)-n)), "\n"), true
}

// collapse replaces the files more than depth directories below their first one with a line
// for the directory at that depth.
func collapse(files []string, depth int) []string {
	var lines []string
	last, n := "", 0
	flush := func() {
		if n > 0 {
			lines = append(lines, fmt.Sprintf("%s/ (%s)", last, plural(n, "file")))
		}
		last, n = "", 0
	}
	for _, f := range files {
		parts := strings.Split(f, "/")
		if len(parts)-1 <= depth {
			flush()
			lines = append(lines, f)
			continue
		}
		dir := strings.Join(parts[:depth+1], "/")
		if dir != last {
			flush()
			last = dir
		}
		n++
	}
	flush()
	return lines
}

// promptFiles is the file list for the system prompt.
func promptFiles(files []string, limit int) string {
	if len(files) == 0 {
		return "(no files yet)"
	}
	text, cut := listText(files, limit)
	if cut {
		text += fmt.Sprintf("\n\nThis list was shortened: the repository has %d files. A line that ends in \"(N files)\" is a directory. Call list_files with its path to see what is in it, or use search.", len(files))
	}
	return text
}

// list is the list_files tool.
func (r *repo) list(ctx context.Context, dir string) (string, error) {
	rel, err := r.rel(dir)
	if err != nil {
		return "", err
	}
	files, err := r.files(ctx)
	if err != nil {
		return "", err
	}
	in := under(files, rel)
	if len(in) == 0 {
		if _, ok := slices.BinarySearch(files, rel); ok {
			return rel, nil
		}
		if rel == "." {
			return "(no files yet)", nil
		}
		return "", tools.Kinded(tools.KindNotFound, fmt.Errorf("cannot list path %q: not found", dir))
	}
	if rel != "." {
		// Measure depth from the directory asked for, so that asking for it always shows more.
		short := make([]string, len(in))
		for i, f := range in {
			short[i] = strings.TrimPrefix(f, rel+"/")
		}
		text, cut := listText(short, listBytes)
		text = "In " + rel + "/:\n" + text
		if cut {
			text += fmt.Sprintf("\n\nShortened: %d files. Call list_files with a deeper directory to see more.", len(in))
		}
		return text, nil
	}
	return promptFiles(in, listBytes), nil
}

// search is the search tool: the lines that hold text, exactly, in the listed files under dir.
func (r *repo) search(ctx context.Context, text, dir string) (string, error) {
	if text == "" {
		return "", tools.Kinded(tools.KindBadArg, errors.New("text must be nonempty"))
	}
	rel, err := r.rel(dir)
	if err != nil {
		return "", err
	}
	files, err := r.files(ctx)
	if err != nil {
		return "", err
	}
	in := under(files, rel)
	if _, ok := slices.BinarySearch(files, rel); ok {
		in = []string{rel}
	}
	if len(in) == 0 && rel != "." {
		return "", tools.Kinded(tools.KindNotFound, fmt.Errorf("cannot search path %q: not found", dir))
	}
	var out strings.Builder
	hits, shown := 0, 0
	for _, f := range in {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		b, err := r.read(f, searchFile+1)
		if err != nil || len(b) > searchFile || bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 || !bytes.Contains(b, []byte(text)) {
			continue
		}
		for i, line := range strings.Split(string(b), "\n") {
			at := strings.Index(line, text)
			if at < 0 {
				continue
			}
			hits++
			if len(line) > searchLine {
				from := max(0, min(at-searchLine/4, len(line)-searchLine))
				line = "..." + strings.ToValidUTF8(line[from:from+searchLine], "") + "..."
			}
			if s := fmt.Sprintf("%s:%d: %s\n", f, i+1, strings.TrimSuffix(line, "\r")); shown == hits-1 && out.Len()+len(s) <= searchBytes {
				out.WriteString(s)
				shown++
			}
		}
	}
	switch {
	case hits == 0:
		return "no matches", nil
	case shown < hits:
		return fmt.Sprintf("%s(%d of %d matches shown; give a path or a longer text)", out.String(), shown, hits), nil
	}
	return strings.TrimSuffix(out.String(), "\n"), nil
}

// readLines is the read_file tool: numbered lines start to end of a listed file.
func (r *repo) readLines(ctx context.Context, file string, start, end int) (string, error) {
	rel, err := r.rel(file)
	if err != nil {
		return "", err
	}
	files, err := r.files(ctx)
	if err != nil {
		return "", err
	}
	if err := r.file(files, rel); err != nil {
		return "", err
	}
	if start < 1 || end < start {
		return "", tools.Kinded(tools.KindBadArg, errors.New("invalid line range"))
	}
	b, err := r.read(rel, maxEditBytes+1)
	if err != nil {
		return "", err
	}
	if len(b) > maxEditBytes {
		return "", tools.Kinded(tools.KindOther, errors.New("file is larger than 10 MB; use search"))
	}
	if bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 {
		return "", tools.Kinded(tools.KindOther, errors.New("this is a binary file"))
	}
	if len(b) == 0 {
		return "(empty file)", nil
	}
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if start > len(lines) {
		return "", tools.Kinded(tools.KindBadArg, fmt.Errorf("start_line %d is past the end: the file has %s", start, plural(len(lines), "line")))
	}
	var out strings.Builder
	for i := start; i <= end && i <= len(lines); i++ {
		s := fmt.Sprintf("%d: %s\n", i, lines[i-1])
		if out.Len()+len(s) > readBytes {
			if i == start {
				return strings.ToValidUTF8(s[:readBytes], "") + fmt.Sprintf("\n(line %d is longer than shown)", i), nil
			}
			return fmt.Sprintf("%s(cut here: the file has %s; read on with start_line %d)", out.String(), plural(len(lines), "line"), i), nil
		}
		out.WriteString(s)
	}
	return strings.TrimSuffix(out.String(), "\n"), nil
}

// pattern is one path or glob the caller gave (--protect, --hide).
type pattern struct {
	text string
	re   *regexp.Regexp
}

type patterns []pattern

// newPatterns reads paths and globs relative to the repository. A plain path matches that file,
// or everything in that folder. In a glob, * and ? stop at a slash and ** does not; a glob
// without a slash (*_test.go) matches in every folder. Upper and lower case count as the same,
// because on macOS they name the same file.
func newPatterns(flag string, texts []string) (patterns, error) {
	var ps patterns
	for _, text := range texts {
		clean := path.Clean(filepath.ToSlash(text))
		if text == "" || clean == "." || !filepath.IsLocal(filepath.FromSlash(clean)) {
			return nil, fmt.Errorf("%s %q must be a path or glob inside the repository", flag, text)
		}
		expr := globExpr(clean)
		if strings.ContainsAny(clean, "*?[") && !strings.Contains(clean, "/") {
			expr = "(?:.*/)?" + expr
		}
		re, err := regexp.Compile("(?is)^" + expr + "(?:/.*)?$")
		if err != nil {
			return nil, fmt.Errorf("%s %q is not a valid glob", flag, text)
		}
		ps = append(ps, pattern{text: text, re: re})
	}
	return ps, nil
}

// globExpr is a glob as a regular expression.
func globExpr(glob string) string {
	var b strings.Builder
	for i := 0; i < len(glob); i++ {
		switch c := glob[i]; c {
		case '*':
			if strings.HasPrefix(glob[i:], "**/") {
				b.WriteString("(?:.*/)?")
				i += 2
			} else if strings.HasPrefix(glob[i:], "**") {
				b.WriteString(".*")
				i++
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		case '[':
			end := strings.IndexByte(glob[i+1:], ']')
			if end < 1 {
				b.WriteString(`\[`)
				continue
			}
			set := glob[i+1 : i+1+end]
			if set[0] == '!' {
				set = "^" + set[1:]
			}
			b.WriteString("[" + strings.ReplaceAll(set, `\`, `\\`) + "]")
			i += end + 1
		default:
			if c < 0x80 {
				b.WriteString(regexp.QuoteMeta(string(rune(c))))
			} else {
				b.WriteByte(c)
			}
		}
	}
	return b.String()
}

func (ps patterns) match(name string) bool {
	return slices.ContainsFunc(ps, func(p pattern) bool { return p.re.MatchString(name) })
}

// matching is the files that match, and an error naming a pattern that matches none: a typing
// mistake must not leave a test file unprotected.
func (ps patterns) matching(flag string, files []string) ([]string, error) {
	var out []string
	for _, p := range ps {
		if !slices.ContainsFunc(files, p.re.MatchString) {
			return nil, fmt.Errorf("%s %q matches no file in the repository", flag, p.text)
		}
	}
	for _, f := range files {
		if ps.match(f) {
			out = append(out, f)
		}
	}
	return out, nil
}
