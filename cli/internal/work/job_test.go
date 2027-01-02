package work

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/compaction"
	"modelpuddle.com/puddle/internal/testutil"
)

// step is one scripted reply of the model.
type step struct {
	content, thinking string
	tool              string
	args              map[string]any
	done              string        // the done reason, "stop" when empty
	hang              bool          // never answers
	do                func()        // runs before the reply
	fail              string        // answers with this error instead
	wait              time.Duration // before the reply
	tokens            int           // the reply's tokens, 10 when 0
	parts             []string      // thinking sent piece by piece first
	calls             []step        // more tool calls in the same reply
	thought           *string       // gets the thinking that was sent
}

// use is a step that calls a tool; pairs are the argument names and values.
func use(tool string, pairs ...any) step {
	args := map[string]any{}
	for i := 0; i+1 < len(pairs); i += 2 {
		args[pairs[i].(string)] = pairs[i+1]
	}
	return step{tool: tool, args: args}
}

func say(text string) step { return step{content: text} }

// scripted is an engine whose model answers with the steps in order, and "Done." after them.
// Requests for a summary or for claims get answers from plain, or are never answered with
// plainHangs.
type scripted struct {
	t     *testing.T
	steps []step
	plain string

	plainHangs bool
	// realCounts reports a prompt of one token for each byte of the request, so that the
	// window fills as in a real run.
	realCounts bool
	// rate is the tokens for each byte of a real count, 1 when 0. With a rate the window is
	// real too: it cuts a reply that does not fit.
	rate float64
	// answer answers such a request, in place of plain, from what it asks.
	answer func(asked string) step

	mu       sync.Mutex
	n        int
	requests [][]api.Message // what the model saw, per request for the next step
	plains   [][]api.Message // the same per request for a summary or for claims
	offered  []int           // the tools offered with each of plains
	tools    []string        // the tool names it was offered
	limits   []int           // the most tokens of a reply, as requests
	thoughts []*string       // the thinking it was answered with, as requests
}

// aside says whether a message asks for a summary or for claims, not for the next step.
func aside(text string) bool {
	return strings.HasPrefix(text, "The conversation is close to filling the context window") || strings.HasPrefix(text, "The task has numbered requirements")
}

func (e *scripted) start() string {
	stop := make(chan struct{})
	hang := func(r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-stop:
		}
	}
	reply := func(w http.ResponseWriter, s step, prompt int) {
		m := map[string]any{"role": "assistant", "content": s.content}
		if s.thinking != "" {
			m["thinking"] = s.thinking
		}
		var calls []any
		for _, c := range append([]step{s}, s.calls...) {
			if c.tool != "" {
				calls = append(calls, map[string]any{"function": map[string]any{"name": c.tool, "arguments": c.args}})
			}
		}
		if s.done == "" {
			s.done = "stop"
		}
		s.tokens = max(s.tokens, 10)
		if free := NumCtx - prompt; e.rate > 0 && s.tokens >= free {
			if free <= 0 {
				e.t.Errorf("a request of %d tokens does not fit", prompt)
			}
			s.thinking, calls = s.thinking[:len(s.thinking)*max(free, 0)/s.tokens], nil
			m["thinking"] = s.thinking
			s.tokens, s.done = free, "length"
		}
		if s.thought != nil {
			e.mu.Lock()
			*s.thought = s.thinking
			e.mu.Unlock()
		}
		if calls != nil {
			m["tool_calls"] = calls
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "test:latest", "message": m, "done": true, "done_reason": s.done, "prompt_eval_count": prompt, "eval_count": s.tokens})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			fmt.Fprint(w, `{"models":[{"name":"test:latest","model":"test:latest","capabilities":["completion","tools"]}]}`)
			return
		case "/api/show":
			fmt.Fprint(w, `{"capabilities":["completion","tools"],"details":{}}`)
			return
		case "/api/chat":
		default:
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		req, err := testutil.ValidateChatRequest(bytes.NewReader(body))
		if err != nil {
			e.t.Errorf("chat request: %v", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		b, _ := json.Marshal(req)
		var seen struct {
			Messages []api.Message
			Tools    api.Tools
			Options  struct {
				NumPredict int `json:"num_predict"`
			}
		}
		if err := json.Unmarshal(b, &seen); err != nil {
			e.t.Error(err)
		}
		prompt := 100
		if e.realCounts {
			prompt = compaction.MessagesBytes(seen.Messages) + compaction.ToolsBytes(seen.Tools)
			if e.rate > 0 {
				prompt = compaction.TokensFor(prompt, e.rate)
			}
		}
		if asked := seen.Messages[len(seen.Messages)-1].Content; aside(asked) {
			e.mu.Lock()
			e.plains, e.offered = append(e.plains, seen.Messages), append(e.offered, len(seen.Tools))
			e.mu.Unlock()
			if e.plainHangs {
				hang(r)
				return
			}
			s := say(e.plain)
			if e.answer != nil {
				s = e.answer(asked)
			}
			reply(w, s, prompt)
			return
		}
		e.mu.Lock()
		s := say("Done.")
		if e.n < len(e.steps) {
			s = e.steps[e.n]
		}
		e.n++
		s.thought = new(string)
		e.thoughts = append(e.thoughts, s.thought)
		e.requests = append(e.requests, seen.Messages)
		e.limits = append(e.limits, seen.Options.NumPredict)
		e.tools = nil
		for _, tool := range seen.Tools {
			e.tools = append(e.tools, tool.Function.Name)
		}
		e.mu.Unlock()
		if s.do != nil {
			s.do()
		}
		for _, part := range s.parts {
			_ = json.NewEncoder(w).Encode(map[string]any{"model": "test:latest", "message": map[string]any{"role": "assistant", "content": "", "thinking": part}, "done": false})
			_ = http.NewResponseController(w).Flush()
		}
		if s.hang {
			hang(r)
			return
		}
		if s.fail != "" {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": s.fail})
			return
		}
		time.Sleep(s.wait)
		reply(w, s, prompt)
	}))
	e.t.Cleanup(server.Close)
	e.t.Cleanup(func() { close(stop) })
	return server.URL
}

