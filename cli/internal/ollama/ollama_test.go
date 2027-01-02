package ollama

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"syscall"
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

// cutToolCallMessages are the messages of the NemoChonk parser (engine v0.40.26), and of the
// Glimmer, Inkling 2 and Qwen3-Coder parsers (engine v0.40.22), for a call that was cut off or
// that they cannot read. NemoChonk's ended two Dec 31 runs of rust-rewrite-003 seed 1 (run
// 20261231T194640 and its retry 20261231T200005), and Glimmer's first two were seen in real runs.
// The Inkling 2 and Qwen3-Coder ones are built the way the parsers build them, with encoding/json's
// and encoding/xml's own errors.
func cutToolCallMessages(t *testing.T) []string {
	t.Helper()
	msgs := []string{
		"nemochonk: the response ended inside a tool call",
		"parse Glimmer call to edit_file: missing ATEM function_calls wrapper",
		"parse Glimmer call to list_files.list_files: missing ATEM function_calls wrapper",
		"parse Glimmer call to edit_file: missing ATEM invoke wrapper",
		"parse Glimmer call to edit_file: malformed ATEM invoke name",
		"parse Glimmer call to edit_file: malformed ATEM parameter",
		"parse Glimmer call to edit_file: malformed ATEM parameter name",
		fmt.Sprintf("parse Glimmer call to edit_file: unterminated ATEM parameter %q", "new_text"),
		fmt.Sprintf("parse Glimmer call to edit_file: unterminated ATEM parameter %q", "odd \"name\"\n"),
		"empty Glimmer function name",
		fmt.Sprintf("undeclared Glimmer function %q", "create_directory"),
		fmt.Sprintf("Glimmer recipient %q does not match ATEM invoke %q", "read_file", "edit_file"),
		fmt.Sprintf("missing Inkling2 tool name for header %q", "edit_file"),
		fmt.Sprintf("missing Inkling2 tool name for header %q", ""),
		fmt.Sprintf("invalid Inkling2 tool name %q for header %q", "read_file", "edit_file"),
	}
	for _, body := range []string{`{"name":"edit_file","args":{"path":"a.rs"`, `{"name":"edit_file","args":{path}}`, `["edit_file"]`} {
		var call struct {
			Name *string        `json:"name"`
			Args map[string]any `json:"args"`
		}
		err := json.Unmarshal([]byte(body), &call)
		if err == nil {
			t.Fatalf("%s parsed", body)
		}
		msgs = append(msgs, fmt.Errorf("invalid Inkling2 tool call: %w", err).Error())
	}
	var call struct {
		XMLName xml.Name `xml:"function"`
	}
	err := xml.Unmarshal([]byte(`<tool name="edit_file"></tool>`), &call)
	if err == nil || err.Error() != "expected element type <function> but have <tool>" {
		t.Fatalf("encoding/xml's message: %v", err)
	}
	return append(msgs, err.Error())
}

// Only a message that is given for nothing but a reply that ended inside a call is a cut call;
// one that a finished but wrong call gives too may be one, and the rest say nothing of it.
func TestToolCallCut(t *testing.T) {
	for _, tc := range []struct {
		msg, tool string
		cut       CutCall
	}{
		{"nemochonk: the response ended inside a tool call", "", CallCut},
		{`llama-server returned invalid tool call arguments for "edit_file": unexpected end of JSON input`, "edit_file", CallCut},
		{`llama-server returned invalid tool call arguments for "edit\"file": unexpected end of JSON input`, `edit"file`, CallCut},
		{`llama-server returned invalid tool call arguments for "edit_file": invalid character 'x' after object key:value pair`, "", CallUnreadable},
		{"parse Glimmer call to edit_file: missing ATEM function_calls wrapper", "edit_file", CallMaybeCut},
		{"parse Glimmer call to edit_file: missing ATEM invoke wrapper", "", CallUnreadable},
		{`undeclared Glimmer function "write_file"`, "", CallUnreadable},
		{"incomplete GLM tool call: XML syntax error on line 1: element <arg_key> closed by </tool_call>", "", CallMaybeCut},
		{"mismatched arg_key and arg_value counts: 0 keys, 1 values", "", CallUnreadable},
		{"invalid Inkling2 tool call: unexpected end of JSON input", "", CallUnreadable},
		{"expected element type <function> but have <tool>", "", CallUnreadable},
		{"XML syntax error on line 6: unexpected EOF", "", CallUnreadable},
		{"tool 'create_directory' not found", "", CallUnreadable},
	} {
		for _, err := range []error{errors.New(tc.msg), api.StatusError{StatusCode: 500, ErrorMessage: tc.msg}} {
			if tool, cut := ToolCallCut(err); tool != tc.tool || cut != tc.cut {
				t.Errorf("%q: tool %q, cut %d", err, tool, cut)
			}
			if !ToolCallParseError(err) {
				t.Errorf("%q not seen as a tool call parse error", err)
			}
		}
	}
	for _, err := range []error{nil, errors.New("chat: nemochonk: the response ended inside a tool call"), errors.New("model runner has unexpectedly stopped")} {
		if tool, cut := ToolCallCut(err); tool != "" || cut != CallUnreadable {
			t.Errorf("%v: tool %q, cut %d", err, tool, cut)
		}
	}
}

