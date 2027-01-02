package work

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

// An edit job never touches the user's repository. It works in a full copy outside it, with
// uncommitted changes, dependencies and build output, so the check runs there as it would in
// the original. Files are cloned (copy on write) where the disk can, which takes no space, and
// copied otherwise.
//
// Next to the copy, a private git folder (base.git) records the files as the job found them.
// Its index is the state the model is responsible for: the files at the start plus the model's
// own edits. What the check or verify command changes on its own is put back from it after
// each run and never gets into the patch, which is the difference between the start and the
// index.
type workcopy struct {
	repo               // the model's view of the copy
	src       string   // the user's repository, only read
	job       string   // the job's folder
	hiddenAt  string   // where the hidden files wait
	hideNames []string // the hidden files, relative to the repository
	tree      string   // the git tree of the files at the start
	start     []string // the files at the start
	protected patterns
	touched   map[string]bool // files the model changed since the index was last updated
	cloned    int
	copied    int
}

// newWorkcopy copies the repository src into the folder job, which must exist and be outside
// it. The caller removes the copy with remove.
func newWorkcopy(ctx context.Context, src, job string, hide, protect patterns) (*workcopy, error) {
	job, err := filepath.EvalSymlinks(job)
	if err != nil {
		return nil, err
	}
	if rel, err := filepath.Rel(src, job); err == nil && filepath.IsLocal(rel) {
		return nil, fmt.Errorf("puddle's own folder (%s) is inside this repository; set PUDDLE_HOME to a folder outside it", job)
	}
	base := filepath.Join(job, "base.git")
	w := &workcopy{src: src, job: job, hiddenAt: filepath.Join(job, "hidden"), protected: protect, touched: map[string]bool{}}
	w.dir = filepath.Join(job, "copy", filepath.Base(src))
	w.env = []string{"GIT_DIR=" + base, "GIT_WORK_TREE=" + w.dir}
	w.hidden = hide
	if err := os.MkdirAll(filepath.Dir(w.dir), 0700); err != nil {
		return nil, err
	}
	files, err := (&repo{dir: src, hidden: hide}).files(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := protect.matching("--protect", files); err != nil {
		return nil, err
	}
	c := &treeCopy{w: w, ctx: ctx, clone: true}
	if err := c.dir("", w.dir); err != nil {
		return nil, err
	}
	if _, err := hide.matching("--hide", w.hideNames); err != nil {
		return nil, err
	}
	w.start = files
	if err := w.ownGit(ctx); err != nil {
		return nil, err
	}
	return w, w.baseline(ctx)
}

// method says how the files were copied, for the log.
func (w *workcopy) method() string {
	switch {
	case w.copied == 0:
		return "copy-on-write clone"
	case w.cloned == 0:
		return "plain copy"
	}
	return fmt.Sprintf("copy-on-write clone, %s copied plainly", plural(w.copied, "file"))
}

// treeCopy copies a folder tree.
type treeCopy struct {
	w     *workcopy
	ctx   context.Context
	clone bool // the disk may be able to clone
}

// dir copies the folder rel of the repository to dst. Hidden files go to the job's own folder
// instead.
func (c *treeCopy) dir(rel, dst string) error {
	src := filepath.Join(c.w.src, rel)
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	// The owner can always write in the copy, so that it can be filled and removed.
	if err := os.MkdirAll(dst, info.Mode().Perm()|0700); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if c.ctx.Err() != nil {
			return c.ctx.Err()
		}
		name := filepath.Join(rel, e.Name())
		from, to := filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())
		if slash := filepath.ToSlash(name); c.w.hidden.match(slash) && !inGit(slash) {
			to = filepath.Join(c.w.hiddenAt, name)
			if !e.IsDir() {
				c.w.hideNames = append(c.w.hideNames, slash)
			}
			if err := os.MkdirAll(filepath.Dir(to), 0700); err != nil {
				return err
			}
		}
		switch t := e.Type(); {
		case t.IsDir():
			err = c.dir(name, to)
		case t&fs.ModeSymlink != 0:
			err = c.link(from, to)
		case t.IsRegular():
			if e.Name() == ".git" && outsideGitFile(c.w.src, from) {
				continue
			}
			err = c.file(from, to)
		default:
			// A socket, pipe or device: nothing to copy.
			continue
		}
		// Another program, such as an editor or git, may have removed it meanwhile.
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return os.Chtimes(dst, info.ModTime(), info.ModTime())
}

