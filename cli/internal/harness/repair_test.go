package harness

import (
	"slices"
	"testing"
)

// The repair round's rules are frozen in 0.3.0-dev: only a run that ended done may earn
// one, after its public tests passed, with its own 450 s (600 s from 0.3.2-dev, half its
// 20-minute run limit), 3 nudges and half a token cap. Older bench harnesses have none.
func TestBenchRepairRulesAreFrozen(t *testing.T) {
	c, err := ForBench(Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	r := c.Bench.Repair
	if r == nil || !slices.Equal(r.TriggerReasons, []string{"done"}) || !r.RequirePublicPass || r.ReportMaxBytes != 2048 || r.WallSeconds != 600 || r.MaxNudges != 3 || r.TokenCapPercent != 50 || r.GradeWaitSeconds != 900 {
		t.Fatalf("repair rules: %+v", r)
	}
	if r.Template != "A reviewer ran more tests on your work. These failed:\n{{failures}}\nFix the code so they pass. You cannot see these tests." {
		t.Fatalf("template: %q", r.Template)
	}
	for reason, want := range map[string]bool{"done": true, "timeout": false, "cap_hit": false, "error": false, "abandoned": false} {
		if r.Triggers(reason) != want {
			t.Fatalf("Triggers(%q) = %v", reason, !want)
		}
	}
	for _, v := range []string{"0.3.0-dev", "0.3.1-dev"} {
		old, err := ForChallenge(v, Overrides{})
		if err != nil || old.Bench == nil || old.Bench.Repair == nil || old.Bench.Repair.WallSeconds != 450 || old.Bench.Repair.GradeWaitSeconds != 900 {
			t.Fatalf("%s keeps its 450 s repair round: %+v %v", v, old.Bench, err)
		}
	}
	for _, v := range []string{"0.2.3-dev", "0.2.4-dev", "0.2.5-dev"} {
		old, err := ForChallenge(v, Overrides{})
		if err != nil || old.Bench == nil || old.Bench.Repair != nil {
			t.Fatalf("%s: %+v %v", v, old.Bench, err)
		}
	}
}
