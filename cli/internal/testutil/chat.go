package testutil

import (
	"encoding/json"
	"fmt"
	"io"
)

// ValidateChatRequest checks the message history sent to a fake Ollama server.
func ValidateChatRequest(body io.Reader) (map[string]any, error) {
	var request map[string]any
	if err := json.NewDecoder(body).Decode(&request); err != nil {
		return nil, err
	}
	messages, ok := request["messages"].([]any)
	if !ok {
		return nil, fmt.Errorf("messages missing or invalid")
	}
	var pending map[string]string
	for i, raw := range messages {
		msg, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("message %d is invalid", i)
		}
		role, _ := msg["role"].(string)
		switch role {
		case "system", "user":
			pending = nil
		case "assistant":
			pending = make(map[string]string)
			if calls, ok := msg["tool_calls"].([]any); ok {
				for _, rawCall := range calls {
					call, ok := rawCall.(map[string]any)
					if !ok {
						return nil, fmt.Errorf("message %d has invalid tool call", i)
					}
					fn, ok := call["function"].(map[string]any)
					if !ok {
						return nil, fmt.Errorf("message %d has invalid tool function", i)
					}
					id, _ := call["id"].(string)
					name, _ := fn["name"].(string)
					if id == "" || name == "" {
						return nil, fmt.Errorf("message %d has missing tool call id/name", i)
					}
					pending[id] = name
				}
			}
		case "tool":
			id, _ := msg["tool_call_id"].(string)
			name, _ := msg["tool_name"].(string)
			if pending == nil || id == "" || pending[id] != name {
				return nil, fmt.Errorf("message %d tool result has no matching preceding assistant call: id=%q name=%q", i, id, name)
			}
			delete(pending, id)
		default:
			return nil, fmt.Errorf("message %d has invalid role %q", i, role)
		}
	}
	return request, nil
}
