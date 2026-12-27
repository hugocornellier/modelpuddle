package trace

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckSubmissionUsesTraceUsage(t *testing.T) {
	for _, tc := range []struct {
		name, trace string
		wantErr     error
	}{
		{"complete", "{\"event\":\"llm.response\",\"prompt_eval_count\":10,\"eval_count\":2}\n", nil},
		{"null prompt", "{\"event\":\"llm.response\",\"prompt_eval_count\":null,\"eval_count\":2}\n", ErrIncompleteUsage},
		{"null completion", "{\"event\":\"llm.response\",\"prompt_eval_count\":10,\"eval_count\":null}\n", ErrIncompleteUsage},
		{"interrupt event", "{\"event\":\"user.interrupt\",\"streamed_chunks\":3}\n", ErrIncompleteUsage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "trace.jsonl"), []byte(tc.trace), 0600); err != nil {
				t.Fatal(err)
			}
			if err := CheckSubmission(dir); !errors.Is(err, tc.wantErr) {
				t.Fatalf("CheckSubmission() = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestCheckSubmissionRequiresNewHarnessDurations(t *testing.T) {
	for _, tc := range []struct {
		name, version, reply string
		wantErr              error
	}{
		{"new complete", "0.1.2-dev", `{"prompt_eval_count":10,"eval_count":2,"prompt_eval_duration_ms":0,"eval_duration_ms":12}`, nil},
		{"new missing prompt", "0.1.2-dev", `{"prompt_eval_count":10,"eval_count":2,"eval_duration_ms":12}`, ErrIncompleteInference},
		{"new null eval", "0.1.2-dev", `{"prompt_eval_count":10,"eval_count":2,"prompt_eval_duration_ms":5,"eval_duration_ms":null}`, ErrIncompleteInference},
		{"later harness", "0.2.0", `{"prompt_eval_count":10,"eval_count":2}`, ErrIncompleteInference},
		{"previous harness", "0.1.1-dev", `{"prompt_eval_count":10,"eval_count":2}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			trace := `{"event":"run.start","harness_version":"` + tc.version + `"}` + "\n" + `{"event":"llm.response",` + tc.reply[1:] + "\n"
			if err := os.WriteFile(filepath.Join(dir, "trace.jsonl"), []byte(trace), 0600); err != nil {
				t.Fatal(err)
			}
			if err := CheckSubmission(dir); !errors.Is(err, tc.wantErr) {
				t.Fatalf("CheckSubmission() = %v, want %v", err, tc.wantErr)
			}
		})
	}
}
