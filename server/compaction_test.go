package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// rules032 are the bench_rules a 0.3.2-dev run reports: 0.3.1-dev's plus compaction, with
// the 20-minute run limit (request 800 s, repair round 600 s).
func rules032() map[string]any {
	rules := rules031()
	b, _ := json.Marshal(benchRules032.Compaction)
	var v map[string]any
	json.Unmarshal(b, &v)
	rules["compaction"] = v
	rules["run_timeout_seconds"] = 1200
	rules["request_timeout_seconds"] = 800
	repair := repairRulesJSON()
	repair["wall_seconds"] = 600
	rules["repair"] = repair
	return rules
}

// on032 is a 0.3.2-dev run of o after the opening "Done." reply (900 prompt, 100 reply
// tokens on abc-001's 65,536-token window): 0.3.1-dev's run plus reply_cap, with o.late
// as the rest of the run and totals (tokens, inference, compactions) recounted from it.
// o.start overrides (nil deletes) and o.end overrides the recounted totals.
func on032(o benchOpts) benchOpts {
	o.harness = "0.3.2-dev"
	replyCap := 2048
	if o.think {
		replyCap = 32768
	}
	start := map[string]any{"bench_rules": rules032(), "engine_version": "0.40.21", "workspace_alias": "/workspace", "engine_managed": true, "runner": "llamacpp", "reply_cap": replyCap}
	for k, v := range o.start {
		start[k] = v
	}
	o.start = start
	o.patch = []byte(fixPatch)
	end := recount(o.late)
	for k, v := range o.end {
		end[k] = v
	}
	o.end = end
	return o
}

// recount is the run.end totals of a run whose replies are the opening "Done." reply (900
// prompt, 100 reply tokens, 2,000 ms) then those in late, counted as token_count "new" does.
func recount(late []map[string]any) map[string]any {
	prevPrompt, prevEval := int64(900), int64(100)
	in, out, ms, compactions := prevPrompt, prevEval, int64(2000), 0
	for _, e := range late {
		switch e["event"] {
		case "context.compact":
			compactions++
		case "llm.response":
			p, okP := e["prompt_eval_count"].(int)
			r, okR := e["eval_count"].(int)
			if !okP || !okR {
				continue
			}
			in += newPromptTokens(false, int64(p), prevPrompt, prevEval)
			out += int64(r)
			ms += 2
			prevPrompt, prevEval = int64(p), int64(r)
		}
	}
	return map[string]any{"prompt_tokens": in, "completion_tokens": out, "total_tokens": in + out, "human_turns": 0, "inference_ms": ms, "compactions": compactions}
}

// totalsWithout is totals without key.
func totalsWithout(totals map[string]any, key string) map[string]any {
	delete(totals, key)
	return totals
}

// reply is a counted llm.response of prompt and reply tokens.
func reply(prompt, eval int) map[string]any {
	return map[string]any{"event": "llm.response", "text": "Working.", "prompt_eval_count": prompt, "eval_count": eval, "prompt_eval_duration_ms": 1, "eval_duration_ms": 1}
}

// fullReply is a counted reply that filled the window.
func fullReply(prompt, eval int) map[string]any {
	r := reply(prompt, eval)
	r["context_full"] = true
	return r
}

// refusedPrompt is a request the engine refused as longer than the window.
func refusedPrompt() map[string]any {
	return map[string]any{"event": "llm.response", "text": "", "prompt_eval_count": nil, "eval_count": nil, "context_full": true, "engine_error": "prompt too long"}
}

func summaryRequest() map[string]any {
	return map[string]any{"event": "llm.request", "index": 9, "sha256": "x", "summary": true}
}

// summaryResponse is a counted summary reply of text.
func summaryResponse(prompt, eval int, text string) map[string]any {
	r := reply(prompt, eval)
	r["text"] = text
	r["summary"] = true
	return r
}

// compact is context.compact number n; extra adds fields (nil deletes).
func compact(n int, trigger, step string, before int, extra map[string]any) map[string]any {
	v := map[string]any{"event": "context.compact", "compaction": n, "trigger": trigger, "tokens_before": before, "target_tokens": 32768, "step": step, "tokens_after_est": 30000, "stubbed": 3, "thinking_dropped": 1, "duration_ms": 5}
	for k, x := range extra {
		if x == nil {
			delete(v, k)
		} else {
			v[k] = x
		}
	}
	return v
}

