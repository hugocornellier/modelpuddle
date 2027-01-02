package ollama

import (
	"errors"
	"fmt"
	"net"
	"testing"

	"github.com/ollama/ollama/api"
)

// Only the engine's own whole message is a repetition stop, in the stream or as an HTTP error.
func TestRepeatAbortMatchesOnlyTheEngineMessage(t *testing.T) {
	const msg = "prediction aborted, token repeat limit reached"
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"error line in the stream", errors.New(msg), true},
		{"HTTP error", api.StatusError{StatusCode: 500, Status: "500 Internal Server Error", ErrorMessage: msg}, true},
		{"no error", nil, false},
		{"text before it", errors.New("chat: " + msg), false},
		{"text after it", errors.New(msg + ": retry"), false},
		{"other case", errors.New("Prediction aborted, token repeat limit reached"), false},
		{"only the first half", errors.New("prediction aborted"), false},
		{"runner stopped", errors.New("model runner has unexpectedly stopped, this may be due to resource limitations or an internal error"), false},
		{"HTTP error with more text", api.StatusError{StatusCode: 500, ErrorMessage: "error: " + msg}, false},
		{"HTTP error with the text only in its status", api.StatusError{StatusCode: 500, Status: msg}, false},
		{"connection error that quotes it", &net.OpError{Op: "read", Net: "tcp", Err: errors.New(msg)}, false},
		{"prompt too long", errors.New("the prompt is longer than the context length currently available to the model"), false},
		{"tool call the engine cannot parse", fmt.Errorf("nemochonk: the response ended inside a tool call"), false},
	} {
		if got := RepeatAbort(tc.err); got != tc.want {
			t.Errorf("%s: RepeatAbort(%v) = %v, want %v", tc.name, tc.err, got, tc.want)
		}
	}
	if ToolCallParseError(errors.New(msg)) || PromptTooLong(errors.New(msg)) {
		t.Error("a repetition stop is taken for another kind of engine error")
	}
}
