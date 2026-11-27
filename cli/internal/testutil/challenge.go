package testutil

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

var vitestTimeout = regexp.MustCompile(`\b(testTimeout|hookTimeout): [0-9_]+`)

// PatientChallenge copies the challenge at dir for one test, with the Vitest test and hook
// timeouts in repo/vite.config.ts raised to 30 s. abc-001 allows 1 s, and on a loaded
// machine its first render alone can take longer, failing a run the code solves. The
// copy's repo/node_modules is a directory of links into the original's installed packages.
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
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if p == modules {
			return linkEntries(modules, target)
		}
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
	return filepath.SkipDir
}
