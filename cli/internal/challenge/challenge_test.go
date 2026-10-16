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

func TestLoadMaxTotalTokens(t *testing.T) {
	c, err := Load(writeChallenge(t, "max_total_tokens: 24000000\n"))
	if err != nil || c.Meta.MaxTotalTokens != 24000000 || c.Meta.HarnessOverrides().MaxTotalTokens != 24000000 {
		t.Fatalf("max_total_tokens: %d, %v", c.Meta.MaxTotalTokens, err)
	}
	c, err = Load(writeChallenge(t, ""))
	if err != nil || c.Meta.MaxTotalTokens != 0 {
		t.Fatalf("absent max_total_tokens: %d, %v", c.Meta.MaxTotalTokens, err)
	}
	for _, bad := range []string{"max_total_tokens: -1\n", "max_total_tokens: 2000000000\n"} {
		if _, err := Load(writeChallenge(t, bad)); err == nil || !strings.Contains(err.Error(), "max_total_tokens") {
			t.Fatalf("%q: want a max_total_tokens error, got %v", bad, err)
		}
	}
}

func TestLoadSampler(t *testing.T) {
	c, err := Load(writeChallenge(t, "sampler: {temperature: 1, top_k: 20, top_p: 0.95, min_p: 0}\n"))
	if err != nil || c.Meta.Sampler["top_k"] != 20 || c.Meta.HarnessOverrides().Sampler["top_p"] != 0.95 {
		t.Fatalf("sampler: %v, %v", c.Meta.Sampler, err)
	}
	c, err = Load(writeChallenge(t, ""))
	if err != nil || c.Meta.Sampler != nil || c.Meta.HarnessOverrides().Sampler != nil {
		t.Fatalf("absent sampler: %v, %v", c.Meta.Sampler, err)
	}
	for _, bad := range []string{"sampler: {temperature: 3}\n", "sampler: {top_k: 2.5}\n", "sampler: {top_p: -0.1}\n", "sampler: {mirostat: 1}\n"} {
		if _, err := Load(writeChallenge(t, bad)); err == nil || !strings.Contains(err.Error(), "sampler") {
			t.Fatalf("%q: want a sampler error, got %v", bad, err)
		}
	}
}