// link makes the copy's version of a symbolic link: one into the repository leads into the
// copy, one out of it still leads where it did.
func (c *treeCopy) link(from, to string) error {
	target, err := os.Readlink(from)
	if err != nil {
		return err
	}
	if filepath.IsAbs(target) {
		if rel, err := filepath.Rel(c.w.src, target); err == nil && filepath.IsLocal(rel) {
			target = filepath.Join(c.w.dir, rel)
		}
	} else if full := filepath.Join(filepath.Dir(from), target); full != c.w.src && !strings.HasPrefix(full, c.w.src+string(filepath.Separator)) {
		target = full
	}
	return os.Symlink(target, to)
}

// file clones or copies one regular file.
func (c *treeCopy) file(from, to string) error {
	if c.clone {
		err := cloneFile(from, to)
		if err == nil {
			c.w.cloned++
			return nil
		}
		os.Remove(to)
		for _, no := range []error{unix.ENOTSUP, unix.EOPNOTSUPP, unix.EXDEV, unix.ENOTTY, unix.EINVAL, unix.ENOSYS} {
			if errors.Is(err, no) {
				c.clone = false
			}
		}
		if !c.clone {
			if err := c.room(); err != nil {
				return err
			}
		}
	}
	c.w.copied++
	return copyFile(from, to)
}

