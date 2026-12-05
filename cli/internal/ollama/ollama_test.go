package ollama

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/ollama/ollama/api"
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

// engineToolCallErrors are the messages Ollama 0.40.18 ended four Dec 2-3 v2 runs with
// (testdata, copied from each run's trace): flint:40b's GLM parser could not pair the call's
// <arg_key> and <arg_value> tags, and gpt-oss:20b's harmony parser could not read the call's
// arguments as JSON (a raw tab inside a string, a value after the object).
func engineToolCallErrors(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("testdata/engine-tool-call-errors-dec2-3.json")
	if err != nil {
		t.Fatal(err)
	}
	var runs []struct{ Run, Error string }
	if err := json.Unmarshal(b, &runs); err != nil || len(runs) != 4 {
		t.Fatalf("testdata: %d runs, %v", len(runs), err)
	}
	var msgs []string
	for _, r := range runs {
		msgs = append(msgs, r.Error)
	}
	return msgs
}

// The harmony (gpt-oss) and GLM (glm-4.7, flint) parsers' messages for a call they cannot
// take are the model's mistake, as the run's own messages and every sibling form of the GLM
// parser (model/parsers/glm46.go, v0.40.18); anything else with similar words is not.
func TestToolCallParseErrorTakesHarmonyAndGLMMessages(t *testing.T) {
	msgs := append(engineToolCallErrors(t),
		`error parsing tool call: raw='{"path":"a.go",}', err=invalid character '}' looking for beginning of object key string`,
		"mismatched arg_key and arg_value counts: 2 keys, 1 values",
		`tool "create_directory" is not declared`,
		`required argument "path" is missing for tool "read_file"`,
		"empty function name",
		"empty argument name",
		"incomplete GLM tool call: mismatched arg_key and arg_value counts: 1 keys, 0 values",
		`incomplete GLM tool call: required argument "new_text" is missing for tool "edit_file"`,
		"incomplete GLM tool call: XML syntax error on line 1: unexpected EOF",
	)
	for _, msg := range msgs {
		if !ToolCallParseError(errors.New(msg)) {
			t.Errorf("%q not seen as a tool call parse error", msg)
		}
		if !ToolCallParseError(api.StatusError{StatusCode: 500, ErrorMessage: msg}) {
			t.Errorf("%q as an error status not seen as a tool call parse error", msg)
		}
	}
	harmony := msgs[3]
	for _, err := range []error{
		// The engine's own failures carry their own prefix, wherever the parser's words appear.
		errors.New("error unmarshalling llama-server response: " + harmony),
		errors.New("chat: " + harmony),
		errors.New("error parsing tool call"),
		// GLM messages are matched whole.
		errors.New("mismatched arg_key and arg_value counts: 0 keys, 1 values, retrying"),
		errors.New("mismatched arg_key and arg_value counts"),
		errors.New(`tool "read_file" is not declared in the template`),
		errors.New("empty function name in the chat template"),
		errors.New("incomplete GLM tool call: "),
		errors.New("model runner has unexpectedly stopped, this may be due to resource limitations"),
		&net.OpError{Op: "read", Net: "tcp", Err: errors.New(harmony)},
		// The client's own decode failure is the harness's, even mid-stream.
		&json.SyntaxError{Offset: 1},
		fmt.Errorf("chat: %w", &json.UnmarshalTypeError{Value: "string"}),
	} {
		if ToolCallParseError(err) {
			t.Errorf("%v seen as a tool call parse error", err)
		}
	}
}

// gemma4Messages are the Gemma 4 parser's messages for a call it cannot take, built the way
// engine v0.40.21's parseGemma4ToolCall builds them (model/parsers/gemma4.go): the arguments
// error is fmt.Errorf("invalid arguments in call to tool %q: %w", name, errors.Join(jsonErr,
// repairErr)), with encoding/json's own error.
func gemma4Messages(t *testing.T) []string {
	t.Helper()
	repair := errors.New("repair failed to produce valid JSON arguments")
	var msgs []string
	for _, c := range []struct{ name, args string }{
		{"edit_file", `{"path":"lib/a.dart" "old_text":"x"}`},
		{"run_tests", `{"args":`},
		{`odd "name"`, `{1}`},
	} {
		jsonErr := json.Unmarshal([]byte(c.args), new(map[string]any))
		if jsonErr == nil {
			t.Fatalf("%s parsed", c.args)
		}
		msgs = append(msgs, fmt.Errorf("invalid arguments in call to tool %q: %w", c.name, errors.Join(jsonErr, repair)).Error())
	}
	if want := "invalid arguments in call to tool \"run_tests\": unexpected end of JSON input\nrepair failed to produce valid JSON arguments"; msgs[1] != want {
		t.Fatalf("message %q, want %q", msgs[1], want)
	}
	return append(msgs, "expected 'call:' prefix", "expected '{' in tool call")
}

