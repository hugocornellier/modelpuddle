package main

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
)

// rules031 are 0.3.1-dev's bench_rules: 0.3.0-dev's plus repeat_failure.
func rules031() map[string]any {
	rules := rules030()
	b, _ := json.Marshal(benchRules031.RepeatFailure)
	var v map[string]any
	json.Unmarshal(b, &v)
	rules["repeat_failure"] = v
	return rules
}

// on031 is a 0.3.1-dev run of o: 0.3.0-dev's run plus the /workspace alias and the run
// records, on a managed engine whose runner was llamacpp. o.start overrides (nil deletes).
func on031(o benchOpts) benchOpts {
	o.harness = "0.3.1-dev"
	start := map[string]any{"bench_rules": rules031(), "engine_version": "0.40.21", "workspace_alias": "/workspace", "engine_managed": true, "runner": "llamacpp"}
	for k, v := range o.start {
		start[k] = v
	}
	o.start = start
	return o
}

func toolCall(name string, args map[string]any) map[string]any {
	return map[string]any{"event": "tool.call", "name": name, "arguments": args}
}

// toolResult is a tool.result as the CLI writes it: kind "" is a success; notice "" is none,
// else the notice is added after the output on its own line and repeat_notice set.
func toolResult(name, output, kind, notice string) map[string]any {
	v := map[string]any{"event": "tool.result", "name": name, "bytes": len(output), "truncated": false}
	if kind != "" {
		v["error_kind"] = kind
	}
	if notice != "" {
		output += "\n" + notice
		v["repeat_notice"] = true
	}
	v["output"] = output
	return v
}

// calls is the pairs of each (call, result) in order.
func calls(pairs ...[2]map[string]any) []map[string]any {
	var out []map[string]any
	for _, p := range pairs {
		out = append(out, p[0], p[1])
	}
	return out
}

const (
	missingPath = "error: missing path: read_file requires path. path: File path relative to the workspace root. read_file has no argument named \"file\"; send path instead."
	noMatch     = "error: old_text not found in src/a.ts"
)

var (
	noticeMissingPath = benchRules031.RepeatFailure.text("path")
	noticePlain       = benchRules031.RepeatFailure.text("")
)

// goodToolEvents are tool calls a 0.3.1-dev run can make: a missing-argument streak of four
// (the notice on the third only), a success, a no-match streak of three, a streak broken by a
// different argument, test runner timeouts (which never count), and a missing argument with
// no details.
func goodToolEvents() []map[string]any {
	bad := map[string]any{"file": "src/a.ts"}
	edit := map[string]any{"path": "src/a.ts", "old_text": "x", "new_text": "y"}
	return calls(
		[2]map[string]any{toolCall("read_file", bad), toolResult("read_file", missingPath, "missing_arg", "")},
		[2]map[string]any{toolCall("read_file", bad), toolResult("read_file", missingPath, "missing_arg", "")},
		[2]map[string]any{toolCall("read_file", bad), toolResult("read_file", missingPath, "missing_arg", noticeMissingPath)},
		[2]map[string]any{toolCall("read_file", bad), toolResult("read_file", missingPath, "missing_arg", "")},
		[2]map[string]any{toolCall("read_file", map[string]any{"path": "src/a.ts"}), toolResult("read_file", "export const x = 1\n", "", "")},
		[2]map[string]any{toolCall("edit_file", edit), toolResult("edit_file", noMatch, "no_match", "")},
		[2]map[string]any{toolCall("edit_file", edit), toolResult("edit_file", noMatch, "no_match", "")},
		[2]map[string]any{toolCall("edit_file", map[string]any{"path": "src/a.ts", "old_text": "x ", "new_text": "y"}), toolResult("edit_file", noMatch, "no_match", "")},
		[2]map[string]any{toolCall("edit_file", edit), toolResult("edit_file", noMatch, "no_match", "")},
		[2]map[string]any{toolCall("edit_file", edit), toolResult("edit_file", noMatch, "no_match", "")},
		[2]map[string]any{toolCall("edit_file", edit), toolResult("edit_file", noMatch, "no_match", noticePlain)},
		[2]map[string]any{toolCall("run_tests", map[string]any{}), toolResult("run_tests", "error: tests timed out after 120s", "timeout", "")},
		[2]map[string]any{toolCall("run_tests", map[string]any{}), toolResult("run_tests", "error: tests timed out after 120s", "timeout", "")},
		[2]map[string]any{toolCall("run_tests", map[string]any{}), toolResult("run_tests", "error: tests timed out after 120s", "timeout", "")},
		[2]map[string]any{toolCall("search", nil), toolResult("search", "error: missing pattern", "missing_arg", "")},
		[2]map[string]any{toolCall("search", nil), toolResult("search", "error: missing pattern", "missing_arg", "")},
		[2]map[string]any{toolCall("search", nil), toolResult("search", "error: missing pattern", "missing_arg", benchRules031.RepeatFailure.text("pattern"))},
	)
}