// last is the newest message the model saw in request n (from 1).
func (e *scripted) last(n int) string {
	e.t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	if n > len(e.requests) {
		e.t.Fatalf("the model got %d requests, want at least %d", len(e.requests), n)
	}
	return e.requests[n-1][len(e.requests[n-1])-1].Content
}

// all is everything the model was ever sent, to prove what it did not see.
func (e *scripted) all() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	b, _ := json.Marshal(e.requests)
	return string(b)
}

func (e *scripted) count() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.n
}

// runSteps does job with a model that answers with steps, and proves that the user's
// repository is exactly as it was and that no copy is left.
func runSteps(t *testing.T, job Job, steps ...step) (Result, *scripted) {
	t.Helper()
	e := &scripted{t: t, steps: steps, plain: "Nothing."}
	return runEngine(t, context.Background(), job, e), e
}

func runEngine(t *testing.T, ctx context.Context, job Job, e *scripted) Result {
	t.Helper()
	url := e.start()
	if job.Home == "" {
		job.Home = t.TempDir()
	}
	if job.Lock == "" {
		job.Lock = filepath.Join(t.TempDir(), "lock")
	}
	if job.Brief == "" {
		job.Brief = "Make the answer 42."
	}
	if job.Connect == nil {
		job.Connect = func(context.Context) (string, string, error) { return url, "test:latest", nil }
	}
	before := treeState(t, job.Repo)
	res := RunJob(ctx, job)
	if after := treeState(t, job.Repo); after != before {
		t.Errorf("the user's repository changed:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if left, _ := filepath.Glob(filepath.Join(job.Home, "work", "edit", "*", "copy")); len(left) > 0 != job.Keep {
		t.Errorf("copies left behind: %v", left)
	}
	if t.Failed() || testing.Verbose() {
		t.Logf("result: %s", res.Line())
		if b, err := os.ReadFile(res.Log); err == nil && t.Failed() {
			t.Logf("log:\n%s", b)
		}
	}
	return res
}

// wantStatus fails the test with the whole result when the status is another one.
func wantStatus(t *testing.T, res Result, status string) {
	t.Helper()
	if res.Status != status {
		b, _ := os.ReadFile(res.Log)
		t.Fatalf("status %q, want %q: %s\nlog:\n%s", res.Status, status, res.Line(), b)
	}
}

func contains(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("%q is missing in:\n%s", part, text)
		}
	}
}

// answerRepo has one file to fix; answerCheck passes when it holds 42.
func answerRepo(t *testing.T) string {
	return newRepo(t, map[string]string{"src/answer.txt": "41\n", "readme.txt": "Hello.\n"})
}

const answerCheck = `echo "answer is $(cat src/answer.txt)"; test "$(cat src/answer.txt)" = 42`

func fix() step {
	return use("edit_file", "path", "src/answer.txt", "old_text", "41", "new_text", "42")
}

