package work

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// gitIn runs git in dir for a test, with a fixed identity and none of the machine's settings.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git(context.Background(), dir, []string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}, nil,
		append([]string{"-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}

func put(t *testing.T, dir, name, text string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
}

// newRepo makes a git repository with files committed and returns its resolved path.
func newRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "init", "-q")
	for name, text := range files {
		put(t, dir, name, text)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "start")
	return dir
}

func TestEditRepoFilesSkipsGitIgnoredAndLinks(t *testing.T) {
	outside := t.TempDir()
	put(t, outside, "secret.txt", "outside secret")
	dir := newRepo(t, map[string]string{"main.go": "package main\n", "sub/a.go": "package sub\n", "gone.go": "x", ".gitignore": "build/\n.env\n"})
	put(t, dir, "new file.go", "untracked")
	put(t, dir, "build/out.txt", "ignored secret")
	put(t, dir, ".env", "KEY=ignored secret")
	for link, target := range map[string]string{"link.txt": filepath.Join(outside, "secret.txt"), "linkdir": outside, "broken": "nowhere", "inside": "main.go"} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(dir, "gone.go")); err != nil {
		t.Fatal(err)
	}
	r := &repo{dir: dir}
	ctx := context.Background()
	files, err := r.files(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{".gitignore", "main.go", "new file.go", "sub/a.go"}; !slices.Equal(files, want) {
		t.Fatalf("files = %q, want %q", files, want)
	}
	for _, p := range []string{"link.txt", "linkdir/secret.txt", "../secret.txt", filepath.Join(outside, "secret.txt"), ".git/config", "build/out.txt", ".env", "inside", "sub/../../x"} {
		if out, err := r.readLines(ctx, p, 1, 10); err == nil {
			t.Errorf("read %s = %q, want an error", p, out)
		}
	}
	for _, p := range []string{"", "linkdir", "build", ".git"} {
		if out, err := r.search(ctx, "secret", p); err == nil && out != "no matches" {
			t.Errorf("search %q found %q", p, out)
		}
	}
	if out, err := r.readLines(ctx, filepath.Join(dir, "sub", "a.go"), 1, 10); err != nil || out != "1: package sub" {
		t.Errorf("absolute path inside: %q, %v", out, err)
	}
	if out, err := r.search(ctx, "package", "sub"); err != nil || out != "sub/a.go:1: package sub" {
		t.Errorf("search in sub: %q, %v", out, err)
	}
	if _, err := r.readLines(ctx, "sub", 1, 10); err == nil || !strings.Contains(err.Error(), "directory") {
		t.Errorf("reading a directory: %v", err)
	}
}

func TestEditListIsCappedAndSaysSo(t *testing.T) {
	var files []string
	for d := range 20 {
		for f := range 100 {
			files = append(files, fmt.Sprintf("pkg/dir%02d/deep/file%03d.go", d, f))
		}
	}
	files = append(files, "readme.md")
	text := promptFiles(files, 2000)
	if len(text) > 2400 || !strings.Contains(text, "pkg/dir07/ (100 files)") && !strings.Contains(text, "pkg/dir07/deep/ (100 files)") {
		t.Fatalf("shortened list is wrong (%d bytes):\n%s", len(text), text)
	}
	for _, want := range []string{"readme.md", "This list was shortened", "2001 files", "list_files"} {
		if !strings.Contains(text, want) {
			t.Errorf("the shortened list lacks %q", want)
		}
	}
	if text := promptFiles(files[:3], 2000); text != strings.Join(files[:3], "\n") {
		t.Errorf("a short list changed: %q", text)
	}
	var flat []string
	for f := range 1000 {
		flat = append(flat, fmt.Sprintf("file%04d.txt", f))
	}
	if text, cut := listText(flat, 500); !cut || len(text) > 500 || !strings.Contains(text, "more entries)") {
		t.Errorf("flat list: cut %v, %d bytes", cut, len(text))
	}
}

func TestEditListFilesShowsMoreInADirectory(t *testing.T) {
	files := map[string]string{}
	for d := range 4 {
		for f := range 150 {
			files[fmt.Sprintf("d%d/%s%03d.txt", d, strings.Repeat("long", 8), f)] = "x"
		}
	}
	r := &repo{dir: newRepo(t, files)}
	top, err := r.list(context.Background(), "")
	if err != nil || !strings.Contains(top, "d2/ (150 files)") || len(top) > listBytes+500 {
		t.Fatalf("top list: %v\n%.300s", err, top)
	}
	sub, err := r.list(context.Background(), "d2")
	if err != nil || strings.Count(sub, "\n") != 150 {
		t.Fatalf("d2 list: %v, %d lines", err, strings.Count(sub, "\n"))
	}
	if _, err := r.list(context.Background(), "nope"); err == nil {
		t.Error("listing a missing directory gave no error")
	}
}