const summaryText = "The task: fix add(). Root cause in src/a.ts. Changed src/a.ts. Tests pass."

var (
	notice64K    = benchRules032.Compaction.noticeText(65536)
	summaryBytes = len(benchRules032.Compaction.SummaryIntro + summaryText)
)

// fourCompactions is a run that compacts the most times the rules allow, one of each kind:
// stubbing at the threshold, a full reply dropped with the notice, a summary, and a summary
// cut off that falls back to stubbing all older tool output.
func fourCompactions() []map[string]any {
	return []map[string]any{
		reply(59000, 100),
		compact(1, "threshold", "elide", 59500, nil),
		reply(31000, 100),
		toolCall("read_file", map[string]any{"path": "src/a.ts"}), toolResult("read_file", "export const x = 1\n", "", ""),
		reply(50000, 300),
		fullReply(65000, 600),
		compact(2, "context_full", "elide", 65600, map[string]any{"notice": notice64K}),
		reply(33000, 100),
		reply(59500, 100),
		summaryRequest(), summaryResponse(59600, 500, summaryText),
		compact(3, "threshold", "summarize", 59600, map[string]any{"summary_bytes": summaryBytes, "messages_dropped": 12}),
		reply(20000, 100),
		reply(60000, 100),
		summaryRequest(), summaryResponse(60100, 8192, "cut off"),
		compact(4, "threshold", "elide_all", 60100, map[string]any{"summary_failed": "cut"}),
		reply(25000, 100),
	}
}

// The server takes a 0.3.2-dev run that compacts by the rules, and shows the compactions
// on its run page.
func TestBench032Accepted(t *testing.T) {
	env := newBenchEnv(t)
	id := env.bench(env.alice, on032(benchOpts{late: fourCompactions()}))
	page := env.get("/r/" + id)
	for _, want := range []string{"Context compaction 1: the conversation reached 59,500 tokens", "this reply was dropped and its tool calls were not run", "CONTEXT NOTICE", "MODEL · SUMMARY FOR COMPACTION", "the model summarized the older conversation"} {
		if !strings.Contains(page, want) {
			t.Errorf("the run page lacks %q", want)
		}
	}
	for _, tc := range []struct {
		name string
		o    benchOpts
	}{
		{"no compaction", on032(benchOpts{})},
		{"a thinking run with a 20,000-token reply", on032(benchOpts{think: true, late: []map[string]any{{"event": "llm.response", "text": "x", "thinking": "hmm", "prompt_eval_count": 1200, "eval_count": 20000, "prompt_eval_duration_ms": 1, "eval_duration_ms": 1}}})},
		{"a refused prompt compacted with no notice", on032(benchOpts{late: []map[string]any{reply(40000, 100), refusedPrompt(), compact(1, "context_full", "elide", 40100, nil), reply(30000, 100)}})},
		{"a summary the engine refused, then stubbing", on032(benchOpts{late: []map[string]any{reply(59000, 100), summaryRequest(), {"event": "llm.response", "text": "", "prompt_eval_count": nil, "eval_count": nil, "context_full": true, "engine_error": "prompt too long", "summary": true}, compact(1, "threshold", "elide_all", 59100, map[string]any{"summary_failed": "no room"}), reply(30000, 100)}})},
		{"a summary cut by the run's time limit", on032(benchOpts{reason: "timeout", late: []map[string]any{reply(59000, 100), summaryRequest(), {"event": "llm.response", "text": "", "prompt_eval_count": nil, "eval_count": nil, "timed_out": true, "summary": true}}})},
		{"a full reply that ends the run at the limit", on032(benchOpts{reason: "cap_hit", endFields: map[string]any{"cap": "context window full"}, late: append(fourCompactions(), reply(50000, 100), fullReply(65500, 600))})},
		{"a prompt that shrinks after a new message", on032(benchOpts{late: []map[string]any{reply(5000, 100), {"event": "harness.msg", "kind": "nudge", "text": benchNudge, "turn": 2}, reply(4000, 100)}})},
	} {
		status, v := env.post(env.alice, "abc-001", benchTrace(tc.o), tc.o.patch, "bench", "1")
		if status != 202 {
			t.Errorf("%s: %d %v", tc.name, status, v)
		}
	}
}

