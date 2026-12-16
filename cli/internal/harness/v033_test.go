package harness

import (
	"reflect"
	"testing"
)

// 0.3.3-dev is 0.3.2-dev's settings exactly on the managed engine Ollama v0.40.22: only the
// version differs, so every 0.3.2-dev rule (thinking cap, compaction, time limits, repair
// round, prompts, presets) holds for it, and 0.3.2-dev itself is unchanged.
func TestBench033KeepsBench032Settings(t *testing.T) {
	if BenchVersion != "0.3.3-dev" {
		t.Fatalf("bench version %s", BenchVersion)
	}
	was, err := Load("0.3.2-dev")
	if err != nil {
		t.Fatal(err)
	}
	now, err := Load("0.3.3-dev")
	if err != nil {
		t.Fatal(err)
	}
	if was.Version != "0.3.2-dev" || now.Version != "0.3.3-dev" {
		t.Fatalf("config versions %q and %q", was.Version, now.Version)
	}
	now.Version = was.Version
	if !reflect.DeepEqual(was, now) {
		t.Fatal("0.3.3-dev must keep 0.3.2-dev's settings")
	}
	old, err := ForChallenge("0.3.2-dev", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	bench, err := ForBench(Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if bench.Version != "0.3.3-dev" || bench.ThinkCap() != 32768 || bench.Bench.Compaction == nil || bench.Bench.RunTimeoutSeconds != 1200 || bench.Bench.Repair == nil || bench.Bench.Repair.WallSeconds != 600 {
		t.Fatalf("bench harness %s: think cap %d, compaction %v, run %d s, repair %+v", bench.Version, bench.ThinkCap(), bench.Bench.Compaction != nil, bench.Bench.RunTimeoutSeconds, bench.Bench.Repair)
	}
	bench.Version = old.Version
	if !reflect.DeepEqual(old, bench) {
		t.Fatal("the bench harness must be 0.3.2-dev's settings under the 0.3.3-dev version")
	}
}
