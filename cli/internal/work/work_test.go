package work

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ollama/ollama/api"
)

func TestWorkSessionPersistsAndResumes(t *testing.T) {
	home, directory := t.TempDir(), t.TempDir()
	s, err := NewSession(home, directory, "test:latest")
	if err != nil {
		t.Fatal(err)
	}
	if !validID.MatchString(s.ID) {
		t.Fatalf("bad session ID %q", s.ID)
	}
	s.Messages = append(s.Messages, api.Message{Role: "user", Content: "keep this conversation"})
	if err := Save(home, s); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(home, s.ID)
	if err != nil || len(loaded.Messages) != 1 || loaded.Messages[0].Content != "keep this conversation" {
		t.Fatalf("resumed session: %+v, %v", loaded, err)
	}
	all, err := List(home)
	if err != nil || len(all) != 1 || all[0].ID != s.ID {
		t.Fatalf("session list: %+v, %v", all, err)
	}
	if _, err := Load(home, "../../provider"); err == nil {
		t.Fatal("accepted traversal as session ID")
	}
	info, err := os.Stat(filepath.Join(sessionDir(home), s.ID+".json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("session file permissions: %v, %v", info, err)
	}
}

func TestWorkCommandRequiresApproval(t *testing.T) {
	dir := t.TempDir()
	s := &Session{Directory: dir}
	marker := filepath.Join(dir, "marker.txt")
	command := "printf yes > marker.txt"
	var output bytes.Buffer
	got := executeTool(context.Background(), s, "run_command", map[string]any{"command": command}, bufio.NewReader(strings.NewReader("n\n")), &output)
	if got != "declined by user" {
		t.Fatalf("denial: %q", got)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("denied command ran: %v", err)
	}
	output.Reset()
	got = executeTool(context.Background(), s, "run_command", map[string]any{"command": command}, bufio.NewReader(strings.NewReader("y\n")), &output)
	if !strings.Contains(got, "completed") {
		t.Fatalf("approval: %q", got)
	}
	b, err := os.ReadFile(marker)
	if err != nil || string(b) != "yes" {
		t.Fatalf("approved command did not run: %q, %v", b, err)
	}
}

func TestWorkWriteShowsContentAndRequiresApproval(t *testing.T) {
	dir := t.TempDir()
	s := &Session{Directory: dir}
	path := filepath.Join(dir, "draft.txt")
	if err := os.WriteFile(path, []byte("original"), 0644); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	args := map[string]any{"path": "draft.txt", "content": "replacement"}
	got := executeTool(context.Background(), s, "write_file", args, bufio.NewReader(strings.NewReader("\n")), &output)
	if got != "declined by user" || !strings.Contains(output.String(), "replacement") {
		t.Fatalf("unreviewable or accepted write: %q, %q", got, output.String())
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != "original" {
		t.Fatalf("denied write changed file: %q, %v", b, err)
	}
	got = executeTool(context.Background(), s, "write_file", args, bufio.NewReader(strings.NewReader("y\n")), &output)
	b, err = os.ReadFile(path)
	if !strings.Contains(got, "wrote") || err != nil || string(b) != "replacement" {
		t.Fatalf("approved write: %q, %q, %v", got, b, err)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0644 {
		t.Fatalf("file permissions changed to %v", info.Mode().Perm())
	}
}

func TestWorkTurnSavesConversation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		fmt.Fprintln(w, `{"model":"test:latest","message":{"role":"assistant","content":"Hello from work mode."},"done":true}`)
	}))
	defer server.Close()
	home := t.TempDir()
	s, err := NewSession(home, t.TempDir(), "test:latest")
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	err = turn(context.Background(), home, server.URL, s, "say hello", bufio.NewReader(strings.NewReader("")), &output)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "Hello from work mode.") {
		t.Fatalf("reply: %q", output.String())
	}
	loaded, err := Load(home, s.ID)
	if err != nil || len(loaded.Messages) != 3 || StripTime(loaded.Messages[1].Content) != "say hello" || loaded.Messages[2].Content != "Hello from work mode." {
		t.Fatalf("saved conversation: %+v, %v", loaded, err)
	}
}

func TestWorkMessagesCarryTheLocalTime(t *testing.T) {
	defer func(previous func() time.Time) { now = previous }(now)
	now = func() time.Time { return time.Date(2026, 10, 7, 13, 45, 0, 0, time.FixedZone("ADT", -3*60*60)) }
	var sent api.ChatRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		fmt.Fprintln(w, `{"model":"test:latest","message":{"role":"assistant","content":"It is 1:45 PM."},"done":true}`)
	}))
	defer server.Close()
	home := t.TempDir()
	s, err := NewSession(home, t.TempDir(), "test:latest")
	if err != nil {
		t.Fatal(err)
	}
	if err := Turn(context.Background(), home, server.URL, s, "what time is it?", Hooks{}); err != nil {
		t.Fatal(err)
	}
	want := "what time is it?\n\n[Current local date and time: Wednesday, October 7, 2026, 1:45 PM ADT (UTC-03:00)]"
	if got := sent.Messages[len(sent.Messages)-1].Content; got != want {
		t.Fatalf("user message sent as %q, want %q", got, want)
	}
	if !strings.Contains(sent.Messages[0].Content, "ends with the current local date and time") {
		t.Fatal("system prompt does not explain the time note")
	}
	if StripTime(s.Messages[1].Content) != "what time is it?" {
		t.Fatalf("StripTime left %q", StripTime(s.Messages[1].Content))
	}
	if StripTime("a message [with brackets]") != "a message [with brackets]" {
		t.Fatal("StripTime changed a message without a time note")
	}
	if sent.KeepAlive == nil || sent.KeepAlive.Duration != 30*time.Minute {
		t.Fatalf("keep_alive = %v, want 30m", sent.KeepAlive)
	}
}

