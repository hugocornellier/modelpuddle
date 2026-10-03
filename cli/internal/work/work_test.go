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
	if err != nil || len(loaded.Messages) != 3 || loaded.Messages[1].Content != "say hello" || loaded.Messages[2].Content != "Hello from work mode." {
		t.Fatalf("saved conversation: %+v, %v", loaded, err)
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
