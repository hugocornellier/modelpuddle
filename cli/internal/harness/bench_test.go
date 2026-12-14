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
	if c.Version != "0.3.2-dev" || !c.EnforceContextWindow || !c.ReplyCutNotice {
		t.Fatalf("bench harness version %q, enforce_context_window %v, reply_cut_notice %v", c.Version, c.EnforceContextWindow, c.ReplyCutNotice)
	}
	want := map[string]string{
		"minimal": "Fix the issue described in the ticket. Run the tests to confirm your fix.",
		"guided":  "Read the ticket, find the relevant code, explain the root cause, apply the smallest fix, run the tests, and keep going until they pass.",
	}
	if !reflect.DeepEqual(b.Presets, want) {
		t.Fatalf("presets changed: %q", b.Presets)
	}
	if b.Nudge != "The tests are not passing yet. Keep working until they all pass." || b.NudgeUntested != "The tests have not run yet. Run them and keep working until they all pass." || b.NudgeEdited != "You edited files after the last test run. Run the tests again and keep working until they all pass." || b.NudgeThinkingCall != "Your tool call was inside your thinking, so it was not run. Call the tool outside your thinking." || b.MaxNudges != 3 || b.RunTimeoutSeconds != 1200 || b.RequestTimeoutSeconds != 800 || b.SamplerSource != "model-defaults" {
		t.Fatalf("bench rules changed: %+v", b)
	}
}

func TestBenchHarnessOnlyAddsBenchRules(t *testing.T) {
	play, err := Load("0.1.3-dev")
	if err != nil {
		t.Fatal(err)
	}
	b, err := Load("0.2.1-dev")
	if err != nil {
		t.Fatal(err)
	}
	if !b.EnforceContextWindow {
		t.Fatal("the bench harness must enforce the context window")
	}
	b.Version, b.Bench, b.EnforceContextWindow = play.Version, nil, false
	if !reflect.DeepEqual(play, b) {
		t.Fatal("0.2.1-dev must differ from 0.1.3-dev only by its version, bench rules and context window rule")
	}
	old, err := Load("0.2.0-dev")
	if err != nil || old.EnforceContextWindow {
		t.Fatalf("0.2.0-dev must keep the engine's own context handling: %v", err)
	}
	old.Version, old.EnforceContextWindow = "0.2.1-dev", true
	if prev, _ := Load("0.2.1-dev"); !reflect.DeepEqual(old, prev) {
		t.Fatal("0.2.1-dev must keep 0.2.0-dev's settings and add only the context window rule")
	}
	// 0.2.2-dev changes only the tools' path descriptions: every path is relative to the
	// workspace root (0.2.1-dev said edit_file paths were "under src/", wrong for lib/ challenges).
	fresh, _ := Load("0.2.2-dev")
	paths := map[string]string{}
	for i, tool := range fresh.Tools {
		if p, ok := tool.Function.Parameters.Properties.Get("path"); ok {
			paths[tool.Function.Name] = p.Description
			p.Description = ""
			fresh.Tools[i].Function.Parameters.Properties.Set("path", p)
		}
	}
	for i, tool := range old.Tools {
		if p, ok := tool.Function.Parameters.Properties.Get("path"); ok {
			p.Description = ""
			old.Tools[i].Function.Parameters.Properties.Set("path", p)
		}
	}
	old.Version = "0.2.2-dev"
	if !reflect.DeepEqual(old, fresh) {
		t.Fatal("0.2.2-dev must keep 0.2.1-dev's settings and change only the path descriptions")
	}
	if len(paths) != 4 {
		t.Fatalf("path parameters: %q", paths)
	}
	for name, d := range paths {
		if !strings.Contains(d, "relative to the workspace root") || strings.Contains(d, "src/") {
			t.Errorf("%s path description %q", name, d)
		}
	}
	// 0.2.3-dev keeps 0.2.2-dev's settings and adds the reply cut notice and the nudges for a
	// run with no finished test run or with edits after the last one.
	next, _ := Load("0.2.3-dev")
	prev, _ := Load("0.2.2-dev")
	if !next.ReplyCutNotice || next.Bench.NudgeUntested == "" || next.Bench.NudgeEdited == "" {
		t.Fatalf("0.2.3-dev: reply_cut_notice %v, bench %+v", next.ReplyCutNotice, next.Bench)
	}
	next.Version, next.ReplyCutNotice, next.Bench.NudgeUntested, next.Bench.NudgeEdited = "0.2.2-dev", false, "", ""
	if !reflect.DeepEqual(prev, next) {
		t.Fatal("0.2.3-dev must keep 0.2.2-dev's settings and add only the reply cut notice and the state nudges")
	}
	// 0.2.4-dev keeps 0.2.3-dev's settings and adds only the nudge opening for a tool call
	// written inside the thinking.
	latest, _ := Load("0.2.4-dev")
	before, _ := Load("0.2.3-dev")
	if latest.Bench.NudgeThinkingCall == "" || before.Bench.NudgeThinkingCall != "" {
		t.Fatalf("nudge_thinking_call: 0.2.4-dev %q, 0.2.3-dev %q", latest.Bench.NudgeThinkingCall, before.Bench.NudgeThinkingCall)
	}
	latest.Version, latest.Bench.NudgeThinkingCall = "0.2.3-dev", ""
	if !reflect.DeepEqual(before, latest) {
		t.Fatal("0.2.4-dev must keep 0.2.3-dev's settings and add only the thinking call nudge")
	}
	if before.Bench.AfterThinkingCall(before.Bench.Nudge) != before.Bench.Nudge {
		t.Fatal("0.2.3-dev must keep its nudges after a tool call in the thinking")
	}
	// 0.2.5-dev keeps 0.2.4-dev's settings exactly; only the version (and the engine the
	// runs use) differs.
	engine, err := Load("0.2.5-dev")
	if err != nil {
		t.Fatal(err)
	}
	was, _ := Load("0.2.4-dev")
	if engine.Version != "0.2.5-dev" {
		t.Fatalf("0.2.5-dev config version %q", engine.Version)
	}
	engine.Version = "0.2.4-dev"
	if !reflect.DeepEqual(was, engine) {
		t.Fatal("0.2.5-dev must keep 0.2.4-dev's settings")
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
