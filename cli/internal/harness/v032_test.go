package harness

import (
	"reflect"
	"testing"
)

// 0.3.2-dev is 0.3.1-dev with a thinking run's reply cap raised to 32,768, the compaction
// rules and a 20-minute run limit (request 800 s, repair round 600 s), nothing else: the
// system prompt, tools and presets stay the same.
func TestBench032ChangesOnly(t *testing.T) {
	old, err := ForChallenge("0.3.1-dev", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	c, err := ForChallenge("0.3.2-dev", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if c.Version != "0.3.2-dev" || c.ThinkReplyCap != 32768 || c.ThinkCap() != 32768 || old.ThinkReplyCap != 0 || old.ThinkCap() != ThinkReplyCap {
		t.Fatalf("version %q, think cap %d (%d), 0.3.1-dev %d (%d)", c.Version, c.ThinkReplyCap, c.ThinkCap(), old.ThinkReplyCap, old.ThinkCap())
	}
	r := c.Bench.Compaction
	if r == nil || old.Bench.Compaction != nil {
		t.Fatalf("compaction %+v, 0.3.1-dev %+v", r, old.Bench.Compaction)
	}
	if r.ThresholdPercent != 90 || r.TargetPercent != 50 || r.KeepToolResults != 4 || r.MaxCompactions != 4 || r.SummaryReplyCap != 8192 || r.SummaryKeepReplies != 2 {
		t.Fatalf("compaction numbers %+v", *r)
	}
	if got := r.StubText(20000); got != "[output dropped to save context: 20000 bytes]" {
		t.Fatalf("stub %q", got)
	}
	if got := r.NoticeText(65536); got != "Your last reply was cut off because the conversation filled the 64K context window, so it was dropped and its tool calls were not run. Older tool output was dropped to make room. Go on from where you were and keep your replies short." {
		t.Fatalf("notice %q", got)
	}
	if b := c.Bench; b.RunTimeoutSeconds != 1200 || b.RequestTimeoutSeconds != 800 || b.Repair == nil || b.Repair.WallSeconds != 600 || b.Repair.GradeWaitSeconds != 900 {
		t.Fatalf("0.3.2-dev run %d s, request %d s, repair %+v; want 1200, 800, wall 600 and grade wait 900", b.RunTimeoutSeconds, b.RequestTimeoutSeconds, b.Repair)
	}
	if b := old.Bench; b.RunTimeoutSeconds != 900 || b.RequestTimeoutSeconds != 600 || b.Repair == nil || b.Repair.WallSeconds != 450 {
		t.Fatalf("0.3.1-dev must keep run 900 s, request 600 s and repair 450 s: %d, %d, %+v", b.RunTimeoutSeconds, b.RequestTimeoutSeconds, b.Repair)
	}
	c.Version, c.ThinkReplyCap, c.Bench.Compaction = old.Version, 0, nil
	c.Bench.RunTimeoutSeconds, c.Bench.RequestTimeoutSeconds, c.Bench.Repair.WallSeconds = old.Bench.RunTimeoutSeconds, old.Bench.RequestTimeoutSeconds, old.Bench.Repair.WallSeconds
	if !reflect.DeepEqual(old, c) {
		t.Fatal("0.3.2-dev must differ from 0.3.1-dev only by its version, think_reply_cap, compaction and time limits")
	}
}

// The bench rules refuse incomplete or inconsistent compaction rules, and a stub is told
// apart from any other tool output.
func TestBench032RulesValidated(t *testing.T) {
	c, err := ForChallenge("0.3.2-dev", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	ok := *c.Bench.Compaction
	if !validCompaction(&ok) || !validCompaction(nil) {
		t.Fatal("valid rules refused")
	}
	for name, change := range map[string]func(*CompactionRules){
		"no target":          func(r *CompactionRules) { r.TargetPercent = 0 },
		"target over thresh": func(r *CompactionRules) { r.TargetPercent = 95 },
		"threshold 100":      func(r *CompactionRules) { r.ThresholdPercent = 100 },
		"keep none":          func(r *CompactionRules) { r.KeepToolResults = 0 },
		"no compactions":     func(r *CompactionRules) { r.MaxCompactions = 0 },
		"stub without size":  func(r *CompactionRules) { r.Stub = "[dropped]" },
		"no prompt":          func(r *CompactionRules) { r.SummaryPrompt = "" },
		"no summary cap":     func(r *CompactionRules) { r.SummaryReplyCap = 0 },
		"keep no replies":    func(r *CompactionRules) { r.SummaryKeepReplies = 0 },
		"no intro":           func(r *CompactionRules) { r.SummaryIntro = "" },
		"no notice":          func(r *CompactionRules) { r.Notice = "" },
	} {
		bad := ok
		change(&bad)
		if validCompaction(&bad) {
			t.Errorf("%s: accepted", name)
		}
	}
	for s, want := range map[string]bool{ok.StubText(12): true, ok.StubText(20000): true, "[output dropped to save context:  bytes]": false, "[output dropped to save context: 1x bytes]": false, "export const x = 1": false, "": false} {
		if got := ok.IsStub(s); got != want {
			t.Errorf("IsStub(%q) = %v", s, got)
		}
	}
}