// Engine v0.40.19 on ends a Gemma 4 run's stream with the parser's error (older engines
// dropped the bad call); it is the model's malformed call, as a stream's last line or as an
// error status, and only the parser's whole message counts.
func TestToolCallParseErrorTakesGemma4Messages(t *testing.T) {
	msgs := gemma4Messages(t)
	line := func(msg string) string {
		b, _ := json.Marshal(map[string]string{"error": msg})
		return string(b)
	}
	reply := `{"message":{"role":"assistant","thinking":"I will edit the file."},"done":false}` + "\n"
	for _, msg := range msgs {
		if !ToolCallParseError(errors.New(msg)) || !ToolCallParseError(api.StatusError{StatusCode: 500, ErrorMessage: msg}) {
			t.Errorf("%q not seen as a tool call parse error", msg)
		}
		for _, body := range []struct {
			status int
			text   string
		}{{200, reply + line(msg) + "\n"}, {500, line(msg)}} {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/x-ndjson")
				w.WriteHeader(body.status)
				fmt.Fprint(w, body.text)
			}))
			client, err := New(server.URL, "gemma4:31b", harness.Config{})
			if err != nil {
				t.Fatal(err)
			}
			req, _, _ := client.Request(nil)
			_, _, _, err = client.Chat(context.Background(), req, nil)
			server.Close()
			if err == nil || !ToolCallParseError(err) {
				t.Errorf("%q with status %d through the client: %v", msg, body.status, err)
			}
		}
	}
	for _, err := range []error{
		// Without the repair's line, or with anything around the message, it is not the parser's.
		errors.New(`invalid arguments in call to tool "edit_file": unexpected end of JSON input`),
		errors.New(`invalid arguments in call to tool "edit_file": unexpected end of JSON input` + "\nrepair failed to produce valid JSON arguments, retrying"),
		errors.New("error unmarshalling llama-server response: " + msgs[0]),
		errors.New("chat: expected 'call:' prefix"),
		errors.New("expected '{' in tool call arguments"),
		errors.New("repair failed to produce valid JSON arguments"),
		&net.OpError{Op: "read", Net: "tcp", Err: errors.New(msgs[3])},
	} {
		if ToolCallParseError(err) {
			t.Errorf("%q seen as a tool call parse error", err)
		}
	}
}

// llamaServerToolCallErrors are the messages the engine's llama-server runner ended three runs
// with (testdata, copied from each run's trace: lfm2.5:24b decompile-001 seed 3 on v0.40.18,
// and qwen3:4b-instruct webdev-001 seed 2 twice on v0.40.21), then the same message built the
// way the runner builds it (llm/llama_server.go, accumulatedToolCalls) for other malformed
// arguments, with encoding/json's own errors through api.ToolCallFunctionArguments.
func llamaServerToolCallErrors(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("testdata/engine-tool-call-errors-llama-server.json")
	if err != nil {
		t.Fatal(err)
	}
	var runs []struct{ Run, Error string }
	if err := json.Unmarshal(b, &runs); err != nil || len(runs) != 3 {
		t.Fatalf("testdata: %d runs, %v", len(runs), err)
	}
	var msgs []string
	for _, r := range runs {
		msgs = append(msgs, r.Error)
	}
	for _, c := range []struct{ name, args string }{
		{"edit_file", `{"path":"src/useProfile.ts","old_text":"const options = {`},
		{"edit_file", "{\"path\":\"a.go\",\"old_text\":\"\tif x {\"}"},
		{"write_file", `{"path":"a.ts","content":"x"}}`},
		{"read_file", `{path:"a.ts"}`},
		{"read_file", `{'path':'a.ts'}`},
		{`odd "name"`, `{"path" "a.ts"}`},
	} {
		var args api.ToolCallFunctionArguments
		jsonErr := json.Unmarshal([]byte(c.args), &args)
		if jsonErr == nil {
			t.Fatalf("%s parsed", c.args)
		}
		msgs = append(msgs, fmt.Errorf("llama-server returned invalid tool call arguments for %q: %w", c.name, jsonErr).Error())
	}
	if want := `llama-server returned invalid tool call arguments for "read_file": invalid character '\'' looking for beginning of object key string`; msgs[7] != want {
		t.Fatalf("message %q, want %q", msgs[7], want)
	}
	return msgs
}