func storedRecords(t *testing.T, db *sql.DB, id string) (sql.NullString, sql.NullInt64) {
	t.Helper()
	var runner sql.NullString
	var managed sql.NullInt64
	if e := db.QueryRow("SELECT runner,engine_managed FROM runs WHERE id=?", id).Scan(&runner, &managed); e != nil {
		t.Fatal(e)
	}
	return runner, managed
}

// The server takes a 0.3.1-dev run whose notices fall where the rule puts them and stores its
// runner and engine_managed.
func TestBench031Accepted(t *testing.T) {
	env := newBenchEnv(t)
	id := env.bench(env.alice, on031(benchOpts{patch: []byte(fixPatch), late: goodToolEvents()}))
	if runner, managed := storedRecords(t, env.db, id); runner.String != "llamacpp" || !runner.Valid || managed.Int64 != 1 || !managed.Valid {
		t.Fatalf("stored runner %v, engine_managed %v", runner, managed)
	}
	if run := env.get("/r/" + id); !strings.Contains(run, "0.3.1-dev") {
		t.Fatal("the 0.3.1-dev run page lacks its harness")
	}
	unmanaged := env.bench(env.alice, on031(benchOpts{patch: []byte(fixPatch), start: map[string]any{"engine_managed": false, "runner": ""}}))
	if runner, managed := storedRecords(t, env.db, unmanaged); runner.String != "" || !runner.Valid || managed.Int64 != 0 || !managed.Valid {
		t.Fatalf("unmanaged run stored runner %v, engine_managed %v", runner, managed)
	}
	older := env.bench(env.alice, on030(benchOpts{patch: []byte(fixPatch)}))
	if runner, managed := storedRecords(t, env.db, older); runner.Valid || managed.Valid {
		t.Fatalf("a 0.3.0-dev run stored runner %v, engine_managed %v", runner, managed)
	}
}

