package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// on035 is a 0.3.5-dev run of o: on034's run (0.3.4-dev's rules and engine) with a run limit
// of runLimit seconds and, on a challenge without context_window, the 0.3.5-dev window of
// 65,536 tokens with max_total_tokens scaled to match. o.start overrides as in on032.
func on035(o benchOpts, runLimit int) benchOpts {
	rules := rules034()
	rules["run_timeout_seconds"] = runLimit
	start := map[string]any{"bench_rules": rules}
	if o.challenge != "" && o.challenge != "abc-001" {
		start["num_ctx"] = 65536
		start["caps"] = map[string]any{"max_turns": 30, "max_model_requests_per_turn": 25, "max_total_tokens": 1600000, "command_timeout_seconds": 120}
	}
	for k, v := range o.start {
		start[k] = v
	}
	o.start = start
	o = on034(o)
	o.harness = "0.3.5-dev"
	return o
}

// publishPlain publishes a challenge id with the harness's own settings plus extra yaml lines.
func publishPlain(t *testing.T, env *benchEnv, id, extra string) {
	t.Helper()
	source := fixtureChallenge(t)
	yaml := "id: " + id + "\ntitle: Fix it " + id + "\ndifficulty: easy\ndescription: description.md\nnode_version: 22.20.0\nallowed_paths: [src/]\nfeatured_model: qwen3:4b-instruct\nharness_version: 0.1.0-dev\n" + extra
	if e := os.WriteFile(filepath.Join(source, "challenge.yaml"), []byte(yaml), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := publishChallenge(context.Background(), env.c, env.db, source, func(context.Context, string, string, string) error { return nil }); e != nil {
		t.Fatal(e)
	}
}

// Harness 0.3.5-dev is 0.3.4-dev's rules and engine with a 65,536-token base window
// (max_total_tokens scaled to match) and a table of per-challenge run limits.
func TestBench035IsBench034WithWindowAndRunLimits(t *testing.T) {
	r := benchHarnesses["0.3.5-dev"]
	if want := map[string]int64{"dart-002": 2400, "decompile-003": 2400, "go-002": 2400, "go-003": 2400}; !reflect.DeepEqual(r.RunTimeoutOverrides, want) {
		t.Fatalf("0.3.5-dev run limits %v, want %v", r.RunTimeoutOverrides, want)
	}
	r.RunTimeoutOverrides = nil
	if !reflect.DeepEqual(r, benchRules034) || benchEngines["0.3.5-dev"] != "0.40.22" || benchRules034.RunTimeoutOverrides != nil {
		t.Fatal("0.3.5-dev's rules (but the run limit table) or engine are not 0.3.4-dev's")
	}
	b34, b35 := harnessBases["0.3.4-dev"], harnessBases["0.3.5-dev"]
	if b35.NumCtx != 65536 || b35.MaxTotalTokens != b34.MaxTotalTokens*65536/b34.NumCtx {
		t.Fatalf("0.3.5-dev base %+v", b35)
	}
	b35.NumCtx, b35.MaxTotalTokens = b34.NumCtx, b34.MaxTotalTokens
	if b35 != b34 {
		t.Fatalf("0.3.5-dev base settings other than the window differ: %+v vs %+v", harnessBases["0.3.5-dev"], b34)
	}
	b, err := os.ReadFile(filepath.Join("..", "cli", "internal", "harness", "configs", "0.3.5-dev.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Bench struct {
			RunTimeoutSeconds   int64            `json:"run_timeout_seconds"`
			RunTimeoutOverrides map[string]int64 `json:"run_timeout_overrides"`
		} `json:"bench"`
	}
	if err := json.Unmarshal(b, &cfg); err != nil || cfg.Bench.RunTimeoutSeconds != 1200 || !reflect.DeepEqual(cfg.Bench.RunTimeoutOverrides, benchRules035.RunTimeoutOverrides) {
		t.Fatalf("CLI 0.3.5-dev run limits %+v (%v), want the server's %v", cfg.Bench, err, benchRules035.RunTimeoutOverrides)
	}
	if !versionLess("0.3.4-dev", "0.3.5-dev") || !versionLess("0.3.5-dev", newestBenchHarness()) {
		t.Fatalf("order: newest %q", newestBenchHarness())
	}
	for _, tc := range []struct {
		id   string
		own  int64
		want int64
	}{{"decompile-003", 0, 2400}, {"go-003", 0, 2400}, {"dart-002", 0, 2400}, {"go-002", 0, 2400}, {"go-001", 0, 1200}, {"ruby-001", 0, 1200}, {"decompile-003", 1800, 1800}, {"go-001", 1800, 1800}} {
		if got := benchRules035.runLimit(tc.id, tc.own); got != tc.want {
			t.Errorf("0.3.5-dev %s own %d: %d, want %d", tc.id, tc.own, got, tc.want)
		}
		if got := benchRules034.runLimit(tc.id, tc.own); got != 1200 {
			t.Errorf("0.3.4-dev %s own %d: %d, want 1200", tc.id, tc.own, got)
		}
	}
}

// The server takes a 0.3.5-dev run only with the run limit and window the CLI applies to its
// challenge, and a 0.3.4-dev run keeps 1200 seconds and 16,384 tokens.
func TestBench035RunLimitAndWindowAreChecked(t *testing.T) {
	env := newBenchEnv(t)
	publishPlain(t, env, "decompile-003", "")
	publishPlain(t, env, "go-001", "")
	publishPlain(t, env, "go-003", "run_timeout_seconds: 1800\n")
	publishPlain(t, env, "webdev-001", "")
	publishPlain(t, env, "ruby-001", "")
	patch := []byte(fixPatch)
	env.bench(env.alice, on035(benchOpts{challenge: "decompile-003"}, 2400))
	env.bench(env.alice, on035(benchOpts{challenge: "ruby-001"}, 1200))
	env.bench(env.alice, on035(benchOpts{challenge: "go-001"}, 1200))
	env.bench(env.alice, on035(benchOpts{challenge: "go-003"}, 1800))
	env.bench(env.alice, on035(benchOpts{challenge: "webdev-001"}, 1200))
	env.bench(env.alice, on035(benchOpts{}, 1200))
	env.bench(env.alice, on034(benchOpts{challenge: "decompile-003"}))
	env.bench(env.alice, on034(benchOpts{challenge: "webdev-001"}))
	old16K := map[string]any{"num_ctx": 16384, "caps": map[string]any{"max_turns": 30, "max_model_requests_per_turn": 25, "max_total_tokens": 400000, "command_timeout_seconds": 120}}
	with34 := func(limit int) map[string]any {
		rules := rules034()
		rules["run_timeout_seconds"] = limit
		return map[string]any{"bench_rules": rules}
	}
	for _, tc := range []struct {
		name string
		o    benchOpts
		want string
	}{
		{"0.3.5-dev decompile-003 at 1200", on035(benchOpts{challenge: "decompile-003"}, 1200), "run_timeout_seconds 1200, but 2400 for this challenge"},
		{"0.3.5-dev go-001 at 2400", on035(benchOpts{challenge: "go-001"}, 2400), "run_timeout_seconds 2400, but 1200 for this challenge"},
		{"0.3.5-dev go-003 (own 1800) at 2400", on035(benchOpts{challenge: "go-003"}, 2400), "run_timeout_seconds 2400, but 1800 for this challenge"},
		{"0.3.5-dev ruby-001 at 1800", on035(benchOpts{challenge: "ruby-001"}, 1800), "run_timeout_seconds 1800, but 1200 for this challenge"},
		{"0.3.5-dev webdev-001 at 16384", on035(benchOpts{challenge: "webdev-001", start: old16K}, 1200), "num_ctx 16384"},
		{"0.3.4-dev decompile-003 at 2400", on034(benchOpts{challenge: "decompile-003", start: with34(2400)}), "run_timeout_seconds 2400, but 1200 for this challenge"},
		{"0.3.4-dev go-003 (own 1800) at 1800", on034(benchOpts{challenge: "go-003", start: with34(1800)}), "run_timeout_seconds 1800, but 1200 for this challenge"},
		{"0.3.4-dev webdev-001 at 65536", on034(benchOpts{challenge: "webdev-001", start: map[string]any{"num_ctx": 65536, "caps": map[string]any{"max_turns": 30, "max_model_requests_per_turn": 25, "max_total_tokens": 1600000, "command_timeout_seconds": 120}}}), "num_ctx 65536"},
	} {
		status, v := env.post(env.alice, tc.o.challenge, benchTrace(tc.o), patch, "bench", "1")
		failure, _ := v["error"].(map[string]any)
		message, _ := failure["message"].(string)
		if status != 400 || failure["code"] != "invalid_bench_run" || !strings.Contains(message, tc.want) {
			t.Errorf("%s: %d %v, want invalid_bench_run with %q", tc.name, status, v, tc.want)
		}
	}
	// The model page shows each run's own window: 16K for the 0.3.4-dev webdev-001 run, 64K
	// for the 0.3.5-dev one.
	a := &app{c: env.c, db: env.db}
	if f, e := a.modelFacts("qwen3:8b"); e != nil || f.Context != "16K to 64K tokens" {
		t.Fatalf("model page context window: %q, %v", f.Context, e)
	}
	if _, e := env.db.Exec("DELETE FROM runs WHERE harness_version='0.3.4-dev'"); e != nil {
		t.Fatal(e)
	}
	if f, e := a.modelFacts("qwen3:8b"); e != nil || f.Context != "64K tokens" {
		t.Fatalf("model page context window, 0.3.5-dev runs only: %q, %v", f.Context, e)
	}
}

// A published challenge.yaml may set run_timeout_seconds only to 1200, 1800 or 2400 (0 means
// the harness's own).
func TestPublishRunTimeoutSeconds(t *testing.T) {
	env := newBenchEnv(t)
	for i, v := range []string{"0", "1200", "1800", "2400"} {
		publishPlain(t, env, "ok-00"+string(rune('1'+i)), "run_timeout_seconds: "+v+"\n")
	}
	for _, bad := range []string{"900", "3000", "-1", "20m"} {
		source := fixtureChallenge(t)
		yaml := "id: bad-001\ntitle: Fix it\ndifficulty: easy\ndescription: description.md\nnode_version: 22.20.0\nallowed_paths: [src/]\nharness_version: 0.1.0-dev\nrun_timeout_seconds: " + bad + "\n"
		if e := os.WriteFile(filepath.Join(source, "challenge.yaml"), []byte(yaml), 0600); e != nil {
			t.Fatal(e)
		}
		if _, e := publishChallenge(context.Background(), env.c, env.db, source, func(context.Context, string, string, string) error { return nil }); e == nil || !strings.Contains(e.Error(), "run_timeout_seconds") {
			t.Errorf("run_timeout_seconds %s: %v, want a run_timeout_seconds error", bad, e)
		}
	}
}
