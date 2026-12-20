package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"testing"
)

// 0.3.4-dev is frozen: its config file is byte for byte the one runs were scored on (f149e51).
func TestBench034ConfigIsFrozen(t *testing.T) {
	b, err := configs.ReadFile("configs/0.3.4-dev.json")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != "c3ca57c5ca4032a03319590d46c6363fa1716f061aaa957c0b0f1ed89d4a0426" {
		t.Fatalf("0.3.4-dev.json changed: sha256 %s", got)
	}
}

// 0.3.5-dev's config file is 0.3.4-dev's with only the version, the window (num_ctx and
// max_total_tokens, scaled together) and the run limit table changed.
func TestBench035ChangesOnlyWindowAndRunLimits(t *testing.T) {
	c, err := ForBenchVersion("0.3.5-dev", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if c.Version != "0.3.5-dev" || c.NumCtx != 65536 || c.Caps.MaxTotalTokens != 1600000 || c.Bench.RunTimeoutSeconds != 1200 {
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
	was, now := raw("0.3.4-dev"), raw("0.3.5-dev")
	table := now["bench"].(map[string]any)["run_timeout_overrides"]
	want := map[string]any{"decompile-003": float64(2400), "go-003": float64(2400), "dart-002": float64(2400), "go-002": float64(2400)}
	if !reflect.DeepEqual(table, want) {
		t.Fatalf("run_timeout_overrides %v", table)
	}
	if now["num_ctx"] != float64(65536) || now["caps"].(map[string]any)["max_total_tokens"] != float64(1600000) {
		t.Fatalf("0.3.5-dev window %v, caps %v", now["num_ctx"], now["caps"])
	}
	delete(now["bench"].(map[string]any), "run_timeout_overrides")
	now["version"], now["num_ctx"] = was["version"], was["num_ctx"]
	now["caps"].(map[string]any)["max_total_tokens"] = was["caps"].(map[string]any)["max_total_tokens"]
	if !reflect.DeepEqual(was, now) {
		t.Fatal("0.3.5-dev must keep every 0.3.4-dev setting but the version, the window and the run limit table")
	}
}

// A 0.3.5-dev run of a challenge with context_window 65536, and of one with none, gets
// exactly the effective settings a 0.3.4-dev run with context_window 65536 got: every field
// is compared but the version and the run limit table.
func TestBench035At64KEqualsBench034At64K(t *testing.T) {
	old, err := ForBenchVersion("0.3.4-dev", Overrides{ContextWindow: 65536})
	if err != nil {
		t.Fatal(err)
	}
	if old.NumCtx != 65536 || old.Caps.MaxTotalTokens != 1600000 {
		t.Fatalf("0.3.4-dev at 64K: num_ctx %d, max_total_tokens %d", old.NumCtx, old.Caps.MaxTotalTokens)
	}
	fields := func(c Config) map[string]any {
		b, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	want := fields(old)
	for name, o := range map[string]Overrides{"context_window 65536": {ContextWindow: 65536, ID: "webdev-001"}, "no context_window": {ID: "webdev-001"}} {
		c, err := ForBenchVersion("0.3.5-dev", o)
		if err != nil {
			t.Fatal(err)
		}
		if c.Version != "0.3.5-dev" || c.Bench.RunTimeoutOverrides == nil {
			t.Fatalf("%s: harness %s, table %v", name, c.Version, c.Bench.RunTimeoutOverrides)
		}
		c.Version, c.Bench.RunTimeoutOverrides = old.Version, nil
		got := fields(c)
		for k := range want {
			if !reflect.DeepEqual(got[k], want[k]) {
				t.Errorf("%s: %s is %v, 0.3.4-dev at 64K has %v", name, k, got[k], want[k])
			}
		}
		for k := range got {
			if _, ok := want[k]; !ok {
				t.Errorf("%s: extra field %s", name, k)
			}
		}
		if !reflect.DeepEqual(c, old) {
			t.Errorf("%s: the effective config differs from 0.3.4-dev at 64K", name)
		}
	}
}

// The run limit of a 0.3.5-dev run: the challenge's own run_timeout_seconds, else the
// harness table's entry for its id (2400 for the four long challenges), else 1200, so
// ruby-001 has 1200 (its 1800 comes with 0.3.6-dev). A 0.3.4-dev run keeps 1200 whatever
// the challenge says.
func TestBench035RunLimitPerChallenge(t *testing.T) {
	for _, tc := range []struct {
		version string
		id      string
		own     int
		want    int
	}{
		{"0.3.5-dev", "decompile-003", 0, 2400},
		{"0.3.5-dev", "go-003", 0, 2400},
		{"0.3.5-dev", "dart-002", 0, 2400},
		{"0.3.5-dev", "go-002", 0, 2400},
		{"0.3.5-dev", "go-001", 0, 1200},
		{"0.3.5-dev", "webdev-001", 0, 1200},
		{"0.3.5-dev", "ruby-001", 0, 1200},
		{"0.3.5-dev", "", 0, 1200},
		{"0.3.5-dev", "go-001", 1800, 1800},
		{"0.3.5-dev", "go-001", 2400, 2400},
		{"0.3.5-dev", "decompile-003", 1200, 1200},
		{"0.3.5-dev", "decompile-003", 1800, 1800},
		{"0.3.4-dev", "decompile-003", 0, 1200},
		{"0.3.4-dev", "go-001", 1800, 1200},
		{"0.3.3-dev", "go-002", 2400, 1200},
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
