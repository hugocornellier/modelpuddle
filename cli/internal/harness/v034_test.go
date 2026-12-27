package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"testing"
)

// 0.3.3-dev is frozen: its config file is byte for byte the one runs were scored on (753397c).
func TestBench033ConfigIsFrozen(t *testing.T) {
	b, err := configs.ReadFile("configs/0.3.3-dev.json")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != "a89eaf3a9d34eadb1fc550808f33dbad1abd2b2032dfac333fa5dd78bb6780fc" {
		t.Fatalf("0.3.3-dev.json changed: sha256 %s", got)
	}
	c, err := ForBenchVersion("0.3.3-dev", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if r := c.Bench.Compaction; r == nil || r.SummaryFirst || r.ThresholdPercent != 90 || r.RefreshPercent != 0 || r.RefreshIntro != "" {
		t.Fatalf("0.3.3-dev compaction %+v", r)
	}
}

// 0.3.4-dev is 0.3.3-dev with only its version and its compaction block changed: the
// summary first at 80% of the window, then the refresh of the files read or edited.
func TestBench034ChangesOnlyCompaction(t *testing.T) {
	raw := func(v string) map[string]any {
		b, err := configs.ReadFile("configs/" + v + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	was, now := raw("0.3.3-dev"), raw("0.3.4-dev")
	if was["version"] != "0.3.3-dev" || now["version"] != "0.3.4-dev" {
		t.Fatalf("versions %v and %v", was["version"], now["version"])
	}
	oldC := was["bench"].(map[string]any)["compaction"].(map[string]any)
	newC := now["bench"].(map[string]any)["compaction"].(map[string]any)
	delete(was, "version")
	delete(now, "version")
	delete(was["bench"].(map[string]any), "compaction")
	delete(now["bench"].(map[string]any), "compaction")
	if !reflect.DeepEqual(was, now) {
		t.Fatal("0.3.4-dev must keep every 0.3.3-dev setting but the version and the compaction block")
	}
	for _, k := range []string{"target_percent", "keep_tool_results", "max_compactions", "stub", "summary_reply_cap", "summary_keep_replies"} {
		if !reflect.DeepEqual(oldC[k], newC[k]) {
			t.Errorf("compaction %s changed: %v to %v", k, oldC[k], newC[k])
		}
	}
	c, err := ForBenchVersion("0.3.4-dev", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	r := c.Bench.Compaction
	if c.Version != "0.3.4-dev" || r == nil || !r.SummaryFirst || r.ThresholdPercent != 80 || r.TargetPercent != 50 || r.RefreshPercent != 25 || r.RefreshCeilingPercent != 65 {
		t.Fatalf("bench harness %s compaction %+v", c.Version, r)
	}
	if r.RefreshIntro != "Current contents of the files you read or edited, read from the workspace just now (your edits are in them), so you do not need to read them again:" ||
		r.OmittedText([]string{"src/a.ts", "src/b.ts"}) != "Not included, to save context (read them again if you need them): src/a.ts, src/b.ts" ||
		r.RefreshTests != "Output of your last run_tests call:" ||
		r.RefreshTestsStale != "Output of your last run_tests call (you edited files after it):" {
		t.Fatalf("refresh texts %+v", r)
	}
	if r.SummaryIntro != "The older part of this conversation was replaced by the summary you wrote of it:\n\n" ||
		r.NoticeText(65536) != "Your last reply was cut off because the conversation filled the 64K context window, so it was dropped and its tool calls were not run. Room was made by shortening the older part of the conversation. Go on from where you were and keep your replies short." {
		t.Fatalf("summary intro %q, notice %q", r.SummaryIntro, r.NoticeText(65536))
	}
	old, err := ForBenchVersion("0.3.3-dev", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	c.Version, c.Bench.Compaction = old.Version, old.Bench.Compaction
	if !reflect.DeepEqual(old, c) {
		t.Fatal("the 0.3.4-dev bench harness must be 0.3.3-dev's but the compaction rules")
	}
}

// The refresh rules come all together, with summary_first, in sound bounds; older rules
// carry none of them.
func TestBench034RefreshRulesValidated(t *testing.T) {
	c, err := ForBench(Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	ok := *c.Bench.Compaction
	if !validCompaction(&ok) {
		t.Fatal("valid rules refused")
	}
	for name, change := range map[string]func(*CompactionRules){
		"no summary_first":      func(r *CompactionRules) { r.SummaryFirst = false },
		"refresh 0":             func(r *CompactionRules) { r.RefreshPercent = 0 },
		"refresh over 50":       func(r *CompactionRules) { r.RefreshPercent = 51 },
		"ceiling at target":     func(r *CompactionRules) { r.RefreshCeilingPercent = r.TargetPercent },
		"ceiling at threshold":  func(r *CompactionRules) { r.RefreshCeilingPercent = r.ThresholdPercent },
		"ceiling under refresh": func(r *CompactionRules) { r.RefreshPercent, r.RefreshCeilingPercent = 40, 39 },
		"no intro":              func(r *CompactionRules) { r.RefreshIntro = "" },
		"omitted without paths": func(r *CompactionRules) { r.RefreshOmitted = "Not included." },
		"no tests header":       func(r *CompactionRules) { r.RefreshTests = "" },
		"no stale header":       func(r *CompactionRules) { r.RefreshTestsStale = "" },
	} {
		bad := ok
		change(&bad)
		if validCompaction(&bad) {
			t.Errorf("%s: accepted", name)
		}
	}
	old, err := ForBenchVersion("0.3.3-dev", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	bad := *old.Bench.Compaction
	bad.RefreshPercent = 25
	if validCompaction(&bad) {
		t.Error("refresh rules without summary_first accepted")
	}
}
