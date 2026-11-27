package ollama

import (
	"context"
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
	} {
		if !ToolCallParseError(errors.New(msg)) {
			t.Errorf("%q not seen as a tool call parse error", msg)
		}
	}
	for _, err := range []error{nil, errors.New("model runner has unexpectedly stopped, this may be due to resource limitations"), errors.New("Ollama stream ended without done"), &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset by peer")}} {
		if ToolCallParseError(err) {
			t.Errorf("%v seen as a tool call parse error", err)
		}
	}
}
