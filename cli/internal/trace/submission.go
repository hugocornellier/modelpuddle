package trace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var ErrIncompleteUsage = errors.New("This run was cut off mid-reply, so its token count is incomplete and it cannot be submitted. Let the model finish before /done.")

// CheckSubmission reads the trace that will be uploaded and rejects unknown reply usage.
func CheckSubmission(runDir string) error {
	data, err := os.ReadFile(filepath.Join(runDir, "trace.jsonl"))
	if err != nil {
		return fmt.Errorf("read trace: %w", err)
	}
	for i, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var event map[string]json.RawMessage
		if err := json.Unmarshal(line, &event); err != nil {
			return fmt.Errorf("invalid trace line %d: %w", i+1, err)
		}
		var kind string
		if err := json.Unmarshal(event["event"], &kind); err != nil {
			return fmt.Errorf("invalid trace event on line %d: %w", i+1, err)
		}
		if kind == "user.interrupt" {
			return ErrIncompleteUsage
		}
		if kind == "llm.response" && (unknownCount(event["prompt_eval_count"]) || unknownCount(event["eval_count"])) {
			return ErrIncompleteUsage
		}
	}
	return nil
}

func unknownCount(raw json.RawMessage) bool {
	return len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}
