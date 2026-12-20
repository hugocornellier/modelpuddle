package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"testing"
)

// 0.3.5-dev is frozen: its config file is byte for byte the one runs were scored on (538f00b).
func TestBench035ConfigIsFrozen(t *testing.T) {
	b, err := configs.ReadFile("configs/0.3.5-dev.json")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != "d697711cff00bcc9cf923e45b9c1b8fcfdc697ec8754026f75268fe9d6d523fb" {
		t.Fatalf("0.3.5-dev.json changed: sha256 %s", got)
	}
}

// 0.3.6-dev is the bench harness; its config file is 0.3.5-dev's with only the version
// changed and ruby-001: 1800 added to the run limit table.
func TestBench036ChangesOnlyTheRunLimitTable(t *testing.T) {
	c, err := ForBench(Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if BenchVersion != "0.3.6-dev" || c.Version != "0.3.6-dev" || c.NumCtx != 65536 || c.Caps.MaxTotalTokens != 1600000 || c.Bench.RunTimeoutSeconds != 1200 {
		t.Fatalf("bench harness %s: num_ctx %d, max_total_tokens %d, run limit %d", c.Version, c.NumCtx, c.Caps.MaxTotalTokens, c.Bench.RunTimeoutSeconds)
	}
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
	was, now := raw("0.3.5-dev"), raw("0.3.6-dev")
	table := now["bench"].(map[string]any)["run_timeout_overrides"].(map[string]any)
	want := map[string]any{"decompile-003": float64(2400), "go-003": float64(2400), "dart-002": float64(2400), "go-002": float64(2400), "ruby-001": float64(1800)}
	if !reflect.DeepEqual(table, want) {
		t.Fatalf("run_timeout_overrides %v", table)
	}
	delete(table, "ruby-001")
	now["version"] = was["version"]
	if !reflect.DeepEqual(was, now) {
		t.Fatal("0.3.6-dev must keep every 0.3.5-dev setting but the version and the ruby-001 table entry")
	}
}

// A 0.3.6-dev run gets exactly the effective settings a 0.3.5-dev run of the same challenge
// got, with or without context_window, but the version, the table and (for ruby-001 only)
// the run limit.
func TestBench036EqualsBench035ButRuby001(t *testing.T) {
	for _, o := range []Overrides{{ID: "webdev-001"}, {ID: "webdev-001", ContextWindow: 16384}, {ID: "decompile-003"}, {ID: "go-001", RunTimeoutSeconds: 2400}, {ID: "ruby-001"}, {ID: "ruby-001", ContextWindow: 32768}} {
		old, err := ForBenchVersion("0.3.5-dev", o)
		if err != nil {
			t.Fatal(err)
		}
		c, err := ForBench(o)
		if err != nil {
			t.Fatal(err)
		}
		if c.Version != "0.3.6-dev" || c.Bench.RunTimeoutOverrides["ruby-001"] != 1800 {
			t.Fatalf("%+v: harness %s, table %v", o, c.Version, c.Bench.RunTimeoutOverrides)
		}
		wantLimit := old.Bench.RunTimeoutSeconds
		if o.ID == "ruby-001" {
			wantLimit = 1800
		}
		if c.Bench.RunTimeoutSeconds != wantLimit {
			t.Errorf("%+v: run limit %d, want %d", o, c.Bench.RunTimeoutSeconds, wantLimit)
		}
		c.Version, c.Bench.RunTimeoutOverrides, c.Bench.RunTimeoutSeconds = old.Version, old.Bench.RunTimeoutOverrides, old.Bench.RunTimeoutSeconds
		if !reflect.DeepEqual(c, old) {
			t.Errorf("%+v: the effective config differs from 0.3.5-dev's", o)
		}
	}
}

// The run limit of a 0.3.6-dev run: the challenge's own run_timeout_seconds, else the
// harness table's entry for its id (2400 for the four hard challenges, 1800 for ruby-001),
// else 1200. 0.3.5-dev keeps ruby-001 at 1200.
func TestBench036RunLimitPerChallenge(t *testing.T) {
	for _, tc := range []struct {
		version string
		id      string
		own     int
		want    int
	}{
		{"0.3.6-dev", "ruby-001", 0, 1800},
		{"0.3.6-dev", "decompile-003", 0, 2400},
		{"0.3.6-dev", "go-003", 0, 2400},
		{"0.3.6-dev", "dart-002", 0, 2400},
		{"0.3.6-dev", "go-002", 0, 2400},
		{"0.3.6-dev", "go-001", 0, 1200},
		{"0.3.6-dev", "webdev-001", 0, 1200},
		{"0.3.6-dev", "ruby-002", 0, 1200},
		{"0.3.6-dev", "", 0, 1200},
		{"0.3.6-dev", "go-001", 1800, 1800},
		{"0.3.6-dev", "go-001", 2400, 2400},
		{"0.3.6-dev", "ruby-001", 1200, 1200},
		{"0.3.6-dev", "ruby-001", 2400, 2400},
		{"0.3.6-dev", "decompile-003", 1800, 1800},
		{"0.3.5-dev", "ruby-001", 0, 1200},
		{"0.3.5-dev", "decompile-003", 0, 2400},
		{"0.3.4-dev", "ruby-001", 0, 1200},
	} {
		c, err := ForBenchVersion(tc.version, Overrides{ID: tc.id, RunTimeoutSeconds: tc.own})
		if err != nil {
			t.Fatal(err)
		}
		if c.Bench.RunTimeoutSeconds != tc.want || c.Bench.RunLimit(tc.id, tc.own) != tc.want {
			t.Errorf("%s %s (own %d): run limit %d, want %d", tc.version, tc.id, tc.own, c.Bench.RunTimeoutSeconds, tc.want)
		}
		if c.Bench.Repair == nil || c.Bench.Repair.WallSeconds != 600 {
			t.Errorf("%s %s: repair round %+v, want 600 s", tc.version, tc.id, c.Bench.Repair)
		}
	}
}