func TestEditJobEditAndPass(t *testing.T) {
	t.Parallel()
	repo := answerRepo(t)
	// Uncommitted work: a changed file and a new one.
	put(t, repo, "readme.txt", "Hello, not committed.\n")
	put(t, repo, "new.txt", "new\n")
	res, e := runSteps(t, Job{Repo: repo, Check: answerCheck, Files: []string{"src/answer.txt"}},
		use("read_file", "path", "src/answer.txt"),
		use("read_file", "path", "readme.txt"),
		fix(),
		use("run_tests"))
	wantStatus(t, res, StatusPass)
	if res.CheckBefore == nil || *res.CheckBefore != (Check{false, 1}) || res.CheckAfter == nil || *res.CheckAfter != (Check{true, 0}) {
		t.Errorf("checks: %s", res.Line())
	}
	if !slices.Equal(res.Files, []Change{{"src/answer.txt", 1, 1}}) || res.Retried || res.CheckChangedFiles || res.Error != "" {
		t.Errorf("result: %s", res.Line())
	}
	if res.Model != "test:latest" || res.LocalTokens <= 0 {
		t.Errorf("model or tokens: %s", res.Line())
	}
	first := e.requests[0]
	contains(t, first[0].Content, "Make the answer 42.", answerCheck, "Start with these files:\nsrc/answer.txt\n", "Files in the repository:\nnew.txt\nreadme.txt\nsrc/answer.txt")
	contains(t, first[1].Content, "The tests failed (exit code 1). Output:\nanswer is 41")
	contains(t, e.last(3), "Hello, not committed.")
	// The job ends with the run that passes: the model is not asked again.
	if e.count() != 4 {
		t.Errorf("%d requests, want 4", e.count())
	}
	if res.DraftNudges != 0 || res.StaleReminders != 0 || res.StoppedReply != nil {
		t.Errorf("reminders or a stopped reply: %s", res.Line())
	}
	// The patch is outside the repository and applies to it, uncommitted work included.
	if rel, err := filepath.Rel(repo, res.Patch); err == nil && filepath.IsLocal(rel) {
		t.Errorf("the patch is in the repository: %s", res.Patch)
	}
	gitIn(t, repo, "apply", res.Patch)
	if got := read(t, repo, "src/answer.txt"); got != "42\n" {
		t.Errorf("after git apply: %q", got)
	}
	if got := read(t, repo, "readme.txt"); got != "Hello, not committed.\n" {
		t.Errorf("uncommitted work after git apply: %q", got)
	}
}

func TestEditJobNudgesThenRetries(t *testing.T) {
	t.Parallel()
	res, e := runSteps(t, Job{Repo: answerRepo(t), Check: answerCheck},
		say("I think it is fine."), say("Still fine."), say("Really."), say("I give up."),
		// The retry.
		fix(), say("Fixed."), use("run_tests"))
	wantStatus(t, res, StatusPass)
	if !res.Retried {
		t.Errorf("not marked as retried: %s", res.Line())
	}
	for n := 2; n <= 4; n++ {
		contains(t, e.last(n), "The tests are not passing yet. Keep working until they all pass.")
	}
	contains(t, e.last(5), "You stopped, but the task is not done. The tests failed (exit code 1). Output:\nanswer is 41")
	contains(t, e.last(7), "You edited files after the last test run.")
}

func TestEditJobFailsAfterTheRetry(t *testing.T) {
	t.Parallel()
	wrong := use("edit_file", "path", "src/answer.txt", "old_text", "41", "new_text", "43")
	res, e := runSteps(t, Job{Repo: answerRepo(t), Check: answerCheck}, wrong)
	wantStatus(t, res, StatusFail)
	// The model never ran the tests on its edit: puddle did, after the nudges.
	if !res.Retried || res.CheckAfter == nil || res.CheckAfter.Pass || len(res.Files) != 1 || res.Patch == "" {
		t.Errorf("result: %s", res.Line())
	}
	// One edit, the first answer and three nudges, then the retry with three more.
	if e.count() != 9 {
		t.Errorf("%d requests, want 9", e.count())
	}
	contains(t, e.last(6), "answer is 43")
}

func TestEditJobThatChangesNothingFails(t *testing.T) {
	t.Parallel()
	res, e := runSteps(t, Job{Repo: answerRepo(t), Check: "true"})
	wantStatus(t, res, StatusFail)
	contains(t, e.last(2), "You have not changed any file yet.")
	if !res.CheckBefore.Pass || len(res.Files) != 0 || res.Patch != "" || res.Error != "the model changed nothing" {
		t.Errorf("result: %s", res.Line())
	}
	// Undoing every edit is no change either.
	res, _ = runSteps(t, Job{Repo: answerRepo(t), Check: "true"}, fix(), use("run_tests"),
		use("edit_file", "path", "src/answer.txt", "old_text", "42", "new_text", "41"), use("run_tests"))
	wantStatus(t, res, StatusFail)
}

func TestEditJobTimeLimit(t *testing.T) {
	t.Parallel()
	res, _ := runSteps(t, Job{Repo: answerRepo(t), Check: answerCheck, Limit: 10 * time.Second},
		use("edit_file", "path", "src/answer.txt", "old_text", "41", "new_text", "43"), step{hang: true})
	wantStatus(t, res, StatusLimit)
	// What there is comes back, and is not claimed to have been checked.
	if len(res.Files) != 1 || res.Patch == "" || res.CheckAfter != nil || res.Seconds < 9 {
		t.Errorf("result: %s", res.Line())
	}
	// A change that passed before the time was up counts. The check passed before the job too,
	// so its pass does not end the job and the model goes on.
	res, e := runSteps(t, Job{Repo: answerRepo(t), Check: "true", Limit: 10 * time.Second}, fix(), use("run_tests"), step{hang: true})
	wantStatus(t, res, StatusPass)
	if e.count() != 3 || res.StoppedReply == nil {
		t.Errorf("%d requests, want 3 with the last one stopped: %s", e.count(), res.Line())
	}
}

