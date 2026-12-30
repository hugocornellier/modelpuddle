package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// rules033 are the bench_rules a 0.3.3-dev run reports: 0.3.2-dev's with no request limit
// (request_timeout_seconds 0).
func rules033() map[string]any {
	rules := rules032()
	rules["request_timeout_seconds"] = 0
	return rules
}

// on033 is a 0.3.3-dev run of o: on032's run (0.3.2-dev's reply cap and records, and its rules
// with no request limit) on the engine 0.3.3-dev pins, Ollama 0.40.22. o.start overrides as in
// on032.
func on033(o benchOpts) benchOpts {
	start := map[string]any{"engine_version": "0.40.22", "bench_rules": rules033()}
	for k, v := range o.start {
		start[k] = v
	}
	o.start = start
	o = on032(o)
	o.harness = "0.3.3-dev"
	return o
}

// Harness 0.3.3-dev is 0.3.2-dev's rules on engine Ollama 0.40.22: the server takes its runs,
// compactions and thinking replies included, only when run.start says they ran there, and a
// 0.3.2-dev run must still say it ran on 0.40.21.
func TestBench033NeedsItsEngine(t *testing.T) {
	env := newBenchEnv(t)
	id := env.bench(env.alice, on033(benchOpts{late: fourCompactions()}))
	page := env.get("/r/" + id)
	for _, want := range []string{"0.3.3-dev", "0.40.22", "Context compaction 1: the conversation reached 59,500 tokens"} {
		if !strings.Contains(page, want) {
			t.Errorf("the 0.3.3-dev run page lacks %q", want)
		}
	}
	env.bench(env.alice, on033(benchOpts{think: true, late: []map[string]any{{"event": "llm.response", "text": "x", "thinking": "hmm", "prompt_eval_count": 1200, "eval_count": 20000, "prompt_eval_duration_ms": 1, "eval_duration_ms": 1}}}))
	env.bench(env.alice, on032(benchOpts{}))
	for _, tc := range []struct {
		name string
		o    benchOpts
		want string
	}{
		{"0.3.3-dev on 0.40.21", on033(benchOpts{start: map[string]any{"engine_version": "0.40.21"}}), `harness 0.3.3-dev runs on engine 0.40.22, but engine_version is "0.40.21"`},
		{"0.3.2-dev on 0.40.22", on032(benchOpts{start: map[string]any{"engine_version": "0.40.22"}}), `harness 0.3.2-dev runs on engine 0.40.21, but engine_version is "0.40.22"`},
		{"0.3.3-dev with no engine_version", on033(benchOpts{start: map[string]any{"engine_version": nil}}), `harness 0.3.3-dev runs on engine 0.40.22, but engine_version is ""`},
		{"0.3.3-dev with a v", on033(benchOpts{start: map[string]any{"engine_version": "v0.40.22"}}), `but engine_version is "v0.40.22"`},
		{"0.3.3-dev with 0.3.1-dev's rules", on033(benchOpts{start: map[string]any{"bench_rules": rules031()}}), "bench_rules do not match"},
		{"0.3.3-dev with the 8,192 thinking cap", on033(benchOpts{think: true, start: map[string]any{"reply_cap": 8192}}), "reply_cap"},
	} {
		status, v := env.post(env.alice, "abc-001", benchTrace(tc.o), tc.o.patch, "bench", "1")
		failure, _ := v["error"].(map[string]any)
		message, _ := failure["message"].(string)
		if status != 400 || failure["code"] != "invalid_bench_run" || !strings.Contains(message, tc.want) {
			t.Errorf("%s: %d %v, want invalid_bench_run with %q", tc.name, status, v, tc.want)
		}
	}
}