func TestEditReadAndSearchAreCapped(t *testing.T) {
	r := &repo{dir: newRepo(t, map[string]string{
		"big.txt": strings.Repeat("a line of text here\n", 5000),
		"min.js":  strings.Repeat("x", 50000) + "needle" + strings.Repeat("y", 50000),
		"bin":     "\x00\x01needle",
	})}
	ctx := context.Background()
	out, err := r.readLines(ctx, "big.txt", 1, 5000)
	if err != nil || len(out) > readBytes+200 || !strings.Contains(out, "read on with start_line") {
		t.Errorf("big read: %v, %d bytes", err, len(out))
	}
	out, err = r.readLines(ctx, "big.txt", 4999, 9999)
	if err != nil || out != "4999: a line of text here\n5000: a line of text here" {
		t.Errorf("tail read: %q, %v", out, err)
	}
	out, err = r.search(ctx, "needle", "")
	if err != nil || strings.Count(out, "\n") != 0 || !strings.HasPrefix(out, "min.js:1: ...") || !strings.Contains(out, "needle") || len(out) > 600 {
		t.Errorf("long line search: %v, %.200q", err, out)
	}
	out, err = r.search(ctx, "a line", "")
	if err != nil || len(out) > searchBytes+200 || !strings.Contains(out, "of 5000 matches shown") {
		t.Errorf("many matches: %v, %d bytes", err, len(out))
	}
}

func TestEditRepoRoot(t *testing.T) {
	dir := newRepo(t, map[string]string{"sub/a": "x"})
	ctx := context.Background()
	if got, err := repoRoot(ctx, dir); err != nil || got != dir {
		t.Errorf("repoRoot = %q, %v", got, err)
	}
	if _, err := repoRoot(ctx, filepath.Join(dir, "sub")); err == nil || !strings.Contains(err.Error(), "top folder") {
		t.Errorf("subfolder: %v", err)
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", "/")
	if _, err := repoRoot(ctx, t.TempDir()); err == nil || !strings.Contains(err.Error(), "not a git repository") {
		t.Errorf("no repository: %v", err)
	}
	// Variables of a surrounding git hook must not redirect puddle's git.
	t.Setenv("GIT_DIR", "/nonexistent")
	if got, err := repoRoot(ctx, dir); err != nil || got != dir {
		t.Errorf("with GIT_DIR set: %q, %v", got, err)
	}
}

func TestEditPatterns(t *testing.T) {
	for _, tc := range []struct {
		pattern, name string
		want          bool
	}{
		{"a/b_test.go", "a/b_test.go", true},
		{"a/b_test.go", "x/a/b_test.go", false},
		{"./tests/", "tests/deep/x.py", true},
		{"tests", "tests2/x.py", false},
		{"*_test.go", "a/b/c_test.go", true},
		{"*_test.go", "c_test.go.txt", false},
		{"src/*.go", "src/a/b.go", false},
		{"src/**/*.go", "src/a/b.go", true},
		{"src/**/*.go", "src/b.go", true},
		{"src/**", "src/a/b", true},
		{"file?.[jt]s", "x/file1.ts", true},
		{"file[!0-9].ts", "file1.ts", false},
		{"Tests", "tests/a", true},
		{"a.b", "axb", false},
		{"héllo.txt", "héllo.txt", true},
	} {
		ps, err := newPatterns("--protect", []string{tc.pattern})
		if err != nil {
			t.Errorf("%q: %v", tc.pattern, err)
		} else if got := ps.match(tc.name); got != tc.want {
			t.Errorf("%q on %q = %v, want %v", tc.pattern, tc.name, got, tc.want)
		}
	}
	for _, bad := range []string{"", ".", "../x", "/etc/passwd"} {
		if _, err := newPatterns("--protect", []string{bad}); err == nil {
			t.Errorf("pattern %q was accepted", bad)
		}
	}
	ps, _ := newPatterns("--protect", []string{"a.go", "typo.go"})
	if _, err := ps.matching("--protect", []string{"a.go"}); err == nil || !strings.Contains(err.Error(), "typo.go") {
		t.Errorf("a pattern that matches nothing: %v", err)
	}
}
