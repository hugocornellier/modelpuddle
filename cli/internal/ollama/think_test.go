package ollama

import (
	"testing"

	"github.com/ollama/ollama/api"
	"github.com/ollama/ollama/types/model"
)

// Only a thinking model that Ollama runs with the harmony parser (gpt-oss) is known up front
// to think with thinking off; a reply without capabilities says nothing.
func TestThinkingAlwaysOn(t *testing.T) {
	harmony := "<|start|>system<|message|>{{ .System }}<|end|>"
	for _, tc := range []struct {
		name     string
		show     api.ShowResponse
		alwaysOn bool
	}{
		{"gpt-oss", api.ShowResponse{Capabilities: []model.Capability{"completion", "tools", "thinking"}, Details: api.ModelDetails{Family: "gptoss"}, Template: harmony}, true},
		{"gpt-oss family spelled with a dash", api.ShowResponse{Capabilities: []model.Capability{"thinking"}, Details: api.ModelDetails{Family: "gpt-oss"}, Template: harmony}, true},
		{"gpt-oss without the harmony template", api.ShowResponse{Capabilities: []model.Capability{"thinking"}, Details: api.ModelDetails{Family: "gptoss"}, Template: "{{ .Prompt }}"}, false},
		{"no capabilities reported", api.ShowResponse{Details: api.ModelDetails{Family: "gptoss"}, Template: harmony}, false},
		{"no thinking capability", api.ShowResponse{Capabilities: []model.Capability{"completion", "tools"}, Details: api.ModelDetails{Family: "gptoss"}, Template: harmony}, false},
		{"qwen3 thinks but can stop", api.ShowResponse{Capabilities: []model.Capability{"completion", "tools", "thinking"}, Details: api.ModelDetails{Family: "qwen3"}, Template: "{{ if .Think }}<think>{{ end }}"}, false},
	} {
		if got := ThinkingAlwaysOn(&tc.show); got != tc.alwaysOn {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.alwaysOn)
		}
	}
}
