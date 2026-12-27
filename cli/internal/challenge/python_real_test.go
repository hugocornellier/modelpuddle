package challenge

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Exercises the real venv setup (network: pip downloads unicorn). Run by hand:
// PUDDLE_REAL_PYTHON=1 go test -run TestRealSetupPython ./internal/challenge
func TestRealSetupPython(t *testing.T) {
	if os.Getenv("PUDDLE_REAL_PYTHON") == "" {
		t.Skip("set PUDDLE_REAL_PYTHON=1 to run")
	}
	s := Store{Home: t.TempDir()}
	bin, err := s.ensurePython(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !pythonHasUnicorn(context.Background(), filepath.Join(bin, "python3")) {
		t.Fatal("venv python cannot import unicorn")
	}
	t.Logf("runtime at %s", bin)
}