// The server refuses a 0.3.1-dev run whose notices, error kinds or run records do not follow
// the harness's rules.
func TestBench031Refused(t *testing.T) {
	env := newBenchEnv(t)
	bad := map[string]any{"file": "src/a.ts"}
	miss := func(notice string) [2]map[string]any {
		return [2]map[string]any{toolCall("read_file", bad), toolResult("read_file", missingPath, "missing_arg", notice)}
	}
	ok := [2]map[string]any{toolCall("read_file", map[string]any{"path": "src/a.ts"}), toolResult("read_file", "export const x = 1\n", "", "")}
	timeout := func(notice string) [2]map[string]any {
		return [2]map[string]any{toolCall("run_tests", map[string]any{}), toolResult("run_tests", "error: tests timed out after 120s", "timeout", notice)}
	}
	rules := func(edit func(map[string]any)) map[string]any {
		r := rules031()
		edit(r)
		return r
	}
	repeat := func(edit func(map[string]any)) map[string]any {
		return rules(func(r map[string]any) { edit(r["repeat_failure"].(map[string]any)) })
	}
	flagFalse := toolResult("read_file", missingPath, "missing_arg", "")
	flagFalse["repeat_notice"] = false
	for _, tc := range []struct {
		name string
		o    benchOpts
	}{
		{"no notice on the third failure", on031(benchOpts{late: calls(miss(""), miss(""), miss(""))})},
		{"a notice on the second failure", on031(benchOpts{late: calls(miss(""), miss(noticeMissingPath))})},
		{"a second notice in one streak", on031(benchOpts{late: calls(miss(""), miss(""), miss(noticeMissingPath), miss(noticeMissingPath))})},
		{"the plain notice for a missing argument", on031(benchOpts{late: calls(miss(""), miss(""), miss(noticePlain))})},
		{"a notice naming another argument", on031(benchOpts{late: calls(miss(""), miss(""), miss(benchRules031.RepeatFailure.text("file")))})},
		{"a notice after a success broke the streak", on031(benchOpts{late: calls(miss(""), miss(""), ok, miss(noticeMissingPath))})},
		{"a notice on a test timeout", on031(benchOpts{late: calls(timeout(""), timeout(""), timeout(noticePlain))})},
		{"repeat_notice false", on031(benchOpts{late: append(calls(miss("")), toolCall("read_file", bad), flagFalse)})},
		{"an unknown error_kind", on031(benchOpts{late: calls([2]map[string]any{toolCall("read_file", bad), toolResult("read_file", missingPath, "oops", "")})})},
		{"an error_kind on a success", on031(benchOpts{late: calls([2]map[string]any{toolCall("read_file", bad), toolResult("read_file", "export const x = 1\n", "other", "")})})},
		{"a tool.result with no tool.call", on031(benchOpts{late: []map[string]any{toolResult("read_file", "export const x = 1\n", "", "")}})},
		{"a tool.result after another tool's call", on031(benchOpts{late: []map[string]any{toolCall("search", nil), toolResult("read_file", "export const x = 1\n", "", "")}})},
		{"no engine_managed", on031(benchOpts{start: map[string]any{"engine_managed": nil}})},
		{"engine_managed as text", on031(benchOpts{start: map[string]any{"engine_managed": "true"}})},
		{"no runner", on031(benchOpts{start: map[string]any{"runner": nil}})},
		{"runner as a number", on031(benchOpts{start: map[string]any{"runner": 1}})},
		{"no workspace_alias", on031(benchOpts{start: map[string]any{"workspace_alias": nil}})},
		{"another workspace_alias", on031(benchOpts{start: map[string]any{"workspace_alias": "/work"}})},
		{"0.3.0-dev's bench_rules", on031(benchOpts{start: map[string]any{"bench_rules": rules030()}})},
		{"a repeat count of 2", on031(benchOpts{start: map[string]any{"bench_rules": repeat(func(r map[string]any) { r["count"] = 2 })}})},
		{"another notice", on031(benchOpts{start: map[string]any{"bench_rules": repeat(func(r map[string]any) { r["notice"] = "Try something else." })}})},
		{"an unknown repeat_failure field", on031(benchOpts{start: map[string]any{"bench_rules": repeat(func(r map[string]any) { r["end_run"] = true })}})},
		{"another engine", on031(benchOpts{start: map[string]any{"engine_version": "0.40.18"}})},
	} {
		tc.o.patch = []byte(fixPatch)
		status, v := env.post(env.alice, "abc-001", benchTrace(tc.o), tc.o.patch, "bench", "1")
		if e, _ := v["error"].(map[string]any); status != 400 || e["code"] != "invalid_bench_run" {
			t.Errorf("%s: %d %v", tc.name, status, v)
		}
	}
}

// 0.3.0-dev and older harnesses validate as before: the 0.3.1-dev records are not checked or
// stored, even when a trace carries them.
func TestBench030IgnoresRunRecords(t *testing.T) {
	env := newBenchEnv(t)
	bad := map[string]any{"file": "src/a.ts"}
	events := append(calls(
		[2]map[string]any{toolCall("read_file", bad), toolResult("read_file", missingPath, "oops", "")},
		[2]map[string]any{toolCall("read_file", bad), toolResult("read_file", missingPath, "missing_arg", noticePlain)},
	), toolResult("search", "x", "", ""))
	id := env.bench(env.alice, on030(benchOpts{patch: []byte(fixPatch), late: events, start: map[string]any{"runner": 7, "engine_managed": "x", "workspace_alias": "/elsewhere"}}))
	if runner, managed := storedRecords(t, env.db, id); runner.Valid || managed.Valid {
		t.Fatalf("a 0.3.0-dev run stored runner %v, engine_managed %v", runner, managed)
	}
	env.bench(env.alice, on025(benchOpts{patch: []byte(fixPatch), late: events}))
}
