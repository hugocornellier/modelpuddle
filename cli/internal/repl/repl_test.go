package repl_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"modelpuddle.com/puddle/internal/agent"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/ollama"
	"modelpuddle.com/puddle/internal/repl"
	"modelpuddle.com/puddle/internal/testutil"
)

func TestScriptedFrontend(t *testing.T) {
	c, e := challenge.Load(testutil.PatientChallenge(t, "../../../challenges/abc-001"))
	if e != nil {
		t.Fatal(e)
	}
	cfg, e := harness.LoadDefault()
	if e != nil {
		t.Fatal(e)
	}
	var n atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/generate":
			fmt.Fprint(w, `{"done":true}`)
		case "/api/tags":
			fmt.Fprint(w, `{"models":[{"name":"fake:latest","model":"fake:latest","digest":"abc"}]}`)
		case "/api/show":
			fmt.Fprint(w, `{"details":{"family":"fake"}}`)
		case "/api/chat":
			if _, e := testutil.ValidateChatRequest(r.Body); e != nil {
				t.Error(e)
				http.Error(w, e.Error(), http.StatusBadRequest)
				return
			}
			i := n.Add(1)
			msg := `{"role":"assistant","content":"Done."}`
			if i == 1 {
				msg = `{"role":"assistant","tool_calls":[{"function":{"name":"read_file","arguments":{"path":"src/useProfile.ts"}}},{"function":{"name":"edit_file","arguments":{"path":"src/useProfile.ts","old_text":"[options]","new_text":"[userId]"}}},{"function":{"name":"run_tests","arguments":{}}}]}`
			}
			fmt.Fprintf(w, `{"message":%s,"done":true,"done_reason":"stop","prompt_eval_count":10,"eval_count":2,"prompt_eval_duration":2400000000,"eval_duration":3800000000}`+"\n", msg)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, e := ollama.New(server.URL, "fake:latest", cfg)
	if e != nil {
		t.Fatal(e)
	}
	a, e := agent.New(c, cfg, client, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	script := filepath.Join(t.TempDir(), "script.txt")
	if e = os.WriteFile(script, []byte("Fix the repeated request and run tests.\n"), 0644); e != nil {
		t.Fatal(e)
	}
	outputFile, e := os.CreateTemp(t.TempDir(), "script-output")
	if e != nil {
		t.Fatal(e)
	}
	defer outputFile.Close()
	oldStdout := os.Stdout
	os.Stdout = outputFile
	e = repl.Run(a, script)
	os.Stdout = oldStdout
	if e != nil {
		t.Fatal(e)
	}
	if _, e = outputFile.Seek(0, 0); e != nil {
		t.Fatal(e)
	}
	output := make([]byte, 8192)
	readBytes, e := outputFile.Read(output)
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(output[:readBytes]), "done | prompt 20 / completion 4 / total 24 tokens | inference 12.4 s") {
		t.Fatalf("script done line lacks inference time: %s", output[:readBytes])
	}
	if !strings.Contains(string(output[:readBytes]), "Running tests…") || !strings.Contains(string(output[:readBytes]), "All 3 included tests passed") || !strings.Contains(string(output[:readBytes]), "tests 3/3") || strings.Contains(strings.ToLower(string(output[:readBytes])), "public") || strings.Contains(strings.ToLower(string(output[:readBytes])), "hidden") {
		t.Fatalf("script test wording: %s", output[:readBytes])
	}
	if a.InferenceMS != 12_400 {
		t.Fatalf("script inference = %d", a.InferenceMS)
	}
	if a.LastTest == nil || a.LastTest.Passed != 3 || a.LastTest.Failed != 0 {
		t.Fatalf("tests: %+v", a.LastTest)
	}
	if a.Total() != 24 || a.Turns != 1 {
		t.Fatalf("totals: %d tokens, %d turns", a.Total(), a.Turns)
	}
	if _, e = os.Stat(filepath.Join(a.RunDir, "final.patch")); e != nil {
		t.Fatal(e)
	}
}

