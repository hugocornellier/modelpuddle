package account

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type memoryKeychain struct {
	mu     sync.Mutex
	tokens map[string]string
}

func (k *memoryKeychain) Get(server string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.tokens[server] == "" {
		return "", ErrNotSignedIn
	}
	return k.tokens[server], nil
}
func (k *memoryKeychain) Set(server, token string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.tokens[server] = token
	return nil
}
func (k *memoryKeychain) Delete(server string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.tokens, server)
	return nil
}

func testRun(t *testing.T) (string, []byte, []byte) {
	t.Helper()
	return testRunIn(t, t.TempDir())
}

func testRunIn(t *testing.T, dir string) (string, []byte, []byte) {
	t.Helper()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	patch := []byte("--- a/src/a.js\n+++ b/src/a.js\n@@ -1 +1 @@\n-old\n+new\n")
	h := sha256.Sum256(patch)
	trace := []byte(fmt.Sprintf("{\"event\":\"schema\",\"version\":1}\n{\"event\":\"run.start\",\"challenge_id\":\"abc-001\",\"harness_version\":\"v1\",\"model_identity\":{\"name\":\"test\"}}\n{\"event\":\"run.end\",\"reason\":\"done\",\"totals\":{\"prompt_tokens\":8433,\"completion_tokens\":1203,\"total_tokens\":9636,\"human_turns\":1},\"final_patch_sha256\":\"%s\"}\n", hex.EncodeToString(h[:])))
	if err := os.WriteFile(filepath.Join(dir, "trace.jsonl"), trace, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "final.patch"), patch, 0600); err != nil {
		t.Fatal(err)
	}
	return dir, trace, patch
}

