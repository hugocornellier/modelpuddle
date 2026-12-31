package work

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// treeState is every file, folder and link under dir with its mode and content, .git included,
// to prove that a job left it alone.
func treeState(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "%s %v", p, info.Mode())
		switch {
		case info.Mode().IsRegular():
			content, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			fmt.Fprintf(&b, " %v %x", info.ModTime().UnixNano(), sha256.Sum256(content))
		case info.Mode()&fs.ModeSymlink != 0:
			target, _ := os.Readlink(p)
			b.WriteString(" " + target)
		}
		b.WriteString("\n")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func globs(t *testing.T, texts ...string) patterns {
	t.Helper()
	ps, err := newPatterns("--test", texts)
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

func copyOf(t *testing.T, src string, hide, protect patterns) *workcopy {
	t.Helper()
	job := filepath.Join(t.TempDir(), "job")
	if err := os.MkdirAll(job, 0700); err != nil {
		t.Fatal(err)
	}
	w, err := newWorkcopy(context.Background(), src, job, hide, protect)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// model writes, or with an empty text deletes, a file in the copy as the model's tools do.
func (w *workcopy) model(t *testing.T, name, text string) {
	t.Helper()
	if text == "" {
		if err := os.Remove(filepath.Join(w.dir, name)); err != nil {
			t.Fatal(err)
		}
	} else {
		put(t, w.dir, name, text)
	}
	w.touched[name] = true
}

func TestEditCopyAndPatch(t *testing.T) {
	ctx := context.Background()
	src := newRepo(t, map[string]string{"a.go": "one\n", "del.go": "bye\n", "crlf.txt": "x\r\ny\r\n", ".gitignore": "node_modules/\n", ".gitattributes": "*.txt text\n"})
	put(t, src, "a.go", "one\nuncommitted\n") // changed, not committed
	put(t, src, "new.go", "untracked\n")
	put(t, src, "node_modules/dep/index.js", "dependency")
	put(t, src, "run.sh", "#!/bin/sh\n")
	if err := os.Chmod(filepath.Join(src, "run.sh"), 0755); err != nil {
		t.Fatal(err)
	}
	old := time.Unix(1700000000, 0)
	if err := os.Chtimes(filepath.Join(src, "node_modules/dep/index.js"), old, old); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	put(t, outside, "o.txt", "outside")
	for name, target := range map[string]string{"node_modules/in": filepath.Join(src, "a.go"), "node_modules/out": filepath.Join(outside, "o.txt"), "node_modules/rel": "dep/index.js"} {
		if err := os.Symlink(target, filepath.Join(src, name)); err != nil {
			t.Fatal(err)
		}
	}
	before := treeState(t, src)
	w := copyOf(t, src, nil, nil)
	t.Logf("copied by: %s", w.method())
	if read(t, w.dir, "a.go") != "one\nuncommitted\n" || read(t, w.dir, "new.go") != "untracked\n" || read(t, w.dir, "node_modules/dep/index.js") != "dependency" {
		t.Fatal("the copy lacks uncommitted, untracked or ignored files")
	}
	if info, err := os.Stat(filepath.Join(w.dir, "node_modules/dep/index.js")); err != nil || !info.ModTime().Equal(old) {
		t.Errorf("file time not kept: %v, %v", info.ModTime(), err)
	}
	if target, _ := os.Readlink(filepath.Join(w.dir, "node_modules/in")); target != filepath.Join(w.dir, "a.go") {
		t.Errorf("a link into the repository leads to %s", target)
	}
	if read(t, w.dir, "node_modules/out") != "outside" || read(t, w.dir, "node_modules/rel") != "dependency" {
		t.Error("links broke in the copy")
	}

	w.model(t, "a.go", "one\nuncommitted\nmodel\n")
	w.model(t, "del.go", "")
	w.model(t, "pkg/made.go", "made\n")
	w.model(t, "crlf.txt", "x\r\nz\r\n")
	w.model(t, "bin.dat", "\x00\x01\x02")
	file := filepath.Join(w.job, "change.patch")
	changes, err := w.patch(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	want := []Change{{"a.go", 1, 0}, {"bin.dat", 0, 0}, {"crlf.txt", 1, 1}, {"del.go", 0, 1}, {"pkg/made.go", 1, 0}}
	if !slices.Equal(changes, want) {
		t.Errorf("changes = %v, want %v", changes, want)
	}
	if treeState(t, src) != before {
		t.Fatal("the user's repository changed")
	}
	if err := w.applies(ctx, file); err != nil {
		t.Fatal(err)
	}
	gitIn(t, src, "apply", file)
	if read(t, src, "a.go") != "one\nuncommitted\nmodel\n" || read(t, src, "pkg/made.go") != "made\n" || read(t, src, "crlf.txt") != "x\r\nz\r\n" || read(t, src, "bin.dat") != "\x00\x01\x02" {
		t.Error("the applied patch gives other content")
	}
	if _, err := os.Stat(filepath.Join(src, "del.go")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("del.go is still there: %v", err)
	}
	if err := w.applies(ctx, file); err == nil {
		t.Error("a patch that no longer applies was accepted")
	}
	if err := w.remove(); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(w.job); len(left) != 1 || left[0].Name() != "change.patch" {
		t.Errorf("left after the copy is removed: %v", left)
	}
}

// The runner kinds and disks differ; this says in the CI log which way each one copies.
func TestEditCopyMethod(t *testing.T) {
	w := copyOf(t, newRepo(t, map[string]string{"a": "x"}), nil, nil)
	t.Logf("%s/%s: %s", runtime.GOOS, runtime.GOARCH, w.method())
	if w.cloned+w.copied == 0 {
		t.Error("no file was copied")
	}
	// The fallback gives the same file.
	from, to := filepath.Join(w.dir, "a"), filepath.Join(w.job, "plain")
	if err := copyFile(from, to); err != nil || read(t, w.job, "plain") != "x" {
		t.Errorf("plain copy: %v", err)
	}
}

func TestEditCheckChangesArePutBack(t *testing.T) {
	ctx := context.Background()
	w := copyOf(t, newRepo(t, map[string]string{"a.go": "a\n", "gen.go": "gen\n", "b.go": "b\n"}), nil, nil)
	w.model(t, "a.go", "model\n")
	if err := w.accept(ctx); err != nil {
		t.Fatal(err)
	}
	if got, err := w.restore(ctx); err != nil || len(got) != 0 {
		t.Fatalf("restore with nothing changed: %v, %v", got, err)
	}
	put(t, w.dir, "a.go", "formatted\n")
	put(t, w.dir, "gen.go", "generated\n")
	put(t, w.dir, "report.xml", "new")
	if err := os.Remove(filepath.Join(w.dir, "b.go")); err != nil {
		t.Fatal(err)
	}
	got, err := w.restore(ctx)
	if err != nil || !slices.Equal(got, []string{"a.go", "b.go", "gen.go"}) {
		t.Fatalf("restored %v, %v", got, err)
	}
	if read(t, w.dir, "a.go") != "model\n" || read(t, w.dir, "gen.go") != "gen\n" || read(t, w.dir, "b.go") != "b\n" {
		t.Error("the files were not put back")
	}
	changes, err := w.patch(ctx, filepath.Join(w.job, "p"))
	if err != nil || !slices.Equal(changes, []Change{{"a.go", 1, 1}}) {
		t.Errorf("the patch holds %v, %v", changes, err)
	}
}

func TestEditPatchOnProtectedPathIsRefused(t *testing.T) {
	ctx := context.Background()
	src := newRepo(t, map[string]string{"a.go": "a\n", "a_test.go": "test\n"})
	w := copyOf(t, src, nil, globs(t, "*_test.go"))
	w.model(t, "a_test.go", "cheat\n")
	file := filepath.Join(w.job, "p")
	if _, err := w.patch(ctx, file); !errors.Is(err, errProtected) || !strings.Contains(err.Error(), "a_test.go") {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("a refused patch was written")
	}
	for _, bad := range []string{"diff --git a/../x b/../x\nnew file mode 100644\n--- /dev/null\n+++ b/../x\n@@ -0,0 +1 @@\n+x\n", "diff --git a/.git/hooks/x b/.git/hooks/x\nnew file mode 100644\n--- /dev/null\n+++ b/.git/hooks/x\n@@ -0,0 +1 @@\n+x\n", "diff --git a/l b/l\nnew file mode 120000\n--- /dev/null\n+++ b/l\n@@ -0,0 +1 @@\n+/etc/passwd\n\\ No newline at end of file\n"} {
		if c, err := w.checkPatch(ctx, []byte(bad)); err == nil {
			t.Errorf("accepted %v", c)
		}
	}
}

func TestEditHiddenFilesAreAwayFromTheModel(t *testing.T) {
	ctx := context.Background()
	src := newRepo(t, map[string]string{"a.go": "a\n", "hidden/deep/h_test.go": "hidden secret\n", "hidden/x": "hidden secret\n"})
	w := copyOf(t, src, globs(t, "hidden"), nil)
	absent := func(when string) {
		t.Helper()
		if _, err := os.Lstat(filepath.Join(w.dir, "hidden")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: the hidden folder is in the copy: %v", when, err)
		}
		if out, err := w.list(ctx, ""); err != nil || strings.Contains(out, "hidden") {
			t.Errorf("%s: list = %q, %v", when, out, err)
		}
		if out, err := w.search(ctx, "secret", ""); err != nil || out != "no matches" {
			t.Errorf("%s: search = %q, %v", when, out, err)
		}
		if out, err := w.readLines(ctx, "hidden/x", 1, 9); err == nil {
			t.Errorf("%s: read = %q", when, out)
		}
	}
	absent("at the start")
	hide, err := w.showHidden(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if read(t, w.dir, "hidden/deep/h_test.go") != "hidden secret\n" {
		t.Error("the hidden file is not there while verify runs")
	}
	put(t, w.dir, "report.txt", "quotes the secret")
	put(t, w.dir, "hidden/deep/cache/c", "secret")
	if err := hide(ctx); err != nil {
		t.Fatal(err)
	}
	absent("after verify")
	if changes, err := w.patch(ctx, filepath.Join(w.job, "p")); err != nil || changes != nil {
		t.Errorf("patch = %v, %v", changes, err)
	}
}

// A linked worktree's .git file names the user's real git folder: the copy must not have it.
func TestEditCopyOfALinkedWorktreeHasItsOwnGit(t *testing.T) {
	main := newRepo(t, map[string]string{"a": "x\n"})
	linked := filepath.Join(filepath.Dir(main), "linked")
	gitIn(t, main, "worktree", "add", "-q", linked)
	before := treeState(t, main) + treeState(t, linked)
	w := copyOf(t, linked, nil, nil)
	gitIn(t, w.dir, "commit", "-q", "--allow-empty", "-m", "from the check")
	gitIn(t, w.dir, "checkout", "-q", "-b", "other")
	if treeState(t, main)+treeState(t, linked) != before {
		t.Error("git in the copy changed the user's repository")
	}
	if status := gitIn(t, w.dir, "status", "--porcelain"); status != "" {
		t.Errorf("status in the copy: %q", status)
	}
}

func TestEditCopyRefusesBadPlacesAndPatterns(t *testing.T) {
	ctx := context.Background()
	src := newRepo(t, map[string]string{"a": "x"})
	job := filepath.Join(src, "job")
	if err := os.Mkdir(job, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := newWorkcopy(ctx, src, job, nil, nil); err == nil || !strings.Contains(err.Error(), "inside this repository") {
		t.Errorf("job folder inside the repository: %v", err)
	}
	for _, tc := range []struct{ hide, protect patterns }{{globs(t, "nope"), nil}, {nil, globs(t, "nope")}} {
		if _, err := newWorkcopy(ctx, src, t.TempDir(), tc.hide, tc.protect); err == nil || !strings.Contains(err.Error(), "matches no file") {
			t.Errorf("a pattern that matches nothing: %v", err)
		}
	}
	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, err := newWorkcopy(stopped, src, t.TempDir(), nil, nil); err == nil {
		t.Error("a stopped copy gave no error")
	}
}

// Other programs may work in the repository while it is copied: an editor's temporary file or a
// lock of git can be gone before its turn comes.
func TestEditCopyWhileFilesComeAndGo(t *testing.T) {
	src := newRepo(t, map[string]string{"a.go": "one\n"})
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			dir := filepath.Join(src, fmt.Sprintf("tmp%d", i%5))
			_ = os.Mkdir(dir, 0755)
			for _, f := range []string{filepath.Join(dir, "f"), filepath.Join(src, ".git", "x.lock"), filepath.Join(src, ".a.go.swp")} {
				_ = os.WriteFile(f, []byte("x"), 0644)
				_ = os.Remove(f)
			}
			_ = os.Remove(dir)
		}
	}()
	defer func() { close(stop); <-done }()
	for range 20 {
		if w := copyOf(t, src, nil, nil); read(t, w.dir, "a.go") != "one\n" {
			t.Fatal("wrong copy")
		}
	}
}
