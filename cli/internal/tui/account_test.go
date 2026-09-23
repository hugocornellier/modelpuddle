package tui

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"modelpuddle.com/puddle/internal/account"
	"modelpuddle.com/puddle/internal/agent"
	"modelpuddle.com/puddle/internal/tools"
	"modelpuddle.com/puddle/internal/trace"
)

type memoryAccountKeychain struct{ token string }

func (k *memoryAccountKeychain) Get(string) (string, error) {
	if k.token == "" {
		return "", account.ErrNotSignedIn
	}
	return k.token, nil
}
func (k *memoryAccountKeychain) Set(_, token string) error { k.token = token; return nil }
func (k *memoryAccountKeychain) Delete(string) error       { k.token = ""; return nil }

func completedRunForSubmit(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	patch := []byte("--- a/src/a.js\n+++ b/src/a.js\n@@ -1 +1 @@\n-old\n+new\n")
	hash := sha256.Sum256(patch)
	trace := fmt.Sprintf("{\"event\":\"schema\",\"version\":1}\n{\"event\":\"run.start\",\"challenge_id\":\"abc-001\",\"harness_version\":\"0.1.0-dev\",\"model_identity\":{\"name\":\"fake\"}}\n{\"event\":\"run.end\",\"reason\":\"done\",\"totals\":{\"prompt_tokens\":8433,\"completion_tokens\":1203,\"total_tokens\":9636,\"human_turns\":1},\"final_patch_sha256\":\"%s\"}\n", hex.EncodeToString(hash[:]))
	if err := os.WriteFile(filepath.Join(dir, "trace.jsonl"), []byte(trace), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "final.patch"), patch, 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func resultsModelForSubmit(t *testing.T, server string, client *account.Client) *Model {
	t.Helper()
	m, err := New(Options{Home: t.TempDir(), ChallengesDir: "../../../challenges", Server: server, Model: "fake:latest"})
	if err != nil {
		t.Fatal(err)
	}
	m.accountClient = client
	m.screen = resultsScreen
	m.width, m.height = 100, 30
	m.agent = &agent.Agent{RunDir: completedRunForSubmit(t), LastTest: &tools.TestSummary{Passed: 3, Total: 3}, PromptTokens: 8433, EvalTokens: 1203, Turns: 1, Start: time.Now()}
	m.patch = filepath.Join(m.agent.RunDir, "final.patch")
	m.enterResults()
	return m
}

func TestResultsSubmitServerVerdictAndNoDoubleSubmit(t *testing.T) {
	const token = "test-token"
	var posts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/me":
			if r.Header.Get("Authorization") != "Bearer "+token {
				t.Error("missing identity token")
			}
			io.WriteString(w, "{\"id\":\"u1\",\"name\":\"Alice\",\"email\":\"alice@example.test\"}")
		case "/api/runs":
			posts.Add(1)
			if err := r.ParseMultipartForm(6 << 20); err != nil || r.FormValue("mode") != "blind" {
				t.Errorf("wrong submitted mode: %q; parse error: %v", r.FormValue("mode"), err)
			}
			if r.Header.Get("Authorization") != "Bearer "+token {
				t.Error("missing submit token")
			}
			w.WriteHeader(http.StatusAccepted)
			io.WriteString(w, "{\"run_id\":\"remote1\",\"status\":\"queued\"}")
		case "/api/runs/remote1":
			io.WriteString(w, "{\"run_id\":\"remote1\",\"status\":\"failed\",\"mode\":\"blind\",\"permalink\":\"https://modelpuddle.com/r/remote1\",\"public_result\":{\"passed\":3,\"total\":3},\"hidden_result\":{\"passed\":4,\"total\":6}}")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := &account.Client{Keychain: &memoryAccountKeychain{token: token}, PollInterval: time.Millisecond}
	m := resultsModelForSubmit(t, server.URL, client)
	m.Update(m.loadIdentity()())
	if !strings.Contains(ansi.Strip(m.render()), "Alice") || !strings.Contains(ansi.Strip(m.render()), "DEV") {
		t.Fatal("signed-in name or DEV tag missing from header")
	}
	if cmd := press(m, 's'); cmd != nil || !m.choosingMode || !strings.Contains(ansi.Strip(m.render()), "Submit as:  b Blind (no knowledge of the code or other solutions)  i Informed  esc cancel") || posts.Load() != 0 {
		t.Fatal("s did not open the mode choice before upload")
	}
	cmd := press(m, 'b')
	if cmd == nil || !m.submitBusy || !strings.Contains(ansi.Strip(m.render()), "Submitting and waiting for hidden tests") {
		t.Fatal("submission did not start in the background")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok {
		t.Fatal("submit command is not a batch")
	}
	m.Update(batch[0]())
	view := ansi.Strip(m.render())
	if posts.Load() != 1 || !m.submitted || !strings.Contains(view, "SERVER VERDICT: FAILED · Blind") || !strings.Contains(view, "Hidden tests: 4 of 6 passed") || !strings.Contains(view, "9,636 tokens") || !strings.Contains(view, "1 turn") || strings.Contains(view, "1 turns") || !strings.Contains(view, "https://modelpuddle.com/r/remote1") {
		t.Fatalf("server verdict missing or wrong, posts=%d:\n%s", posts.Load(), view)
	}
	if cmd := press(m, 's'); cmd != nil || posts.Load() != 1 {
		t.Fatalf("second submit was not blocked, posts=%d", posts.Load())
	}
	m.width, m.height = 80, 24
	view = ansi.Strip(m.render())
	if !strings.Contains(view, "SERVER VERDICT: FAILED · Blind") || !strings.Contains(view, "Hidden tests: 4 of 6 passed") || !strings.Contains(view, "https://modelpuddle.com/r/remote1") {
		t.Fatalf("80x24 server verdict lost required details:\n%s", view)
	}
}

func TestResultsSubmitInformedModeAt80Columns(t *testing.T) {
	var posts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/runs":
			posts.Add(1)
			if err := r.ParseMultipartForm(6 << 20); err != nil || r.FormValue("mode") != "informed" {
				t.Errorf("wrong submitted mode: %q; parse error: %v", r.FormValue("mode"), err)
			}
			w.WriteHeader(http.StatusAccepted)
			io.WriteString(w, `{"run_id":"remote2","status":"queued"}`)
		case "/api/runs/remote2":
			io.WriteString(w, `{"run_id":"remote2","status":"passed","mode":"informed","permalink":"https://modelpuddle.com/r/remote2","public_result":{"passed":3,"total":3},"hidden_result":{"passed":6,"total":6}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	m := resultsModelForSubmit(t, server.URL, &account.Client{Keychain: &memoryAccountKeychain{token: "token"}, PollInterval: time.Millisecond})
	m.width, m.height = 80, 24
	if cmd := press(m, 's'); cmd != nil || !m.choosingMode || posts.Load() != 0 {
		t.Fatal("s must ask for a mode without uploading")
	}
	choiceLines := 0
	for _, line := range strings.Split(ansi.Strip(m.render()), "\n") {
		if strings.Contains(line, "Submit as:") {
			choiceLines++
			if !strings.Contains(line, "esc cancel") || ansi.StringWidth(line) > 80 {
				t.Fatalf("80-column choice does not fit: %q", line)
			}
		}
	}
	if choiceLines != 1 {
		t.Fatalf("mode choice occupied %d lines", choiceLines)
	}
	cmd := press(m, 'i')
	if cmd == nil || !m.submitBusy {
		t.Fatal("i did not start informed submission")
	}
	batch := cmd().(tea.BatchMsg)
	m.Update(batch[0]())
	view := ansi.Strip(m.render())
	if posts.Load() != 1 || !m.submitted || !strings.Contains(view, "SERVER VERDICT: PASSED · Informed") || !strings.Contains(view, "Hidden tests: 6 of 6 passed") {
		t.Fatalf("informed verdict missing, posts=%d:\n%s", posts.Load(), view)
	}
}

func TestResultsModeChoiceEscapeCancelsWithoutUpload(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Error(w, "unexpected request", http.StatusInternalServerError)
	}))
	defer server.Close()
	m := resultsModelForSubmit(t, server.URL, &account.Client{Keychain: &memoryAccountKeychain{token: "token"}})
	press(m, 's')
	if !m.choosingMode {
		t.Fatal("mode choice missing")
	}
	special(m, tea.KeyEsc)
	view := ansi.Strip(m.render())
	if m.choosingMode || m.submitBusy || requests.Load() != 0 || strings.Contains(view, "Submit as:") || !strings.Contains(view, "s submit") {
		t.Fatalf("esc did not cancel mode choice, requests=%d:\n%s", requests.Load(), view)
	}
}

func TestResultsSubmitUnsigned(t *testing.T) {
	var posts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posts.Add(1)
		http.NotFound(w, r)
	}))
	defer server.Close()
	m := resultsModelForSubmit(t, server.URL, &account.Client{Keychain: &memoryAccountKeychain{}})
	m.Update(m.loadIdentity()())
	if !strings.Contains(ansi.Strip(m.render()), "not signed in · puddle login") {
		t.Fatal("unsigned header missing")
	}
	if cmd := press(m, 's'); cmd != nil || !strings.Contains(ansi.Strip(m.render()), "run: puddle login") || posts.Load() != 0 {
		t.Fatalf("unsigned submission: cmd=%v posts=%d", cmd, posts.Load())
	}
	m.width, m.height = 80, 24
	view := ansi.Strip(m.render())
	if !strings.Contains(view, "DEV") || !strings.Contains(view, "not signed in · puddle login") || !strings.Contains(view, "abc-001") {
		t.Fatalf("narrow unsigned header lost context:\n%s", view)
	}
}

func TestResultsRefuseInterruptedTraceBeforeUpload(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Error(w, "unexpected request", http.StatusInternalServerError)
	}))
	defer server.Close()
	m := resultsModelForSubmit(t, server.URL, &account.Client{Keychain: &memoryAccountKeychain{token: "token"}})
	path := filepath.Join(m.agent.RunDir, "trace.jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data = []byte(strings.Replace(string(data), `{"event":"run.end"`, `{"event":"llm.response","prompt_eval_count":null,"eval_count":null,"streamed_chunks":4}`+"\n"+`{"event":"user.interrupt"}`+"\n"+`{"event":"run.end"`, 1))
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	m.enterResults()
	view := ansi.Strip(m.render())
	if !strings.Contains(view, "token count is incomplete") || strings.Contains(view, "s submit") || strings.Contains(view, "Hidden tests run when you submit.") {
		t.Fatalf("results must explain the refusal and hide submit:\n%s", view)
	}
	if cmd := press(m, 's'); cmd != nil || requests.Load() != 0 {
		t.Fatalf("interrupted TUI submit: cmd=%v; fake-server requests=%d", cmd, requests.Load())
	}
	m.width, m.height = 80, 24
	narrow := ansi.Strip(m.render())
	if !strings.Contains(narrow, "token count is incomplete") || strings.Contains(narrow, "s submit") || strings.Contains(narrow, "Hidden tests run when you submit.") {
		t.Fatalf("80x24 results lost refusal or offered submit:\n%s", narrow)
	}
	t.Logf("results refusal: %s; fake-server requests: %d", trace.ErrIncompleteUsage, requests.Load())
}

func TestResultsViewKeepsEligibilityAfterTraceRemoved(t *testing.T) {
	m := resultsModelForSubmit(t, "https://modelpuddle.com", nil)
	if m.submissionIssue != nil {
		t.Fatalf("normal run unexpectedly ineligible: %v", m.submissionIssue)
	}
	path := filepath.Join(m.agent.RunDir, "trace.jsonl")
	if err := os.Rename(path, path+".moved"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		view := ansi.Strip(m.render())
		if !strings.Contains(view, "s submit") || strings.Contains(view, "read trace") {
			t.Fatalf("results redraw read the removed trace:\n%s", view)
		}
	}
}