// 0.3.3-dev has 0.3.2-dev's rules (but the request limit), base settings and CLI config
// (thinking cap and compaction), and orders after it: it is the newest harness, the floor and
// rank put it after 0.3.2-dev, and the presets (and so the current preset shas) are 0.3.2-dev's.
func TestBench033OrdersAfter032(t *testing.T) {
	r := benchHarnesses["0.3.3-dev"]
	if r.RequestTimeoutSeconds != 0 || benchHarnesses["0.3.2-dev"].RequestTimeoutSeconds != 800 {
		t.Fatalf("request limits: 0.3.2-dev %d s, 0.3.3-dev %d s; want 800 and 0", benchHarnesses["0.3.2-dev"].RequestTimeoutSeconds, r.RequestTimeoutSeconds)
	}
	r.RequestTimeoutSeconds = benchRules032.RequestTimeoutSeconds
	if !reflect.DeepEqual(r, benchRules032) || harnessBases["0.3.3-dev"] != harnessBases["0.3.2-dev"] {
		t.Fatal("0.3.3-dev's rules (but the request limit) or base settings are not 0.3.2-dev's")
	}
	if benchEngines["0.3.3-dev"] != "0.40.22" || benchEngines["0.3.2-dev"] != "0.40.21" {
		t.Fatalf("engines: 0.3.2-dev %q, 0.3.3-dev %q", benchEngines["0.3.2-dev"], benchEngines["0.3.3-dev"])
	}
	if !versionLess("0.3.2-dev", "0.3.3-dev") || versionLess("0.3.3-dev", "0.3.2-dev") || newestBenchHarness() != "0.3.8-dev" {
		t.Fatalf("order: newest %q", newestBenchHarness())
	}
	if rank := harnessRank("h"); !strings.Contains(rank, " WHEN '0.3.2-dev' THEN 9 WHEN '0.3.3-dev' THEN 10 WHEN '0.3.4-dev' THEN 11 WHEN '0.3.5-dev' THEN 12 WHEN '0.3.6-dev' THEN 13 WHEN '0.3.7-dev' THEN 14 WHEN '0.3.8-dev' THEN 15 ELSE 0 END)") {
		t.Fatalf("rank: %s", rank)
	}
	t.Cleanup(func() { benchFloor, benchFloorMode = "", "" })
	if e := setBenchFloor("0.3.2-dev", "strict"); e != nil || floorHarnesses() != "('0.3.2-dev','0.3.3-dev','0.3.4-dev','0.3.5-dev','0.3.6-dev','0.3.7-dev','0.3.8-dev')" {
		t.Fatalf("0.3.2-dev floor: %v %s", e, floorHarnesses())
	}
	if e := setBenchFloor("0.3.3-dev", "strict"); e != nil || floorHarnesses() != "('0.3.3-dev','0.3.4-dev','0.3.5-dev','0.3.6-dev','0.3.7-dev','0.3.8-dev')" {
		t.Fatalf("0.3.3-dev floor: %v %s", e, floorHarnesses())
	}
	b, err := os.ReadFile(filepath.Join("..", "cli", "internal", "harness", "configs", "0.3.3-dev.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Version       string `json:"version"`
		ThinkReplyCap int64  `json:"think_reply_cap"`
		Bench         struct {
			Compaction *compactionRules `json:"compaction"`
		} `json:"bench"`
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Version != "0.3.3-dev" || cfg.ThinkReplyCap != benchRules032.ThinkReplyCap || cfg.Bench.Compaction == nil || *cfg.Bench.Compaction != *benchRules032.Compaction {
		t.Fatalf("CLI 0.3.3-dev config: version %q, think_reply_cap %d, compaction %+v", cfg.Version, cfg.ThinkReplyCap, cfg.Bench.Compaction)
	}
}

// From 0.3.3-dev a model request has no time limit (owner, 2026-12-16): a 0.3.3-dev run must
// report request_timeout_seconds 0, so one from a CLI built before the change (800) is
// refused, and a 0.3.2-dev run must still report 800.
func TestBench033HasNoRequestLimit(t *testing.T) {
	env := newBenchEnv(t)
	with := func(rules map[string]any, request int) map[string]any {
		rules["request_timeout_seconds"] = request
		return map[string]any{"bench_rules": rules}
	}
	env.bench(env.alice, on033(benchOpts{start: with(rules033(), 0)}))
	env.bench(env.alice, on032(benchOpts{start: with(rules032(), 800)}))
	for _, tc := range []struct {
		name string
		o    benchOpts
	}{
		{"0.3.3-dev with the 800 s request limit", on033(benchOpts{start: with(rules033(), 800)})},
		{"0.3.2-dev with no request limit", on032(benchOpts{start: with(rules032(), 0)})},
		{"0.3.3-dev with no request_timeout_seconds", on033(benchOpts{start: map[string]any{"bench_rules": func() map[string]any { r := rules033(); delete(r, "request_timeout_seconds"); return r }()}})},
	} {
		status, v := env.post(env.alice, "abc-001", benchTrace(tc.o), tc.o.patch, "bench", "1")
		failure, _ := v["error"].(map[string]any)
		message, _ := failure["message"].(string)
		if status != 400 || failure["code"] != "invalid_bench_run" || !strings.Contains(message, "bench_rules do not match harness") {
			t.Errorf("%s: %d %v, want invalid_bench_run with bench_rules do not match harness", tc.name, status, v)
		}
	}
}

// With a floor at 0.3.2-dev, a seed rerun on 0.3.3-dev counts instead of its 0.3.2-dev run,
// and the 0.3.2-dev run's page says so: one run per seed, on the newer engine.
func TestBench033RunReplaces032RunOfItsSeed(t *testing.T) {
	env := newBenchEnv(t)
	floor(t, "0.3.2-dev", "strict")
	old := env.bench(env.alice, on032(benchOpts{model: "rerun", seed: 1}))
	env.bench(env.alice, on032(benchOpts{model: "rerun", seed: 2}))
	if rate := rateOf(benchRows(t, env.get("/c/abc-001?preset=minimal")), "rerun"); rate != "2/2" {
		t.Fatalf("before the rerun: %q, want 2/2", rate)
	}
	fresh := env.bench(env.alice, on033(benchOpts{model: "rerun", seed: 1}))
	if rate := rateOf(benchRows(t, env.get("/c/abc-001?preset=minimal")), "rerun"); rate != "2/2" {
		t.Fatalf("one seed rerun: %q, want 2/2 (seed 1 once)", rate)
	}
	if run := env.get("/r/" + old); !strings.Contains(run, "not counted: this seed was run again on harness 0.3.3-dev, and the boards count that run instead") {
		t.Fatal("the replaced 0.3.2-dev run's page has no note")
	}
	if run := env.get("/r/" + fresh); strings.Contains(run, "not counted") {
		t.Fatal("the 0.3.3-dev rerun says not counted")
	}
}
