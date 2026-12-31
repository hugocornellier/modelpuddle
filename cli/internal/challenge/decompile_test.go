package challenge

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDecompileRemoteNeedsNoNode(t *testing.T) {
	sha := "5e7dd29a3db927b68868ca867555556a92e36adba6fd8ae4294c4aefa0025934"
	r := Remote{ID: "decompile-001", Title: "T", Difficulty: "easy", Kind: "decompile", Bundle: "/download/x.tar.gz", SHA256: sha, Size: 10}
	if err := validateRemote(r); err != nil {
		t.Fatalf("decompile without node_version: %v", err)
	}
	r.NodeVersion = "22.20.0"
	if validateRemote(r) == nil {
		t.Fatal("decompile with a node_version must be rejected")
	}
	w := Remote{ID: "webdev-001", Title: "T", Difficulty: "easy", Bundle: "/download/x.tar.gz", SHA256: sha, Size: 10}
	if validateRemote(w) == nil {
		t.Fatal("webdev without node_version must be rejected")
	}
}

func TestEnsurePythonUsesSetupHook(t *testing.T) {
	if _, err := compiler(); err != nil {
		t.Skip("no C++ compiler on this machine")
	}
	home := t.TempDir()
	calls := 0
	s := Store{Home: home, SetupPython: func(ctx context.Context, dir string) error {
		calls++
		if err := os.MkdirAll(filepath.Join(dir, "bin"), 0755); err != nil {
			return err
		}
		// A stand-in python3 that "has" unicorn: it exits 0 for the import check.
		return os.WriteFile(filepath.Join(dir, "bin", "python3"), []byte("#!/bin/sh\nexit 0\n"), 0755)
	}}
	bin, err := s.ensurePython(context.Background())
	if err != nil || bin != filepath.Join(home, "runtimes", "python-decompile", "bin") || calls != 1 {
		t.Fatalf("first setup: %q %v calls %d", bin, err, calls)
	}
	if _, err = s.ensurePython(context.Background()); err != nil || calls != 1 {
		t.Fatalf("second call must reuse the runtime: %v calls %d", err, calls)
	}
}

func TestArchiveAllowsRunner(t *testing.T) {
	for _, name := range []string{"runner", "runner/image.bin", "runner/puddle_report.py", "tests/public/test_ledger.py", "scripts/run-tests.sh", "scripts/LICENSE", "scripts/NOTICE.md"} {
		if !safeBundleRoot(name) {
			t.Errorf("%s must be allowed", name)
		}
	}
	for _, name := range []string{"secret/solution.patch", "README.md", "secret"} {
		if safeBundleRoot(name) {
			t.Errorf("%s must be refused", name)
		}
	}
}
