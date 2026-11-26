package trace

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestBenchSubmissionAllowsOnlyTimedOutReplyWithoutUsage(t *testing.T) {
	for _, tc := range []struct {
		name, trace       string
		benchErr, playErr error
	}{
		{"timed out", "{\"event\":\"llm.response\",\"prompt_eval_count\":null,\"eval_count\":null,\"cancelled\":true,\"timed_out\":\"request\"}\n", nil, ErrIncompleteUsage},
		{"cut without timeout", "{\"event\":\"llm.response\",\"prompt_eval_count\":null,\"eval_count\":null,\"cancelled\":true}\n", ErrIncompleteUsage, ErrIncompleteUsage},
		{"interrupt", "{\"event\":\"user.interrupt\"}\n", ErrIncompleteUsage, ErrIncompleteUsage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "trace.jsonl"), []byte(tc.trace), 0600); err != nil {
				t.Fatal(err)
			}
			if err := CheckBenchSubmission(dir); !errors.Is(err, tc.benchErr) {
				t.Fatalf("CheckBenchSubmission() = %v, want %v", err, tc.benchErr)
			}
			if err := CheckSubmission(dir); !errors.Is(err, tc.playErr) {
				t.Fatalf("CheckSubmission() = %v, want %v", err, tc.playErr)
			}
		})
	}
}