// room refuses a plain copy that would nearly fill the disk.
func (c *treeCopy) room() error {
	var need int64
	err := filepath.WalkDir(c.w.src, func(_ string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if c.ctx.Err() != nil {
			return c.ctx.Err()
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				need += info.Size()
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	var st unix.Statfs_t
	if err := unix.Statfs(c.w.job, &st); err != nil {
		return nil
	}
	if free := int64(st.Bavail) * int64(st.Bsize); need+1<<30 > free {
		return fmt.Errorf("not enough disk space for a copy of the repository: it needs %d MB and %d MB are free (this disk cannot clone files)", need>>20, free>>20)
	}
	return nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return finishFile(out, info)
}

// finishFile closes a new file and gives it the mode and time of the one it copies: build
// tools compare times to decide what is out of date.
func finishFile(out *os.File, info fs.FileInfo) error {
	err := out.Chmod(info.Mode().Perm())
	if e := out.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Chtimes(out.Name(), info.ModTime(), info.ModTime())
}

// outsideGitFile says whether a .git file (a linked worktree or a submodule) leads to a git
// folder outside the repository. Copied, it would let a git command in the copy change the
// user's real branches and index.
func outsideGitFile(src, file string) bool {
	b, err := os.ReadFile(file)
	target, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
	if err != nil || !ok || filepath.IsAbs(target) {
		return true
	}
	rel, err := filepath.Rel(src, filepath.Join(filepath.Dir(file), target))
	return err != nil || !filepath.IsLocal(rel)
}

// ownGit makes sure that git commands in the copy (from the check, for example) stay in it: a
// repository whose .git was not copied gets a new one with a single commit.
func (w *workcopy) ownGit(ctx context.Context) error {
	if _, err := os.Lstat(filepath.Join(w.dir, ".git")); err == nil {
		// A core.worktree setting would name the original folder.
		if _, err := git(ctx, w.dir, []string{"GIT_WORK_TREE=" + w.dir, "GIT_DIR=" + filepath.Join(w.dir, ".git")}, nil, "config", "--local", "--get", "core.worktree"); err == nil {
			_, err = git(ctx, w.dir, []string{"GIT_WORK_TREE=" + w.dir, "GIT_DIR=" + filepath.Join(w.dir, ".git")}, nil, "config", "--local", "--unset-all", "core.worktree")
			return err
		}
		return ctx.Err()
	}
	for _, args := range [][]string{
		{"init", "-q", "--template="},
		{"add", "-A"},
		{"-c", "user.name=puddle", "-c", "user.email=puddle@localhost", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "Copy"},
	} {
		if _, err := git(ctx, w.dir, nil, nil, args...); err != nil {
			return err
		}
	}
	return nil
}

// baseline records the copy's files in the private git folder.
func (w *workcopy) baseline(ctx context.Context) error {
	format, err := git(ctx, w.src, nil, nil, "rev-parse", "--show-object-format")
	if err != nil {
		return err
	}
	if _, err := git(ctx, w.dir, w.env, nil, "init", "-q", "--template=", "--object-format="+strings.TrimSpace(string(format))); err != nil {
		return err
	}
	base := filepath.Join(w.job, "base.git")
	if err := os.MkdirAll(filepath.Join(base, "info"), 0700); err != nil {
		return err
	}
	// Bytes go in and out as they are: no line ending, filter or encoding settings.
	if err := os.WriteFile(filepath.Join(base, "info", "attributes"), []byte("* -text !filter !ident !working-tree-encoding !diff\n"), 0600); err != nil {
		return err
	}
	// The user's private ignore list applies in the copy too.
	if p, err := git(ctx, w.src, nil, nil, "rev-parse", "--git-path", "info/exclude"); err == nil {
		file := strings.TrimSpace(string(p))
		if !filepath.IsAbs(file) {
			file = filepath.Join(w.src, file)
		}
		if b, err := os.ReadFile(file); err == nil {
			if err := os.WriteFile(filepath.Join(base, "info", "exclude"), b, 0600); err != nil {
				return err
			}
		}
	}
	if err := w.index(ctx, w.start); err != nil {
		return err
	}
	tree, err := git(ctx, w.dir, w.env, nil, "write-tree")
	w.tree = strings.TrimSpace(string(tree))
	return err
}

// index records files as they are now, or their removal, in the private index.
func (w *workcopy) index(ctx context.Context, files []string) error {
	if len(files) == 0 {
		return nil
	}
	_, err := git(ctx, w.dir, append([]string{"GIT_LITERAL_PATHSPECS=1"}, w.env...), strings.NewReader(strings.Join(files, "\x00")+"\x00"),
		"-c", "core.looseCompression=0", "-c", "core.autocrlf=false", "update-index", "--add", "--remove", "--replace", "-z", "--stdin")
	return err
}

// accept records the model's edits since the last call, so that restore keeps them.
func (w *workcopy) accept(ctx context.Context) error {
	var files []string
	for f := range w.touched {
		files = append(files, f)
	}
	slices.Sort(files)
	if err := w.index(ctx, files); err != nil {
		return err
	}
	clear(w.touched)
	return nil
}

// restore puts back every file that a command changed since accept and names them.
func (w *workcopy) restore(ctx context.Context) ([]string, error) {
	// --refresh fails when files differ, which is what the next command reports.
	_, _ = git(ctx, w.dir, w.env, nil, "update-index", "-q", "--refresh")
	out, err := git(ctx, w.dir, w.env, nil, "diff-files", "--name-only", "-z")
	if err != nil || len(out) == 0 {
		return nil, err
	}
	if _, err := git(ctx, w.dir, w.env, bytes.NewReader(out), "-c", "core.autocrlf=false", "checkout-index", "-f", "-z", "--stdin"); err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00"), nil
}

// showHidden puts the hidden files in the copy and returns the function that takes them out
// again, with every other new file that git does not ignore: a report the command wrote could
// quote them.
func (w *workcopy) showHidden(ctx context.Context) (func(context.Context) error, error) {
	before, err := w.files(ctx)
	if err != nil {
		return nil, err
	}
	var dirs []string
	hide := func(ctx context.Context) error {
		for _, name := range w.hideNames {
			if err := os.RemoveAll(filepath.Join(w.dir, filepath.FromSlash(name))); err != nil {
				return err
			}
		}
		view := repo{dir: w.dir, env: w.env}
		after, err := view.files(ctx)
		if err != nil {
			return err
		}
		for _, f := range after {
			if _, old := slices.BinarySearch(before, f); !old {
				if err := os.Remove(filepath.Join(w.dir, filepath.FromSlash(f))); err != nil {
					return err
				}
			}
		}
		for _, d := range slices.Backward(dirs) {
			_ = removeTree(filepath.Join(w.dir, filepath.FromSlash(d)))
		}
		return nil
	}
	for _, name := range w.hideNames {
		dirs = append(dirs, w.missingDirs(name)...)
		from, to := filepath.Join(w.hiddenAt, filepath.FromSlash(name)), filepath.Join(w.dir, filepath.FromSlash(name))
		err := os.MkdirAll(filepath.Dir(to), 0755)
		if err == nil {
			err = os.RemoveAll(to)
		}
		if target, e := os.Readlink(from); err == nil && e == nil {
			err = os.Symlink(target, to)
		} else if err == nil {
			err = copyFile(from, to)
		}
		if err != nil {
			return nil, errors.Join(err, hide(ctx))
		}
	}
	return hide, nil
}

// missingDirs is the folders of name that the copy does not have, outermost first.
func (w *workcopy) missingDirs(name string) []string {
	var dirs []string
	for d := path.Dir(name); d != "."; d = path.Dir(d) {
		if _, err := os.Lstat(filepath.Join(w.dir, filepath.FromSlash(d))); err == nil {
			break
		}
		dirs = append(dirs, d)
	}
	slices.Reverse(dirs)
	return dirs
}

// Change is one file of a patch.
type Change struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
}

// errProtected is returned by patch when the change touches a protected or hidden file.
var errProtected = errors.New("the change touches a protected file, so it is not offered")

// patch writes the model's change to file, in git's format, and returns what it changes. No
// change writes no file. The changes are read back from the patch itself, and every path in it
// is checked again.
func (w *workcopy) patch(ctx context.Context, file string) ([]Change, error) {
	if err := w.accept(ctx); err != nil {
		return nil, err
	}
	out, err := git(ctx, w.dir, w.env, nil, "diff-index", "--cached", "-p", "-U3", "--binary", "--full-index", "--no-renames", "--no-ext-diff", "--no-textconv", "--no-color", "--src-prefix=a/", "--dst-prefix=b/", w.tree)
	if err != nil || len(out) == 0 {
		return nil, err
	}
	changes, err := w.checkPatch(ctx, out)
	if err != nil {
		return nil, err
	}
	return changes, os.WriteFile(file, out, 0600)
}

// checkPatch reads a patch's changes and refuses one that touches a protected or hidden file,
// the .git folder, a link, or anything outside the repository.
func (w *workcopy) checkPatch(ctx context.Context, patch []byte) ([]Change, error) {
	out, err := git(ctx, w.dir, w.env, bytes.NewReader(patch), "apply", "--numstat", "-z", "-")
	if err != nil {
		return nil, err
	}
	var changes []Change
	for _, line := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 {
			return nil, fmt.Errorf("unexpected line in the patch summary: %q", line)
		}
		c := Change{Path: parts[2]}
		// Binary files have "-" for both counts and stay at 0.
		fmt.Sscan(parts[0], &c.Added)
		fmt.Sscan(parts[1], &c.Removed)
		if !filepath.IsLocal(c.Path) || inGit(c.Path) {
			return nil, fmt.Errorf("the change has a path outside the repository: %q", c.Path)
		}
		if w.protected.match(c.Path) || w.hidden.match(c.Path) {
			return nil, fmt.Errorf("%w: %s", errProtected, c.Path)
		}
		changes = append(changes, c)
	}
	for _, line := range bytes.Split(patch, []byte("\n")) {
		if bytes.Equal(line, []byte("new file mode 120000")) || bytes.Equal(line, []byte("new mode 120000")) {
			return nil, errors.New("the change creates a symbolic link")
		}
	}
	return changes, nil
}

// inGit says whether a path is in a .git folder.
func inGit(name string) bool {
	return slices.ContainsFunc(strings.Split(name, "/"), func(part string) bool { return strings.EqualFold(part, ".git") })
}

// applies checks that the patch still applies to the user's repository, without applying it.
func (w *workcopy) applies(ctx context.Context, file string) error {
	if _, err := git(ctx, w.src, nil, nil, "apply", "--check", "--whitespace=nowarn", file); err != nil {
		return fmt.Errorf("the patch does not apply to the repository, which changed while the model worked: %w", err)
	}
	return nil
}

// remove deletes the copy and everything the job no longer needs.
func (w *workcopy) remove() error {
	return errors.Join(removeTree(filepath.Join(w.job, "copy")), removeTree(filepath.Join(w.job, "base.git")), removeTree(w.hiddenAt))
}

// removeTree is os.RemoveAll that also removes read-only folders, such as Go's module cache.
func removeTree(dir string) error {
	if os.RemoveAll(dir) == nil {
		return nil
	}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if d != nil && d.IsDir() {
			_ = os.Chmod(p, 0700)
		}
		return nil
	})
	return os.RemoveAll(dir)
}
