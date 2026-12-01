package ollama

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"modelpuddle.com/puddle/internal/harness"
)

func TestFriendlyUnavailableMessage(t *testing.T) {
	err := FriendlyError(&net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")})
	if err.Error() != UnavailableMessage || !strings.Contains(err.Error(), "puddle setup") {
		t.Fatalf("connection message: %v", err)
	}
	if strings.Contains(strings.ToLower(err.Error()), "qwen") {
		t.Fatalf("message recommended a model: %v", err)
	}
	other := errors.New("workspace failed")
	if FriendlyError(other) != other {
		t.Fatal("unrelated error was hidden")
	}
}

func TestEngineVersionFromAPIOrNull(t *testing.T) {
	version := `{"version":"0.40.18"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/version" || version == "" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, version)
	}))
	defer server.Close()
	client, err := New(server.URL, "fake:latest", harness.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if got := client.EngineVersion(context.Background()); got != "0.40.18" {
		t.Fatalf("engine version: %v", got)
	}
	version = `{"version":""}`
	if got := client.EngineVersion(context.Background()); got != nil {
		t.Fatalf("empty engine version: %v", got)
	}
	version = ""
	if got := client.EngineVersion(context.Background()); got != nil {
		t.Fatalf("engine without /api/version: %v", got)
	}
}

// The messages are the ones Ollama 0.40.18 ended qwen3.5:4b's streams with in the Nov 27
// sweep (runs 20261127T073307, T074256, T104633).
func TestToolCallParseErrorMatchesOnlyTheEngineParser(t *testing.T) {
	for _, msg := range []string{
		"XML syntax error on line 3: element <function> closed by </parameter>",
		"XML syntax error on line 6: element <function> closed by </parameter>",
		"XML syntax error on line 6: unexpected EOF",
		"failed to parse XML: XML syntax error on line 2: unexpected EOF",
		// Ministral's parser in the Dec 1 sweep (ministral-3:8b, runs 20261201T140450 and
		// T143325).
		"invalid character 'o' looking for beginning of object key string",
		"tool 'create_directory' not found",
	} {
		if !ToolCallParseError(errors.New(msg)) {
			t.Errorf("%q not seen as a tool call parse error", msg)
		}
	}
	var clientDecode error
	if clientDecode = json.Unmarshal([]byte("{o}"), new(map[string]any)); clientDecode == nil || clientDecode.Error() != "invalid character 'o' looking for beginning of object key string" {
		t.Fatalf("client decode error: %v", clientDecode)
	}
	for _, err := range []error{
		nil,
		errors.New("model runner has unexpectedly stopped, this may be due to resource limitations"),
		errors.New("Ollama stream ended without done"),
		&net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset by peer")},
		// The engine's own JSON failures carry a prefix, and an unknown tool is matched whole.
		errors.New("error unmarshalling llama-server response: invalid character 'o' looking for beginning of object key string"),
		errors.New("model 'create_directory' not found"),
		errors.New("tool 'create_directory' not found, try pulling it first"),
		// The same text from the client's own decoder is the harness's failure.
		clientDecode,
		fmt.Errorf("chat: %w", clientDecode),
		&json.UnmarshalTypeError{Value: "string", Type: nil},
	} {
		if ToolCallParseError(err) {
			t.Errorf("%v seen as a tool call parse error", err)
		}
	}
}

// How the engine ends a chat with a parser error: an {"error": ...} line when the stream is
// under way (as in the Dec 1 sweep, after the model's text), or an error status when the
// error is its first output. The client must see each through the real api package.
func TestToolCallParseErrorThroughTheAPIClient(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   bool
	}{
		{"bad arguments mid-stream", 200, `{"message":{"role":"assistant","content":"Let me fix it."},"done":false}` + "\n" + `{"error":"invalid character 'o' looking for beginning of object key string"}` + "\n", true},
		{"unknown tool mid-stream", 200, `{"message":{"role":"assistant","content":"Let me fix it."},"done":false}` + "\n" + `{"error":"tool 'create_directory' not found"}` + "\n", true},
		{"unknown tool as first output", 500, `{"error":"tool 'create_directory' not found"}`, true},
		{"XML as first output", 500, `{"error":"XML syntax error on line 6: unexpected EOF"}`, true},
		// A bare JSON message before any reply may be the engine failing to tokenize the prompt.
		{"bare JSON message as first output", 500, `{"error":"invalid character 'o' looking for beginning of object key string"}`, false},
		{"runner failure mid-stream", 200, `{"message":{"role":"assistant","content":"Let me fix it."},"done":false}` + "\n" + `{"error":"error unmarshalling llama-server response: invalid character 'o' looking for beginning of object key string"}` + "\n", false},
		// A reply line the client cannot decode is the harness's failure, never the model's.
		{"line the client cannot decode", 200, `{"message":{"role":"assistant","content":"Let me fix it.","tool_calls":[{"function":{"name":"read_file","arguments":"{o}"}}]},"done":false}` + "\n", false},
		{"line of the wrong type", 200, `{"message":{"role":"assistant","content":"invalid character 'o' looking for beginning of object key string"},"done":"invalid character 'o'"}` + "\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/x-ndjson")
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			client, err := New(server.URL, "fake:latest", harness.Config{})
			if err != nil {
				t.Fatal(err)
			}
			req, _, err := client.Request(nil)
			if err != nil {
				t.Fatal(err)
			}
			_, _, _, err = client.Chat(context.Background(), req, nil)
			if err == nil {
				t.Fatal("chat did not fail")
			}
			if got := ToolCallParseError(err); got != tc.want {
				t.Fatalf("ToolCallParseError(%v) = %v", err, got)
			}
		})
	}
}
