package testutil

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

var vitestTimeout = regexp.MustCompile(`\b(testTimeout|hookTimeout): [0-9_]+`)

// PatientChallenge copies the challenge at dir for one test, with the Vitest test and hook
// timeouts in repo/vite.config.ts raised to 30 s. abc-001 allows 1 s, and on a loaded
// machine its first render alone can take longer, failing a run the code solves. The
// copy's repo/node_modules is a directory of links into a shared install made from the
// challenge's package-lock.json (see nodeModules); any node_modules in the source tree is
// ignored, so every checkout tests against the same packages.
func PatientChallenge(t testing.TB, dir string) string {
	t.Helper()
	src, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), filepath.Base(src))
	modules := filepath.Join(src, "repo", "node_modules")
	err = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == modules {
			return filepath.SkipDir
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, info.Mode().Perm())
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := linkEntries(nodeModules(t, filepath.Join(src, "repo")), filepath.Join(dst, "repo", "node_modules")); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dst, "repo", "vite.config.ts")
	b, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if len(vitestTimeout.FindAll(b, -1)) != 2 {
		t.Fatalf("%s does not set testTimeout and hookTimeout", config)
	}
	if err := os.WriteFile(config, vitestTimeout.ReplaceAll(b, []byte("$1: 30_000")), 0644); err != nil {
		t.Fatal(err)
	}
	return dst
}

// nodeModules returns a node_modules directory installed from repo's package.json and
// package-lock.json with `npm ci --ignore-scripts`, the install players get (challenge.Store).
// It is made once per lockfile, Node version and platform under PUDDLE_TEST_NODE_CACHE
// (default: the user cache directory), behind a file lock, so parallel test binaries share
// one install and the source tree is never written. The first install needs the npm registry.
func nodeModules(t testing.TB, repo string) string {
	t.Helper()
	sum := sha256.New()
	for _, name := range []string{"package.json", "package-lock.json"} {
		b, err := os.ReadFile(filepath.Join(repo, name))
		if err != nil {
			t.Fatal(err)
		}
		sum.Write([]byte(name + "\x00"))
		sum.Write(b)
	}
	node, err := exec.Command("node", "--version").Output()
	if err != nil {
		t.Fatalf("node --version: %v", err)
	}
	sum.Write([]byte("\x00" + strings.TrimSpace(string(node)) + "\x00" + runtime.GOOS + "-" + runtime.GOARCH))
	root := os.Getenv("PUDDLE_TEST_NODE_CACHE")
	if root == "" {
		cache, err := os.UserCacheDir()
		if err != nil {
			t.Fatal(err)
		}
		root = filepath.Join(cache, "modelpuddle-tests", "node_modules")
	}
	if err := os.MkdirAll(root, 0755); err != nil {
		t.Fatal(err)
	}
	key := hex.EncodeToString(sum.Sum(nil))[:24]
	final := filepath.Join(root, key)
	installed := filepath.Join(final, "node_modules")
	lock, err := os.OpenFile(final+".lock", os.O_CREATE|os.O_RDWR, 0644)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(installed, ".bin", "vitest")); err == nil && !info.IsDir() {
		return installed
	}
	os.RemoveAll(final)
	work, err := os.MkdirTemp(root, key+".partial-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(work)
	for _, name := range []string{"package.json", "package-lock.json"} {
		b, err := os.ReadFile(filepath.Join(repo, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, name), b, 0644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("npm", "ci", "--ignore-scripts", "--no-audit", "--no-fund")
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "npm_config_cache="+filepath.Join(root, "npm-cache"), "npm_config_update_notifier=false")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("npm ci for %s: %v\n%s", repo, err, out)
	}
	if err := os.Rename(work, final); err != nil {
		t.Fatal(err)
	}
	return installed
}

// linkEntries makes dir a real directory whose entries link to those of src, so a
// workspace copy that refuses symlinked folders still sees node_modules as a folder.
func linkEntries(src, dir string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	for _, e := range entries {
		if err := os.Symlink(filepath.Join(src, e.Name()), filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}
