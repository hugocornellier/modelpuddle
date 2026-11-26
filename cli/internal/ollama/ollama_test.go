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
