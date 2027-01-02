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
// cut off (marked timed_out), that ended in a tool call the engine could not parse (marked
// tool_call_error), that the engine refused because the prompt no longer fit the context
// window (marked context_full), or that the engine stopped because the model repeated one
// token (marked repeat_abort), has no usage, and is allowed.
func CheckBenchSubmission(runDir string) error { return checkSubmission(runDir, true) }

func checkSubmission(runDir string, bench bool) error {
	data, err := os.ReadFile(filepath.Join(runDir, "trace.jsonl"))
	if err != nil {
		return fmt.Errorf("read trace: %w", err)
	}
	lines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
	if bench {
		if err := checkBenchOrder(lines); err != nil {
			return err
		}
	}
	requireDurations := false
	for i, line := range lines {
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
		if kind == "llm.response" && bench && (!unknownCount(event["timed_out"]) || !unknownCount(event["tool_call_error"]) || !unknownCount(event["context_full"]) || !unknownCount(event["repeat_abort"])) {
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

// checkBenchOrder holds a benchmark trace to the server's bench rules: schema, run.start
// first and run.end last (with at most one inner run.end, attempt 1's, right before a
// repair.start); the preset harness.msg before any model request or reply; a
// non-empty sampler whose seed is run.start's and which leaves num_ctx and num_predict to the
// pins; and user.interrupt only in a run that ended on a timeout.
func checkBenchOrder(lines [][]byte) error {
	var kinds []string
	var start, end map[string]json.RawMessage
	interrupted, presetSeen := false, false
	for i, line := range lines {
		var event map[string]json.RawMessage
		var kind string
		if json.Unmarshal(line, &event) != nil || json.Unmarshal(event["event"], &kind) != nil {
			return fmt.Errorf("invalid trace line %d", i+1)
		}
		kinds = append(kinds, kind)
		switch kind {
		case "run.start":
			start = event
		case "run.end":
			end = event
		case "user.interrupt":
			interrupted = true
		case "harness.msg":
			var k string
			if json.Unmarshal(event["kind"], &k) == nil && k == "preset" {
				presetSeen = true
			}
		case "llm.request", "llm.response":
			if !presetSeen {
				return fmt.Errorf("trace line %d: %s before the preset harness.msg", i+1, kind)
			}
		}
	}
	if len(kinds) < 3 || kinds[0] != "schema" || kinds[1] != "run.start" || kinds[len(kinds)-1] != "run.end" {
		return errors.New("benchmark trace must run schema, run.start, ..., run.end")
	}
	// A repair round (harness 0.3.0-dev on) keeps attempt 1's run.end inside the trace: it is
	// allowed once, directly followed by repair.start, and repair.start only there.
	repairs := 0
	for i := 2; i < len(kinds)-1; i++ {
		kind := kinds[i]
		switch {
		case kind == "run.end" && kinds[i+1] == "repair.start" && repairs == 0:
			repairs++
		case kind == "repair.start" && kinds[i-1] == "run.end":
		case kind == "schema" || kind == "run.start" || kind == "run.end" || kind == "repair.start":
			return fmt.Errorf("trace line %d: %s inside the run", i+1, kind)
		}
	}
	var reason string
	json.Unmarshal(end["reason"], &reason)
	if interrupted && reason != "timeout" {
		return errors.New("benchmark trace has user.interrupt but did not end on a timeout")
	}
	var sampler map[string]json.RawMessage
	if json.Unmarshal(start["sampler"], &sampler) != nil || len(sampler) == 0 {
		return errors.New("benchmark run.start has no sampler")
	}
	var seed, samplerSeed int64
	if json.Unmarshal(start["seed"], &seed) != nil || json.Unmarshal(sampler["seed"], &samplerSeed) != nil || seed != samplerSeed {
		return errors.New("benchmark sampler seed must equal run.start seed")
	}
	for _, pin := range []string{"num_ctx", "num_predict"} {
		if v, ok := sampler[pin]; ok && !bytes.Equal(bytes.TrimSpace(v), bytes.TrimSpace(start[pin])) {
			return fmt.Errorf("benchmark sampler %s differs from the pinned %s", pin, pin)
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