func TestRepeatAborted(t *testing.T) {
	const msg = "prediction aborted, token repeat limit reached"
	for err, want := range map[error]bool{
		errors.New(msg): true,
		api.StatusError{StatusCode: 500, ErrorMessage: msg}: true,
		errors.New("model runner has unexpectedly stopped"): false,
		nil: false,
	} {
		if got := RepeatAborted(err); got != want {
			t.Errorf("%v: %v", err, got)
		}
	}
}

// A call cut off by the reply cap, or one these parsers cannot read, is the model's malformed
// call, as a stream's last line or as an error status; only the parser's whole message counts,
// never a crashed or overloaded engine.
func TestToolCallParseErrorTakesCutToolCallMessages(t *testing.T) {
	line := func(msg string) string {
		b, _ := json.Marshal(map[string]string{"error": msg})
		return string(b)
	}
	reply := `{"message":{"role":"assistant","thinking":"I will edit the file."},"done":false}` + "\n"
	msgs := cutToolCallMessages(t)
	for _, msg := range msgs {
		if !ToolCallParseError(errors.New(msg)) || !ToolCallParseError(api.StatusError{StatusCode: 500, ErrorMessage: msg}) {
			t.Errorf("%q not seen as a tool call parse error", msg)
		}
		// The same words inside another failure, or with more around them, are not the parser's.
		for _, err := range []error{
			errors.New("error unmarshalling llama-server response: " + msg),
			errors.New("chat: " + msg),
			&net.OpError{Op: "read", Net: "tcp", Err: errors.New(msg)},
		} {
			if ToolCallParseError(err) {
				t.Errorf("%q seen as a tool call parse error", err)
			}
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
			client, err := New(server.URL, "nemochonk:latest", harness.Config{})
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
	for _, msg := range []string{
		"model runner has unexpectedly stopped, this may be due to resource limitations or an internal error, check ollama server logs for details",
		"model requires more system memory (40.1 GiB) than is available (30.2 GiB)",
		"llama-server process has terminated: signal: killed",
		"nemochonk: the response ended",
		"nemochonk: the response ended inside a tool call, retrying",
		"nemochonk: failed to load the model",
		"parse Glimmer call to edit_file: ",
		"parse Glimmer call to edit_file: unexpected EOF",
		"parse Glimmer call to edit_file: missing ATEM function_calls wrapper in the chat template",
		"parse Glimmer call to edit_file: unterminated ATEM parameter new_text",
		"missing ATEM function_calls wrapper",
		"undeclared Glimmer function",
		"empty Glimmer function name in the chat template",
		"invalid Inkling2 tool call: ",
		"invalid Inkling2 tool call",
		"missing Inkling2 tool name",
		"invalid Inkling2 config",
		"expected element type <tool_call> but have <function>",
		"expected element type <function> but have <tool> in the template",
	} {
		if ToolCallParseError(errors.New(msg)) || ToolCallParseError(api.StatusError{StatusCode: 500, ErrorMessage: msg}) {
			t.Errorf("%q seen as a tool call parse error", msg)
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

// The Qwen3-Coder parser's message for a <tool_call> block with no XML element in it (engine
// v0.40.21, nemotron-cascade-2:30b, flutter-002 seed 2, run 20261217T023559): encoding/xml's
// io.EOF, sent as the stream's last line. It counts only as that line's exact text, never as
// an error status, Go's own io.EOF, or any text that merely holds EOF.
func TestToolCallParseErrorTakesQwen3CoderEOFOnlyAsAStreamLine(t *testing.T) {
	if !ToolCallParseError(errors.New("EOF")) {
		t.Error("the engine's EOF line not seen as a tool call parse error")
	}
	for _, err := range []error{
		io.EOF,
		io.ErrUnexpectedEOF,
		fmt.Errorf("chat: %w", io.EOF),
		errors.New("unexpected EOF"),
		errors.New("EOF "),
		errors.New("eof"),
		errors.New("error reading llama-server response: EOF"),
		errors.New("an error was encountered while running the model: unexpected EOF"),
		&url.Error{Op: "Post", URL: "http://127.0.0.1:11434/api/chat", Err: io.EOF},
		&url.Error{Op: "Post", URL: "http://127.0.0.1:11434/api/chat", Err: &net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET}},
		&net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET},
		// Before any reply an error status "EOF" can be the engine failing to read the model's
		// own files (server/images.go, GetModel: json.Decoder's io.EOF on an empty blob).
		api.StatusError{StatusCode: 500, Status: "500 Internal Server Error", ErrorMessage: "EOF"},
		api.StatusError{StatusCode: 500, ErrorMessage: "EOF"},
	} {
		if ToolCallParseError(err) {
			t.Errorf("%#v (%v) seen as a tool call parse error", err, err)
		}
	}
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   bool
	}{
		{"EOF mid-stream", 200, `{"message":{"role":"assistant","content":"Let me read the file."},"done":false}` + "\n" + `{"error":"EOF"}` + "\n", true},
		{"EOF as the only line of a stream", 200, `{"error":"EOF"}` + "\n", true},
		{"EOF as first output", 500, `{"error":"EOF"}`, false},
		{"unexpected EOF mid-stream", 200, `{"message":{"role":"assistant","content":"Let me read the file."},"done":false}` + "\n" + `{"error":"unexpected EOF"}` + "\n", false},
		{"runner read failure mid-stream", 200, `{"message":{"role":"assistant","content":"Let me read the file."},"done":false}` + "\n" + `{"error":"error reading llama-server response: EOF"}` + "\n", false},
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

// A connection the engine drops (its process killed, the connection reset) never reads as
// the model's bad call, through the real api client: before the reply net/http wraps the
// failure in the request ("Post \"...\": EOF"), mid-stream a cut chunked body is "unexpected
// EOF" (a line cut in two comes back as its own first half) and a reset is a net error, and
// a close-delimited body cut clean has no done line.
func TestDroppedConnectionIsNeverAToolCallParseError(t *testing.T) {
	reply := `{"message":{"role":"assistant","content":"Let me read the file."},"done":false}` + "\n"
	for _, tc := range []struct {
		name string
		// After the request is read: flushed sends a chunked 200 with reply first, raw is
		// then written straight to the hijacked connection, and reset closes it with a RST.
		flushed, reset bool
		raw            string
		want           func(t *testing.T, err error, serverURL string)
	}{
		{name: "closed before any reply", want: func(t *testing.T, err error, u string) {
			if err.Error() != fmt.Sprintf("Post %q: EOF", u+"/api/chat") || !errors.Is(err, io.EOF) {
				t.Fatalf("error: %v", err)
			}
		}},
		{name: "reset before any reply", reset: true, want: func(t *testing.T, err error, u string) {
			if !errors.Is(err, syscall.ECONNRESET) || !strings.HasPrefix(err.Error(), fmt.Sprintf("Post %q: ", u+"/api/chat")) {
				t.Fatalf("error: %v", err)
			}
		}},
		{name: "closed mid-stream", flushed: true, want: func(t *testing.T, err error, _ string) {
			if err.Error() != "unexpected EOF" || !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatalf("error: %v", err)
			}
		}},
		// bufio.Scanner hands the cut line to the client as its last token, and the client
		// returns a line it cannot decode as an error with the line's text: a reply line
		// always starts with '{', so a cut one is never the bare "EOF".
		{name: "closed mid-line", flushed: true, raw: "a\r\n{\"mes", want: func(t *testing.T, err error, _ string) {
			if err.Error() != `{"mes` {
				t.Fatalf("error: %v", err)
			}
		}},
		{name: "reset mid-stream", flushed: true, reset: true, want: func(t *testing.T, err error, _ string) {
			if !errors.Is(err, syscall.ECONNRESET) || !strings.HasSuffix(err.Error(), "connection reset by peer") {
				t.Fatalf("error: %v", err)
			}
		}},
		{name: "close-delimited body cut", raw: "HTTP/1.1 200 OK\r\nContent-Type: application/x-ndjson\r\nConnection: close\r\n\r\n" + reply, want: func(t *testing.T, err error, _ string) {
			if err.Error() != "Ollama stream ended without done" {
				t.Fatalf("error: %v", err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				if tc.flushed {
					w.Header().Set("Content-Type", "application/x-ndjson")
					fmt.Fprint(w, reply)
					w.(http.Flusher).Flush()
				}
				conn, buf, err := http.NewResponseController(w).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				defer conn.Close()
				if tc.raw != "" {
					buf.WriteString(tc.raw)
					buf.Flush()
				}
				if tc.reset {
					conn.(*net.TCPConn).SetLinger(0)
				}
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
			tc.want(t, err, server.URL)
			if ToolCallParseError(err) {
				t.Fatalf("ToolCallParseError(%v) = true", err)
			}
		})
	}
}
