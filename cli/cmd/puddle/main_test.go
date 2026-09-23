package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"modelpuddle.com/puddle/internal/account"
	"modelpuddle.com/puddle/internal/tui"
)

func TestScriptModelDefaultsToLastUsedOrListsInstalled(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"models":[{"name":"zeta:latest"},{"name":"alpha:latest"}]}`)
	}))
	defer server.Close()
	home := t.TempDir()
	t.Setenv("PUDDLE_HOME", home)
	args := []string{"play", "missing-challenge", "--script", "missing-script", "--ollama-url", server.URL}
	err := runWithAccount(context.Background(), args, defaultAccountCalls())
	if err == nil || !strings.Contains(err.Error(), "installed models: alpha:latest, zeta:latest") {
		t.Fatalf("missing model should list installed models: %v", err)
	}
	if err := tui.RememberModel(home, "zeta:latest"); err != nil {
		t.Fatal(err)
	}
	err = runWithAccount(context.Background(), args, defaultAccountCalls())
	if err == nil || !strings.Contains(err.Error(), "missing-challenge") || strings.Contains(err.Error(), "choose a model") {
		t.Fatalf("last-used model should bypass model selection: %v", err)
	}
}

type testKeychain struct {
	mu     sync.Mutex
	tokens map[string]string
}

func (k *testKeychain) Get(server string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.tokens[server] == "" {
		return "", account.ErrNotSignedIn
	}
	return k.tokens[server], nil
}
func (k *testKeychain) Set(server, token string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.tokens[server] = token
	return nil
}
func (k *testKeychain) Delete(server string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.tokens, server)
	return nil
}

func captureStdout(t *testing.T, run func() error) (string, error) {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	old := os.Stdout
	os.Stdout = f
	defer func() { os.Stdout = old }()
	err = run()
	if _, seekErr := f.Seek(0, io.SeekStart); seekErr != nil {
		t.Fatal(seekErr)
	}
	b, readErr := io.ReadAll(f)
	if readErr != nil {
		t.Fatal(readErr)
	}
	return string(b), err
}

func writeCompletedRun(t *testing.T, home string) string {
	t.Helper()
	dir := filepath.Join(home, "runs", "local1")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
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

func TestAccountCommandWiringWithFakeServer(t *testing.T) {
	const token = "secret-test-token"
	keychain := &testKeychain{tokens: map[string]string{}}
	var posts atomic.Int32
	var modeMu sync.Mutex
	var uploadedModes []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cli/connect":
			http.Redirect(w, r, fmt.Sprintf("http://127.0.0.1:%s/callback?code=one-time&state=%s", r.URL.Query().Get("port"), r.URL.Query().Get("state")), http.StatusFound)
		case "/api/cli/token":
			io.WriteString(w, "{\"token\":\""+token+"\",\"token_type\":\"Bearer\"}")
		case "/api/me":
			if r.Header.Get("Authorization") != "Bearer "+token {
				t.Error("missing token on whoami")
			}
			io.WriteString(w, "{\"id\":\"u1\",\"name\":\"Alice\",\"email\":\"alice@example.test\"}")
		case "/api/runs":
			posts.Add(1)
			if err := r.ParseMultipartForm(6 << 20); err != nil {
				t.Error(err)
			}
			modeMu.Lock()
			uploadedModes = append(uploadedModes, r.FormValue("mode"))
			modeMu.Unlock()
			if r.Header.Get("Authorization") != "Bearer "+token {
				t.Error("missing token on submit")
			}
			w.WriteHeader(http.StatusAccepted)
			io.WriteString(w, "{\"run_id\":\"remote1\",\"status\":\"queued\"}")
		case "/api/runs/remote1":
			modeMu.Lock()
			mode := uploadedModes[len(uploadedModes)-1]
			modeMu.Unlock()
			fmt.Fprintf(w, "{\"run_id\":\"remote1\",\"status\":\"passed\",\"mode\":%q,\"permalink\":\"https://modelpuddle.com/r/remote1\",\"public_result\":{\"passed\":3,\"total\":3},\"hidden_result\":{\"passed\":4,\"total\":6}}", mode)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	var loginOutput bytes.Buffer
	client := &account.Client{Keychain: keychain, PollInterval: time.Millisecond, Output: &loginOutput, OpenBrowser: func(link string) error {
		go func() {
			resp, err := http.Get(link)
			if err != nil {
				t.Error(err)
				return
			}
			resp.Body.Close()
		}()
		return nil
	}}
	calls := accountCalls{
		login: func(ctx context.Context, opts account.LoginOptions) (account.Identity, error) {
			return client.Login(ctx, opts.Server)
		},
		logout: client.Logout,
		whoami: client.WhoAmI,
		submit: client.Submit,
	}
	home := t.TempDir()
	t.Setenv("PUDDLE_HOME", home)
	t.Setenv("PUDDLE_SERVER", server.URL)
	dir := writeCompletedRun(t, home)
	if err := runWithAccount(context.Background(), []string{"login"}, calls); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(loginOutput.String(), "DEV ") || !strings.Contains(loginOutput.String(), "Signed in to "+server.URL+" as Alice") {
		t.Fatalf("login output: %s", loginOutput.String())
	}
	who, err := captureStdout(t, func() error { return runWithAccount(context.Background(), []string{"whoami"}, calls) })
	if err != nil || !strings.Contains(who, "DEV ") || !strings.Contains(who, "Alice (alice@example.test)") {
		t.Fatalf("whoami: %q %v", who, err)
	}
	out, err := captureStdout(t, func() error {
		return runWithAccount(context.Background(), []string{"submit", "--last", "--blind"}, calls)
	})
	if err != nil || !strings.Contains(out, "PASSED · Blind · 4 of 6 tests passed") || !strings.Contains(out, "9,636 tokens (8,433 in / 1,203 out), 1 turn") || !strings.Contains(out, "https://modelpuddle.com/r/remote1") || posts.Load() != 1 {
		t.Fatalf("submit: %q %v posts=%d", out, err, posts.Load())
	}
	t.Setenv("PUDDLE_SERVER", "https://example.invalid")
	informedOutput, err := captureStdout(t, func() error {
		return runWithAccount(context.Background(), []string{"submit", filepath.Base(dir), "--informed", "--server", server.URL}, calls)
	})
	if err != nil || !strings.Contains(informedOutput, "PASSED · Informed") {
		t.Fatalf("informed verdict: %q, %v", informedOutput, err)
	}
	t.Setenv("PUDDLE_SERVER", server.URL)
	modeMu.Lock()
	modes := append([]string(nil), uploadedModes...)
	modeMu.Unlock()
	if posts.Load() != 2 || len(modes) != 2 || modes[0] != "blind" || modes[1] != "informed" {
		t.Fatalf("submission modes: %v; posts=%d", modes, posts.Load())
	}
	if err := runWithAccount(context.Background(), []string{"logout"}, calls); err != nil {
		t.Fatal(err)
	}
	if err := runWithAccount(context.Background(), []string{"submit", "--last", "--blind"}, calls); !errors.Is(err, account.ErrNotSignedIn) {
		t.Fatalf("unsigned submit: %v", err)
	}
}

func TestInterruptedRunRefusedBeforeCLIUpload(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Error(w, "unexpected request", http.StatusInternalServerError)
	}))
	defer server.Close()
	home := t.TempDir()
	t.Setenv("PUDDLE_HOME", home)
	dir := writeCompletedRun(t, home)
	path := filepath.Join(dir, "trace.jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data = []byte(strings.Replace(string(data), `{"event":"run.end"`, `{"event":"llm.response","prompt_eval_count":null,"eval_count":null,"streamed_chunks":4}`+"\n"+`{"event":"user.interrupt"}`+"\n"+`{"event":"run.end"`, 1))
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	calls := accountCalls{submit: (&account.Client{Keychain: &testKeychain{tokens: map[string]string{server.URL: "token"}}}).Submit}
	for _, flags := range [][]string{{"--blind"}, {}} {
		args := append([]string{"submit", "--last", "--server", server.URL}, flags...)
		_, err = captureStdout(t, func() error { return runWithAccount(context.Background(), args, calls) })
		if err == nil || !strings.Contains(err.Error(), "token count is incomplete") || requests.Load() != 0 {
			t.Fatalf("interrupted submit with %v: %v; fake-server requests: %d", flags, err, requests.Load())
		}
	}
	t.Logf("refused submission: %v; fake-server requests: %d", err, requests.Load())
}

func TestCommandHelpAndSelectionErrors(t *testing.T) {
	out, err := captureStdout(t, func() error { return runWithAccount(context.Background(), []string{"--help"}, defaultAccountCalls()) })
	if err != nil || !strings.Contains(out, "puddle login") || !strings.Contains(out, "PUDDLE_SERVER") || !strings.Contains(out, "--blind | --informed") {
		t.Fatalf("help: %q %v", out, err)
	}
	if err := runWithAccount(context.Background(), []string{"submit"}, defaultAccountCalls()); err == nil || !strings.Contains(err.Error(), "--last") {
		t.Fatalf("missing selector: %v", err)
	}
}

func TestSubmitRequiresExactlyOneModeWithoutUpload(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Error(w, "unexpected request", http.StatusInternalServerError)
	}))
	defer server.Close()
	home := t.TempDir()
	t.Setenv("PUDDLE_HOME", home)
	writeCompletedRun(t, home)
	calls := accountCalls{submit: (&account.Client{Keychain: &testKeychain{tokens: map[string]string{server.URL: "token"}}}).Submit}
	for _, flags := range [][]string{{}, {"--blind", "--informed"}, {"--blind", "--blind"}} {
		args := append([]string{"submit", "--last", "--server", server.URL}, flags...)
		_, err := captureStdout(t, func() error { return runWithAccount(context.Background(), args, calls) })
		if err == nil || !strings.Contains(err.Error(), "--blind") || !strings.Contains(err.Error(), "--informed") || requests.Load() != 0 {
			t.Fatalf("flags %v: error %v; fake-server requests %d", flags, err, requests.Load())
		}
	}
}
