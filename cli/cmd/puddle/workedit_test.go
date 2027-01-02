package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"modelpuddle.com/puddle/internal/work"
)

func TestWorkEditArguments(t *testing.T) {
	for args, want := range map[string]bool{
		"work": false, "work --model x": false, "work --server http://localhost:1": false, "--check": false, "bench --check x": false,
		"work --brief b.md": true, "work --model x --brief=b.md": true, "work --check true": true, "work --fit": true, "work --detach": true, "work --detached": false, "work --no-claims": true, "work --claims": true, "work --no-summary": true, "work --steps small": true, "work --first-reply-tokens 9": true, "work --compact-at 70": true, "work --fit-reply": true,
	} {
		if got := isWorkEdit(strings.Fields(args)); got != want {
			t.Errorf("isWorkEdit(%q) = %v", args, got)
		}
	}
	o, err := parseWorkEdit([]string{"--brief", "-", "--check=go test ./...", "--files", "a", "--files=b", "--limit", "90s", "--keep", "--model", "m"})
	if err != nil || o.brief != "-" || o.job.Check != "go test ./..." || strings.Join(o.job.Files, ",") != "a,b" || o.job.Limit != 90*time.Second || !o.job.Keep || o.model != "m" {
		t.Errorf("parsed %+v, %v", o, err)
	}
	o, err = parseWorkEdit([]string{"--draft-requests", "12", "--draft-tokens=0"})
	if err != nil || o.job.DraftRequests != 12 || o.job.DraftTokens != -1 || o.job.StaleRequests != 0 {
		t.Errorf("parsed %+v, %v", o, err)
	}
	if o.job.Claims || o.job.NoSummary || o.job.Steps != "" || o.job.FirstReplyTokens != 0 || o.job.CompactAt != 0 || o.job.FitReply {
		t.Errorf("not off by default: %+v", o)
	}
	o, err = parseWorkEdit([]string{"--no-claims", "--first-reply-tokens", "6000"})
	if err != nil || o.job.Claims || o.job.FirstReplyTokens != 6000 {
		t.Errorf("parsed %+v, %v", o, err)
	}
	o, err = parseWorkEdit([]string{"--claims", "--no-summary", "--steps", "small"})
	if err != nil || !o.job.Claims || !o.job.NoSummary || o.job.Steps != work.StepsSmall {
		t.Errorf("parsed %+v, %v", o, err)
	}
	o, err = parseWorkEdit([]string{"--compact-at", "70", "--fit-reply"})
	if err != nil || o.job.CompactAt != 70 || !o.job.FitReply || o.fit {
		t.Errorf("parsed %+v, %v", o, err)
	}
	// A caller that says no means it.
	if o, err = parseWorkEdit([]string{"--no-claims", "--claims", "--steps=off"}); err != nil || o.job.Claims || o.job.Steps != work.StepsOff {
		t.Errorf("parsed %+v, %v", o, err)
	}
	for _, args := range [][]string{{"--steps", "large"}, {"--steps="}, {"--compact-at", "0"}, {"--compact-at", "49"}, {"--compact-at", "86"}, {"--compact-at", "most"}, {"--first-reply-tokens", "-1"}, {"--stale-requests", "-1"}, {"--draft-tokens", "many"}, {"--brief"}, {"--brief="}, {"--limit", "20"}, {"--limit", "-5m"}, {"--no-such-flag"}, {"extra"}} {
		if _, err := parseWorkEdit(args); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
}

// editEngine is an engine whose model makes one edit, runs the tests and stops. It holds back
// the replies that have a gate.
func editEngine(t *testing.T, gates ...*gate) string {
	t.Helper()
	calls := []string{
		`"tool_calls":[{"function":{"name":"edit_file","arguments":{"path":"answer.txt","old_text":"41","new_text":"42"}}}]`,
		`"tool_calls":[{"function":{"name":"run_tests","arguments":{}}}]`,
		`"role":"assistant"`,
	}
	var asked atomic.Int32
	over := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			fmt.Fprint(w, `{"models":[{"name":"test:latest","model":"test:latest","capabilities":["completion","tools"]}]}`)
		case "/api/show":
			fmt.Fprint(w, `{"capabilities":["completion","tools"],"details":{}}`)
		case "/api/version":
			fmt.Fprint(w, `{"version":"0.0.0"}`)
		case "/api/chat":
			n := int(asked.Add(1)) - 1
			if n < len(gates) && gates[n] != nil {
				close(gates[n].reached)
				select {
				case <-gates[n].release:
				case <-over:
				}
			}
			fmt.Fprintf(w, `{"model":"test:latest","message":{"content":"",%s},"done":true,"done_reason":"stop","prompt_eval_count":100,"eval_count":10}`+"\n", calls[min(n, len(calls)-1)])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(over) })
	return server.URL
}