func TestEditJobCheckThatHangs(t *testing.T) {
	t.Parallel()
	res, e := runSteps(t, Job{Repo: answerRepo(t), Check: `test "$(cat src/answer.txt)" = 42 || sleep 600`, CheckLimit: 2 * time.Second},
		fix(), use("run_tests"))
	wantStatus(t, res, StatusPass)
	if *res.CheckBefore != (Check{false, -1}) {
		t.Errorf("check before: %s", res.Line())
	}
	contains(t, e.last(1), "The tests did not finish within 2s and were stopped.")
}

func TestEditJobToolMistakes(t *testing.T) {
	t.Parallel()
	missing := use("read_file", "path", "no.txt")
	res, e := runSteps(t, Job{Repo: answerRepo(t), Check: answerCheck},
		say(`<tool_call>{"name": "run_tests", "arguments": {}}</tool_call>`), // 1
		use("read_file"),          // 2
		missing, missing, missing, // 3 to 5
		use("read_file", "path", "../outside.txt"),                                           // 6
		use("edit_file", "path", "/etc/hosts", "old_text", "a", "new_text", "b"),             // 7
		use("run_command", "command", "ls"),                                                  // 8
		use("read_file", "path", "readme.txt", "start_line", "one"),                          // 9
		step{thinking: "hm", done: "length"},                                                 // 10
		use("edit_file", "path", "src/answer.txt", "old_text", "no such", "new_text", "x"),   // 11
		step{thinking: `<tool_call>{"name": "run_tests", "arguments": {}}`, content: "Done"}, // 12
		use("list_files", "path", "src"),                                                     // 13
		use("search", "text", "41"),                                                          // 14
		fix(), use("run_tests"))
	wantStatus(t, res, StatusPass)
	contains(t, e.last(2), "Malformed tool call. Use the native tool-calling interface.")
	contains(t, e.last(3), "error: missing path: read_file requires path.")
	contains(t, e.last(4), "file not found")
	if a, b := e.last(5), e.last(6); a == b || !strings.HasPrefix(b, a) {
		t.Errorf("the third failure in a row should add a notice: %q then %q", a, b)
	}
	for n := 7; n <= 9; n++ {
		contains(t, e.last(n), "error: ")
	}
	contains(t, e.last(9), `unknown tool "run_command"`)
	contains(t, e.last(10), "start_line must be an integer")
	if !strings.Contains(e.last(11), "cut") {
		t.Errorf("no notice about the cut reply: %q", e.last(11))
	}
	contains(t, e.last(12), "error: ")
	contains(t, e.last(13), "Your tool call was inside your thinking, so it was not run.")
	contains(t, e.last(14), "In src/:\nanswer.txt")
	contains(t, e.last(15), "src/answer.txt:1:")
}

func TestEditJobRefusesARepeatedEdit(t *testing.T) {
	t.Parallel()
	add := use("edit_file", "path", "readme.txt", "old_text", "Hello.", "new_text", "Hello. Hello")
	res, e := runSteps(t, Job{Repo: newRepo(t, map[string]string{"readme.txt": "Hello.\n"}), Check: "grep -q World readme.txt"},
		add, use("edit_file", "path", "readme.txt", "old_text", " Hello", "new_text", " World"), add, use("run_tests"))
	wantStatus(t, res, StatusPass)
	contains(t, e.last(4), "this exact edit was already made earlier in this run")
}

func TestEditJobCheckThatChangesFiles(t *testing.T) {
	t.Parallel()
	res, e := runSteps(t, Job{Repo: answerRepo(t), Check: "echo changed by the check >> readme.txt; " + answerCheck},
		use("read_file", "path", "readme.txt"), fix(), use("run_tests"))
	wantStatus(t, res, StatusPass)
	if !res.CheckChangedFiles || len(res.Files) != 1 {
		t.Errorf("result: %s", res.Line())
	}
	// The check ran once before the model did.
	if got := e.last(2); got != "1: Hello." {
		t.Errorf("the check's change was not put back: %q", got)
	}
}

func TestEditJobKeepsTheCopy(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	res, _ := runSteps(t, Job{Home: home, Repo: answerRepo(t), Check: answerCheck, Keep: true}, fix(), use("run_tests"))
	wantStatus(t, res, StatusPass)
	kept, _ := filepath.Glob(filepath.Join(home, "work", "edit", "*", "copy", "*", "src", "answer.txt"))
	if len(kept) != 1 || read(t, "", kept[0]) != "42\n" {
		t.Errorf("kept copy: %v", kept)
	}
}

