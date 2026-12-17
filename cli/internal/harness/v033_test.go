package harness

import (
	"reflect"
	"testing"
)

// 0.3.3-dev is 0.3.2-dev's settings on the managed engine Ollama v0.40.22, except that a model
// request has no time limit of its own (request_timeout_seconds 0, owner 2026-12-16): only the
// version and that limit differ, so every other 0.3.2-dev rule (thinking cap, compaction, run
// limit, repair round, prompts, presets) holds for it, and 0.3.2-dev itself is unchanged.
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
	if was.Bench.RequestTimeoutSeconds != 800 || now.Bench.RequestTimeoutSeconds != 0 {
		t.Fatalf("request limits %d s (0.3.2-dev) and %d s (0.3.3-dev), want 800 and 0", was.Bench.RequestTimeoutSeconds, now.Bench.RequestTimeoutSeconds)
	}
	now.Version, now.Bench.RequestTimeoutSeconds = was.Version, was.Bench.RequestTimeoutSeconds
	if !reflect.DeepEqual(was, now) {
		t.Fatal("0.3.3-dev must keep 0.3.2-dev's settings but the request limit")
	}
	old, err := ForChallenge("0.3.2-dev", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	bench, err := ForBench(Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if bench.Version != "0.3.3-dev" || bench.ThinkCap() != 32768 || bench.Bench.Compaction == nil || bench.Bench.RunTimeoutSeconds != 1200 || bench.Bench.RequestTimeoutSeconds != 0 || bench.Bench.Repair == nil || bench.Bench.Repair.WallSeconds != 600 {
		t.Fatalf("bench harness %s: think cap %d, compaction %v, run %d s, request %d s, repair %+v", bench.Version, bench.ThinkCap(), bench.Bench.Compaction != nil, bench.Bench.RunTimeoutSeconds, bench.Bench.RequestTimeoutSeconds, bench.Bench.Repair)
	}
	bench.Version, bench.Bench.RequestTimeoutSeconds = old.Version, old.Bench.RequestTimeoutSeconds
	if !reflect.DeepEqual(old, bench) {
		t.Fatal("the bench harness must be 0.3.2-dev's settings, but the request limit, under the 0.3.3-dev version")
	}
}