// The server refuses a 0.3.2-dev run whose reply cap or compactions break the rules.
func TestBench032Refused(t *testing.T) {
	env := newBenchEnv(t)
	rules := func(edit func(map[string]any)) map[string]any {
		r := rules032()
		edit(r["compaction"].(map[string]any))
		return r
	}
	replace := func(at int, e map[string]any) []map[string]any {
		events := fourCompactions()
		events[at] = e
		return events
	}
	without := func(at int) []map[string]any {
		events := fourCompactions()
		return append(events[:at:at], events[at+1:]...)
	}
	thinking := func(eval int) []map[string]any {
		return []map[string]any{{"event": "llm.response", "text": "x", "thinking": "hmm", "prompt_eval_count": 1200, "eval_count": eval, "prompt_eval_duration_ms": 1, "eval_duration_ms": 1}}
	}
	limits := func(run, request, wall int) map[string]any {
		r := rules032()
		r["run_timeout_seconds"], r["request_timeout_seconds"] = run, request
		r["repair"].(map[string]any)["wall_seconds"] = wall
		return r
	}
	for _, tc := range []struct {
		name string
		o    benchOpts
	}{
		{"no reply_cap", on032(benchOpts{start: map[string]any{"reply_cap": nil}})},
		{"0.3.1-dev's thinking cap", on032(benchOpts{think: true, start: map[string]any{"reply_cap": 8192}})},
		{"a thinking reply over 32,768 tokens", on032(benchOpts{think: true, late: thinking(40000)})},
		{"a prompt that shrinks with no compaction", on032(benchOpts{late: []map[string]any{reply(59000, 100), reply(30000, 100)}})},
		{"five compactions", on032(benchOpts{late: append(fourCompactions(), reply(59000, 100), compact(5, "threshold", "elide", 59100, nil), reply(30000, 100))})},
		{"no compactions total", on032(benchOpts{late: fourCompactions(), endFields: map[string]any{"totals": totalsWithout(recount(fourCompactions()), "compactions")}})},
		{"tokens_before as text", on032(benchOpts{late: replace(1, compact(1, "threshold", "elide", 59500, map[string]any{"tokens_before": "59500"}))})},
		{"a compactions total that does not count them", on032(benchOpts{late: fourCompactions(), end: map[string]any{"compactions": 3}})},
		{"another notice", on032(benchOpts{late: replace(7, compact(2, "context_full", "elide", 65600, map[string]any{"notice": "Go on. Also, the bug is in src/a.ts."}))})},
		{"no notice after a dropped reply", on032(benchOpts{late: replace(7, compact(2, "context_full", "elide", 65600, nil))})},
		{"a notice at the threshold", on032(benchOpts{late: replace(1, compact(1, "threshold", "elide", 59500, map[string]any{"notice": notice64K}))})},
		{"a compaction under the threshold", on032(benchOpts{late: replace(1, compact(1, "threshold", "elide", 50000, nil))})},
		{"another target", on032(benchOpts{late: replace(1, compact(1, "threshold", "elide", 59500, map[string]any{"target_tokens": 40000}))})},
		{"numbered out of order", on032(benchOpts{late: replace(1, compact(2, "threshold", "elide", 59500, nil))})},
		{"an unknown step", on032(benchOpts{late: replace(1, compact(1, "threshold", "rewrite", 59500, nil))})},
		{"an unknown trigger", on032(benchOpts{late: replace(1, compact(1, "manual", "elide", 59500, nil))})},
		{"two compactions with no reply between", on032(benchOpts{late: []map[string]any{reply(59000, 100), compact(1, "threshold", "elide", 59500, nil), compact(2, "threshold", "elide", 59500, nil), reply(30000, 100)}})},
		{"context_full with no full reply", on032(benchOpts{late: without(6)})},
		{"a full reply's tool call run before its compaction", on032(benchOpts{late: func() []map[string]any {
			events := fourCompactions()
			return append(events[:7:7], append([]map[string]any{toolCall("read_file", map[string]any{"path": "src/a.ts"}), toolResult("read_file", "export const x = 1\n", "", "")}, events[7:]...)...)
		}()})},
		{"a full reply over the window left in the run", on032(benchOpts{late: []map[string]any{reply(50000, 300), fullReply(65000, 600), reply(65100, 100)}})},
		{"summarize with no summary reply", on032(benchOpts{late: []map[string]any{reply(59500, 100), compact(1, "threshold", "summarize", 59600, map[string]any{"summary_bytes": summaryBytes}), reply(20000, 100)}})},
		{"summary_bytes that do not match", on032(benchOpts{late: replace(12, compact(3, "threshold", "summarize", 59600, map[string]any{"summary_bytes": summaryBytes + 1000}))})},
		{"a summary over its cap", on032(benchOpts{late: replace(16, summaryResponse(60100, 9000, "cut off"))})},
		{"a summary reply with no request", on032(benchOpts{late: without(10)})},
		{"a summary request with no reply", on032(benchOpts{late: []map[string]any{reply(59000, 100), summaryRequest(), compact(1, "threshold", "elide_all", 59100, nil), reply(30000, 100)}})},
		{"a summary reply not followed by its compaction", on032(benchOpts{late: []map[string]any{reply(59000, 100), summaryRequest(), summaryResponse(59200, 500, summaryText), reply(59300, 100)}})},
		{"another compaction limit", on032(benchOpts{late: fourCompactions(), start: map[string]any{"bench_rules": rules(func(r map[string]any) { r["max_compactions"] = 8 })}})},
		{"another summary prompt", on032(benchOpts{start: map[string]any{"bench_rules": rules(func(r map[string]any) { r["summary_prompt"] = "Summarize." })}})},
		{"an unknown compaction field", on032(benchOpts{start: map[string]any{"bench_rules": rules(func(r map[string]any) { r["keep_all"] = true })}})},
		{"no compaction rules", on032(benchOpts{start: map[string]any{"bench_rules": rules031()}})},
		{"0.3.1-dev's run limit", on032(benchOpts{start: map[string]any{"bench_rules": limits(900, 800, 600)}})},
		{"0.3.1-dev's request limit", on032(benchOpts{start: map[string]any{"bench_rules": limits(1200, 600, 600)}})},
		{"0.3.1-dev's repair wall", on032(benchOpts{start: map[string]any{"bench_rules": limits(1200, 800, 450)}})},
		{"0.3.1-dev's three limits", on032(benchOpts{start: map[string]any{"bench_rules": limits(900, 600, 450)}})},
		{"a run limit past 20 minutes", on032(benchOpts{start: map[string]any{"bench_rules": limits(1500, 800, 600)}})},
		{"a request limit past 800 s", on032(benchOpts{start: map[string]any{"bench_rules": limits(1200, 1200, 600)}})},
		{"a repair wall past 600 s", on032(benchOpts{start: map[string]any{"bench_rules": limits(1200, 800, 900)}})},
		{"the run limit as text", on032(benchOpts{start: map[string]any{"bench_rules": func() map[string]any { r := rules032(); r["run_timeout_seconds"] = "1200"; return r }()}})},
	} {
		status, v := env.post(env.alice, "abc-001", benchTrace(tc.o), tc.o.patch, "bench", "1")
		e, _ := v["error"].(map[string]any)
		if status != 400 || e["code"] != "invalid_bench_run" {
			t.Errorf("%s: %d %v", tc.name, status, v)
		}
		t.Logf("%s: %v", tc.name, e["message"])
	}
}