// A full context window ends the REPL run as cap_hit with a plain notice, before the reply's
// tool call runs and before the script's next prompt.
func TestContextWindowFullEndsTheRun(t *testing.T) {
	c, e := challenge.Load(testutil.PatientChallenge(t, "../../../challenges/abc-001"))
	if e != nil {
		t.Fatal(e)
	}
	cfg, e := harness.Load("0.2.1-dev")
	if e != nil {
		t.Fatal(e)
	}
	var n atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/generate":
			fmt.Fprint(w, `{"done":true}`)
		case "/api/tags":
			fmt.Fprint(w, `{"models":[{"name":"fake:latest","model":"fake:latest","digest":"abc"}]}`)
		case "/api/show":
			fmt.Fprint(w, `{"details":{"family":"fake"}}`)
		case "/api/chat":
			if _, e := testutil.ValidateChatRequest(r.Body); e != nil {
				t.Error(e)
				http.Error(w, e.Error(), http.StatusBadRequest)
				return
			}
			n.Add(1)
			fmt.Fprint(w, `{"message":{"role":"assistant","tool_calls":[{"function":{"name":"edit_file","arguments":{"path":"src/useProfile.ts","old_text":"[options]","new_text":"[userId]"}}}]},"done":true,"done_reason":"length","prompt_eval_count":16000,"eval_count":384,"prompt_eval_duration":2400000000,"eval_duration":3800000000}`+"\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, e := ollama.New(server.URL, "fake:latest", cfg)
	if e != nil {
		t.Fatal(e)
	}
	a, e := agent.New(c, cfg, client, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	script := filepath.Join(t.TempDir(), "script.txt")
	if e = os.WriteFile(script, []byte("Fix the repeated request.\nKeep going.\n"), 0644); e != nil {
		t.Fatal(e)
	}
	outputFile, e := os.CreateTemp(t.TempDir(), "script-output")
	if e != nil {
		t.Fatal(e)
	}
	defer outputFile.Close()
	oldStdout := os.Stdout
	os.Stdout = outputFile
	e = repl.Run(a, script)
	os.Stdout = oldStdout
	if e != nil {
		t.Fatal(e)
	}
	output, e := os.ReadFile(outputFile.Name())
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(output), "[context window full: the conversation filled the 16K window, so the run ends as cap hit") || !strings.Contains(string(output), "cap_hit | ") {
		t.Fatalf("output: %s", output)
	}
	if n.Load() != 1 || a.Turns != 1 {
		t.Fatalf("%d requests, %d turns after the window filled", n.Load(), a.Turns)
	}
	b, e := os.ReadFile(filepath.Join(a.RunDir, "trace.jsonl"))
	if e != nil {
		t.Fatal(e)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	var end map[string]any
	if e = json.Unmarshal([]byte(lines[len(lines)-1]), &end); e != nil {
		t.Fatal(e)
	}
	if end["event"] != "run.end" || end["reason"] != "cap_hit" || end["cap"] != "context window full" || strings.Contains(string(b), `"event":"tool.call"`) {
		t.Fatalf("trace: %s", b)
	}
}

func TestInjectedInterruptCancelsStreaming(t *testing.T) {
	c, e := challenge.Load("../../../challenges/abc-001")
	if e != nil {
		t.Fatal(e)
	}
	cfg, e := harness.LoadDefault()
	if e != nil {
		t.Fatal(e)
	}
	started := make(chan struct{})
	var chats atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			fmt.Fprint(w, `{"models":[{"name":"fake:latest","model":"fake:latest","digest":"abc"}]}`)
		case "/api/show":
			fmt.Fprint(w, `{"template":"test template","details":{"family":"fake"}}`)
		case "/api/generate":
			fmt.Fprint(w, `{"done":true}`)
		case "/api/chat":
			if _, e := testutil.ValidateChatRequest(r.Body); e != nil {
				t.Error(e)
				http.Error(w, e.Error(), http.StatusBadRequest)
				return
			}
			if chats.Add(1) == 1 {
				fmt.Fprint(w, `{"message":{"role":"assistant","content":"working"},"done":false}`+"\n")
				w.(http.Flusher).Flush()
				close(started)
				<-r.Context().Done()
				return
			}
			fmt.Fprint(w, `{"message":{"role":"assistant","content":"ready"},"done":true,"done_reason":"stop","prompt_eval_count":7,"eval_count":2}`+"\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, e := ollama.New(server.URL, "fake:latest", cfg)
	if e != nil {
		t.Fatal(e)
	}
	a, e := agent.New(c, cfg, client, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	interrupts := make(chan os.Signal, 1)
	finished := make(chan error, 1)
	go func() {
		finished <- repl.RunWithInterrupts(a, "", strings.NewReader("first\nsecond\n/quit\n"), interrupts)
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("stream never started")
	}
	time.Sleep(50 * time.Millisecond)
	began := time.Now()
	interrupts <- os.Interrupt
	select {
	case e = <-finished:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(time.Second):
		t.Fatal("interrupt did not cancel and return to prompt within 1 second")
	}
	if d := time.Since(began); d >= time.Second {
		t.Fatalf("interrupt took %s", d)
	}
	if a.Turns != 2 || chats.Load() != 2 {
		t.Fatalf("prompt did not survive: turns=%d chats=%d", a.Turns, chats.Load())
	}
	data, e := os.ReadFile(filepath.Join(a.RunDir, "trace.jsonl"))
	if e != nil {
		t.Fatal(e)
	}
	var interrupt, partial, continued bool
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var row map[string]any
		if e = json.Unmarshal([]byte(line), &row); e != nil {
			t.Fatal(e)
		}
		if row["event"] == "user.interrupt" {
			interrupt = true
		}
		if row["event"] == "llm.response" && row["cancelled"] == true {
			partial = true
			if row["streamed_chunks"].(float64) < 1 || row["eval_count"] != nil {
				t.Fatalf("partial usage: %v", row)
			}
			for _, field := range []string{"prompt_eval_duration_ms", "eval_duration_ms", "load_duration_ms", "total_duration_ms"} {
				if value, ok := row[field]; !ok || value != nil {
					t.Fatalf("cancelled %s = %v", field, value)
				}
			}
		}
		if row["event"] == "llm.response" && row["text"] == "ready" {
			continued = true
			for _, field := range []string{"prompt_eval_duration_ms", "eval_duration_ms", "load_duration_ms", "total_duration_ms"} {
				if value, ok := row[field]; !ok || value != nil {
					t.Fatalf("absent %s = %v", field, value)
				}
			}
		}
	}
	if !interrupt || !partial || !continued {
		t.Fatalf("missing interrupt/continuation: %v %v %v", interrupt, partial, continued)
	}
	t.Logf("cancelled after %s; streamed chunks recorded; next turn completed", time.Since(began).Round(time.Millisecond))
}
