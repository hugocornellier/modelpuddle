package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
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
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/tui"
)

func setupArchive(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	tw := tar.NewWriter(z)
	for name, content := range entries {
		mode := int64(0644)
		if strings.Contains(name, "/bin/") || strings.HasPrefix(name, "scripts/") {
			mode = 0755
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestScriptChallengeIDShowsOneTimeSetupProgress(t *testing.T) {
	oldFactory := makeChallengeStore
	defer func() { makeChallengeStore = oldFactory }()
	home := t.TempDir()
	t.Setenv("PUDDLE_HOME", home)
	bundle := setupArchive(t, map[string]string{
		"challenge.yaml":         "id: abc-001\ntitle: Example\ndifficulty: easy\ndescription: description.md\nnode_version: 22.20.0\nallowed_paths: [src/]\npublic_tests: tests/public\nharness_version: TBD\n",
		"description.md":         "Fix the hook.\n",
		"repo/package.json":      `{"name":"example","version":"1.0.0"}`,
		"repo/package-lock.json": `{"name":"example","lockfileVersion":3}`,
		"repo/src/useProfile.ts": "export const x = 1;\n",
		"scripts/run-tests.sh":   "#!/bin/sh\n",
	})
	nodeRoot := "node-v22.20.0-darwin-arm64/"
	node := setupArchive(t, map[string]string{
		nodeRoot + "bin/node": "#!/bin/sh\necho v22.20.0\n",
		nodeRoot + "bin/npm":  "#!/bin/sh\nexit 0\n",
	})
	bundleSHA, nodeSHA := sha256.Sum256(bundle), sha256.Sum256(node)
	var bundleGets, nodeGets, npmCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("wrong setup method %s", r.Method)
		}
		switch r.URL.Path {
		case "/api/challenges":
			fmt.Fprintf(w, `{"challenges":[{"id":"abc-001","title":"Example","difficulty":"easy","node_version":"22.20.0","bundle":"/bundle.tgz","sha256":"%s","size":%d}]}`, hex.EncodeToString(bundleSHA[:]), len(bundle))
		case "/bundle.tgz":
			bundleGets.Add(1)
			w.Write(bundle)
		case "/node/v22.20.0/SHASUMS256.txt":
			nodeGets.Add(1)
			fmt.Fprintf(w, "%s  node-v22.20.0-darwin-arm64.tar.gz\n", hex.EncodeToString(nodeSHA[:]))
		case "/node/v22.20.0/node-v22.20.0-darwin-arm64.tar.gz":
			nodeGets.Add(1)
			w.Write(node)
		default:
			t.Errorf("unexpected setup path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	makeChallengeStore = func(home, serverURL string) challenge.Store {
		return challenge.Store{Home: home, Server: serverURL, NodeBase: server.URL + "/node", OS: "darwin", Arch: "arm64", RunNPM: func(ctx context.Context, bin, repo string) ([]byte, error) {
			npmCalls.Add(1)
			return nil, os.MkdirAll(filepath.Join(repo, "node_modules"), 0755)
		}}
	}
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			io.WriteString(w, `{"models":[{"name":"fake:latest","model":"fake:latest"}]}`)
		case "/api/show":
			io.WriteString(w, `{"template":"fake"}`)
		case "/api/generate":
			io.WriteString(w, `{"done":true}`)
		case "/api/version":
			io.WriteString(w, `{"version":"0.40.18"}`)
		default:
			t.Errorf("unexpected fake Ollama path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer ollama.Close()
	args := []string{"play", "abc-001", "--model", "fake:latest", "--script", filepath.Join(t.TempDir(), "missing.txt"), "--server", server.URL, "--ollama-url", ollama.URL}
	out, err := captureStdout(t, func() error { return runWithAccount(context.Background(), args, defaultAccountCalls()) })
	if !errors.Is(err, os.ErrNotExist) || !strings.Contains(out, "Downloading challenge abc-001") || !strings.Contains(out, "Setting up Node 22.20.0") || !strings.Contains(out, "Installing challenge dependencies") || bundleGets.Load() != 1 || nodeGets.Load() != 2 || npmCalls.Load() != 1 {
		t.Fatalf("first setup: output %q, error %v, bundle %d, node %d, npm %d", out, err, bundleGets.Load(), nodeGets.Load(), npmCalls.Load())
	}
	out, err = captureStdout(t, func() error { return runWithAccount(context.Background(), args, defaultAccountCalls()) })
	if !errors.Is(err, os.ErrNotExist) || strings.Contains(out, "Downloading challenge") || bundleGets.Load() != 1 || nodeGets.Load() != 2 || npmCalls.Load() != 1 {
		t.Fatalf("second setup used network or npm: output %q, error %v, bundle %d, node %d, npm %d", out, err, bundleGets.Load(), nodeGets.Load(), npmCalls.Load())
	}
}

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
	t.Setenv("PUDDLE_SERVER", server.URL)
	args := []string{"play", "missing-challenge", "--script", "missing-script", "--ollama-url", server.URL}
	err := runWithAccount(context.Background(), args, defaultAccountCalls())
	if err == nil || !strings.Contains(err.Error(), "installed models: alpha:latest, zeta:latest") {
		t.Fatalf("missing model should list installed models: %v", err)
	}
	if err := tui.RememberModel(home, "zeta:latest"); err != nil {
		t.Fatal(err)
	}
	err = runWithAccount(context.Background(), args, defaultAccountCalls())
	if err == nil || !strings.Contains(err.Error(), "Offline: no challenges are set up yet") || strings.Contains(err.Error(), "choose a model") {
		t.Fatalf("last-used model should bypass model selection: %v", err)
	}
}

func TestStartAndPlainPuddleShareBrowserPath(t *testing.T) {
	old := openBrowser
	defer func() { openBrowser = old }()
	var seen []tui.Options
	openBrowser = func(opts tui.Options) error {
		seen = append(seen, opts)
		return nil
	}
	t.Setenv("PUDDLE_HOME", t.TempDir())
	for _, args := range [][]string{{"start", "--challenges", "../test-challenges", "--server", "http://127.0.0.1:8000"}, {"--challenges", "../test-challenges", "--server", "http://127.0.0.1:8000"}} {
		if err := runWithAccount(context.Background(), args, defaultAccountCalls()); err != nil {
			t.Fatalf("browser %v: %v", args, err)
		}
	}
	if len(seen) != 2 || seen[0].ChallengesDir != seen[1].ChallengesDir || seen[0].Server != seen[1].Server || seen[0].Home != seen[1].Home {
		t.Fatalf("start and plain options differ: %+v", seen)
	}
	if err := runWithAccount(context.Background(), []string{"start", "--unknown"}, defaultAccountCalls()); err == nil || !strings.Contains(err.Error(), "unknown flag") {
		t.Fatalf("start accepted unknown flag: %v", err)
	}
	t.Setenv("PUDDLE_CHALLENGES", "../from-env")
	if err := runWithAccount(context.Background(), []string{"start", "--server", "http://127.0.0.1:8000"}, defaultAccountCalls()); err != nil || seen[2].ChallengesDir != "../from-env" {
		t.Fatalf("start environment challenges: %+v %v", seen, err)
	}
}

func TestVersionAndUpdateCheckCommands(t *testing.T) {
	oldVersion := version
	version = "1.2.3"
	defer func() { version = oldVersion }()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/download/latest.json" {
			t.Errorf("unexpected update request: %s %s", r.Method, r.URL.Path)
		}
		io.WriteString(w, `{"version":"1.2.4","builds":{"darwin-arm64":{"file":"1.2.4/puddle-darwin-arm64.gz","sha256":"`+strings.Repeat("0", 64)+`","size":100},"darwin-amd64":{"file":"1.2.4/puddle-darwin-amd64.gz","sha256":"`+strings.Repeat("0", 64)+`","size":100},"linux-arm64":{"file":"1.2.4/puddle-linux-arm64.gz","sha256":"`+strings.Repeat("0", 64)+`","size":100},"linux-amd64":{"file":"1.2.4/puddle-linux-amd64.gz","sha256":"`+strings.Repeat("0", 64)+`","size":100}}}`)
	}))
	defer server.Close()
	for _, args := range [][]string{{"version"}, {"--version"}} {
		out, err := captureStdout(t, func() error { return runWithAccount(context.Background(), args, defaultAccountCalls()) })
		if err != nil || out != "puddle 1.2.3 (harness 0.1.2-dev, bench harness 0.3.4-dev)\n" {
			t.Fatalf("version %v: %q %v", args, out, err)
		}
	}
	if requests.Load() != 0 {
		t.Fatal("version contacted the server")
	}
	for _, command := range []string{"update", "--update"} {
		out, err := captureStdout(t, func() error {
			return runWithAccount(context.Background(), []string{command, "--check", "--server", server.URL}, defaultAccountCalls())
		})
		if err != nil || out != "puddle 1.2.4 is available. Run: puddle update\n" {
			t.Fatalf("update check %s: %q %v", command, out, err)
		}
	}
	if requests.Load() != 2 {
		t.Fatalf("update checks sent %d requests", requests.Load())
	}
	version = "dev"
	if err := runWithAccount(context.Background(), []string{"update", "--server", server.URL}, defaultAccountCalls()); err == nil || !strings.Contains(err.Error(), "development build") || requests.Load() != 2 {
		t.Fatalf("development update: %v requests %d", err, requests.Load())
	}
}