// 0.3.1-dev keeps its own rules: the 8,192-token thinking cap, reply_cap optional, and no
// compaction at all.
func TestBench031KeepsItsRules(t *testing.T) {
	env := newBenchEnv(t)
	thinking := func(eval int) []map[string]any {
		return []map[string]any{{"event": "llm.response", "text": "x", "thinking": "hmm", "prompt_eval_count": 1200, "eval_count": eval, "prompt_eval_duration_ms": 1, "eval_duration_ms": 1}}
	}
	ok := on031(benchOpts{think: true, patch: []byte(fixPatch), late: thinking(8000), end: map[string]any{"prompt_tokens": 1100, "completion_tokens": 8100, "total_tokens": 9200, "inference_ms": 2002}})
	// It keeps the 15-minute run limit (request 600 s, repair round 450 s).
	if r := ok.start["bench_rules"].(map[string]any); fmt.Sprint(r["run_timeout_seconds"], r["request_timeout_seconds"], r["repair"].(map[string]any)["wall_seconds"]) != "900 600 450" {
		t.Fatalf("0.3.1-dev bench_rules %v", r)
	}
	env.bench(env.alice, ok)
	for _, tc := range []struct {
		name string
		o    benchOpts
	}{
		{"a thinking reply over 8,192 tokens", on031(benchOpts{think: true, late: thinking(20000), end: map[string]any{"prompt_tokens": 1100, "completion_tokens": 20100, "total_tokens": 21200, "inference_ms": 2002}})},
		{"0.3.2-dev's reply_cap", on031(benchOpts{think: true, start: map[string]any{"reply_cap": 32768}})},
		{"a compaction", on031(benchOpts{late: []map[string]any{reply(59000, 100), compact(1, "threshold", "elide", 59500, nil), reply(30000, 100)}, end: totalsWithout(recount([]map[string]any{reply(59000, 100), reply(30000, 100)}), "compactions")})},
		{"a compactions total", on031(benchOpts{end: map[string]any{"compactions": 0}})},
		{"compaction rules", on031(benchOpts{start: map[string]any{"bench_rules": rules032()}})},
		{"0.3.2-dev's time limits", on031(benchOpts{start: map[string]any{"bench_rules": func() map[string]any {
			r := rules031()
			r["run_timeout_seconds"], r["request_timeout_seconds"] = 1200, 800
			r["repair"].(map[string]any)["wall_seconds"] = 600
			return r
		}()}})},
		{"0.3.2-dev's run limit", on031(benchOpts{start: map[string]any{"bench_rules": func() map[string]any { r := rules031(); r["run_timeout_seconds"] = 1200; return r }()}})},
		{"a summary reply", on031(benchOpts{late: []map[string]any{summaryRequest(), summaryResponse(1200, 100, summaryText)}, end: map[string]any{"prompt_tokens": 1100, "completion_tokens": 200, "total_tokens": 1300, "inference_ms": 2002}})},
	} {
		tc.o.patch = []byte(fixPatch)
		status, v := env.post(env.alice, "abc-001", benchTrace(tc.o), tc.o.patch, "bench", "1")
		e, _ := v["error"].(map[string]any)
		if status != 400 || e["code"] != "invalid_bench_run" {
			t.Errorf("%s: %d %v", tc.name, status, v)
		}
		t.Logf("%s: %v", tc.name, e["message"])
	}
}

