package challenge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeChallenge(t *testing.T, extra string) string {
	t.Helper()
	dir := t.TempDir()
	meta := "id: test-001\ndescription: description.md\nallowed_paths: [src/]\nharness_version: 0.1.2-dev\n" + extra
	if err := os.WriteFile(filepath.Join(dir, "challenge.yaml"), []byte(meta), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "description.md"), []byte("Do it."), 0644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoadContextWindow(t *testing.T) {
	c, err := Load(writeChallenge(t, "context_window: 65536\n"))
	if err != nil || c.Meta.ContextWindow != 65536 {
		t.Fatalf("context_window: %d, %v", c.Meta.ContextWindow, err)
	}
	c, err = Load(writeChallenge(t, ""))
	if err != nil || c.Meta.ContextWindow != 0 {
		t.Fatalf("absent context_window: %d, %v", c.Meta.ContextWindow, err)
	}
	for _, bad := range []string{"context_window: -1\n", "context_window: 2097152\n"} {
		if _, err := Load(writeChallenge(t, bad)); err == nil || !strings.Contains(err.Error(), "context_window") {
			t.Fatalf("%q: want a context_window error, got %v", bad, err)
		}
	}
}
