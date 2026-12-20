package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// on036 is a 0.3.6-dev run of o: on035's run (0.3.5-dev's rules, engine and window) with a
// run limit of runLimit seconds.
func on036(o benchOpts, runLimit int) benchOpts {
	o = on035(o, runLimit)
	o.harness = "0.3.6-dev"
	return o
}

// Harness 0.3.6-dev is 0.3.5-dev's rules, engine and base settings with ruby-001: 1800 added
// to the run limit table (the 20/30/40 minute rule), and it is the newest bench harness.
func TestBench036IsBench035WithRuby001At1800(t *testing.T) {
	r := benchHarnesses["0.3.6-dev"]
	if want := map[string]int64{"dart-002": 2400, "decompile-003": 2400, "go-002": 2400, "go-003": 2400, "ruby-001": 1800}; !reflect.DeepEqual(r.RunTimeoutOverrides, want) {
		t.Fatalf("0.3.6-dev run limits %v, want %v", r.RunTimeoutOverrides, want)
	}
	if want := map[string]int64{"dart-002": 2400, "decompile-003": 2400, "go-002": 2400, "go-003": 2400}; !reflect.DeepEqual(benchRules035.RunTimeoutOverrides, want) {
		t.Fatalf("0.3.5-dev run limits changed: %v", benchRules035.RunTimeoutOverrides)
	}
	r.RunTimeoutOverrides = benchRules035.RunTimeoutOverrides
	if !reflect.DeepEqual(r, benchRules035) || benchEngines["0.3.6-dev"] != "0.40.22" || harnessBases["0.3.6-dev"] != harnessBases["0.3.5-dev"] {
		t.Fatal("0.3.6-dev's rules (but the run limit table), engine or base settings are not 0.3.5-dev's")
	}
	b, err := os.ReadFile(filepath.Join("..", "cli", "internal", "harness", "configs", "0.3.6-dev.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Bench struct {
			RunTimeoutSeconds   int64            `json:"run_timeout_seconds"`
			RunTimeoutOverrides map[string]int64 `json:"run_timeout_overrides"`
		} `json:"bench"`
	}
	if err := json.Unmarshal(b, &cfg); err != nil || cfg.Bench.RunTimeoutSeconds != 1200 || !reflect.DeepEqual(cfg.Bench.RunTimeoutOverrides, benchRules036.RunTimeoutOverrides) {
		t.Fatalf("CLI 0.3.6-dev run limits %+v (%v), want the server's %v", cfg.Bench, err, benchRules036.RunTimeoutOverrides)
	}
	if !versionLess("0.3.5-dev", "0.3.6-dev") || newestBenchHarness() != "0.3.6-dev" || challengeWindow(0) != 65536 {
		t.Fatalf("order: newest %q, window %d", newestBenchHarness(), challengeWindow(0))
	}
	for _, tc := range []struct {
		id         string
		own        int64
		want, w035 int64
	}{
		{"ruby-001", 0, 1800, 1200},
		{"decompile-003", 0, 2400, 2400},
		{"go-003", 0, 2400, 2400},
		{"dart-002", 0, 2400, 2400},
		{"go-002", 0, 2400, 2400},
		{"go-001", 0, 1200, 1200},
		{"ruby-002", 0, 1200, 1200},
		{"ruby-001", 1200, 1200, 1200},
		{"ruby-001", 2400, 2400, 2400},
		{"go-001", 1800, 1800, 1800},
	} {
		if got := benchRules036.runLimit(tc.id, tc.own); got != tc.want {
			t.Errorf("0.3.6-dev %s own %d: %d, want %d", tc.id, tc.own, got, tc.want)
		}
		if got := benchRules035.runLimit(tc.id, tc.own); got != tc.w035 {
			t.Errorf("0.3.5-dev %s own %d: %d, want %d", tc.id, tc.own, got, tc.w035)
		}
	}
}

// The server takes a 0.3.6-dev run of ruby-001 with the 1800 s limit and refuses one that
// reports more (or the 0.3.5-dev 1200); the hard four keep 2400 and the others 1200, and a
// 0.3.5-dev run of ruby-001 is still taken only at 1200.
func TestBench036RunLimitIsChecked(t *testing.T) {
	env := newBenchEnv(t)
	publishPlain(t, env, "ruby-001", "")
	publishPlain(t, env, "decompile-003", "")
	publishPlain(t, env, "go-001", "")
	publishPlain(t, env, "go-003", "run_timeout_seconds: 1800\n")
	patch := []byte(fixPatch)
	env.bench(env.alice, on036(benchOpts{challenge: "ruby-001"}, 1800))
	env.bench(env.alice, on036(benchOpts{challenge: "decompile-003"}, 2400))
	env.bench(env.alice, on036(benchOpts{challenge: "go-001"}, 1200))
	env.bench(env.alice, on036(benchOpts{challenge: "go-003"}, 1800))
	env.bench(env.alice, on036(benchOpts{}, 1200))
	env.bench(env.alice, on035(benchOpts{challenge: "ruby-001"}, 1200))
	for _, tc := range []struct {
		name string
		o    benchOpts
		want string
	}{
		{"0.3.6-dev ruby-001 at 2400", on036(benchOpts{challenge: "ruby-001"}, 2400), "run_timeout_seconds 2400, but 1800 for this challenge"},
		{"0.3.6-dev ruby-001 at 1200", on036(benchOpts{challenge: "ruby-001"}, 1200), "run_timeout_seconds 1200, but 1800 for this challenge"},
		{"0.3.6-dev decompile-003 at 1800", on036(benchOpts{challenge: "decompile-003"}, 1800), "run_timeout_seconds 1800, but 2400 for this challenge"},
		{"0.3.6-dev go-001 at 1800", on036(benchOpts{challenge: "go-001"}, 1800), "run_timeout_seconds 1800, but 1200 for this challenge"},
		{"0.3.6-dev go-003 (own 1800) at 2400", on036(benchOpts{challenge: "go-003"}, 2400), "run_timeout_seconds 2400, but 1800 for this challenge"},
		{"0.3.5-dev ruby-001 at 1800", on035(benchOpts{challenge: "ruby-001"}, 1800), "run_timeout_seconds 1800, but 1200 for this challenge"},
	} {
		status, v := env.post(env.alice, tc.o.challenge, benchTrace(tc.o), patch, "bench", "1")
		failure, _ := v["error"].(map[string]any)
		message, _ := failure["message"].(string)
		if status != 400 || failure["code"] != "invalid_bench_run" || !strings.Contains(message, tc.want) {
			t.Errorf("%s: %d %v, want invalid_bench_run with %q", tc.name, status, v, tc.want)
		}
	}
	var n int
	if e := env.db.QueryRow(`SELECT count(*) FROM runs WHERE harness_version='0.3.6-dev' AND challenge_id='ruby-001'`).Scan(&n); e != nil || n != 1 {
		t.Fatalf("0.3.6-dev ruby-001 runs: %d, %v", n, e)
	}
}
