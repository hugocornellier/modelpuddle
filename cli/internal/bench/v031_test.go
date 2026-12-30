package bench

import (
	"context"
	"strings"
	"testing"

	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/trace"
)

const (
	// noNewText is the model case's call (run 20261205T053257-84603e76a7b8c74a): an edit
	// without new_text.
	noNewText    = `{"role":"assistant","tool_calls":[{"function":{"name":"edit_file","arguments":{"path":"src/useProfile.ts","old_text":"[options]"}}}]}`
	aliasRead    = `{"role":"assistant","tool_calls":[{"function":{"name":"read_file","arguments":{"path":"/workspace/src/useProfile.ts"}}}]}`
	aliasFix     = `{"role":"assistant","tool_calls":[{"function":{"name":"edit_file","arguments":{"path":"/workspace/src/useProfile.ts","old_text":"[options]","new_text":"[userId]"}}}]}`
	runnerPS     = `{"models":[{"name":"fake:latest","model":"fake:latest","size":22247123189,"size_vram":22247123189,"context_length":65536,"details":{"quantization_level":"Q4_K_M"},"runner":"llamacpp"}]}`
	notice031Arg = "This exact call has now failed 3 times in a row with the same error and will fail again, so you must change the call and include the new_text argument."
)

func toolResults(evs []map[string]any) []map[string]any {
	var out []map[string]any
	for _, e := range evs {
		if e["event"] == "tool.result" {
			out = append(out, e)
		}
	}
	return out
}

// A 0.3.1-dev run (and a 0.3.2-dev, 0.3.3-dev, 0.3.4-dev, 0.3.5-dev, 0.3.6-dev, 0.3.7-dev or 0.3.8-dev one, which keep these rules): the third identical failure
// in a row gets the notice naming the missing argument (once), every failed result records its
// error_kind, /workspace paths reach the workspace, run.start records runner and
// engine_managed, run.end engine_memory keeps the runner, and the trace passes the bench
// submission checks.
func TestBench031RepeatNoticeAliasAndRecords(t *testing.T) {
	if harness.BenchVersion != "0.3.1-dev" && harness.BenchVersion != "0.3.2-dev" && harness.BenchVersion != "0.3.3-dev" && harness.BenchVersion != "0.3.4-dev" && harness.BenchVersion != "0.3.5-dev" && harness.BenchVersion != "0.3.6-dev" && harness.BenchVersion != "0.3.7-dev" && harness.BenchVersion != "0.3.8-dev" {
		t.Fatalf("bench version %s", harness.BenchVersion)
	}
	replies := []string{noNewText, noNewText, noNewText, noNewText, aliasRead, aliasFix, testCall, stopReply}
	f := newFakeOllama(t, func(i int) string { return replies[min(i, len(replies))-1] })
	f.mu.Lock()
	f.ps = runnerPS
	f.mu.Unlock()
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1, EngineManaged: true}, minimal(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if line.Reason != "done" || line.HarnessVersion != harness.BenchVersion {
		t.Fatalf("line: %+v", line)
	}
	evs := events(t, line.RunDir)
	results := toolResults(evs)
	if len(results) != 7 {
		t.Fatalf("tool results: %d", len(results))
	}
	for i, r := range results {
		out, _ := r["output"].(string)
		_, notice := r["repeat_notice"]
		switch {
		case i < 4:
			if r["error_kind"] != "missing_arg" || !strings.Contains(out, "missing new_text") {
				t.Fatalf("result %d: %v", i+1, r)
			}
			if (i == 2) != notice || (i == 2) != strings.HasSuffix(out, "\n"+notice031Arg) {
				t.Fatalf("result %d notice: %v", i+1, r)
			}
		default:
			if _, ok := r["error_kind"]; ok || notice {
				t.Fatalf("result %d: %v", i+1, r)
			}
		}
	}
	if out := results[4]["output"].(string); !strings.Contains(out, "useProfile") {
		t.Fatalf("alias read: %q", out)
	}
	// The model saw the notice in the tool message of its 4th request.
	msgs := f.requests[3]["messages"].([]any)
	last := msgs[len(msgs)-1].(map[string]any)
	if last["role"] != "tool" || !strings.HasSuffix(last["content"].(string), notice031Arg) {
		t.Fatalf("4th request ends with %v", last)
	}
	start := evs[1]
	rules := start["bench_rules"].(map[string]any)
	rf, _ := rules["repeat_failure"].(map[string]any)
	if start["event"] != "run.start" || start["harness_version"] != harness.BenchVersion || start["engine_managed"] != true || start["runner"] != "llamacpp" || start["workspace_alias"] != "/workspace" || rf["count"] != float64(3) {
		t.Fatalf("run.start: %v", start)
	}
	m, _ := evs[len(evs)-1]["engine_memory"].(map[string]any)
	if m["runner"] != "llamacpp" || line.EngineMemory == nil || line.EngineMemory.Runner != "llamacpp" {
		t.Fatalf("engine_memory: %v %+v", m, line.EngineMemory)
	}
	if err := trace.CheckBenchSubmission(line.RunDir); err != nil {
		t.Fatal(err)
	}
}

// Without /api/ps there is no runner to record: run.start keeps runner "" and engine_managed
// says what the job says.
func TestBench031RecordsWithoutProcessList(t *testing.T) {
	f := newFakeOllama(t, func(i int) string {
		return []string{readCall, fixCall, testCall, stopReply}[min(i, 4)-1]
	})
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, minimal(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	evs := events(t, line.RunDir)
	start := evs[1]
	if runner, ok := start["runner"]; !ok || runner != "" || start["engine_managed"] != false {
		t.Fatalf("run.start: %v", start)
	}
	for _, r := range toolResults(evs) {
		if _, ok := r["error_kind"]; ok {
			t.Fatalf("successful result with error_kind: %v", r)
		}
		if _, ok := r["repeat_notice"]; ok {
			t.Fatalf("notice: %v", r)
		}
	}
	if _, ok := evs[len(evs)-1]["engine_memory"]; ok {
		t.Fatalf("run.end: %v", evs[len(evs)-1])
	}
}

// The sweep's own runner passes Options.EngineManaged on to every job.
func TestSweepPassesEngineManaged(t *testing.T) {
	for _, managed := range []bool{true, false} {
		f := newFakeOllama(t, func(i int) string {
			return []string{readCall, fixCall, testCall, stopReply}[min(i, 4)-1]
		})
		o := Options{Home: t.TempDir(), OllamaURL: f.URL, Preset: minimal(t), EngineManaged: managed}
		o.defaults()
		line, err := o.Run(context.Background(), Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if start := events(t, line.RunDir)[1]; start["engine_managed"] != managed {
			t.Fatalf("managed %v: run.start %v", managed, start)
		}
	}
}
