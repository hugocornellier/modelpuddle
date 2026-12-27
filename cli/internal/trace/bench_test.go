package trace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	benchSchema = `{"event":"schema","version":1}`
	benchStart  = `{"event":"run.start","seed":4,"num_ctx":16384,"num_predict":4096,"sampler":{"seed":4,"temperature":0.7}}`
	benchPreset = `{"event":"harness.msg","kind":"preset","text":"fix it","turn":1}`
	benchReply  = `{"event":"llm.response","prompt_eval_count":10,"eval_count":2}`
)

func benchEnd(reason string) string { return `{"event":"run.end","reason":"` + reason + `"}` }

func benchTrace(lines ...string) string { return strings.Join(lines, "\n") + "\n" }

func writeTrace(t *testing.T, trace string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "trace.jsonl"), []byte(trace), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestBenchSubmissionAllowsOnlyTimedOutReplyWithoutUsage(t *testing.T) {
	for _, tc := range []struct {
		name, line, reason string
		benchErr, playErr  error
	}{
		{"timed out", "{\"event\":\"llm.response\",\"prompt_eval_count\":null,\"eval_count\":null,\"cancelled\":true,\"timed_out\":\"request\"}", "timeout", nil, ErrIncompleteUsage},
		{"tool call the engine could not parse", "{\"event\":\"llm.response\",\"prompt_eval_count\":null,\"eval_count\":null,\"tool_call_error\":\"XML syntax error on line 3: element <function> closed by </parameter>\"}", "done", nil, ErrIncompleteUsage},
		{"tool call to a tool the engine does not know", "{\"event\":\"llm.response\",\"prompt_eval_count\":null,\"eval_count\":null,\"tool_call_error\":\"tool 'create_directory' not found\"}", "done", nil, ErrIncompleteUsage},
		{"cut without timeout", "{\"event\":\"llm.response\",\"prompt_eval_count\":null,\"eval_count\":null,\"cancelled\":true}", "timeout", ErrIncompleteUsage, ErrIncompleteUsage},
		{"interrupt", "{\"event\":\"user.interrupt\"}", "timeout", ErrIncompleteUsage, ErrIncompleteUsage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeTrace(t, benchTrace(benchSchema, benchStart, benchPreset, tc.line, benchEnd(tc.reason)))
			if err := CheckBenchSubmission(dir); !errors.Is(err, tc.benchErr) {
				t.Fatalf("CheckBenchSubmission() = %v, want %v", err, tc.benchErr)
			}
			if err := CheckSubmission(dir); !errors.Is(err, tc.playErr) {
				t.Fatalf("CheckSubmission() = %v, want %v", err, tc.playErr)
			}
		})
	}
}

func TestBenchSubmissionHoldsTheServerOrderRules(t *testing.T) {
	for _, tc := range []struct {
		name, trace, wantErr string
	}{
		{"valid", benchTrace(benchSchema, benchStart, benchPreset, benchReply, benchEnd("done")), ""},
		{"event before run.start", benchTrace(benchSchema, benchPreset, benchStart, benchReply, benchEnd("done")), "schema, run.start"},
		{"event after run.end", benchTrace(benchSchema, benchStart, benchPreset, benchReply, benchEnd("done"), `{"event":"test.run"}`), "schema, run.start"},
		{"no schema", benchTrace(benchStart, benchPreset, benchReply, benchEnd("done")), "schema, run.start"},
		{"two run.end", benchTrace(benchSchema, benchStart, benchPreset, benchEnd("done"), benchReply, benchEnd("done")), "inside the run"},
		{"reply before preset", benchTrace(benchSchema, benchStart, `{"event":"llm.request","index":1}`, benchPreset, benchReply, benchEnd("done")), "llm.request before the preset"},
		{"nudge is not the preset", benchTrace(benchSchema, benchStart, `{"event":"harness.msg","kind":"nudge"}`, benchReply, benchEnd("done")), "before the preset"},
		{"interrupt without timeout", benchTrace(benchSchema, benchStart, benchPreset, `{"event":"user.interrupt"}`, benchEnd("abandoned")), "did not end on a timeout"},
		{"empty sampler", benchTrace(benchSchema, `{"event":"run.start","seed":4,"sampler":{}}`, benchPreset, benchReply, benchEnd("done")), "no sampler"},
		{"no sampler", benchTrace(benchSchema, `{"event":"run.start","seed":4}`, benchPreset, benchReply, benchEnd("done")), "no sampler"},
		{"sampler seed differs", benchTrace(benchSchema, `{"event":"run.start","seed":4,"sampler":{"seed":5}}`, benchPreset, benchReply, benchEnd("done")), "seed must equal"},
		{"sampler without seed", benchTrace(benchSchema, `{"event":"run.start","seed":4,"sampler":{"temperature":0.7}}`, benchPreset, benchReply, benchEnd("done")), "seed must equal"},
		{"sampler num_ctx differs", benchTrace(benchSchema, `{"event":"run.start","seed":4,"num_ctx":16384,"sampler":{"seed":4,"num_ctx":4096}}`, benchPreset, benchReply, benchEnd("done")), "num_ctx differs"},
		{"sampler num_predict differs", benchTrace(benchSchema, `{"event":"run.start","seed":4,"num_predict":4096,"sampler":{"seed":4,"num_predict":128}}`, benchPreset, benchReply, benchEnd("done")), "num_predict differs"},
		{"sampler num_ctx equals the pin", benchTrace(benchSchema, `{"event":"run.start","seed":4,"num_ctx":16384,"sampler":{"seed":4,"num_ctx":16384}}`, benchPreset, benchReply, benchEnd("done")), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckBenchSubmission(writeTrace(t, tc.trace))
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("CheckBenchSubmission() = %v, want %q", err, tc.wantErr)
			}
		})
	}
}
