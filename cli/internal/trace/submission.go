package trace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var ErrIncompleteUsage = errors.New("This run was cut off mid-reply, so its token count is incomplete and it cannot be submitted. Let the model finish before /done.")
var ErrIncompleteInference = errors.New("This run is missing inference time for a model reply and cannot be submitted.")

// CheckSubmission reads the trace that will be uploaded and rejects unknown reply usage.
func CheckSubmission(runDir string) error { return checkSubmission(runDir, false) }

// CheckBenchSubmission is CheckSubmission for a benchmark run: a reply that a time limit
// cut off (marked timed_out) has no usage, and is allowed.
func CheckBenchSubmission(runDir string) error { return checkSubmission(runDir, true) }

func checkSubmission(runDir string, bench bool) error {
	data, err := os.ReadFile(filepath.Join(runDir, "trace.jsonl"))
	if err != nil {
		return fmt.Errorf("read trace: %w", err)
	}
	requireDurations := false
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
		if kind == "run.start" {
			var version string
			if err := json.Unmarshal(event["harness_version"], &version); err == nil {
				requireDurations = recordsDurations(version)
			}
		}
		if kind == "llm.response" && bench && !unknownCount(event["timed_out"]) {
			continue
		}
		if kind == "llm.response" && (unknownCount(event["prompt_eval_count"]) || unknownCount(event["eval_count"])) {
			return ErrIncompleteUsage
		}
		if kind == "llm.response" && requireDurations && (unknownCount(event["prompt_eval_duration_ms"]) || unknownCount(event["eval_duration_ms"])) {
			return ErrIncompleteInference
		}
	}
	return nil
}

func recordsDurations(version string) bool {
	parts := strings.SplitN(strings.SplitN(version, "-", 2)[0], ".", 3)
	if len(parts) != 3 {
		return false
	}
	major, e1 := strconv.Atoi(parts[0])
	minor, e2 := strconv.Atoi(parts[1])
	patch, e3 := strconv.Atoi(parts[2])
	return e1 == nil && e2 == nil && e3 == nil && (major > 0 || minor > 1 || minor == 1 && patch >= 2)
}

func unknownCount(raw json.RawMessage) bool {
	return len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}
