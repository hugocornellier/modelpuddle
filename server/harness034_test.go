package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// rules034 are the bench_rules a 0.3.4-dev run reports: 0.3.3-dev's with the summary-first
// compaction block.
func rules034() map[string]any {
	rules := rules033()
	b, _ := json.Marshal(benchRules034.Compaction)
	var v map[string]any
	json.Unmarshal(b, &v)
	rules["compaction"] = v
	return rules
}

// on034 is a 0.3.4-dev run of o: on033's run with the 0.3.4-dev rules. o.start overrides as
// in on032.
func on034(o benchOpts) benchOpts {
	start := map[string]any{"bench_rules": rules034()}
	for k, v := range o.start {
		start[k] = v
	}
	o.start = start
	o = on033(o)
	o.harness = "0.3.4-dev"
	return o
}

// refresh034 are the summary-first fields of a context.compact event: one file refreshed,
// one left out, no tests part; extra overrides (nil deletes).
func refresh034(extra map[string]any) map[string]any {
	v := map[string]any{"prestubbed": 0, "refresh_files": []map[string]any{{"path": "src/a.ts", "bytes": 640}}, "refresh_omitted": []string{"package-lock.json"}, "refresh_bytes": 900, "refresh_tests": false}
	for k, x := range extra {
		v[k] = x
	}
	return v
}

// compact034 is compact with the summary-first fields (and summary_failed when the step is
// not summarize); extra as in compact.
func compact034(n int, trigger, step string, before int, extra map[string]any) map[string]any {
	fields := refresh034(nil)
	if step != "summarize" {
		fields["summary_failed"] = "cut"
	}
	for k, x := range extra {
		fields[k] = x
	}
	return compact(n, trigger, step, before, fields)
}

var notice034 = benchRules034.Compaction.noticeText(65536)

// summary034 is a summary reply's compaction under 0.3.4-dev: summary_bytes for its intro.
func summary034(n int, trigger string, before int, extra map[string]any) map[string]any {
	fields := map[string]any{"summary_bytes": len(benchRules034.Compaction.SummaryIntro + summaryText), "messages_dropped": 6}
	for k, x := range extra {
		fields[k] = x
	}
	return compact034(n, trigger, "summarize", before, fields)
}

// fourCompactions034 is a 0.3.4-dev run that compacts the most times the rules allow: a
// summary at the threshold (80%) with no stubbing before it, a summary with the oldest results
// stubbed to make room for it, a summary after a full reply was dropped (with the notice and
// the tests part), and a summary cut off that falls back to elide (after a summary reply,
// which 0.3.3-dev refuses) with nothing to refresh.
func fourCompactions034() []map[string]any {
	return []map[string]any{
		reply(52500, 100),
		summaryRequest(), summaryResponse(52000, 300, summaryText), summary034(1, "threshold", 52600, nil),
		reply(40000, 100),
		reply(53000, 100),
		summaryRequest(), summaryResponse(52000, 300, summaryText), summary034(2, "threshold", 53100, map[string]any{"prestubbed": 3, "stubbed": 0}),
		reply(41000, 100),
		fullReply(64000, 1536),
		summaryRequest(), summaryResponse(52000, 300, summaryText), summary034(3, "context_full", 65536, map[string]any{"notice": notice034, "refresh_tests": true}),
		reply(42000, 100),
		reply(54000, 100),
		summaryRequest(), summaryResponse(54000, 8192, "The task"), compact034(4, "threshold", "elide", 54100, map[string]any{"refresh_files": []any{}, "refresh_omitted": []any{}, "refresh_bytes": 0}),
		reply(30000, 100),
	}
}

