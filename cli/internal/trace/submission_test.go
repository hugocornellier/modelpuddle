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