// The window label in the notice is the CLI's harness.Tokens.
func TestWindowTokens(t *testing.T) {
	for n, want := range map[int64]string{512: "512", 65536: "64K", 16384: "16K", 40000: "39.1K"} {
		if got := windowTokens(n); got != want {
			t.Errorf("windowTokens(%d) = %q, want %q", n, got, want)
		}
	}
	if !strings.Contains(notice64K, "the 64K context window") {
		t.Fatalf("notice %q", notice64K)
	}
}

// 0.3.2-dev's time limits are 1200 s a run, 800 s a request and 600 s for the repair round
// (the grade wait stays 900 s) on both sides; 0.3.1-dev and older keep 900, 600 and 450.
func TestBench032TimeLimits(t *testing.T) {
	r := benchRules032
	if r.RunTimeoutSeconds != 1200 || r.RequestTimeoutSeconds != 800 || r.Repair == nil || r.Repair.WallSeconds != 600 || r.Repair.GradeWaitSeconds != 900 || !r.RepairStartWall {
		t.Fatalf("0.3.2-dev: run %d, request %d, repair %+v, repair.start checked %v", r.RunTimeoutSeconds, r.RequestTimeoutSeconds, r.Repair, r.RepairStartWall)
	}
	for _, v := range []string{"0.2.0-dev", "0.2.3-dev", "0.2.4-dev", "0.2.5-dev", "0.3.0-dev", "0.3.1-dev"} {
		old := benchHarnesses[v]
		if old.RunTimeoutSeconds != 900 || old.RequestTimeoutSeconds != 600 || old.RepairStartWall || (old.Repair != nil && old.Repair.WallSeconds != 450) {
			t.Errorf("%s: run %d, request %d, repair %+v, repair.start checked %v", v, old.RunTimeoutSeconds, old.RequestTimeoutSeconds, old.Repair, old.RepairStartWall)
		}
	}
	// Everything else in the repair round is 0.3.1-dev's.
	other := *r.Repair
	other.WallSeconds = benchRules031.Repair.WallSeconds
	if !reflect.DeepEqual(other, *benchRules031.Repair) {
		t.Fatalf("0.3.2-dev repair %+v, 0.3.1-dev %+v", *r.Repair, *benchRules031.Repair)
	}
	b, err := os.ReadFile(filepath.Join("..", "cli", "internal", "harness", "configs", "0.3.2-dev.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Bench struct {
			RunTimeoutSeconds     int64 `json:"run_timeout_seconds"`
			RequestTimeoutSeconds int64 `json:"request_timeout_seconds"`
			Repair                struct {
				WallSeconds      int64 `json:"wall_seconds"`
				GradeWaitSeconds int64 `json:"grade_wait_seconds"`
			} `json:"repair"`
		} `json:"bench"`
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	if c := cfg.Bench; c.RunTimeoutSeconds != r.RunTimeoutSeconds || c.RequestTimeoutSeconds != r.RequestTimeoutSeconds || c.Repair.WallSeconds != r.Repair.WallSeconds || c.Repair.GradeWaitSeconds != r.Repair.GradeWaitSeconds {
		t.Fatalf("CLI config %+v, server run %d, request %d, repair %+v", c, r.RunTimeoutSeconds, r.RequestTimeoutSeconds, *r.Repair)
	}
}

// A repair upload's repair.start must state 600 s from 0.3.2-dev; older harnesses' are not
// checked, as before.
func TestRepairStartWallCheckedFrom032(t *testing.T) {
	stored := []byte("{\"event\":\"run.start\"}\n{\"event\":\"run.end\"}\n")
	trace := func(start string) []byte {
		return append(append([]byte(nil), stored...), start+"\n{\"event\":\"run.end\"}\n"...)
	}
	for _, tc := range []struct {
		harness, start string
		ok             bool
	}{
		{"0.3.2-dev", `{"event":"repair.start","wall_seconds":600}`, true},
		{"0.3.2-dev", `{"event":"repair.start","wall_seconds":450}`, false},
		{"0.3.2-dev", `{"event":"repair.start","wall_seconds":900}`, false},
		{"0.3.2-dev", `{"event":"repair.start","wall_seconds":600.5}`, false},
		{"0.3.2-dev", `{"event":"repair.start","wall_seconds":"600"}`, false},
		{"0.3.2-dev", `{"event":"repair.start"}`, false},
		{"0.3.1-dev", `{"event":"repair.start","wall_seconds":450}`, true},
		{"0.3.1-dev", `{"event":"repair.start","wall_seconds":600}`, true},
		{"0.3.1-dev", `{"event":"repair.start"}`, true},
		{"0.3.0-dev", `{"event":"repair.start","wall_seconds":450}`, true},
	} {
		e := checkRepairStartWall(trace(tc.start), stored, benchHarnesses[tc.harness])
		if (e == nil) != tc.ok {
			t.Errorf("%s %s: %v, want ok %v", tc.harness, tc.start, e, tc.ok)
		}
	}
	if e := checkRepairStartWall(stored, stored, benchRules032); e == nil {
		t.Error("0.3.2-dev with no repair.start: ok")
	}
}

// The CLI's 0.3.2-dev config and the server's rules agree on the thinking cap and compaction.
func TestCompactionRulesMatchCLIConfig(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "cli", "internal", "harness", "configs", "0.3.2-dev.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		ThinkReplyCap int64 `json:"think_reply_cap"`
		Bench         struct {
			Compaction *compactionRules `json:"compaction"`
		} `json:"bench"`
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.ThinkReplyCap != benchRules032.ThinkReplyCap {
		t.Errorf("think_reply_cap %d, server %d", cfg.ThinkReplyCap, benchRules032.ThinkReplyCap)
	}
	if cfg.Bench.Compaction == nil || *cfg.Bench.Compaction != *benchRules032.Compaction {
		t.Errorf("compaction %+v, server %+v", cfg.Bench.Compaction, benchRules032.Compaction)
	}
}

// A repair round continues attempt 1's conversation, so its compactions count on from attempt
// 1's and share one limit; the final run.end counts both.
func TestBench032RepairCountsCompactionsAcrossAttempts(t *testing.T) {
	env := newRepairEnv(t)
	first := []map[string]any{reply(59000, 100), compact(1, "threshold", "elide", 59500, nil), reply(30000, 100)}
	o := on032(benchOpts{late: first})
	o.patch = []byte(almostPatch)
	attempt1 := benchTrace(o)
	status, v := env.post(env.alice, "abc-001", attempt1, o.patch, "bench", "1")
	if status != 202 {
		t.Fatalf("attempt 1 upload: %d %v", status, v)
	}
	id := v["run_id"].(string)
	env.drain()
	_, got := env.runAPI(env.alice, id)
	offer, _ := got["repair"].(map[string]any)
	if offer == nil {
		t.Fatalf("no repair offer: %v", got)
	}
	repairID, report := offer["id"].(string), offer["report"].(string)
	wall := any(600)
	upload := func(second []map[string]any, edit func(map[string]any)) (int, map[string]any) {
		sum, patchSum := sha256.Sum256([]byte(report)), sha256.Sum256([]byte(fixPatch))
		lines := []map[string]any{
			{"event": "repair.start", "remote_run_id": id, "repair_id": repairID, "report_sha256": hex.EncodeToString(sum[:]), "wall_seconds": wall, "first_try": map[string]any{"status": "failed"}},
			{"event": "harness.msg", "kind": "repair", "text": report, "turn": 2},
		}
		lines = append(lines, second...)
		totals := recount(append(append([]map[string]any(nil), first...), second...))
		edit(totals)
		lines = append(lines, map[string]any{"event": "run.end", "reason": "done", "totals": totals, "final_patch_sha256": hex.EncodeToString(patchSum[:])})
		trace := append([]byte(nil), attempt1...)
		for _, l := range lines {
			b, _ := json.Marshal(l)
			trace = append(append(trace, b...), '\n')
		}
		return env.post(env.alice, "abc-001", trace, []byte(fixPatch), "bench", "1", "repair_of", id, "repair_id", repairID)
	}
	second := []map[string]any{reply(59000, 100), compact(2, "threshold", "elide", 59500, nil), reply(30000, 100)}
	// Refused first (a refused upload leaves the offer open): numbered from 1 again, or a total
	// that counts only the repair's.
	again := []map[string]any{reply(59000, 100), compact(1, "threshold", "elide", 59500, nil), reply(30000, 100)}
	for name, try := range map[string]struct {
		events []map[string]any
		total  int
	}{"numbering its compactions from 1": {again, 2}, "counting only its own compactions": {second, 1}} {
		status, v := upload(try.events, func(t map[string]any) { t["compactions"] = try.total })
		if status != 400 {
			t.Fatalf("a repair %s: %d %v", name, status, v)
		}
		t.Logf("a repair %s: %v", name, v["error"])
	}
	// A repair.start that does not state 0.3.2-dev's 600 s repair wall is refused too.
	for name, w := range map[string]any{"0.3.1-dev's 450 s": 450, "900 s": 900, "no": nil, "text": "600", "a fraction": 600.5} {
		wall = w
		status, v := upload(second, func(map[string]any) {})
		e, _ := v["error"].(map[string]any)
		if status != 400 || e["code"] != "invalid_bench_run" || !strings.Contains(fmt.Sprint(e["message"]), "wall_seconds") {
			t.Fatalf("a repair.start with %s wall_seconds: %d %v", name, status, v)
		}
	}
	wall = 600
	if status, v := upload(second, func(map[string]any) {}); status != 202 {
		t.Fatalf("repair upload: %d %v", status, v)
	}
}

// overWindowThenTime is the end of a 0.3.2-dev run like 20261215T075928 (a thinking run): a
// reply that went over the 64K window (50,622 + 21,814 = 72,436), the summary request of the
// compaction it set off, and that summary cut by the time limit (limit "run" or "request").
func overWindowThenTime(limit string) []map[string]any {
	full := fullReply(50622, 21814)
	full["thinking"], full["done_reason"] = "hmm", "stop"
	full["tool_calls"] = []map[string]any{{"id": "call_3_1", "function": map[string]any{"index": 0, "name": "read_file", "arguments": map[string]any{"path": "src/a.ts"}}}}
	cut := map[string]any{"event": "llm.response", "text": "## Task", "thinking": "summing up", "tool_calls": nil, "prompt_eval_count": nil, "eval_count": nil, "done_reason": nil, "cancelled": true, "timed_out": limit, "summary": true}
	return []map[string]any{reply(30000, 300), full, summaryRequest(), cut}
}

// From 0.3.2-dev the server takes a run whose last counted reply went over the window when
// the run then ended on a time limit (the run's, or a request's) before it could compact.
func TestBench032OverWindowLastReplyOnTime(t *testing.T) {
	env := newBenchEnv(t)
	for i, limit := range []string{"run", "request"} {
		o := on032(benchOpts{think: true, seed: int64(i + 1), reason: "timeout", endFields: map[string]any{"timeout": limit}, late: overWindowThenTime(limit)})
		status, v := env.post(env.alice, "abc-001", benchTrace(o), o.patch, "bench", "1")
		if status != 202 {
			t.Errorf("%s timeout: %d %v", limit, status, v)
		}
	}
}

// Every other over-window reply is still refused: the same run on 0.3.1-dev (under its
// 8,192-token thinking cap), a 0.3.2-dev over-window reply with another reply after it and
// no compaction, one whose tool ran, and an over-window last reply in a run that ended done.
func TestOverWindowLastReplyRefusedOtherwise(t *testing.T) {
	env := newBenchEnv(t)
	over := func(prompt, eval int) map[string]any {
		r := fullReply(prompt, eval)
		r["thinking"], r["done_reason"] = "hmm", "stop"
		return r
	}
	late031 := []map[string]any{reply(30000, 300), over(60000, 6000)}
	notLast := []map[string]any{reply(30000, 300), over(50622, 21814), reply(50700, 100)}
	toolRan := []map[string]any{reply(30000, 300), over(50622, 21814), toolCall("read_file", map[string]any{"path": "src/a.ts"}), toolResult("read_file", "export const x = 1\n", "", "")}
	done := []map[string]any{reply(30000, 300), over(50622, 21814)}
	for _, tc := range []struct {
		name string
		o    benchOpts
		want string
	}{
		{"0.3.1-dev: the last reply over the window, then the run's time limit", on031(benchOpts{think: true, patch: []byte(fixPatch), reason: "timeout", endFields: map[string]any{"timeout": "run"}, late: late031, end: totalsWithout(recount(late031), "compactions")}), "prompt_eval_count 60000 plus eval_count 6000 is over num_ctx 65536"},
		{"0.3.2-dev: a reply over the window that is not the last, no compaction", on032(benchOpts{think: true, reason: "timeout", endFields: map[string]any{"timeout": "run"}, late: notLast}), "prompt_eval_count 50622 plus eval_count 21814 is over num_ctx 65536"},
		{"0.3.2-dev: the last reply over the window, its tool run", on032(benchOpts{think: true, reason: "timeout", endFields: map[string]any{"timeout": "run"}, late: toolRan}), "prompt_eval_count 50622 plus eval_count 21814 is over num_ctx 65536"},
		{"0.3.2-dev: the last reply over the window, the run done", on032(benchOpts{think: true, late: done}), "prompt_eval_count 50622 plus eval_count 21814 is over num_ctx 65536"},
	} {
		status, v := env.post(env.alice, "abc-001", benchTrace(tc.o), tc.o.patch, "bench", "1")
		failure, _ := v["error"].(map[string]any)
		message, _ := failure["message"].(string)
		if status != 400 || !strings.Contains(message, tc.want) {
			t.Errorf("%s: %d %v, want a message with %q", tc.name, status, v, tc.want)
		}
	}
}