// Harness 0.3.4-dev is 0.3.3-dev's rules, engine and base settings with the summary-first
// compaction block, the same as the CLI's config, and it orders after 0.3.3-dev.
func TestBench034OrdersAfter033(t *testing.T) {
	r := benchHarnesses["0.3.4-dev"]
	c := *r.Compaction
	r.Compaction = benchRules033.Compaction
	if !reflect.DeepEqual(r, benchRules033) || harnessBases["0.3.4-dev"] != harnessBases["0.3.3-dev"] || benchEngines["0.3.4-dev"] != "0.40.22" {
		t.Fatal("0.3.4-dev's rules (but compaction), base settings or engine are not 0.3.3-dev's")
	}
	if !c.SummaryFirst || c.ThresholdPercent != 80 || c.RefreshPercent != 25 || c.RefreshCeilingPercent != 65 || benchRules033.Compaction.SummaryFirst || benchRules033.Compaction.ThresholdPercent != 90 {
		t.Fatalf("0.3.4-dev compaction %+v", c)
	}
	if !versionLess("0.3.3-dev", "0.3.4-dev") || newestBenchHarness() != "0.3.8-dev" {
		t.Fatalf("order: newest %q", newestBenchHarness())
	}
	if rank := harnessRank("h"); !strings.Contains(rank, " WHEN '0.3.3-dev' THEN 10 WHEN '0.3.4-dev' THEN 11 WHEN '0.3.5-dev' THEN 12 WHEN '0.3.6-dev' THEN 13 WHEN '0.3.7-dev' THEN 14 WHEN '0.3.8-dev' THEN 15 ELSE 0 END)") {
		t.Fatalf("rank: %s", rank)
	}
	t.Cleanup(func() { benchFloor, benchFloorMode = "", "" })
	if e := setBenchFloor("0.3.3-dev", "strict"); e != nil || floorHarnesses() != "('0.3.3-dev','0.3.4-dev','0.3.5-dev','0.3.6-dev','0.3.7-dev','0.3.8-dev')" {
		t.Fatalf("0.3.3-dev floor: %v %s", e, floorHarnesses())
	}
	b, err := os.ReadFile(filepath.Join("..", "cli", "internal", "harness", "configs", "0.3.4-dev.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Version       string `json:"version"`
		ThinkReplyCap int64  `json:"think_reply_cap"`
		Bench         struct {
			Compaction json.RawMessage `json:"compaction"`
		} `json:"bench"`
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	var got compactionRules
	dec := json.NewDecoder(bytes.NewReader(cfg.Bench.Compaction))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&got); err != nil || cfg.Version != "0.3.4-dev" || cfg.ThinkReplyCap != benchRules034.ThinkReplyCap || got != c {
		t.Fatalf("CLI 0.3.4-dev config: %v, version %q, compaction %+v", err, cfg.Version, got)
	}
}

// The server takes a 0.3.4-dev run with its own compaction block and summary-first
// compactions, and refuses the blocks and the fields of one harness on the other.
func TestBench034Compaction(t *testing.T) {
	env := newBenchEnv(t)
	id := env.bench(env.alice, on034(benchOpts{late: fourCompactions034()}))
	page := env.get("/r/" + id)
	for _, want := range []string{"0.3.4-dev", "Context compaction 1: the conversation reached 52,600 tokens, so the model summarized the older conversation", "Context compaction 4: the conversation reached 54,100 tokens, so the oldest tool output was dropped"} {
		if !strings.Contains(page, want) {
			t.Errorf("the 0.3.4-dev run page lacks %q", want)
		}
	}
	env.bench(env.alice, on034(benchOpts{}))
	env.bench(env.alice, on033(benchOpts{late: fourCompactions()}))
	with := func(late []map[string]any, i int, change func(map[string]any)) []map[string]any {
		change(late[i])
		return late
	}
	del := func(k string) func(map[string]any) { return func(e map[string]any) { delete(e, k) } }
	set := func(k string, v any) func(map[string]any) { return func(e map[string]any) { e[k] = v } }
	for _, tc := range []struct {
		name string
		o    benchOpts
		want string
	}{
		{"0.3.4-dev with the 0.3.3-dev block", on034(benchOpts{start: map[string]any{"bench_rules": rules033()}}), "bench_rules.compaction does not match harness 0.3.4-dev"},
		{"0.3.3-dev with the 0.3.4-dev block", on033(benchOpts{start: map[string]any{"bench_rules": rules034()}}), "bench_rules.compaction does not match harness 0.3.3-dev"},
		{"0.3.3-dev with the summary-first fields", on033(benchOpts{late: with(fourCompactions(), 1, set("refresh_bytes", 0))}), "context.compact 1 has summary-first fields"},
		{"0.3.3-dev with prestubbed", on033(benchOpts{late: with(fourCompactions(), 1, set("prestubbed", 0))}), "context.compact 1 has summary-first fields"},
		{"0.3.3-dev elide after a summary", on033(benchOpts{late: []map[string]any{reply(59000, 100), summaryRequest(), summaryResponse(52000, 300, ""), compact(1, "threshold", "elide", 59500, nil), reply(30000, 100)}}), "step elide follows a summary"},
		{"0.3.4-dev without refresh_files", on034(benchOpts{late: with(fourCompactions034(), 3, del("refresh_files"))}), "context.compact 1 lacks a summary-first field"},
		{"0.3.4-dev with prestubbed -1", on034(benchOpts{late: with(fourCompactions034(), 3, set("prestubbed", -1))}), "prestubbed is not a whole number"},
		{"0.3.4-dev with a file without bytes", on034(benchOpts{late: with(fourCompactions034(), 3, set("refresh_files", []map[string]any{{"path": "src/a.ts"}}))}), "without path or bytes"},
		{"0.3.4-dev with a path twice", on034(benchOpts{late: with(fourCompactions034(), 3, set("refresh_omitted", []string{"src/a.ts"}))}), "refresh_omitted has an empty or repeated path"},
		{"0.3.4-dev with refresh_omitted null", on034(benchOpts{late: with(fourCompactions034(), 3, set("refresh_omitted", nil))}), "malformed"},
		{"0.3.4-dev with refresh_tests a string", on034(benchOpts{late: with(fourCompactions034(), 3, set("refresh_tests", "yes"))}), "malformed"},
		{"0.3.4-dev with refresh_bytes 0 and a file", on034(benchOpts{late: with(fourCompactions034(), 3, set("refresh_bytes", 0))}), "refresh_bytes does not match"},
		{"0.3.4-dev with refresh_bytes under its files", on034(benchOpts{late: with(fourCompactions034(), 3, set("refresh_bytes", 10))}), "refresh_bytes does not match"},
		{"0.3.4-dev summarize with summary_failed", on034(benchOpts{late: with(fourCompactions034(), 3, set("summary_failed", "cut"))}), "step summarize with summary_failed"},
		{"0.3.4-dev elide without summary_failed", on034(benchOpts{late: with(fourCompactions034(), 18, del("summary_failed"))}), "step elide with summary_failed \"\""},
		{"0.3.4-dev with an unknown summary_failed", on034(benchOpts{late: with(fourCompactions034(), 18, set("summary_failed", "tired"))}), "summary_failed \"tired\""},
		{"0.3.4-dev summarize after a cut summary", on034(benchOpts{late: with(fourCompactions034(), 18, func(e map[string]any) {
			e["step"] = "summarize"
			delete(e, "summary_failed")
		})}), "summary_bytes does not match"},
		{"0.3.4-dev under the 80% threshold", on034(benchOpts{late: []map[string]any{reply(52000, 100), compact034(1, "threshold", "elide_all", 52420, map[string]any{"summary_failed": "no room"}), reply(30000, 100)}}), "under the threshold of 80%"},
	} {
		status, v := env.post(env.alice, "abc-001", benchTrace(tc.o), tc.o.patch, "bench", "1")
		failure, _ := v["error"].(map[string]any)
		message, _ := failure["message"].(string)
		if status != 400 || failure["code"] != "invalid_bench_run" || !strings.Contains(message, tc.want) {
			t.Errorf("%s: %d %v, want invalid_bench_run with %q", tc.name, status, v, tc.want)
		}
	}
	// The kinds of compaction on their own: a summary with no stubbing, elide_all when no
	// summary could be asked for, and elide after an empty summary.
	for _, late := range [][]map[string]any{
		{reply(52500, 100), summaryRequest(), summaryResponse(52000, 300, summaryText), summary034(1, "threshold", 52600, nil), reply(20000, 100)},
		{reply(52500, 100), compact034(1, "threshold", "elide_all", 52600, map[string]any{"summary_failed": "no room", "prestubbed": 5}), reply(20000, 100)},
		{reply(52500, 100), summaryRequest(), summaryResponse(52000, 3, " "), compact034(1, "threshold", "elide", 52600, map[string]any{"summary_failed": "empty"}), reply(20000, 100)},
	} {
		env.bench(env.alice, on034(benchOpts{late: late}))
	}
}

// Under the floor PUDDLE_BENCH_MIN_HARNESS=0.3.1-dev (strict), a seed rerun on 0.3.4-dev
// counts instead of the same model's 0.3.3-dev run of that seed.
func TestBench034RunReplaces033RunOfItsSeed(t *testing.T) {
	env := newBenchEnv(t)
	floor(t, "0.3.1-dev", "strict")
	old := env.bench(env.alice, on033(benchOpts{model: "rerun", seed: 1}))
	env.bench(env.alice, on033(benchOpts{model: "rerun", seed: 2}))
	fresh := env.bench(env.alice, on034(benchOpts{model: "rerun", seed: 1}))
	if rate := rateOf(benchRows(t, env.get("/c/abc-001?preset=minimal")), "rerun"); rate != "2/2" {
		t.Fatalf("one seed rerun: %q, want 2/2 (seed 1 once)", rate)
	}
	if run := env.get("/r/" + old); !strings.Contains(run, "not counted: this seed was run again on harness 0.3.4-dev, and the boards count that run instead") {
		t.Fatal("the replaced 0.3.3-dev run's page has no note")
	}
	if run := env.get("/r/" + fresh); strings.Contains(run, "not counted") {
		t.Fatal("the 0.3.4-dev rerun says not counted")
	}
}

// Under the v2 floor at 0.3.1-dev (and the global floor at 0.3.1-dev, strict), 0.3.4-dev runs
// count on a v2 challenge, and a 0.3.4-dev rerun of a seed replaces its 0.3.3-dev run there.
func TestBench034CountsUnderTheV2Floor(t *testing.T) {
	env := newRoundsEnv(t, "q-001", "n-001")
	v2Rounds(t, "q-001", "q-001,n-001", "20")
	floor(t, "0.3.1-dev", "strict")
	t.Cleanup(func() { setV2Floor("") })
	if e := setV2Floor("0.3.1-dev"); e != nil {
		t.Fatal(e)
	}
	rate := func() string { return rateOf(benchRows(t, env.get("/c/n-001?preset=minimal")), "alpha") }
	var old []string
	for seed := 1; seed <= 3; seed++ {
		old = append(old, env.insertRun("alpha", "n-001", "0.3.3-dev", seed, false))
	}
	if got := rate(); got != "0/3" {
		t.Fatalf("0.3.3-dev runs: %q, want 0/3", got)
	}
	fresh := env.insertRun("alpha", "n-001", "0.3.4-dev", 1, true)
	if got := rate(); got != "1/3" {
		t.Fatalf("one 0.3.4-dev seed rerun: %q, want 1/3 (seed 1 once, on 0.3.4-dev)", got)
	}
	a := &app{db: env.db}
	if n, e := a.harnessNote(old[0], "0.3.3-dev"); e != nil || !strings.Contains(n, "this seed was run again on harness 0.3.4-dev") {
		t.Fatalf("the replaced run: %q %v", n, e)
	}
	if n, e := a.harnessNote(fresh, "0.3.4-dev"); e != nil || n != "" {
		t.Fatalf("the 0.3.4-dev run: %q %v", n, e)
	}
}

// The traces the CLI wrote in two 0.3.4-dev bench runs that compact (cli/internal/agent
// TestCompaction034TraceFixtures: a summary, and a cut summary that falls back to elide_all)
// pass the server's checks of their records, compaction, context window and token counts, and
// fail the compaction checks as 0.3.3-dev runs.
func TestBench034FixtureTraces(t *testing.T) {
	for _, name := range []string{"summarize", "fallback"} {
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join("testdata", "compact034-"+name+".trace.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			hash := ""
			for _, line := range bytes.Split(b, []byte("\n")) {
				var v map[string]any
				if json.Unmarshal(line, &v) == nil && v["event"] == "run.end" {
					hash, _ = v["final_patch_sha256"].(string)
				}
			}
			s, err := parseTraceTrack(b, "abc-001", hash, true)
			if err != nil {
				t.Fatal(err)
			}
			numCtx, ok := startInt(s, "num_ctx")
			if s.Harness != "0.3.4-dev" || !ok || numCtx != 65536 || len(s.Compaction.Compacts) != 1 {
				t.Fatalf("harness %q, num_ctx %d, %d compactions", s.Harness, numCtx, len(s.Compaction.Compacts))
			}
			rules := benchHarnesses[s.Harness]
			if err := checkRunRecords(s, rules); err != nil {
				t.Fatal(err)
			}
			if err := checkCompaction(s, rules, numCtx); err != nil {
				t.Fatal(err)
			}
			if err := checkContextWindow(s, numCtx, compactionExempt(s), true); err != nil {
				t.Fatal(err)
			}
			if in, out := countedTokens(s.Replies); s.In != in || s.Out != out {
				t.Fatalf("totals %d and %d, counted %d and %d", s.In, s.Out, in, out)
			}
			e := s.Compaction.Compacts[0]
			if want := map[string]string{"summarize": "summarize", "fallback": "elide_all"}[name]; e.Step != want || len(e.SummaryFirst) != len(summaryFirstFields) {
				t.Fatalf("step %q, summary-first fields %v", e.Step, e.SummaryFirst)
			}
			if err := checkCompaction(s, benchHarnesses["0.3.3-dev"], numCtx); err == nil || !strings.Contains(err.Error(), "bench_rules.compaction does not match") {
				t.Fatalf("as a 0.3.3-dev run: %v", err)
			}
		})
	}
}