// newAnswerRepo is a repository with a file answer.txt that says 41.
func newAnswerRepo(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "answer.txt"), []byte("41\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return dir
}

func answerRepo(t *testing.T) {
	t.Helper()
	t.Chdir(newAnswerRepo(t))
	t.Setenv("PUDDLE_HOME", t.TempDir())
	old := workLock
	workLock = filepath.Join(t.TempDir(), "lock")
	t.Cleanup(func() { workLock = old })
}

func TestWorkEditPrintsOneLine(t *testing.T) {
	answerRepo(t)
	var stdout, stderr bytes.Buffer
	err := runWorkEdit(context.Background(), []string{"--brief", "-", "--check", "grep -q 42 answer.txt", "--ollama-url", editEngine(t)}, strings.NewReader("Make it 42."), &stdout, &stderr)
	if err != nil {
		t.Fatalf("%v\n%s%s", err, stdout.String(), stderr.String())
	}
	if strings.Count(stdout.String(), "\n") != 1 || !strings.HasSuffix(stdout.String(), "}\n") {
		t.Errorf("standard output is not one line: %q", stdout.String())
	}
	var res map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil || res["status"] != "pass" {
		t.Errorf("result %q, %v", stdout.String(), err)
	}
	if out, err := exec.Command("git", "apply", fmt.Sprint(res["patch"])).CombinedOutput(); err != nil {
		t.Errorf("git apply: %v\n%s", err, out)
	}
	if b, _ := os.ReadFile("answer.txt"); string(b) != "42\n" {
		t.Errorf("after git apply: %q", b)
	}
	if !strings.Contains(stderr.String(), "run_tests: pass") {
		t.Errorf("no progress on standard error: %q", stderr.String())
	}
}

func TestWorkEditReportsErrorsAsJSON(t *testing.T) {
	answerRepo(t)
	url := editEngine(t)
	for want, args := range map[string][]string{
		"needs both --brief and --check":     {"--brief", "-"},
		"missing value for --check":          {"--brief", "-", "--check"},
		"no such file":                       {"--brief", "missing.md", "--check", "true"},
		"the model other:1 is not installed": {"--brief", "-", "--check", "true", "--model", "other:1", "--ollama-url", url},
	} {
		var stdout, stderr bytes.Buffer
		err := runWorkEdit(context.Background(), args, strings.NewReader("x"), &stdout, &stderr)
		var code exitCode
		var res map[string]any
		if !errors.As(err, &code) || code != 2 {
			t.Errorf("%v: %v, want exit code 2", args, err)
		}
		if e := json.Unmarshal(stdout.Bytes(), &res); e != nil || res["status"] != "error" || !strings.Contains(fmt.Sprint(res["error"]), want) {
			t.Errorf("%v printed %q, %v", args, stdout.String(), e)
		}
	}
}

func TestWorkEditFit(t *testing.T) {
	answerRepo(t)
	url := editEngine(t)
	for _, c := range []struct {
		args []string
		want string
		code int
	}{
		{[]string{"--fit", "--ollama-url", url}, `{"model":"test:latest","level":"none","tested":false,"board_date":`, 0},
		{[]string{"--fit", "--model", "other:1", "--ollama-url", url}, `"error":"the model other:1 is not installed"`, 2},
		{[]string{"--fit", "--brief", "-"}, `"level":"none","tested":false,"error":"--fit only names the model`, 2},
	} {
		var stdout, stderr bytes.Buffer
		err := runWorkEdit(context.Background(), c.args, strings.NewReader(""), &stdout, &stderr)
		var code exitCode
		errors.As(err, &code)
		if int(code) != c.code || (err == nil) != (c.code == 0) || !strings.Contains(stdout.String(), c.want) || strings.Count(stdout.String(), "\n") != 1 {
			t.Errorf("%v: exit code %d (%v), printed %q", c.args, code, err, stdout.String())
		}
	}
}
