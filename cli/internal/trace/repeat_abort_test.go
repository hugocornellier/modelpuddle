package trace

import (
	"errors"
	"testing"
)

// A benchmark reply the engine stopped for repetition has no counts and can still be uploaded;
// without the mark, or in an interactive run, it cannot.
func TestBenchSubmissionAllowsARepeatAbortedReply(t *testing.T) {
	const noCounts = `{"event":"llm.response","prompt_eval_count":null,"eval_count":null`
	for _, tc := range []struct {
		name, line string
		benchErr   error
	}{
		{"marked", noCounts + `,"repeat_abort":true,"engine_error":"prediction aborted, token repeat limit reached"}`, nil},
		{"not marked", noCounts + `,"engine_error":"prediction aborted, token repeat limit reached"}`, ErrIncompleteUsage},
		{"marked null", noCounts + `,"repeat_abort":null}`, ErrIncompleteUsage},
	} {
		dir := writeTrace(t, benchTrace(benchSchema, benchStart, benchPreset, benchReply, tc.line, benchEnd("repeat_abort")))
		if err := CheckBenchSubmission(dir); !errors.Is(err, tc.benchErr) {
			t.Errorf("%s: CheckBenchSubmission() = %v, want %v", tc.name, err, tc.benchErr)
		}
		if err := CheckSubmission(dir); !errors.Is(err, ErrIncompleteUsage) {
			t.Errorf("%s: CheckSubmission() = %v, want %v", tc.name, err, ErrIncompleteUsage)
		}
	}
}