func TestScriptModeSkipsUpdateNotice(t *testing.T) {
	oldVersion := version
	version = "1.2.3"
	defer func() { version = oldVersion }()
	var updateRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		updateRequests.Add(1)
		http.Error(w, "unexpected update check", http.StatusInternalServerError)
	}))
	defer server.Close()
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			io.WriteString(w, `{"models":[{"name":"fake:latest","model":"fake:latest"}]}`)
		case "/api/show":
			io.WriteString(w, `{"template":"fake"}`)
		case "/api/generate":
			io.WriteString(w, `{"done":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ollama.Close()
	t.Setenv("PUDDLE_HOME", t.TempDir())
	_, err := captureStdout(t, func() error {
		return runWithAccount(context.Background(), []string{"play", "../../../challenges/abc-001", "--model", "fake:latest", "--script", filepath.Join(t.TempDir(), "missing.txt"), "--ollama-url", ollama.URL, "--server", server.URL}, defaultAccountCalls())
	})
	if err == nil || !errors.Is(err, os.ErrNotExist) || updateRequests.Load() != 0 {
		t.Fatalf("script startup: %v update requests %d", err, updateRequests.Load())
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
	if err != nil || !strings.Contains(out, "puddle start") || !strings.Contains(out, "puddle login") || !strings.Contains(out, "PUDDLE_SERVER") || !strings.Contains(out, "--blind | --informed") {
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