func TestEditJobErrors(t *testing.T) {
	t.Parallel()
	repo := answerRepo(t)
	outside, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		job   Job
		steps []step
		want  string
	}{
		"no repository": {Job{Repo: outside, Check: "true"}, nil, "the current folder is not a git repository"},
		"not the top":   {Job{Repo: filepath.Join(repo, "src"), Check: "true"}, nil, "run this in the top folder of the repository"},
		"empty brief":   {Job{Repo: repo, Check: "true", Brief: " \n"}, nil, "the brief is empty"},
		"large brief":   {Job{Repo: repo, Check: "true", Brief: strings.Repeat("x", briefBytes+1)}, nil, "the brief is larger than 64 KB"},
		"files":         {Job{Repo: repo, Check: "true", Files: []string{"no.txt"}}, nil, `--files "no.txt": file not found`},
		"no engine": {Job{Repo: repo, Check: "true", Connect: func(context.Context) (string, string, error) {
			return "", "", errors.New("no engine")
		}}, nil, "no engine"},
		"engine fails":                     {Job{Repo: repo, Check: "true"}, []step{{fail: "out of memory"}}, "out of memory"},
		"the repository changes meanwhile": {Job{Repo: answerRepo(t), Check: answerCheck}, nil, "the patch does not apply"},
	} {
		t.Run(name, func(t *testing.T) {
			if name == "the repository changes meanwhile" {
				e := &scripted{t: t, steps: []step{fix(), use("run_tests")}}
				url := e.start()
				home := t.TempDir()
				res := RunJob(context.Background(), Job{Home: home, Lock: filepath.Join(home, "lock"), Repo: c.job.Repo, Brief: "x", Check: answerCheck, Log: &onLine{"run_tests: pass", func() { put(t, c.job.Repo, "src/answer.txt", "7\n") }},
					Connect: func(context.Context) (string, string, error) { return url, "test:latest", nil }})
				wantStatus(t, res, StatusError)
				contains(t, res.Error, c.want)
				if res.Patch == "" {
					t.Error("the patch should be kept")
				}
				return
			}
			res, _ := runSteps(t, c.job, c.steps...)
			wantStatus(t, res, StatusError)
			contains(t, res.Error, c.want)
		})
	}
}

// onLine is a log that calls do when a line with text is written.
type onLine struct {
	text string
	do   func()
}

func (o *onLine) Write(p []byte) (int, error) {
	if o.do != nil && strings.Contains(string(p), o.text) {
		o.do()
		o.do = nil
	}
	return len(p), nil
}

func TestEditJobInterrupted(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e := &scripted{t: t, steps: []step{fix(), {hang: true, do: cancel}}}
	res := runEngine(t, ctx, Job{Repo: answerRepo(t), Check: answerCheck}, e)
	wantStatus(t, res, StatusError)
	if res.Error != "interrupted" || len(res.Files) != 1 || res.StoppedReply != nil {
		t.Errorf("result: %s", res.Line())
	}
}