// The llama-server runner's message for a call whose arguments are not JSON is the model's
// malformed call, as a stream's last line or as an error status; only the whole message with
// encoding/json's syntax error after the tool name counts, never the runner's own failures.
func TestToolCallParseErrorTakesLlamaServerMessages(t *testing.T) {
	msgs := llamaServerToolCallErrors(t)
	line := func(msg string) string {
		b, _ := json.Marshal(map[string]string{"error": msg})
		return string(b)
	}
	reply := `{"message":{"role":"assistant","content":"Let me fix the hook."},"done":false}` + "\n"
	for _, msg := range msgs {
		if !ToolCallParseError(errors.New(msg)) || !ToolCallParseError(api.StatusError{StatusCode: 500, ErrorMessage: msg}) {
			t.Errorf("%q not seen as a tool call parse error", msg)
		}
		for _, body := range []struct {
			status int
			text   string
		}{{200, reply + line(msg) + "\n"}, {500, line(msg)}} {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/x-ndjson")
				w.WriteHeader(body.status)
				fmt.Fprint(w, body.text)
			}))
			client, err := New(server.URL, "qwen3:4b-instruct", harness.Config{})
			if err != nil {
				t.Fatal(err)
			}
			req, _, _ := client.Request(nil)
			_, _, _, err = client.Chat(context.Background(), req, nil)
			server.Close()
			if err == nil || !ToolCallParseError(err) {
				t.Errorf("%q with status %d through the client: %v", msg, body.status, err)
			}
		}
	}
	run := msgs[1]
	for _, err := range []error{
		// Infrastructure-style text after the name is not the model's JSON.
		errors.New(`llama-server returned invalid tool call arguments for "edit_file": read tcp 127.0.0.1:52144->127.0.0.1:52101: read: connection reset by peer`),
		errors.New(`llama-server returned invalid tool call arguments for "edit_file": `),
		errors.New(`llama-server returned invalid tool call arguments for edit_file: unexpected end of JSON input`),
		// The runner's own failures reading llama-server's stream, whatever words follow.
		errors.New("error unmarshalling llama-server chat response: unexpected end of JSON input"),
		errors.New("error unmarshalling llama-server response: " + run),
		errors.New("llama-server chat error: map[code:500 message:" + run + "]"),
		errors.New("an error was encountered while running the model: unexpected EOF"),
		errors.New("error reading llama-server chat response: unexpected EOF"),
		errors.New("llama-server returned no grammar for the schema"),
		// The message is matched whole.
		errors.New("chat: " + run),
		errors.New(run + ", retrying"),
		errors.New(run + "\nunexpected end of JSON input"),
		&net.OpError{Op: "read", Net: "tcp", Err: errors.New(run)},
		// The client's own decode failure is the harness's.
		&json.SyntaxError{Offset: 1},
	} {
		if ToolCallParseError(err) {
			t.Errorf("%q seen as a tool call parse error", err)
		}
	}
}

// The runs' messages reach ToolCallParseError through the real api client both as a
// stream's last line and as an error status, and a runner failure with the same words does not.
func TestHarmonyAndGLMMessagesThroughTheAPIClient(t *testing.T) {
	msgs := engineToolCallErrors(t)
	line := func(msg string) string {
		b, _ := json.Marshal(map[string]string{"error": msg})
		return string(b)
	}
	reply := `{"message":{"role":"assistant","thinking":"I will fix the lease check."},"done":false}` + "\n"
	type tc struct {
		name   string
		status int
		body   string
		want   bool
	}
	var cases []tc
	for i, msg := range msgs {
		cases = append(cases,
			tc{fmt.Sprintf("run %d mid-stream", i), 200, reply + line(msg) + "\n", true},
			tc{fmt.Sprintf("run %d as first output", i), 500, line(msg), true},
			tc{fmt.Sprintf("run %d inside a runner failure", i), 200, reply + line("error unmarshalling llama-server response: "+msg) + "\n", false},
		)
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/x-ndjson")
				w.WriteHeader(c.status)
				fmt.Fprint(w, c.body)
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
			if got := ToolCallParseError(err); got != c.want {
				t.Fatalf("ToolCallParseError(%.200v) = %v", err, got)
			}
		})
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
