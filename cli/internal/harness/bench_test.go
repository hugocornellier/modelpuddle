package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestBenchPresetTextIsFrozen(t *testing.T) {
	c, err := ForBench(Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	b := c.Bench
	if c.Version != "0.2.1-dev" || !c.EnforceContextWindow {
		t.Fatalf("bench harness version %q, enforce_context_window %v", c.Version, c.EnforceContextWindow)
	}
	want := map[string]string{
		"minimal": "Fix the issue described in the ticket. Run the tests to confirm your fix.",
		"guided":  "Read the ticket, find the relevant code, explain the root cause, apply the smallest fix, run the tests, and keep going until they pass.",
	}
	if !reflect.DeepEqual(b.Presets, want) {
		t.Fatalf("presets changed: %q", b.Presets)
	}
	if b.Nudge != "The tests are not passing yet. Keep working until they all pass." || b.MaxNudges != 3 || b.RunTimeoutSeconds != 900 || b.RequestTimeoutSeconds != 600 || b.SamplerSource != "model-defaults" {
		t.Fatalf("bench rules changed: %+v", b)
	}
}

func TestBenchHarnessOnlyAddsBenchRules(t *testing.T) {
	play, err := Load("0.1.3-dev")
	if err != nil {
		t.Fatal(err)
	}
	b, err := Load(BenchVersion)
	if err != nil {
		t.Fatal(err)
	}
	if !b.EnforceContextWindow {
		t.Fatal("the bench harness must enforce the context window")
	}
	b.Version, b.Bench, b.EnforceContextWindow = play.Version, nil, false
	if !reflect.DeepEqual(play, b) {
		t.Fatal("the bench harness must differ from 0.1.3-dev only by its version, bench rules and context window rule")
	}
	old, err := Load("0.2.0-dev")
	if err != nil || old.EnforceContextWindow {
		t.Fatalf("0.2.0-dev must keep the engine's own context handling: %v", err)
	}
	old.Version, old.EnforceContextWindow = BenchVersion, true
	if fresh, _ := Load(BenchVersion); !reflect.DeepEqual(old, fresh) {
		t.Fatal("0.2.1-dev must keep 0.2.0-dev's settings and add only the context window rule")
	}
	if d, _ := LoadDefault(); d.Bench != nil || d.Version != "0.1.2-dev" {
		t.Fatalf("play default changed: %s %+v", d.Version, d.Bench)
	}
	wide, err := ForBench(Overrides{ContextWindow: 65536, MaxRequestsPerTurn: 60})
	if err != nil || wide.NumCtx != 65536 || wide.Caps.MaxModelRequestsPerTurn != 60 {
		t.Fatalf("bench overrides: %+v %v", wide.Caps, err)
	}
}

func TestResolvePreset(t *testing.T) {
	c, _ := ForBench(Overrides{})
	p, err := c.Bench.ResolvePreset("minimal", os.ReadFile)
	sum := sha256.Sum256([]byte(c.Bench.Presets["minimal"]))
	if err != nil || p.ID != "minimal" || p.Text != c.Bench.Presets["minimal"] || p.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("minimal: %+v %v", p, err)
	}
	path := filepath.Join(t.TempDir(), "mine.txt")
	os.WriteFile(path, []byte("\n  Fix it, please.\n\n"), 0600)
	p, err = c.Bench.ResolvePreset(path, os.ReadFile)
	sum = sha256.Sum256([]byte("Fix it, please."))
	if err != nil || p.ID != "custom" || p.Text != "Fix it, please." || p.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("custom: %+v %v", p, err)
	}
	if _, err := c.Bench.ResolvePreset("verbose", os.ReadFile); err == nil || !strings.Contains(err.Error(), "guided, minimal") {
		t.Fatalf("unknown preset: %v", err)
	}
	empty := filepath.Join(t.TempDir(), "empty.txt")
	os.WriteFile(empty, []byte(" \n"), 0600)
	if _, err := c.Bench.ResolvePreset(empty, os.ReadFile); err == nil {
		t.Fatal("empty preset file must fail")
	}
	if _, err := c.Bench.ResolvePreset("./missing.txt", os.ReadFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file: %v", err)
	}
}