func TestWorkPromptNamesTheCurrentModel(t *testing.T) {
	var sent []api.ChatRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req api.ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		sent = append(sent, req)
		w.Header().Set("Content-Type", "application/x-ndjson")
		fmt.Fprintln(w, `{"model":"test:latest","message":{"role":"assistant","content":"Done."},"done":true}`)
	}))
	defer server.Close()
	home := t.TempDir()
	s, err := NewSession(home, t.TempDir(), "qwen3:4b-instruct")
	if err != nil {
		t.Fatal(err)
	}
	if err := Turn(context.Background(), home, server.URL, s, "which model are you?", Hooks{}); err != nil {
		t.Fatal(err)
	}
	first := sent[0].Messages[0].Content
	if !strings.Contains(first, "You are running as the local model qwen3:4b-instruct through ModelPuddle. If asked which model you are, say qwen3:4b-instruct.") {
		t.Fatalf("first prompt does not name the model: %q", first)
	}
	loaded, err := Load(home, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	loaded.Model = "qwen3:8b"
	if err := Turn(context.Background(), home, server.URL, loaded, "and now?", Hooks{}); err != nil {
		t.Fatal(err)
	}
	second := sent[1].Messages[0].Content
	if !strings.HasSuffix(second, "You are running as the local model qwen3:8b through ModelPuddle. If asked which model you are, say qwen3:8b.") || strings.Contains(second, "4b-instruct") {
		t.Fatalf("second prompt does not name only the new model: %q", second)
	}
	if strings.TrimSuffix(first, "qwen3:4b-instruct through ModelPuddle. If asked which model you are, say qwen3:4b-instruct.") != strings.TrimSuffix(second, "qwen3:8b through ModelPuddle. If asked which model you are, say qwen3:8b.") {
		t.Fatal("switching models changed more of the prompt than the model note")
	}
	saved, err := Load(home, s.ID)
	if err != nil || saved.Messages[0].Content != second {
		t.Fatalf("session did not save the updated prompt: %v", err)
	}
}

func TestWarmLoadsTheModelWithWorkOptions(t *testing.T) {
	var sent api.ChatRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			http.NotFound(w, r)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		fmt.Fprintln(w, `{"model":"test:latest","message":{"role":"assistant","content":""},"done":true,"done_reason":"load"}`)
	}))
	defer server.Close()
	if err := Warm(context.Background(), server.URL, "test:latest"); err != nil {
		t.Fatal(err)
	}
	cfg, _ := config()
	if sent.Model != "test:latest" || len(sent.Messages) != 0 {
		t.Fatalf("warm request: model %q, %d messages", sent.Model, len(sent.Messages))
	}
	// A different num_ctx would make Ollama load the model again for the first message.
	if numCtx, _ := sent.Options["num_ctx"].(float64); int(numCtx) != cfg.NumCtx {
		t.Fatalf("warm num_ctx = %v, want %d", sent.Options["num_ctx"], cfg.NumCtx)
	}
	if sent.KeepAlive == nil || sent.KeepAlive.Duration != 30*time.Minute {
		t.Fatalf("keep_alive = %v, want 30m", sent.KeepAlive)
	}
}

func TestWorkTurnCallsToolAndContinues(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("saved"), 0600); err != nil {
		t.Fatal(err)
	}
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			http.NotFound(w, r)
			return
		}
		requests++
		w.Header().Set("Content-Type", "application/x-ndjson")
		if requests == 1 {
			fmt.Fprintln(w, `{"model":"test:latest","message":{"role":"assistant","tool_calls":[{"function":{"name":"read_file","arguments":{"path":"note.txt"}}}]},"done":true}`)
			return
		}
		var body struct {
			Messages []api.Message `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if len(body.Messages) == 0 || body.Messages[len(body.Messages)-1].Role != "tool" || body.Messages[len(body.Messages)-1].Content != "saved" {
			t.Errorf("tool result was not sent back to model: %+v", body.Messages)
		}
		fmt.Fprintln(w, `{"model":"test:latest","message":{"role":"assistant","content":"The note says saved."},"done":true}`)
	}))
	defer server.Close()
	home := t.TempDir()
	s, err := NewSession(home, dir, "test:latest")
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := turn(context.Background(), home, server.URL, s, "read note", bufio.NewReader(strings.NewReader("")), &output); err != nil {
		t.Fatal(err)
	}
	if requests != 2 || !strings.Contains(output.String(), "The note says saved.") {
		t.Fatalf("tool conversation: %d requests, %q", requests, output.String())
	}
	loaded, err := Load(home, s.ID)
	if err != nil || len(loaded.Messages) != 5 {
		t.Fatalf("saved tool conversation: %+v, %v", loaded, err)
	}
}