func TestLoginEndToEndAndSubmit(t *testing.T) {
	const token = "pud_SECRET_NEVER_PRINT_ME"
	keychain := &memoryKeychain{tokens: map[string]string{}}
	var challenge, state string
	var traceExpected, patchExpected []byte
	var mu sync.Mutex
	polls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cli/connect":
			q := r.URL.Query()
			state = q.Get("state")
			challenge = q.Get("code_challenge")
			if len(state) != 43 || len(challenge) != 43 || len(q.Get("label")) == 0 || len(q.Get("label")) > 100 {
				t.Errorf("invalid connect query: %s", q.Encode())
			}
			if _, err := base64.RawURLEncoding.DecodeString(state); err != nil {
				t.Error(err)
			}
			http.Redirect(w, r, "http://127.0.0.1:"+q.Get("port")+"/callback?code=one-time-code&state="+url.QueryEscape(state), http.StatusFound)
		case "/api/cli/token":
			if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
				t.Error("bad token request")
			}
			var body struct {
				Code     string `json:"code"`
				Verifier string `json:"code_verifier"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			h := sha256.Sum256([]byte(body.Verifier))
			if body.Code != "one-time-code" || len(body.Verifier) < 43 || subtle.ConstantTimeCompare([]byte(challenge), []byte(base64.RawURLEncoding.EncodeToString(h[:]))) != 1 {
				t.Error("invalid PKCE exchange")
			}
			w.Header().Set("Cache-Control", "no-store")
			io.WriteString(w, `{"token":"`+token+`","token_type":"Bearer"}`)
		case "/api/me":
			if r.Header.Get("Authorization") != "Bearer "+token {
				t.Error("missing bearer token")
			}
			io.WriteString(w, `{"id":"u1","name":"Alice","email":"alice@example.test"}`)
		case "/api/runs":
			if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer "+token {
				t.Error("invalid submit auth")
			}
			if err := r.ParseMultipartForm(6 << 20); err != nil {
				t.Error(err)
				return
			}
			if len(r.MultipartForm.Value) != 2 || len(r.MultipartForm.File) != 2 || len(r.MultipartForm.Value["challenge_id"]) != 1 || r.FormValue("challenge_id") != "abc-001" || r.FormValue("mode") != string(ModeBlind) {
				t.Error("invalid multipart fields")
			}
			for name, expected := range map[string][]byte{"trace.jsonl": traceExpected, "final.patch": patchExpected} {
				parts := r.MultipartForm.File[name]
				if len(parts) != 1 {
					t.Errorf("missing %s", name)
					continue
				}
				f, err := parts[0].Open()
				if err != nil {
					t.Error(err)
					continue
				}
				got, err := io.ReadAll(f)
				f.Close()
				if err != nil || !bytes.Equal(got, expected) {
					t.Errorf("wrong %s bytes", name)
				}
			}
			w.WriteHeader(http.StatusAccepted)
			io.WriteString(w, `{"run_id":"remote1","status":"queued","permalink":"https://modelpuddle.com/r/remote1"}`)
		case "/api/runs/remote1":
			if r.Header.Get("Authorization") != "Bearer "+token {
				t.Error("missing poll auth")
			}
			mu.Lock()
			polls++
			n := polls
			mu.Unlock()
			if n == 1 {
				io.WriteString(w, `{"run_id":"remote1","status":"queued"}`)
			} else {
				io.WriteString(w, `{"run_id":"remote1","status":"passed","mode":"blind","permalink":"https://modelpuddle.com/r/remote1","public_result":{"passed":3,"total":3},"hidden_result":{"passed":6,"total":6}}`)
			}
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	home := t.TempDir()
	t.Setenv("PUDDLE_HOME", home)
	stdout, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = stdout, stderr
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr; stdout.Close(); stderr.Close() }()
	client := &Client{Keychain: keychain, PollInterval: time.Millisecond, OpenBrowser: func(link string) error {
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
	id, err := client.Login(context.Background(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	stdout.Seek(0, io.SeekStart)
	output, err := io.ReadAll(stdout)
	if err != nil {
		t.Fatal(err)
	}
	if id.Name != "Alice" || keychain.tokens[server.URL] != token || !strings.Contains(string(output), "Signed in to "+server.URL+" as Alice (alice@example.test)") {
		t.Fatal("login did not complete")
	}
	dir, trace, patch := testRunIn(t, filepath.Join(home, "runs", "local1"))
	traceExpected, patchExpected = trace, patch
	v, err := client.Submit(context.Background(), server.URL, dir, ModeBlind)
	if err != nil {
		t.Fatal(err)
	}
	if v.Status != "passed" || v.Mode != ModeBlind || v.HiddenResult.Passed != 6 || v.Score.TotalTokens != 9636 || !strings.Contains(FormatVerdict(v), "PASSED · Blind") || !strings.Contains(FormatVerdict(v), "8,433") && !strings.Contains(FormatVerdict(v), "8433 in") {
		t.Fatalf("wrong verdict: %+v", v)
	}
	stderr.Seek(0, io.SeekStart)
	errOutput, err := io.ReadAll(stderr)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(output, []byte(token)) || bytes.Contains(errOutput, []byte(token)) || strings.Contains(FormatVerdict(v), token) || bytes.Contains(trace, []byte(token)) || bytes.Contains(patch, []byte(token)) {
		t.Fatal("token leaked into output or run")
	}
	if err := filepath.WalkDir(home, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		b, err := os.ReadFile(path)
		if err == nil && bytes.Contains(b, []byte(token)) {
			t.Errorf("token in %s", path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := client.Logout(server.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := client.WhoAmI(context.Background(), server.URL); !errors.Is(err, ErrNotSignedIn) {
		t.Fatalf("expected signed out, got %v", err)
	}
}

func TestSubmitFailures(t *testing.T) {
	dir, _, _ := testRun(t)
	const token = "pud_SECRET_NEVER_PRINT_ME"
	keychain := &memoryKeychain{tokens: map[string]string{}}
	client := &Client{Keychain: keychain, PollInterval: time.Millisecond}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/runs" {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":{"code":"unauthorized","message":"revoked"}}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	if _, err := client.Submit(context.Background(), server.URL, dir, ModeBlind); !errors.Is(err, ErrNotSignedIn) {
		t.Fatalf("unsigned: %v", err)
	}
	keychain.Set(server.URL, token)
	if _, err := client.Submit(context.Background(), server.URL, dir, ModeBlind); !errors.Is(err, ErrRevoked) {
		t.Fatalf("revoked: %v", err)
	}
	tracePath := filepath.Join(dir, "trace.jsonl")
	b, err := os.ReadFile(tracePath)
	if err != nil {
		t.Fatal(err)
	}
	b = bytes.Replace(b, []byte(`"reason":"done"`), []byte(`"reason":"quit"`), 1)
	if err := os.WriteFile(tracePath, b, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Submit(context.Background(), server.URL, dir, ModeBlind); err == nil || !strings.Contains(err.Error(), "not finished") {
		t.Fatalf("unfinished: %v", err)
	}
}

func TestRejectedAndNetworkFailure(t *testing.T) {
	dir, _, _ := testRun(t)
	k := &memoryKeychain{tokens: map[string]string{}}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/runs" {
			w.WriteHeader(202)
			io.WriteString(w, `{"run_id":"r1","status":"queued"}`)
			return
		}
		io.WriteString(w, `{"run_id":"r1","status":"rejected","error":{"code":"patch_apply_failed"}}`)
	}))
	k.Set(s.URL, "pud_secret")
	c := &Client{Keychain: k, PollInterval: time.Millisecond}
	_, err := c.Submit(context.Background(), s.URL, dir, ModeBlind)
	if err == nil || !strings.Contains(err.Error(), "patch_apply_failed") {
		t.Fatalf("rejected: %v", err)
	}
	s.Close()
	_, err = c.Submit(context.Background(), s.URL, dir, ModeBlind)
	if err == nil || !strings.Contains(err.Error(), "network failure") {
		t.Fatalf("network: %v", err)
	}
}

func TestVerdictShowsInferenceTime(t *testing.T) {
	v := Verdict{Status: "passed", Mode: ModeBlind, Score: Score{PromptTokens: 4171, CompletionTokens: 685, TotalTokens: 4856, HumanTurns: 1, InferenceMS: 12_400, InferenceKnown: true}}
	if got := FormatVerdict(v); !strings.Contains(got, "Score: 4,856 tokens (4,171 in / 685 out), 1 turn, 12.4 s") {
		t.Fatalf("verdict: %s", got)
	}
}

func TestLocalRunReadsInferenceTime(t *testing.T) {
	dir, trace, _ := testRun(t)
	trace = bytes.Replace(trace, []byte(`"human_turns":1`), []byte(`"human_turns":1,"inference_ms":12400`), 1)
	if err := os.WriteFile(filepath.Join(dir, "trace.jsonl"), trace, 0600); err != nil {
		t.Fatal(err)
	}
	_, _, _, score, err := localRun(dir, false)
	if err != nil || score.InferenceMS != 12_400 || !score.InferenceKnown {
		t.Fatalf("score: %+v, %v", score, err)
	}
}

func TestLegacyVerdictDoesNotInventInferenceTime(t *testing.T) {
	dir, _, _ := testRun(t)
	_, _, _, score, err := localRun(dir, false)
	if err != nil || score.InferenceKnown || !strings.Contains(FormatVerdict(Verdict{Score: score}), "1 turn, inference time unavailable") {
		t.Fatalf("legacy score: %+v, %v", score, err)
	}
}

// A bench run that changed no file is failed at upload with error no_patch: the verdict says
// "No patch", as the run page does, never "Tests could not run".
func TestVerdictSaysNoPatch(t *testing.T) {
	v := Verdict{Status: "failed", Mode: ModeBlind, Score: Score{TotalTokens: 10, HumanTurns: 1}, Permalink: "https://modelpuddle.com/r/r1"}
	v.Error = &struct {
		Code    string `json:"code"`
		Message string `json:"message,omitempty"`
	}{Code: "no_patch"}
	if got := FormatVerdict(v); !strings.HasPrefix(got, "FAILED · Blind · No patch\n") || strings.Contains(got, "could not run") {
		t.Fatalf("verdict: %s", got)
	}
	v.Error.Code = "grading_failed"
	if got := FormatVerdict(v); !strings.HasPrefix(got, "FAILED · Blind · Tests could not run\n") {
		t.Fatalf("a patch that broke grading still could not run: %s", got)
	}
}

func TestVerdictUsesOneTestResult(t *testing.T) {
	score := Score{PromptTokens: 4171, CompletionTokens: 685, TotalTokens: 4856, HumanTurns: 1, InferenceMS: 12_400, InferenceKnown: true}
	for _, tc := range []struct {
		name, status   string
		included, full *Counts
		want           string
	}{
		{"passed", "passed", &Counts{3, 3}, &Counts{6, 6}, "PASSED · Blind · All tests passed\nScore: 4,856 tokens (4,171 in / 685 out), 1 turn, 12.4 s\nhttps://modelpuddle.com/r/r1"},
		{"failed", "failed", &Counts{2, 3}, &Counts{5, 6}, "FAILED · Blind · 5 of 6 tests passed\nScore: 4,856 tokens (4,171 in / 685 out), 1 turn, 12.4 s\nhttps://modelpuddle.com/r/r1"},
		{"failed after included pass", "failed", &Counts{3, 3}, &Counts{5, 6}, "FAILED · Blind · 5 of 6 tests passed\nPassed the included tests, but not the full suite.\nScore: 4,856 tokens (4,171 in / 685 out), 1 turn, 12.4 s\nhttps://modelpuddle.com/r/r1"},
		{"fallback", "failed", &Counts{2, 3}, nil, "FAILED · Blind · 2 of 3 tests passed\nScore: 4,856 tokens (4,171 in / 685 out), 1 turn, 12.4 s\nhttps://modelpuddle.com/r/r1"},
		{"no counts", "failed", nil, nil, "FAILED · Blind · Tests could not run\nScore: 4,856 tokens (4,171 in / 685 out), 1 turn, 12.4 s\nhttps://modelpuddle.com/r/r1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := Verdict{Status: tc.status, Mode: ModeBlind, PublicResult: tc.included, HiddenResult: tc.full, Score: score, Permalink: "https://modelpuddle.com/r/r1"}
			if got := FormatVerdict(v); got != tc.want {
				t.Fatalf("verdict:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}
