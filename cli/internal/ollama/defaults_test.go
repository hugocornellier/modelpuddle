package ollama

import (
	"reflect"
	"testing"
)

func TestModelDefaultsReadsShippedSampler(t *testing.T) {
	params := "repeat_penalty                 1\nstop                           \"<|im_start|>\"\nstop                           \"<|im_end|>\"\ntemperature                    0.6\ntop_k                          20\ntop_p                          0.95\nmin_p                          0\npresence_penalty               1.5\nnum_ctx                        4096\n"
	got := ModelDefaults(params, 7)
	want := map[string]any{"seed": 7, "repeat_penalty": 1.0, "temperature": 0.6, "top_k": 20, "top_p": 0.95, "min_p": 0.0, "presence_penalty": 1.5}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	if got := ModelDefaults("", 2); !reflect.DeepEqual(got, map[string]any{"seed": 2}) {
		t.Fatalf("no parameters: %v", got)
	}
}