func TestEditCommand(t *testing.T) {
	t.Parallel()
	w := copyOf(t, answerRepo(t), nil, nil)
	run := func(command string, limit time.Duration) outcome {
		t.Helper()
		o, err := w.command(context.Background(), command, limit)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	if o := run("pwd; echo $PWD; echo $PWD/src/answer.txt; exit 3", time.Minute); o.ok || o.code != 3 || o.output != ".\n.\nsrc/answer.txt" {
		t.Errorf("working folder: %+v", o)
	}
	if o := run(`printf '\033[31mred\033[0m'`, time.Minute); !o.ok || o.output != "red" {
		t.Errorf("colours: %+v", o)
	}
	if o := run("no-such-command-anywhere", time.Minute); o.ok || o.code != 127 {
		t.Errorf("unknown command: %+v", o)
	}
	o := run(`echo first; i=0; while [ $i -lt 2000 ]; do echo "line $i of the output"; i=$((i+1)); done; echo last`, time.Minute)
	if len(o.output) > outputHead+outputTail+100 || !strings.HasPrefix(o.output, "first\nline 0 ") || !strings.HasSuffix(o.output, "\nlast") || !strings.Contains(o.output, "bytes left out") {
		t.Errorf("long output: %d bytes, %.60q", len(o.output), o.output)
	}
	// A child that keeps the output open neither holds the run nor survives it.
	start := time.Now()
	if o := run("sleep 600 & echo started", time.Minute); !o.ok || o.output != "started" || time.Since(start) > 30*time.Second {
		t.Errorf("background child: %+v after %s", o, time.Since(start))
	}
	if o := run("sleep 600 & sleep 600", time.Second); o.ok || !o.stopped || o.code != -1 {
		t.Errorf("time limit: %+v", o)
	}
}

func TestEditJobCreatesAndDeletesFiles(t *testing.T) {
	t.Parallel()
	repo := newRepo(t, map[string]string{"src/old.txt": "old\n", "src/empty.txt": "", "readme.txt": "Hello.\n", ".gitignore": "build/\n"})
	if err := os.Symlink("src", filepath.Join(repo, "link")); err != nil {
		t.Fatal(err)
	}
	put(t, repo, "vendor/other/main.txt", "x\n")
	gitIn(t, filepath.Join(repo, "vendor/other"), "init", "-q")
	create := func(path, text string) step {
		return use("edit_file", "path", path, "old_text", "", "new_text", text)
	}
	res, e := runSteps(t, Job{Repo: repo, Check: `test "$(cat src/new/a.txt)" = "new file" && ! test -e src/old.txt`},
		create("src/new/a.txt", "new file\n"),                                // 1
		use("delete_file", "path", "src/old.txt"),                            // 2
		create("src/empty.txt", "filled\n"),                                  // 3
		create("readme.txt", "over\n"),                                       // 4: exists
		create("link/b.txt", "x"),                                            // 5: through a link
		create(".git/hooks/post-commit", "x"),                                // 6
		create("build/out.txt", "x"),                                         // 7: ignored
		create("vendor/other/new.txt", "x"),                                  // 8: another repository
		create("../out.txt", "x"),                                            // 9
		create("src", "x"),                                                   // 10: a folder
		create("link", "x"),                                                  // 11: a link
		use("delete_file", "path", "src"),                                    // 12
		use("delete_file", "path", "link"),                                   // 13
		use("delete_file"),                                                   // 14
		use("edit_file", "path", "no.txt", "old_text", "a", "new_text", "b"), // 15
		use("list_files"),                                                    // 16
		use("run_tests"))
	wantStatus(t, res, StatusPass)
	if want := []Change{{"src/empty.txt", 1, 0}, {"src/new/a.txt", 1, 0}, {"src/old.txt", 0, 1}}; !slices.Equal(res.Files, want) {
		t.Errorf("files %v, want %v", res.Files, want)
	}
	contains(t, e.last(2), "created src/new/a.txt (1 line)")
	contains(t, e.last(3), "deleted src/old.txt")
	for n, want := range map[int]string{5: "the file exists already", 6: "link is not a folder", 7: "cannot be created", 8: "git ignores this path", 9: "a repository of its own",
		10: "outside the repository", 11: "path is a directory", 12: "not one of the repository's own files", 13: "delete its files one by one", 14: "file not found", 15: "missing path: delete_file requires path. path: File relative to the repository.", 16: "To create it, use an empty old_text"} {
		if got := e.last(n); !strings.HasPrefix(got, "error: ") || !strings.Contains(got, want) {
			t.Errorf("before request %d: %q, want %q", n, got, want)
		}
	}
	if list := e.last(17); strings.Contains(list, "old.txt") || !strings.Contains(list, "src/new/a.txt") {
		t.Errorf("list after the changes:\n%s", list)
	}
	gitIn(t, repo, "apply", res.Patch)
	if got := read(t, repo, "src/new/a.txt"); got != "new file\n" {
		t.Errorf("created file after git apply: %q", got)
	}
	if info, err := os.Stat(filepath.Join(repo, "src/new/a.txt")); err != nil || info.Mode().Perm()&0111 != 0 {
		t.Errorf("mode of the created file: %v, %v", info, err)
	}
	if _, err := os.Stat(filepath.Join(repo, "src/old.txt")); !os.IsNotExist(err) {
		t.Errorf("the deleted file is still there: %v", err)
	}
}

func TestEditJobNewFileThatIsDeletedAgain(t *testing.T) {
	t.Parallel()
	res, _ := runSteps(t, Job{Repo: answerRepo(t), Check: answerCheck},
		use("edit_file", "path", "scratch.txt", "old_text", "", "new_text", "notes"), use("run_tests"),
		fix(), use("delete_file", "path", "scratch.txt"), use("run_tests"))
	wantStatus(t, res, StatusPass)
	if !slices.Equal(res.Files, []Change{{"src/answer.txt", 1, 1}}) {
		t.Errorf("files: %v", res.Files)
	}
}

// testedRepo has code and the test it must pass, which lives in a file.
func testedRepo(t *testing.T) string {
	return newRepo(t, map[string]string{"src/answer.txt": "41\n", "tests/check.sh": "test \"$(cat src/answer.txt)\" = 42\n", "tests/data/x.txt": "x\n"})
}

func TestEditJobProtectedFiles(t *testing.T) {
	t.Parallel()
	const refusal = "error: This file is protected: it holds the tests your change must pass. Change the code, not the tests."
	repo := testedRepo(t)
	res, e := runSteps(t, Job{Repo: repo, Check: "sh tests/check.sh", Protect: []string{"tests/**"}},
		use("read_file", "path", "tests/check.sh"),
		use("search", "text", "answer.txt", "path", "tests"),
		use("edit_file", "path", "tests/check.sh", "old_text", "42", "new_text", "41"),
		use("edit_file", "path", "tests/new.sh", "old_text", "", "new_text", "true"),
		use("delete_file", "path", "tests/check.sh"),
		use("edit_file", "path", "./tests/../tests/check.sh", "old_text", "", "new_text", "true"),
		fix(), use("run_tests"))
	wantStatus(t, res, StatusPass)
	if res.Protected != 2 || !slices.Equal(res.Files, []Change{{"src/answer.txt", 1, 1}}) {
		t.Errorf("result: %s", res.Line())
	}
	contains(t, e.requests[0][0].Content, "but not change them: tests/**")
	contains(t, e.last(2), "= 42")
	contains(t, e.last(3), "tests/check.sh:1:")
	for n := 4; n <= 7; n++ {
		if got := e.last(n); got != refusal {
			t.Errorf("before request %d: %q", n, got)
		}
	}
}

func TestEditJobPatchOnAProtectedFileIsAnError(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	// The tools refuse such an edit, so it is made behind their back: what is proven here is
	// that the patch is checked again on its own.
	cheat := func() {
		dirs, _ := filepath.Glob(filepath.Join(home, "work", "edit", "*", "copy", "*"))
		if len(dirs) != 1 {
			t.Errorf("copies: %v", dirs)
			return
		}
		put(t, dirs[0], "tests/check.sh", "true\n")
		if _, err := git(context.Background(), dirs[0], []string{"GIT_DIR=" + filepath.Join(dirs[0], "../../base.git"), "GIT_WORK_TREE=" + dirs[0]}, nil, "update-index", "--add", "tests/check.sh"); err != nil {
			t.Error(err)
		}
	}
	edit := use("edit_file", "path", "src/answer.txt", "old_text", "41", "new_text", "7")
	edit.do = cheat
	res, _ := runSteps(t, Job{Home: home, Repo: testedRepo(t), Check: "sh tests/check.sh", Protect: []string{"tests/check.sh"}}, edit, use("run_tests"))
	wantStatus(t, res, StatusError)
	contains(t, res.Error, "touches a protected file", "tests/check.sh")
	if res.Patch != "" || len(res.Files) != 0 {
		t.Errorf("the patch is offered: %s", res.Line())
	}
	if left, _ := filepath.Glob(filepath.Join(home, "work", "edit", "*", "*.patch")); len(left) != 0 {
		t.Errorf("the patch was written: %v", left)
	}
}

func TestEditJobProtectThatMatchesNothing(t *testing.T) {
	t.Parallel()
	res, _ := runSteps(t, Job{Repo: testedRepo(t), Check: "true", Protect: []string{"test/**"}})
	wantStatus(t, res, StatusError)
	contains(t, res.Error, `--protect "test/**" matches no file`)
}

// reviewedRepo has a public test and a hidden one that asks for more.
func reviewedRepo(t *testing.T) string {
	return newRepo(t, map[string]string{
		"src/answer.txt":   "41\n",
		"tests/check.sh":   "test \"$(cat src/answer.txt)\" -gt 41\n",
		"hidden/review.sh": "# secret-review\ncat src/answer.txt > hidden/seen.txt\necho \"answer is $(cat src/answer.txt), want 42 (zebra)\"\necho report > review-report.txt\ntest \"$(cat src/answer.txt)\" = 42\n",
	})
}

func reviewed(t *testing.T) Job {
	return Job{Repo: reviewedRepo(t), Check: "sh tests/check.sh", Verify: "sh hidden/review.sh", Hide: []string{"hidden/**"}, Protect: []string{"tests/**"}}
}

func change(from, to string) step {
	return use("edit_file", "path", "src/answer.txt", "old_text", from, "new_text", to)
}

func TestEditJobVerifyPasses(t *testing.T) {
	t.Parallel()
	res, e := runSteps(t, reviewed(t),
		use("list_files"),
		use("read_file", "path", "hidden/review.sh"),
		use("search", "text", "secret-review"),
		use("list_files", "path", "hidden"),
		use("edit_file", "path", "hidden/review.sh", "old_text", "", "new_text", "true"),
		fix(), use("run_tests"))
	wantStatus(t, res, StatusPass)
	if res.VerifyAfter == nil || *res.VerifyAfter != (Check{true, 0}) || res.Repaired || !slices.Equal(res.Files, []Change{{"src/answer.txt", 1, 1}}) {
		t.Errorf("result: %s", res.Line())
	}
	contains(t, e.last(3), "error: ")
	if got := e.last(4); got != "no matches" {
		t.Errorf("search found %q", got)
	}
	contains(t, e.last(5), "error: ")
	contains(t, e.last(6), "error: this path is reserved")
	// Neither the hidden files nor the command ever reach the model, apart from the names it
	// guessed itself.
	for n, messages := range e.requests {
		for _, m := range messages {
			if m.Role != "assistant" && (strings.Contains(m.Content, "sh hidden/review.sh") || strings.Contains(m.Content, "zebra") || strings.Contains(m.Content, "# secret")) {
				t.Errorf("request %d shows the hidden check: %q", n+1, m.Content)
			}
		}
	}
	if strings.Contains(e.requests[0][0].Content, "hidden") || strings.Contains(e.last(2), "hidden") {
		t.Errorf("the hidden files are listed: %q, %q", e.requests[0][0].Content, e.last(2))
	}
	patch, err := os.ReadFile(res.Patch)
	if err != nil || strings.Contains(string(patch), "hidden") || strings.Contains(string(patch), "report") {
		t.Errorf("patch: %v\n%s", err, patch)
	}
}

func TestEditJobRepairRoundFixesIt(t *testing.T) {
	t.Parallel()
	res, e := runSteps(t, reviewed(t),
		change("41", "50"), use("run_tests"),
		use("list_files"), use("read_file", "path", "review-report.txt"), change("50", "42"), use("run_tests"), say("Fixed."))
	wantStatus(t, res, StatusPass)
	if !res.Repaired || res.Retried || res.VerifyAfter == nil || !res.VerifyAfter.Pass || e.count() != 7 {
		t.Errorf("%d requests, result: %s", e.count(), res.Line())
	}
	want := "A reviewer ran more tests on your work. These failed:\nanswer is 50, want 42 (zebra)\nFix the code so they pass. You cannot see these tests."
	if got := e.last(3); got != want {
		t.Errorf("repair message %q, want %q", got, want)
	}
	// It is the same conversation, and the hidden files and the report are gone again.
	if n := len(e.requests[2]); n != 7 {
		t.Errorf("the repair round starts with %d messages, want 7", n)
	}
	if strings.Contains(e.last(4), "hidden") || strings.Contains(e.last(4), "report") {
		t.Errorf("listing in the repair round: %q", e.last(4))
	}
	contains(t, e.last(5), "error: ")
}

func TestEditJobStillFailsVerifyAfterRepair(t *testing.T) {
	t.Parallel()
	res, e := runSteps(t, reviewed(t),
		change("41", "50"), use("run_tests"),
		change("50", "51"), use("run_tests"), say("Done."))
	wantStatus(t, res, StatusPartial)
	if !res.Repaired || res.VerifyAfter == nil || *res.VerifyAfter != (Check{false, 1}) || !res.CheckAfter.Pass || res.Patch == "" || e.count() != 5 {
		t.Errorf("%d requests, result: %s", e.count(), res.Line())
	}
}

func TestEditJobRepairThatBreaksTheCheckFails(t *testing.T) {
	t.Parallel()
	res, _ := runSteps(t, reviewed(t), change("41", "50"), use("run_tests"), change("50", "7"))
	wantStatus(t, res, StatusFail)
	if !res.Repaired || res.VerifyAfter != nil || res.CheckAfter == nil || res.CheckAfter.Pass {
		t.Errorf("result: %s", res.Line())
	}
}

func TestEditJobVerifyDoesNotRunWhenTheCheckFails(t *testing.T) {
	t.Parallel()
	marker := filepath.Join(t.TempDir(), "ran")
	job := reviewed(t)
	job.Verify = "touch '" + marker + "'"
	res, _ := runSteps(t, job, change("41", "7"))
	wantStatus(t, res, StatusFail)
	if _, err := os.Stat(marker); err == nil || res.VerifyAfter != nil {
		t.Errorf("verify ran: %s", res.Line())
	}
}

func TestEditJobTimeRunsOutInVerify(t *testing.T) {
	t.Parallel()
	job := reviewed(t)
	job.Verify, job.Limit = "sleep 600", 10*time.Second
	res, _ := runSteps(t, job, fix(), use("run_tests"))
	wantStatus(t, res, StatusLimit)
	if res.VerifyAfter != nil || !res.CheckAfter.Pass || res.Patch == "" {
		t.Errorf("result: %s", res.Line())
	}
}

func TestEditJobHideNeedsVerify(t *testing.T) {
	t.Parallel()
	job := reviewed(t)
	job.Verify = ""
	res, _ := runSteps(t, job)
	wantStatus(t, res, StatusError)
	contains(t, res.Error, "--hide needs --verify")
	job = reviewed(t)
	job.Hide = []string{"hiden/**"}
	res, _ = runSteps(t, job)
	wantStatus(t, res, StatusError)
	contains(t, res.Error, `--hide "hiden/**" matches no file`)
}

func TestEditJobFailuresAreCut(t *testing.T) {
	long := outcome{code: 1, output: "first\n" + strings.Repeat("é", 5000) + "\nlast"}
	got := long.failures(time.Minute, 2048)
	if len(got) > 2048 || !strings.HasPrefix(got, "first\n") || !strings.HasSuffix(got, "\nlast") || strings.ContainsRune(got, '\uFFFD') {
		t.Errorf("%d bytes: %q", len(got), got)
	}
	for want, o := range map[string]outcome{
		"The tests ended with exit code 3 and printed nothing.": {code: 3},
		"The tests did not finish within 1m0s.\nabc":            {code: -1, stopped: true, output: "abc"},
		"short": {code: 1, output: "short"},
	} {
		if got := o.failures(time.Minute, 2048); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
