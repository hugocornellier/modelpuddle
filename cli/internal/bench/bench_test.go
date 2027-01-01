package bench

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"modelpuddle.com/puddle/internal/agent"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/ollama"
	"modelpuddle.com/puddle/internal/testutil"
	"modelpuddle.com/puddle/internal/trace"
)

const (
	readCall  = `{"role":"assistant","tool_calls":[{"function":{"name":"read_file","arguments":{"path":"src/useProfile.ts"}}}]}`
	fixCall   = `{"role":"assistant","tool_calls":[{"function":{"name":"edit_file","arguments":{"path":"src/useProfile.ts","old_text":"[options]","new_text":"[userId]"}}}]}`
	testCall  = `{"role":"assistant","tool_calls":[{"function":{"name":"run_tests","arguments":{}}}]}`
	stopReply = `{"role":"assistant","content":"Done."}`
)

// fakeOllama answers chat request i (from 1) with reply(i); a reply of "" blocks until the
// request is cancelled, "slow" streams a text chunk every 10 ms until the request is cancelled,
// one starting "raw:" is sent as the stream itself, and one starting "cut:" is sent the same
// way (a chunked 200) before the connection is closed mid-stream, as an engine killed while
// it replies ("cut:" alone closes it before any reply). It records each chat request's
// options and user messages.
type fakeOllama struct {
	*httptest.Server
	mu       sync.Mutex
	options  []map[string]any
	messages [][]string
	requests []map[string]any // every chat request body
	ps       string           // the /api/ps reply; "" answers 404, as old engines do
	show     string           // the /api/show reply; "" answers the default below
}

func newFakeOllama(t *testing.T, reply func(i int) string) *fakeOllama {
	f := &fakeOllama{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/generate":
			fmt.Fprint(w, `{"done":true}`)
		case "/api/tags":
			fmt.Fprint(w, `{"models":[{"name":"fake:latest","model":"fake:latest","digest":"abc"}]}`)
		case "/api/ps":
			f.mu.Lock()
			ps := f.ps
			f.mu.Unlock()
			if ps == "" {
				http.NotFound(w, r)
				return
			}
			fmt.Fprint(w, ps)
		case "/api/show":
			f.mu.Lock()
			show := f.show
			f.mu.Unlock()
			if show != "" {
				fmt.Fprint(w, show)
				return
			}
			fmt.Fprint(w, `{"details":{"family":"fake"},"capabilities":["completion","tools"],"parameters":"temperature 0.7\ntop_k 20\ntop_p 0.8\nmin_p 0\nrepeat_penalty 1.05\nstop \"<|im_end|>\"\nnum_ctx 4096\nnum_predict 64\nseed 9"}`)
		case "/api/chat":
			req, err := testutil.ValidateChatRequest(r.Body)
			if err != nil {
				t.Error(err)
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			f.mu.Lock()
			f.options = append(f.options, req["options"].(map[string]any))
			f.requests = append(f.requests, req)
			var users []string
			for _, m := range req["messages"].([]any) {
				if msg := m.(map[string]any); msg["role"] == "user" {
					users = append(users, msg["content"].(string))
				}
			}
			f.messages = append(f.messages, users)
			i := len(f.options)
			f.mu.Unlock()
			msg := reply(i)
			if msg == "" {
				<-r.Context().Done()
				return
			}
			if msg == "slow" {
				tick := time.NewTicker(10 * time.Millisecond)
				defer tick.Stop()
				for {
					fmt.Fprint(w, `{"message":{"role":"assistant","content":"still writing "},"done":false}`+"\n")
					w.(http.Flusher).Flush()
					select {
					case <-r.Context().Done():
						return
					case <-tick.C:
					}
				}
			}
			if raw, ok := strings.CutPrefix(msg, "raw:"); ok {
				fmt.Fprint(w, raw)
				return
			}
			if raw, ok := strings.CutPrefix(msg, "cut:"); ok {
				if raw != "" {
					fmt.Fprint(w, raw)
					w.(http.Flusher).Flush()
				}
				conn, _, err := http.NewResponseController(w).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				conn.Close()
				return
			}
			if text, ok := strings.CutPrefix(msg, "400:"); ok {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]string{"error": text})
				return
			}
			fmt.Fprintf(w, `{"message":%s,"done":true,"done_reason":"stop","prompt_eval_count":10,"eval_count":2,"prompt_eval_duration":2000000,"eval_duration":3000000}`+"\n", msg)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func loadABC(t *testing.T) challenge.Challenge {
	t.Helper()
	c, err := challenge.Load(testutil.PatientChallenge(t, "../../../challenges/abc-001"))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// loadABC16K is abc-001 with context_window 16384, the window the fake's full replies fill
// (the bench harness opens with 65,536 tokens from 0.3.5-dev).
func loadABC16K(t *testing.T) challenge.Challenge {
	t.Helper()
	c := loadABC(t)
	c.Meta.ContextWindow = 16384
	return c
}

func minimal(t *testing.T) harness.Preset {
	t.Helper()
	cfg, err := harness.ForBench(harness.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	p, err := cfg.Bench.ResolvePreset("minimal", os.ReadFile)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func events(t *testing.T, runDir string) []map[string]any {
	t.Helper()
	f, err := os.Open(filepath.Join(runDir, "trace.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []map[string]any
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 4096), 1<<20)
	for s.Scan() {
		var e map[string]any
		if err := json.Unmarshal(s.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

func count(evs []map[string]any, kind string) int {
	n := 0
	for _, e := range evs {
		if e["event"] == kind {
			n++
		}
	}
	return n
}

func TestBenchRunPassingTestsEndsWithoutNudgeAndUsesModelSampler(t *testing.T) {
	f := newFakeOllama(t, func(i int) string {
		return []string{readCall, fixCall, testCall, stopReply}[min(i, 4)-1]
	})
	home := t.TempDir()
	preset := minimal(t)
	line, err := RunOne(context.Background(), home, f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 3}, preset, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The fake engine reports 10 prompt and 2 reply tokens on each of the 4 replies. Under
	// 0.3.0-dev's token_count "new" the first reply counts 12 and each later one only its 2
	// reply tokens, since its prompt is no longer than the previous prompt and reply.
	if line.Reason != "done" || !line.Solved || line.Nudges != 0 || line.Passed != 3 || line.Total != 3 || line.TotalTokens != 18 || line.Preset != "minimal" || line.Seed != 3 {
		t.Fatalf("line: %+v", line)
	}
	want := map[string]any{"seed": float64(3), "temperature": 0.7, "top_k": float64(20), "top_p": 0.8, "min_p": float64(0), "repeat_penalty": 1.05}
	for _, opts := range f.options {
		for k, v := range want {
			if opts[k] != v {
				t.Fatalf("option %s = %v, want %v (all: %v)", k, opts[k], v, opts)
			}
		}
		if _, ok := opts["stop"]; ok || opts["num_ctx"] != float64(65536) || opts["num_predict"] != float64(2048) {
			t.Fatalf("options: %v", opts)
		}
	}
	if users := f.messages[0]; len(users) != 1 || users[0] != preset.Text {
		t.Fatalf("opening message: %q", users)
	}
	evs := events(t, line.RunDir)
	start, end := evs[1], evs[len(evs)-1]
	p := start["preset"].(map[string]any)
	if start["bench"] != true || start["seed"] != float64(3) || start["sampler_source"] != "model-defaults" || start["harness_version"] != harness.BenchVersion || start["challenge_harness_version"] != "TBD" || p["id"] != "minimal" || p["text"] != preset.Text || p["prompt_sha256"] != preset.SHA256 || start["think"] != false || start["think_setting"] != "auto" {
		t.Fatalf("run.start: %v", start)
	}
	s := start["sampler"].(map[string]any)
	if s["temperature"] != 0.7 || s["seed"] != start["seed"] {
		t.Fatalf("recorded sampler: %v", s)
	}
	if _, ok := s["num_ctx"]; ok {
		t.Fatalf("sampler carries num_ctx: %v", s)
	}
	if _, ok := s["num_predict"]; ok {
		t.Fatalf("sampler carries num_predict: %v", s)
	}
	assertBenchOrder(t, evs)
	rules := start["bench_rules"].(map[string]any)
	if rules["max_nudges"] != float64(3) || rules["run_timeout_seconds"] != float64(1200) || rules["request_timeout_seconds"] != float64(0) {
		t.Fatalf("bench_rules: %v", rules)
	}
	totals := end["totals"].(map[string]any)
	if end["event"] != "run.end" || end["reason"] != "done" || end["nudges"] != float64(0) || totals["human_turns"] != float64(0) || totals["harness_turns"] != float64(1) {
		t.Fatalf("run.end: %v", end)
	}
	if count(evs, "user.msg") != 0 || count(evs, "harness.msg") != 1 {
		t.Fatalf("messages: %d user, %d harness", count(evs, "user.msg"), count(evs, "harness.msg"))
	}
	if _, err := os.Stat(filepath.Join(line.RunDir, "final.patch")); err != nil {
		t.Fatal(err)
	}
	if err := trace.CheckBenchSubmission(line.RunDir); err != nil {
		t.Fatal(err)
	}
}

// benchThinkCap is the bench harness's reply cap for a thinking run (think_reply_cap,
// 32,768 from 0.3.2-dev; 8,192 before).
const benchThinkCap = 32768

// A model without the thinking capability runs with think false; if it thinks anyway the
// run is recorded as a thinking run, so no upload pairs think false with thinking text.
func TestBenchRunThatThinksAnywayRecordsThinkTrue(t *testing.T) {
	thinkingRead := strings.Replace(readCall, `"role":"assistant",`, `"role":"assistant","thinking":"Read it first.",`, 1)
	f := newFakeOllama(t, func(i int) string {
		return []string{thinkingRead, fixCall, testCall, stopReply}[min(i, 4)-1]
	})
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 3}, minimal(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if line.Reason != "done" || !line.Solved {
		t.Fatalf("line: %+v", line)
	}
	if first, later := f.options[0]["num_predict"], f.options[1]["num_predict"]; first != float64(2048) || later != float64(benchThinkCap) {
		t.Fatalf("num_predict: first %v, later %v", first, later)
	}
	evs := events(t, line.RunDir)
	start := evs[1]
	if start["event"] != "run.start" || start["think"] != true || start["think_setting"] != "auto" || start["think_seen"] != true || start["reply_cap"] != float64(benchThinkCap) {
		t.Fatalf("run.start: %v", start)
	}
	thinking := 0
	for _, e := range evs {
		if e["event"] == "llm.response" && e["thinking"] != nil {
			thinking++
		}
	}
	if thinking != 1 {
		t.Fatalf("%d replies with thinking, want 1", thinking)
	}
	assertBenchOrder(t, evs)
	if err := trace.CheckBenchSubmission(line.RunDir); err != nil {
		t.Fatal(err)
	}
}

// thinkingShow is a show reply for a model with thinking and reasoning effort levels.
const thinkingShow = `{"details":{"family":"fake"},"capabilities":["completion","tools","thinking"],"parameters":"temperature 0.7\ntop_k 20\ntop_p 0.8\nmin_p 0\nrepeat_penalty 1.05\nseed 9","thinking":{"values":[false,"low","high"],"default":"high"}}`

func TestBenchRunAtAnEffortLevel(t *testing.T) {
	for _, c := range []struct {
		effort, think, setting, def string
		on                          bool
		cap                         float64
	}{
		{"low", `"low"`, "low", "high", true, benchThinkCap},
		{"high", `"high"`, "high", "high", true, benchThinkCap},
		{"off", `false`, "off", "high", false, 2048},
		{"", `true`, "auto", "", true, benchThinkCap},
	} {
		f := newFakeOllama(t, func(i int) string {
			return []string{readCall, fixCall, testCall, stopReply}[min(i, 4)-1]
		})
		f.show = thinkingShow
		line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 3, Effort: c.effort}, minimal(t), nil)
		if err != nil {
			t.Fatalf("effort %q: %v", c.effort, err)
		}
		if line.Reason != "done" || line.ThinkEffort != c.effort {
			t.Fatalf("effort %q line: %+v", c.effort, line)
		}
		for _, req := range f.requests {
			got, _ := json.Marshal(req["think"])
			if string(got) != c.think {
				t.Fatalf("effort %q sent think %s, want %s", c.effort, got, c.think)
			}
		}
		if got := f.options[0]["num_predict"]; got != c.cap {
			t.Fatalf("effort %q num_predict %v, want %v", c.effort, got, c.cap)
		}
		start := events(t, line.RunDir)[1]
		def, hasDefault := start["think_default"]
		if start["think"] != c.on || start["think_effort"] != c.effort || start["think_setting"] != c.setting || start["reply_cap"] != c.cap || hasDefault != (c.def != "") || hasDefault && def != c.def {
			t.Fatalf("effort %q run.start: %v", c.effort, start)
		}
		if err := trace.CheckBenchSubmission(line.RunDir); err != nil {
			t.Fatalf("effort %q: %v", c.effort, err)
		}
	}
	f := newFakeOllama(t, func(int) string { return stopReply })
	f.show = thinkingShow
	_, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 3, Effort: "xhigh"}, minimal(t), nil)
	if err == nil || !strings.Contains(err.Error(), "does not offer") || len(f.requests) != 0 {
		t.Fatalf("a level the model does not list must be refused before any request: %v, %d requests", err, len(f.requests))
	}
}

func benchAgent(t *testing.T, url string) (*agent.Agent, harness.BenchRules) {
	t.Helper()
	cfg, err := harness.ForBench(harness.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	return benchAgentWith(t, url, cfg)
}

// benchAgentOn is benchAgent on an older bench harness version.
func benchAgentOn(t *testing.T, url, version string) (*agent.Agent, harness.BenchRules) {
	t.Helper()
	cfg, err := harness.ForChallenge(version, harness.Overrides{})
	if err != nil || cfg.Bench == nil {
		t.Fatalf("harness %s: %v", version, err)
	}
	return benchAgentWith(t, url, cfg)
}

func benchAgentWith(t *testing.T, url string, cfg harness.Config) (*agent.Agent, harness.BenchRules) {
	t.Helper()
	client, err := ollama.New(url, "fake:latest", cfg)
	if err != nil {
		t.Fatal(err)
	}
	a, err := agent.NewBench(context.Background(), loadABC(t), cfg, client, t.TempDir(), agent.Bench{Preset: minimal(t), Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	return a, *cfg.Bench
}

func TestFailingTestsNudgeThreeTimesThenEnd(t *testing.T) {
	f := newFakeOllama(t, func(i int) string {
		if i%2 == 1 {
			return testCall
		}
		return stopReply
	})
	a, rules := benchAgent(t, f.URL)
	nudges, err := Converse(context.Background(), a, minimal(t), rules)
	if err != nil || nudges != 3 {
		t.Fatalf("nudges %d, err %v", nudges, err)
	}
	reason, extra := EndReason(context.Background(), err)
	extra["nudges"] = nudges
	if _, err := a.EndWith(reason, extra); err != nil {
		t.Fatal(err)
	}
	last := f.messages[len(f.messages)-1]
	if len(f.options) != 8 || len(last) != 4 || last[1] != rules.Nudge || last[3] != rules.Nudge {
		t.Fatalf("requests %d, user messages of the last: %q", len(f.options), last)
	}
	evs := events(t, a.RunDir)
	end := evs[len(evs)-1]
	totals := end["totals"].(map[string]any)
	if end["reason"] != "done" || end["nudges"] != float64(3) || totals["human_turns"] != float64(0) || totals["harness_turns"] != float64(4) || count(evs, "harness.msg") != 4 || count(evs, "user.msg") != 0 {
		t.Fatalf("run.end %v; harness.msg %d", end, count(evs, "harness.msg"))
	}
	kinds := []string{}
	for _, e := range evs {
		if e["event"] == "harness.msg" {
			kinds = append(kinds, e["kind"].(string))
		}
	}
	assertBenchOrder(t, evs)
	if err := trace.CheckBenchSubmission(a.RunDir); err != nil {
		t.Fatal(err)
	}
	if strings.Join(kinds, ",") != "preset,nudge,nudge,nudge" {
		t.Fatalf("harness messages: %v", kinds)
	}
}

func TestNudgeStopsOnceTestsPass(t *testing.T) {
	f := newFakeOllama(t, func(i int) string {
		return []string{testCall, stopReply, fixCall, testCall, stopReply}[min(i, 5)-1]
	})
	a, rules := benchAgent(t, f.URL)
	nudges, err := Converse(context.Background(), a, minimal(t), rules)
	if err != nil || nudges != 1 || !a.LastTest.AllPassed() || len(f.options) != 5 {
		t.Fatalf("nudges %d, err %v, tests %+v, requests %d", nudges, err, a.LastTest, len(f.options))
	}
}

// The request limit exists up to bench harness 0.3.2-dev (800 s there, cut to 100 ms here);
// the run limit ends a run on every harness, the bench harness's included.
func TestTimeoutsEndAsTimeout(t *testing.T) {
	for _, limit := range []string{"request", "run"} {
		t.Run(limit, func(t *testing.T) {
			f := newFakeOllama(t, func(i int) string {
				if i == 1 {
					return readCall
				}
				return ""
			})
			ctx := context.Background()
			var a *agent.Agent
			var rules harness.BenchRules
			if limit == "request" {
				a, rules = benchAgentOn(t, f.URL, "0.3.2-dev")
				if a.RequestTimeout != 800*time.Second {
					t.Fatalf("0.3.2-dev request limit %v, want 800s", a.RequestTimeout)
				}
				a.RequestTimeout = 100 * time.Millisecond
			} else {
				a, rules = benchAgent(t, f.URL)
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 300*time.Millisecond)
				defer cancel()
			}
			_, err := Converse(ctx, a, minimal(t), rules)
			reason, extra := EndReason(context.Background(), err)
			if reason != "timeout" || extra["timeout"] != limit {
				t.Fatalf("reason %s %v (err %v)", reason, extra, err)
			}
			if _, err := a.EndWith(reason, extra); err != nil {
				t.Fatal(err)
			}
			evs := events(t, a.RunDir)
			end := evs[len(evs)-1]
			if end["event"] != "run.end" || end["reason"] != "timeout" || end["timeout"] != limit || count(evs, "user.interrupt") != 0 {
				t.Fatalf("run.end: %v", end)
			}
			assertBenchOrder(t, evs)
			cut := evs[len(evs)-2]
			if cut["event"] != "llm.response" || cut["timed_out"] != limit {
				t.Fatalf("cut reply: %v", cut)
			}
			if _, err := os.Stat(filepath.Join(a.RunDir, "final.patch")); err != nil {
				t.Fatal(err)
			}
			if err := trace.CheckBenchSubmission(a.RunDir); err != nil {
				t.Fatalf("timed-out bench run must stay submittable: %v", err)
			}
		})
	}
}

// From bench harness 0.3.3-dev (and 0.3.4-dev, 0.3.5-dev, 0.3.6-dev, 0.3.7-dev and 0.3.8-dev) a model request has no time limit of its own: a reply that is
// still streaming when the run limit passes is cut by the run limit, as timed_out "run".
func TestBench033SlowReplyEndsOnlyOnRunLimit(t *testing.T) {
	f := newFakeOllama(t, func(i int) string {
		if i == 1 {
			return readCall
		}
		return "slow"
	})
	a, rules := benchAgent(t, f.URL)
	if a.RequestTimeout != 0 || rules.RequestTimeoutSeconds != 0 || rules.RunTimeoutSeconds != 1200 {
		t.Fatalf("bench harness request limit %v (%d s), run %d s; want no request limit and 1200 s", a.RequestTimeout, rules.RequestTimeoutSeconds, rules.RunTimeoutSeconds)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err := Converse(ctx, a, minimal(t), rules)
	reason, extra := EndReason(context.Background(), err)
	if reason != "timeout" || extra["timeout"] != "run" {
		t.Fatalf("reason %s %v (err %v)", reason, extra, err)
	}
	if _, err := a.EndWith(reason, extra); err != nil {
		t.Fatal(err)
	}
	evs := events(t, a.RunDir)
	if r := evs[1]["bench_rules"].(map[string]any); evs[1]["harness_version"] != harness.BenchVersion || r["request_timeout_seconds"] != float64(0) || r["run_timeout_seconds"] != float64(1200) {
		t.Fatalf("run.start: %v", evs[1])
	}
	end := evs[len(evs)-1]
	if end["event"] != "run.end" || end["reason"] != "timeout" || end["timeout"] != "run" {
		t.Fatalf("run.end: %v", end)
	}
	assertBenchOrder(t, evs)
	cut := evs[len(evs)-2]
	if cut["event"] != "llm.response" || cut["cancelled"] != true || cut["timed_out"] != "run" || cut["streamed_chunks"].(float64) < 1 || !strings.HasPrefix(fmt.Sprint(cut["text"]), "still writing ") {
		t.Fatalf("cut reply: %v", cut)
	}
	for _, e := range evs {
		if e["timed_out"] == "request" {
			t.Fatalf("a 0.3.3-dev run has no request limit: %v", e)
		}
	}
	if err := trace.CheckBenchSubmission(a.RunDir); err != nil {
		t.Fatalf("timed-out bench run must stay submittable: %v", err)
	}
}

// assertBenchOrder checks the server's bench order rules: schema then run.start first,
// run.end last and only once, and the preset harness.msg before any model request or reply.
func assertBenchOrder(t *testing.T, evs []map[string]any) {
	t.Helper()
	if len(evs) < 3 || evs[0]["event"] != "schema" || evs[1]["event"] != "run.start" || evs[len(evs)-1]["event"] != "run.end" || count(evs, "run.start") != 1 || count(evs, "run.end") != 1 {
		t.Fatalf("trace must run schema, run.start, ..., run.end: %v first, %v last", evs[1]["event"], evs[len(evs)-1]["event"])
	}
	for _, e := range evs[2:] {
		if e["event"] == "harness.msg" {
			if e["kind"] != "preset" {
				t.Fatalf("first harness.msg is %v, not the preset", e["kind"])
			}
			return
		}
		if e["event"] == "llm.request" || e["event"] == "llm.response" {
			t.Fatalf("%v before the preset harness.msg", e["event"])
		}
	}
	t.Fatal("no preset harness.msg")
}

func TestAbandonedBenchRunWritesNoInterrupt(t *testing.T) {
	f := newFakeOllama(t, func(i int) string {
		if i == 1 {
			return readCall
		}
		return ""
	})
	a, rules := benchAgent(t, f.URL)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for {
			f.mu.Lock()
			n := len(f.options)
			f.mu.Unlock()
			if n >= 2 {
				cancel()
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	_, err := Converse(ctx, a, minimal(t), rules)
	reason, extra := EndReason(ctx, err)
	if reason != "abandoned" {
		t.Fatalf("reason %s (err %v)", reason, err)
	}
	if _, err := a.EndWith(reason, extra); err != nil {
		t.Fatal(err)
	}
	evs := events(t, a.RunDir)
	if count(evs, "user.interrupt") != 0 {
		t.Fatalf("abandoned bench run wrote user.interrupt")
	}
	if cut := evs[len(evs)-2]; cut["event"] != "llm.response" || cut["cancelled"] != true {
		t.Fatalf("cut reply: %v", cut)
	}
	assertBenchOrder(t, evs)
	if err := trace.CheckBenchSubmission(a.RunDir); !errors.Is(err, trace.ErrIncompleteUsage) {
		t.Fatalf("abandoned run must not be submittable: %v", err)
	}
}

func TestEndReasons(t *testing.T) {
	ctx := context.Background()
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	for _, tc := range []struct {
		ctx  context.Context
		err  error
		want string
	}{
		{ctx, nil, "done"},
		{ctx, &agent.TimeoutError{Limit: "run"}, "timeout"},
		{ctx, fmt.Errorf("model request cap reached"), "cap_hit"},
		{ctx, fmt.Errorf("token cap reached"), "cap_hit"},
		{ctx, agent.ErrContextFull, "cap_hit"},
		{cancelled, context.Canceled, "abandoned"},
		{ctx, fmt.Errorf("model failed to load"), "error"},
	} {
		if got, _ := EndReason(tc.ctx, tc.err); got != tc.want {
			t.Errorf("EndReason(%v) = %s, want %s", tc.err, got, tc.want)
		}
	}
}

func TestTableMediansAndSolved(t *testing.T) {
	rows := Table([]Line{
		{Model: "a", ChallengeID: "c", Solved: true, TotalTokens: 100, InferenceMS: 1000, WallMS: 3000},
		{Model: "b", ChallengeID: "c", TotalTokens: 7},
		{Model: "a", ChallengeID: "c", TotalTokens: 300, InferenceMS: 3000, WallMS: 9000},
		{Model: "a", ChallengeID: "c", Solved: true, TotalTokens: 200, InferenceMS: 2000, WallMS: 4000},
	})
	if len(rows) != 2 || rows[0] != (Row{Model: "a", Challenge: "c", Runs: 3, Solved: 2, MedianTokens: 200, MedianInferenceMS: 2000, MedianWallMS: 4000}) || rows[1].Model != "b" || rows[1].Runs != 1 {
		t.Fatalf("rows: %+v", rows)
	}
	var b strings.Builder
	PrintTable(&b, rows)
	if !strings.Contains(b.String(), "solved/N") || !strings.Contains(b.String(), "2/3") {
		t.Fatalf("table:\n%s", b.String())
	}
}

// parseFailures are the stream ends Ollama 0.40.18 sent qwen3.5:4b in the Nov 27 sweep, where
// its tool-call parser could not read the model's call (dart-001, go-001, decompile-001), and
// ministral-3:8b in the Dec 1 sweep, where its Ministral parser could not read the call's
// arguments or did not know the tool it named, and flint:40b (GLM parser: flutter-002 seed 1,
// run 20261202T002546) and gpt-oss:20b (harmony parser: go-003 seed 3, run 20261203T075749)
// in the Dec 2-3 v2 sweep, qwen3:4b-instruct (the llama-server runner, engine v0.40.21:
// webdev-001 seed 2, run 20261205T031017) in the Dec 4-5 rerun, and nemotron-cascade-2:30b
// (Qwen3-Coder parser, a <tool_call> block with no XML element in it, engine v0.40.21:
// flutter-002 seed 2, run 20261217T023559) on Dec 16, then NemoChonk (engine v0.40.26:
// rust-rewrite-003 seed 1, run 20261231T194640), whose call the reply cap cut off, and Muse 1.5
// (Glimmer parser, engine v0.40.22: decompile-007 seed 3) on Dec 30-31. The last two are the
// Inkling 2 and Qwen3-Coder parsers' own forms, not seen in a run.
var parseFailures = []string{
	"XML syntax error on line 3: element <function> closed by </parameter>",
	"XML syntax error on line 6: element <function> closed by </parameter>",
	"XML syntax error on line 6: unexpected EOF",
	"invalid character 'o' looking for beginning of object key string",
	"tool 'create_directory' not found",
	"mismatched arg_key and arg_value counts: 0 keys, 1 values",
	"error parsing tool call: raw='{\"path\":\"src/limit/bucket.go\",\"old_text\":\"\tif now.Before(b.last) {\\n\\t\\t// A clock that steps back earns nothing until it catches up.\\n\\t\\treturn\\n\\t}\\n\\tearned := int(now.Sub(b.last) / b.interval)\\n\\tb.tokens += earned\\n\\tif b.tokens > b.burst {\\n\\t\\tb.tokens = b.burst\\n\\t}\\n\\tb.last = now\\n\",\"new_text\":\"\tif now.Before(b.last) {\\n\\t\\t// A clock that steps back earns nothing until it catches up.\\n\\t\\treturn\\n\\t}\\n\\tearned := int(now.Sub(b.last) / b.interval)\\n\\tb.tokens += earned\\n\\tif b.tokens > b.burst {\\n\\t\\tb.tokens = b.burst\\n\\t}\\n\\t// Update last only if tokens were earned. This keeps the \\\"last\\\" timestamp\\n\\t// anchored to the most recent moment tokens were actually increased.\\n\\t// When no tokens were earned, keep the original last value so that\\n\\t// subsequent calculations of wait time are based on the true last\\n\\t// refill moment.\\n\\tif earned > 0 {\\n\\t\\tb.last = now\\n\\t}\\n\"}', err=invalid character '\\t' in string literal",
	`llama-server returned invalid tool call arguments for "edit_file": unexpected end of JSON input`,
	"EOF",
	"nemochonk: the response ended inside a tool call",
	"parse Glimmer call to edit_file: missing ATEM function_calls wrapper",
	"invalid Inkling2 tool call: unexpected end of JSON input",
	"expected element type <function> but have <tool>",
}

// malformedStream is how the engine streams such a reply: thinking, any calls it parsed
// before the bad one, then the parser's error in place of the done line.
func malformedStream(calls string, parseErr string) string {
	stream := `{"message":{"role":"assistant","thinking":"I will read the file."},"done":false}` + "\n"
	if calls != "" {
		stream += `{"message":` + calls + `,"done":false}` + "\n"
	}
	b, _ := json.Marshal(map[string]string{"error": parseErr})
	return "raw:" + stream + string(b) + "\n"
}

// A tool call the engine cannot parse is the model's mistake: the run goes on with the
// model told what went wrong, the calls parsed before it still run, and the run ends as a
// normal benchmark run that can be uploaded.
func TestMalformedToolCallFromEngineParserContinuesTheRun(t *testing.T) {
	for _, parseErr := range parseFailures {
		t.Run(parseErr, func(t *testing.T) {
			f := newFakeOllama(t, func(i int) string {
				return []string{malformedStream(readCall, parseErr), fixCall, testCall, stopReply}[min(i, 4)-1]
			})
			line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, minimal(t), nil)
			if err != nil {
				t.Fatal(err)
			}
			if line.Reason != "done" || !line.Solved || line.Error != "" || line.TotalTokens != 16 {
				t.Fatalf("line: %+v", line)
			}
			notice := f.messages[1][len(f.messages[1])-1]
			cut := strings.HasPrefix(parseErr, "nemochonk: ") || strings.HasSuffix(parseErr, `"edit_file": unexpected end of JSON input`)
			if cut {
				if !strings.HasPrefix(notice, "Your last reply was cut off before the ") || !strings.Contains(notice, "The call was NOT run; the calls before it in the same reply were run.") {
					t.Fatalf("second request did not tell the model of the cut: %q", f.messages[1])
				}
			} else if notice != "Malformed tool call: the engine could not parse it ("+parseErr+"). Call the tool again with well-formed arguments." {
				t.Fatalf("second request did not tell the model: %q", f.messages[1])
			}
			evs := events(t, line.RunDir)
			assertBenchOrder(t, evs)
			var reply, malformed map[string]any
			for _, e := range evs {
				if e["event"] == "llm.response" && reply == nil {
					reply = e
				}
				if e["event"] == "llm.malformed" {
					malformed = e
				}
			}
			if reply["tool_call_error"] != parseErr || reply["prompt_eval_count"] != nil || reply["eval_count"] != nil || reply["thinking"] != "I will read the file." || len(reply["tool_calls"].([]any)) != 1 {
				t.Fatalf("malformed reply: %v", reply)
			}
			// 5 ms for each of the three replies the engine measured, and this one's own time.
			if reply["inference_wall_ms"] != reply["latency_ms"] || float64(line.InferenceMS) != 15+reply["latency_ms"].(float64) {
				t.Fatalf("inference time %d ms with a malformed reply of %v ms", line.InferenceMS, reply["latency_ms"])
			}
			if malformed == nil || malformed["tool_call_error"] != parseErr || (malformed["reply_cut"] == true) != cut || (line.ToolCallCuts == 1) != cut {
				t.Fatalf("llm.malformed: %v", malformed)
			}
			if count(evs, "tool.result") != 3 {
				t.Fatalf("the read_file call parsed before the bad one did not run: %d tool results", count(evs, "tool.result"))
			}
			if err := trace.CheckBenchSubmission(line.RunDir); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A model that never writes a call the engine can parse ends on the request cap: a normal,
// graded failure, never an error run.
func TestRepeatedMalformedToolCallsEndOnACap(t *testing.T) {
	f := newFakeOllama(t, func(int) string { return malformedStream("", parseFailures[0]) })
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, minimal(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if line.Reason != "cap_hit" || line.Error != "" {
		t.Fatalf("line: %+v", line)
	}
	if err := trace.CheckBenchSubmission(line.RunDir); err != nil {
		t.Fatal(err)
	}
}

// promptTooLong is Ollama 0.40.18's 400 for a prompt that no longer fits the window under
// shift:false (llm/llama_server.go).
const promptTooLong = "the prompt is longer than the context length currently available to the model; shorten the prompt, adjust the context length in settings, or use a model with a longer context length"

// Every bench request asks the engine to neither drop old messages nor shift the window, at
// the top level of the request (Ollama reads them there, not in options).
func TestBenchRequestsTurnOffTruncateAndShift(t *testing.T) {
	f := newFakeOllama(t, func(i int) string {
		return []string{readCall, fixCall, testCall, stopReply}[min(i, 4)-1]
	})
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, minimal(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if line.Reason != "done" || len(f.requests) != 4 {
		t.Fatalf("line %+v after %d requests", line, len(f.requests))
	}
	for i, req := range f.requests {
		if req["truncate"] != false || req["shift"] != false {
			t.Fatalf("request %d: truncate %v, shift %v", i+1, req["truncate"], req["shift"])
		}
		opts := req["options"].(map[string]any)
		if _, ok := opts["truncate"]; ok {
			t.Fatalf("request %d: truncate in options: %v", i+1, opts)
		}
		if _, ok := opts["shift"]; ok {
			t.Fatalf("request %d: shift in options: %v", i+1, opts)
		}
	}
}

// fullReply is a reply whose prompt plus reply reaches the abc-001 window (16K), with a tool call.
const fullReply = `raw:{"message":` + fixCall + `,"done":true,"done_reason":"length","prompt_eval_count":16000,"eval_count":384,"prompt_eval_duration":2000000,"eval_duration":3000000}` + "\n"

// compactions is the run's context.compact events.
func compactions(evs []map[string]any) []map[string]any {
	var out []map[string]any
	for _, ev := range evs {
		if ev["event"] == "context.compact" {
			out = append(out, ev)
		}
	}
	return out
}

// From harness 0.3.2-dev a reply whose prompt plus reply reaches num_ctx does not end the run:
// the reply is recorded and dropped, its tool call is not run, the conversation is compacted
// (trigger context_full, with the notice), and the model goes on from there.
func TestFullContextWindowCompactsAndTheRunGoesOn(t *testing.T) {
	f := newFakeOllama(t, func(i int) string {
		return []string{readCall, fullReply, fixCall, testCall, stopReply}[min(i, 5)-1]
	})
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC16K(t), Seed: 1}, minimal(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if line.Reason != "done" || line.Error != "" || len(f.requests) != 5 {
		t.Fatalf("line %+v after %d requests", line, len(f.requests))
	}
	evs := events(t, line.RunDir)
	cs := compactions(evs)
	// The fake's counts say the prompt alone was 16000 tokens and there is too little to
	// summarize, so the harness falls back to stubbing every tool output.
	if len(cs) != 1 || cs[0]["trigger"] != "context_full" || cs[0]["step"] != "elide_all" || cs[0]["summary_failed"] != "nothing to summarize" || !strings.Contains(fmt.Sprint(cs[0]["notice"]), "filled the 16K context window") {
		t.Fatalf("compactions: %v", cs)
	}
	// The third request no longer has the full reply, and ends with the notice.
	third := f.messages[2]
	if notice := third[len(third)-1]; notice != cs[0]["notice"] {
		t.Fatalf("third request did not end with the notice: %q", third)
	}
	if msgs := f.requests[2]["messages"].([]any); strings.Contains(fmt.Sprint(msgs), "[userId]") {
		t.Fatalf("the dropped reply is still in the conversation: %v", msgs)
	}
	var full map[string]any
	for i, ev := range evs {
		if ev["event"] == "llm.response" && ev["context_full"] == true {
			full = ev
			if next := evs[i+1]; next["event"] != "context.compact" {
				t.Fatalf("the full reply is followed by %v", next)
			}
		}
	}
	if full == nil || full["prompt_eval_count"] != float64(16000) || full["tool_calls"] == nil {
		t.Fatalf("full reply: %v", full)
	}
	if count(evs, "tool.call") != 3 {
		t.Fatalf("%d tool calls, want 3 (the full reply's was not run)", count(evs, "tool.call"))
	}
	end := evs[len(evs)-1]
	if totals, _ := end["totals"].(map[string]any); end["event"] != "run.end" || end["reason"] != "done" || totals["compactions"] != float64(1) {
		t.Fatalf("run.end: %v", end)
	}
	if err := trace.CheckBenchSubmission(line.RunDir); err != nil {
		t.Fatal(err)
	}
}

// A reply that fills the window again right after a compaction ends the run as cap_hit
// "context window full", as every full reply did before 0.3.2-dev: the reply is recorded, its
// tool call is not run, and the patch is what came before.
func TestFullContextWindowEndsTheRunOnACap(t *testing.T) {
	f := newFakeOllama(t, func(i int) string {
		if i == 2 || i == 3 {
			return fullReply
		}
		return readCall
	})
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC16K(t), Seed: 1}, minimal(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if line.Reason != "cap_hit" || line.Cap != "context window full" || line.Solved || line.Error != "" || len(f.requests) != 3 {
		t.Fatalf("line %+v after %d requests", line, len(f.requests))
	}
	if !strings.Contains(describe(line), "cap_hit") || !strings.Contains(describe(line), "(context window full)") {
		t.Fatalf("describe: %s", describe(line))
	}
	evs := events(t, line.RunDir)
	var last map[string]any
	for i, ev := range evs {
		if ev["event"] == "llm.response" {
			last = ev
			for _, after := range evs[i+1:] {
				if after["event"] == "tool.call" && last["context_full"] == true {
					t.Fatalf("a tool call ran after the window filled: %v", after)
				}
			}
		}
	}
	if last["context_full"] != true || last["prompt_eval_count"] != float64(16000) || last["eval_count"] != float64(384) || last["tool_calls"] == nil {
		t.Fatalf("last reply: %v", last)
	}
	if count(evs, "fs.diff") != 0 || count(evs, "tool.call") != 1 || len(compactions(evs)) != 1 {
		t.Fatalf("%d diffs, %d tool calls, %d compactions", count(evs, "fs.diff"), count(evs, "tool.call"), len(compactions(evs)))
	}
	end := evs[len(evs)-1]
	if totals, _ := end["totals"].(map[string]any); end["event"] != "run.end" || end["reason"] != "cap_hit" || end["cap"] != "context window full" || totals["compactions"] != float64(1) {
		t.Fatalf("run.end: %v", end)
	}
	if patch, err := os.ReadFile(filepath.Join(line.RunDir, "final.patch")); err != nil || len(patch) != 0 {
		t.Fatalf("final patch %q, %v", patch, err)
	}
	if err := trace.CheckBenchSubmission(line.RunDir); err != nil {
		t.Fatal(err)
	}
}

// When the prompt alone no longer fits, the engine answers 400 and sends no reply: the refused
// request is recorded and the conversation compacted (no notice: there was no reply to drop);
// refused again right after, the run ends as cap_hit "context window full".
func TestPromptTooLongEndsTheRunOnACap(t *testing.T) {
	// The refusal comes as an HTTP 400, or as an error line when the stream had begun.
	for _, refusal := range []string{"400:" + promptTooLong, `raw:{"error":"` + promptTooLong + `"}` + "\n"} {
		promptTooLongEndsTheRun(t, refusal)
	}
}

func promptTooLongEndsTheRun(t *testing.T, refusal string) {
	t.Helper()
	f := newFakeOllama(t, func(i int) string {
		if i == 2 || i == 3 {
			return refusal
		}
		return readCall
	})
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, minimal(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if line.Reason != "cap_hit" || line.Cap != "context window full" || line.Error != "" || len(f.requests) != 3 {
		t.Fatalf("line %+v after %d requests", line, len(f.requests))
	}
	evs := events(t, line.RunDir)
	end := evs[len(evs)-1]
	last := evs[len(evs)-2]
	if last["event"] != "llm.response" || last["context_full"] != true || last["prompt_eval_count"] != nil || last["eval_count"] != nil || !strings.Contains(fmt.Sprint(last["engine_error"]), "the prompt is longer than the context length") {
		t.Fatalf("refused request: %v", last)
	}
	if cs := compactions(evs); len(cs) != 1 || cs[0]["trigger"] != "context_full" || cs[0]["notice"] != nil {
		t.Fatalf("compactions: %v", cs)
	}
	if end["event"] != "run.end" || end["reason"] != "cap_hit" || end["cap"] != "context window full" {
		t.Fatalf("run.end: %v", end)
	}
	if err := trace.CheckBenchSubmission(line.RunDir); err != nil {
		t.Fatal(err)
	}
}

// A call the full window cut off reaches the client only as the llama-server runner's message,
// with no counts (qwen3:4b-instruct webdev-001 seed 2, Dec 5): the model is told, and when the
// next prompt no longer fits, even after a compaction, the run ends on the context cap, as an
// uploadable run.
func TestCutLlamaServerCallThenFullWindowEndsOnACap(t *testing.T) {
	cut := `llama-server returned invalid tool call arguments for "edit_file": unexpected end of JSON input`
	f := newFakeOllama(t, func(i int) string {
		return []string{readCall, malformedStream("", cut), "400:" + promptTooLong}[min(i, 3)-1]
	})
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, minimal(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if line.Reason != "cap_hit" || line.Cap != "context window full" || line.Error != "" || len(f.requests) != 4 {
		t.Fatalf("line %+v after %d requests", line, len(f.requests))
	}
	if notice := f.messages[2][len(f.messages[2])-1]; !strings.HasPrefix(notice, "Your last reply was cut off before the edit_file call was complete. The call was NOT run and nothing was written. ") {
		t.Fatalf("third request did not tell the model: %q", f.messages[2])
	}
	evs := events(t, line.RunDir)
	if count(evs, "llm.malformed") != 1 || len(compactions(evs)) != 1 {
		t.Fatalf("%d llm.malformed events, %d compactions", count(evs, "llm.malformed"), len(compactions(evs)))
	}
	if err := trace.CheckBenchSubmission(line.RunDir); err != nil {
		t.Fatal(err)
	}
}

// fastReply is a done reply of a model so fast that any time is enough for it to reach a
// limit, with the conversation at prompt tokens.
func fastReply(msg string, prompt int) string {
	return fmt.Sprintf(`raw:{"message":%s,"done":true,"done_reason":"stop","prompt_eval_count":%d,"eval_count":10,"prompt_eval_duration":2000000,"eval_duration":1}`+"\n", msg, prompt)
}

// A reply cut off inside a tool call is not only malformed: the model is told that it was cut,
// by which limit when the run's own numbers show it, and what to do. What the cut reply wrote
// is not sent back, and the system prompt and the tools stay as they were.
func TestCutToolCallTellsTheModelWhy(t *testing.T) {
	const nemo = "nemochonk: the response ended inside a tool call"
	const glimmer = "parse Glimmer call to edit_file: missing ATEM function_calls wrapper"
	const glm = "incomplete GLM tool call: XML syntax error on line 1: element <arg_key> closed by </tool_call>"
	const ranOut = "Your last reply ran out of context room before the edit_file call was complete. "
	for _, tc := range []struct {
		name, parseErr string
		small          bool // the 16K window
		first          string
		want           string // the notice's start, {{cap}} for the request's own reply cap
		cause          any
	}{
		{"reply cap, tool not named", nemo, false, fastReply(readCall, 100), "Your last reply hit the output limit ({{cap}} tokens) before the tool call was complete. ", "reply_cap"},
		{"reply cap, tool named", glimmer, false, fastReply(readCall, 100), "Your last reply hit the output limit ({{cap}} tokens) before the edit_file call was complete. ", "reply_cap"},
		{"full window", glimmer, true, fastReply(readCall, 12000), ranOut, "context_window"},
		{"reply far from a limit", nemo, false, readCall, "Your last reply was cut off before the tool call was complete. ", nil},
		{"wrong Glimmer call far from a limit", glimmer, false, readCall, "Malformed tool call: the engine could not parse it (" + glimmer + "). ", nil},
		{"wrong GLM call far from a limit", glm, false, readCall, "Malformed tool call: the engine could not parse it (" + glm + "). ", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeOllama(t, func(i int) string {
				return []string{tc.first, malformedStream("", tc.parseErr), fixCall, testCall, stopReply}[min(i, 5)-1]
			})
			c := loadABC(t)
			if tc.small {
				c = loadABC16K(t)
			}
			line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: c, Seed: 1}, minimal(t), nil)
			if err != nil {
				t.Fatal(err)
			}
			if line.Reason != "done" || !line.Solved || line.Error != "" {
				t.Fatalf("line: %+v", line)
			}
			want := strings.ReplaceAll(tc.want, "{{cap}}", fmt.Sprint(f.requests[1]["options"].(map[string]any)["num_predict"]))
			notice := f.messages[2][len(f.messages[2])-1]
			if !strings.HasPrefix(notice, want) {
				t.Fatalf("notice %q, want %q", notice, want)
			}
			cut := !strings.HasPrefix(want, "Malformed")
			before, after := f.requests[1]["messages"].([]any), f.requests[2]["messages"].([]any)
			added := 2 // the malformed reply and the message about it
			if cut {
				added = 1
			}
			if len(after) != len(before)+added {
				t.Fatalf("%d messages after the reply, %d before it", len(after), len(before))
			}
			if fmt.Sprint(before[0]) != fmt.Sprint(after[0]) || fmt.Sprint(f.requests[1]["tools"]) != fmt.Sprint(f.requests[2]["tools"]) {
				t.Fatal("the system prompt or the tools changed")
			}
			evs := events(t, line.RunDir)
			assertBenchOrder(t, evs)
			for _, e := range evs {
				if e["event"] == "llm.malformed" && ((e["reply_cut"] == true) != cut || cut && (e["notice"] != notice || e["cuts_in_row"] != 1.0 || e["cut_cause"] != tc.cause)) {
					t.Fatalf("llm.malformed: %v", e)
				}
			}
			if count(evs, "llm.malformed") != 1 || count(evs, "llm.reply_cut") != 0 {
				t.Fatal("one message to the model is one event")
			}
			if err := trace.CheckBenchSubmission(line.RunDir); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// The trace keeps what a cut reply had written before the call, marked as cut, with the time
// it took and the engine's error, and shortens only a runaway one.
func TestCutToolCallReplyIsKeptInTheTrace(t *testing.T) {
	const nemo = "nemochonk: the response ended inside a tool call"
	stream := func(text, thinking string) string {
		b, _ := json.Marshal(map[string]any{"message": map[string]any{"role": "assistant", "content": text, "thinking": thinking}, "done": false})
		return "raw:" + string(b) + "\n" + `{"error":"` + nemo + `"}` + "\n"
	}
	whole, runaway := strings.Repeat("0123456789abcdef", 8<<10), strings.Repeat("0123456789abcdef", 20<<10)
	f := newFakeOllama(t, func(i int) string {
		return []string{stream("I will write the whole file.", whole), stream(runaway, ""), fixCall, testCall, stopReply}[min(i, 5)-1]
	})
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, minimal(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if line.Reason != "done" || !line.Solved || line.ToolCallCuts != 2 {
		t.Fatalf("line: %+v", line)
	}
	var replies, notices []map[string]any
	for _, e := range events(t, line.RunDir) {
		switch e["event"] {
		case "llm.response":
			replies = append(replies, e)
		case "llm.malformed":
			notices = append(notices, e)
		}
	}
	first, second := replies[0], replies[1]
	if _, timed := first["latency_ms"].(float64); !timed || first["reply_cut"] != true || first["tool_call_error"] != nemo || first["text"] != "I will write the whole file." || first["thinking"] != whole {
		t.Fatalf("the first cut reply is not whole in the trace: text %v, %d bytes of thinking", first["text"], len(fmt.Sprint(first["thinking"])))
	}
	text, _ := second["text"].(string)
	if second["reply_cut"] != true || second["thinking"] != nil || len(text) > 256<<10+100 || !strings.Contains(text, "\n[65536 bytes left out]\n") || notices[1]["text"] != text {
		t.Fatalf("the runaway cut reply: %d bytes of text", len(text))
	}
	if _, marked := replies[2]["reply_cut"]; marked {
		t.Fatal("a whole reply is marked as cut")
	}
	for _, body := range f.requests[1:] {
		if s := fmt.Sprint(body["messages"]); strings.Contains(s, "I will write the whole file.") || strings.Contains(s, "0123456789abcdef") {
			t.Fatal("a cut reply was sent back to the model")
		}
	}
	if err := trace.CheckBenchSubmission(line.RunDir); err != nil {
		t.Fatal(err)
	}
}

// The time of a cut request, which has no counts, is part of the run's inference time, in the
// line and in the trace's totals; its tokens are not known and are not made up.
func TestCutToolCallTimeCounts(t *testing.T) {
	const wait = 300 * time.Millisecond
	f := newFakeOllama(t, func(i int) string {
		if i == 1 {
			time.Sleep(wait)
		}
		return []string{malformedStream("", "nemochonk: the response ended inside a tool call"), fixCall, testCall, stopReply}[min(i, 4)-1]
	})
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, minimal(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	evs := events(t, line.RunDir)
	var cut map[string]any
	for _, e := range evs {
		if e["event"] == "llm.response" {
			if e["reply_cut"] == true {
				cut = e
			} else if _, wall := e["inference_wall_ms"]; wall {
				t.Fatalf("a reply the engine measured has a wall time too: %v", e)
			}
		}
	}
	took, _ := cut["inference_wall_ms"].(float64)
	if took < float64(wait.Milliseconds()) || took != cut["latency_ms"] || cut["eval_count"] != nil || cut["prompt_eval_count"] != nil {
		t.Fatalf("the cut reply: %v", cut)
	}
	totals := evs[len(evs)-1]["totals"].(map[string]any)
	if float64(line.InferenceMS) != 15+took || totals["inference_ms"] != 15+took || line.TotalTokens != 16 {
		t.Fatalf("line %+v, totals %v, the cut reply took %v ms", line, totals, took)
	}
}

// Cuts in a row are counted, the second and later ones are told so first, and a tool call that
// works starts the count over. Calls that ran before a cut one do not, and stay in the
// conversation without the reply's text.
func TestCutToolCallsInARowAreCounted(t *testing.T) {
	const nemo = "nemochonk: the response ended inside a tool call"
	badEdit := strings.Replace(fixCall, "[options]", "no such text", 1)
	f := newFakeOllama(t, func(i int) string {
		return []string{malformedStream("", nemo), malformedStream(readCall, nemo), badEdit, malformedStream("", nemo), fixCall, malformedStream("", nemo), testCall, stopReply}[min(i, 8)-1]
	})
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, minimal(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if line.Reason != "done" || !line.Solved || line.ToolCallCuts != 4 {
		t.Fatalf("line: %+v", line)
	}
	for _, tc := range []struct {
		request int
		want    string
	}{
		{2, "Your last reply was cut off before the tool call was complete. "},
		{3, "This is cut number 2 in a row. You must change your approach. Your last reply was cut off before the tool call was complete. "},
		{5, "This is cut number 3 in a row. You must change your approach. Your last reply was cut off before the tool call was complete. "},
		{7, "Your last reply was cut off before the tool call was complete. "},
	} {
		users := f.messages[tc.request-1]
		if got := users[len(users)-1]; !strings.HasPrefix(got, tc.want) {
			t.Fatalf("request %d: %q, want %q", tc.request, got, tc.want)
		}
	}
	msgs := f.requests[2]["messages"].([]any)
	reply := msgs[len(msgs)-3].(map[string]any)
	if reply["role"] != "assistant" || len(reply["tool_calls"].([]any)) != 1 || strings.Contains(fmt.Sprint(msgs), "I will read the file.") {
		t.Fatalf("the cut reply in the conversation: %v", reply)
	}
	var rows []any
	evs := events(t, line.RunDir)
	for _, e := range evs {
		if e["event"] == "llm.malformed" {
			rows = append(rows, e["cuts_in_row"])
		}
	}
	if fmt.Sprint(rows) != "[1 2 3 1]" || evs[len(evs)-1]["tool_call_cuts"] != 4.0 {
		t.Fatalf("cuts_in_row %v, run.end %v", rows, evs[len(evs)-1])
	}
	if err := trace.CheckBenchSubmission(line.RunDir); err != nil {
		t.Fatal(err)
	}
}

// The way out the message names works with the tools the model has: a skeleton with
// placeholders put in with edit_file, then one edit_file per placeholder.
func TestCutToolCallAdviceWorksWithEditFile(t *testing.T) {
	edit := func(old, text string) string {
		b, _ := json.Marshal(map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"function": map[string]any{"name": "edit_file", "arguments": map[string]any{"path": "src/useProfile.ts", "old_text": old, "new_text": text}}}}})
		return string(b)
	}
	f := newFakeOllama(t, func(i int) string {
		return []string{malformedStream("", "nemochonk: the response ended inside a tool call"), edit("[options]", "[/* part one */ /* part two */]"), edit("/* part one */", "userId,"), edit("/* part two */", "// the end\n"), testCall, stopReply}[min(i, 6)-1]
	})
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, minimal(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if line.Reason != "done" || !line.Solved || count(events(t, line.RunDir), "fs.diff") != 3 {
		t.Fatalf("line: %+v", line)
	}
}

// Any other error the engine sends mid-stream is still the harness's: the run ends as error.
func TestOtherStreamErrorsStillEndAsError(t *testing.T) {
	f := newFakeOllama(t, func(int) string {
		return `raw:{"error":"model runner has unexpectedly stopped, this may be due to resource limitations or an internal error"}` + "\n"
	})
	line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, minimal(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if line.Reason != "error" || !strings.Contains(line.Error, "model runner") {
		t.Fatalf("line: %+v", line)
	}
}

// A connection the engine drops, before its reply or in the middle of it (its process killed
// as it writes the model's tool call), is never the model's bad call: the run ends as error.
func TestDroppedConnectionStillEndsAsError(t *testing.T) {
	thinking := `{"message":{"role":"assistant","thinking":"I will read the file."},"done":false}` + "\n"
	for _, tc := range []struct{ name, reply, want string }{
		{"before any reply", "cut:", `: EOF`},
		{"mid-stream", "cut:" + thinking, "unexpected EOF"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeOllama(t, func(int) string { return tc.reply })
			line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, minimal(t), nil)
			if err != nil {
				t.Fatal(err)
			}
			if line.Reason != "error" || !strings.HasSuffix(line.Error, tc.want) || line.Error == "EOF" {
				t.Fatalf("line: %+v", line)
			}
			if tc.name == "before any reply" && line.Error != fmt.Sprintf("Post %q: EOF", f.URL+"/api/chat") {
				t.Fatalf("error: %q", line.Error)
			}
			evs := events(t, line.RunDir)
			if count(evs, "llm.malformed") != 0 || len(f.messages) != 1 {
				t.Fatalf("a dropped connection was traced as the model's malformed call: %d requests", len(f.messages))
			}
		})
	}
}

// A reply line the client itself cannot decode is the harness's failure even mid-stream, and
// so is the engine's own JSON failure (its message has a prefix): both end the run as error.
func TestClientDecodeAndRunnerJSONFailuresStillEndAsError(t *testing.T) {
	for _, tc := range []struct{ name, stream, want string }{
		{"line the client cannot decode", `{"message":{"role":"assistant","content":"Let me fix it."},"done":false}` + "\n" + `{"message":{"role":"assistant","tool_calls":[{"function":{"name":"read_file","arguments":"{o}"}}]},"done":false}` + "\n", "closing '}'"},
		{"runner JSON failure", `{"message":{"role":"assistant","content":"Let me fix it."},"done":false}` + "\n" + `{"error":"error unmarshalling llama-server response: invalid character 'o' looking for beginning of object key string"}` + "\n", "llama-server"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeOllama(t, func(int) string { return "raw:" + tc.stream })
			line, err := RunOne(context.Background(), t.TempDir(), f.URL, Job{Model: "fake:latest", Challenge: loadABC(t), Seed: 1}, minimal(t), nil)
			if err != nil {
				t.Fatal(err)
			}
			if line.Reason != "error" || !strings.Contains(line.Error, tc.want) {
				t.Fatalf("line: %+v", line)
			}
			if count(events(t, line.RunDir), "llm.malformed") != 0 {
				t.Fatal("a harness failure was traced as the model's malformed call")
			}
		})
	}
}

// cutReply is a reply the reply cap stopped (done_reason "length") before any tool call.
func cutReply(evalCount int) string {
	return fmt.Sprintf(`raw:{"message":{"role":"assistant","content":"Let me think about the fix"},"done":true,"done_reason":"length","prompt_eval_count":10,"eval_count":%d,"prompt_eval_duration":2000000,"eval_duration":3000000}`+"\n", evalCount)
}

func harnessMessages(evs []map[string]any) []string {
	var texts []string
	for _, e := range evs {
		if e["event"] == "harness.msg" {
			texts = append(texts, e["kind"].(string)+": "+e["text"].(string))
		}
	}
	return texts
}

// A reply the reply cap cut before any tool call did not end the model's turn: from bench
// harness 0.2.3-dev the model is told so and the turn goes on, with no nudge.
func TestReplyCutBeforeAToolCallAsksForOne(t *testing.T) {
	f := newFakeOllama(t, func(i int) string {
		return []string{cutReply(2048), fixCall, testCall, stopReply}[min(i, 4)-1]
	})
	a, rules := benchAgent(t, f.URL)
	if !a.Config.ReplyCutNotice {
		t.Fatal("the bench harness must have reply_cut_notice")
	}
	nudges, err := Converse(context.Background(), a, minimal(t), rules)
	if err != nil || nudges != 0 || !a.LastTest.AllPassed() || len(f.messages) != 4 {
		t.Fatalf("nudges %d, err %v, tests %+v, requests %d", nudges, err, a.LastTest, len(f.messages))
	}
	want := "Your reply reached the 2048-token limit before any tool call. Call a tool now."
	if got := f.messages[1]; len(got) != 2 || got[1] != want {
		t.Fatalf("user messages of request 2: %q", got)
	}
	if _, err := a.EndWith("done", map[string]any{"nudges": nudges}); err != nil {
		t.Fatal(err)
	}
	evs := events(t, a.RunDir)
	var cut map[string]any
	for _, e := range evs {
		if e["event"] == "llm.reply_cut" {
			cut = e
		}
	}
	if count(evs, "llm.reply_cut") != 1 || cut["text"] != want || cut["reply_cap"] != float64(2048) || count(evs, "harness.msg") != 1 {
		t.Fatalf("reply cut %v, harness messages %q", cut, harnessMessages(evs))
	}
	if err := trace.CheckBenchSubmission(a.RunDir); err != nil {
		t.Fatal(err)
	}
}

// Replies that are all cut still end on the request cap, as any other loop does.
func TestRepeatedReplyCutsEndOnTheRequestCap(t *testing.T) {
	f := newFakeOllama(t, func(int) string { return cutReply(2048) })
	a, rules := benchAgent(t, f.URL)
	_, err := Converse(context.Background(), a, minimal(t), rules)
	if reason, extra := EndReason(context.Background(), err); reason != "cap_hit" || extra["cap"] != "model request cap reached" || len(f.messages) != a.Config.Caps.MaxModelRequestsPerTurn {
		t.Fatalf("reason %s %v after %d requests", reason, extra, len(f.messages))
	}
}

// Older bench harnesses and play keep ending the turn on a cut reply.
func TestReplyCutEndsTheTurnWithoutTheNotice(t *testing.T) {
	cfg, err := harness.Load("0.2.2-dev")
	if err != nil || cfg.ReplyCutNotice {
		t.Fatalf("0.2.2-dev: %v %v", cfg.ReplyCutNotice, err)
	}
	if play, _ := harness.LoadDefault(); play.ReplyCutNotice {
		t.Fatal("play must not have reply_cut_notice")
	}
	f := newFakeOllama(t, func(i int) string { return []string{cutReply(2048), stopReply}[min(i, 2)-1] })
	client, err := ollama.New(f.URL, "fake:latest", cfg)
	if err != nil {
		t.Fatal(err)
	}
	a, err := agent.NewBench(context.Background(), loadABC(t), cfg, client, t.TempDir(), agent.Bench{Preset: minimal(t), Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	rules := *cfg.Bench
	rules.MaxNudges = 1
	if nudges, err := Converse(context.Background(), a, minimal(t), rules); err != nil || nudges != 1 || len(f.messages) != 2 || f.messages[1][1] != cfg.Bench.Nudge {
		t.Fatalf("nudges %d, err %v, messages %q", nudges, err, f.messages)
	}
}

// The nudge says the run's actual test state: no finished test run yet, files edited after
// the last (failing) run, or a failing last run. It never says the tests fail when no test
// run has said so.
func TestNudgeSaysTheTestState(t *testing.T) {
	f := newFakeOllama(t, func(i int) string {
		return []string{stopReply, testCall, stopReply, fixCall, stopReply, stopReply}[min(i, 6)-1]
	})
	a, rules := benchAgent(t, f.URL)
	nudges, err := Converse(context.Background(), a, minimal(t), rules)
	if err != nil || nudges != 3 || len(f.messages) != 6 {
		t.Fatalf("nudges %d, err %v, requests %d", nudges, err, len(f.messages))
	}
	if _, err := a.EndWith("done", map[string]any{"nudges": nudges}); err != nil {
		t.Fatal(err)
	}
	untested := "nudge: The tests have not run yet. Run them and keep working until they all pass."
	failing := "nudge: The tests are not passing yet. Keep working until they all pass."
	edited := "nudge: You edited files after the last test run. Run the tests again and keep working until they all pass."
	got := harnessMessages(events(t, a.RunDir))
	if len(got) != 4 || got[1] != untested || got[2] != failing || got[3] != edited {
		t.Fatalf("harness messages %q", got)
	}
	if rules.NudgeFor(true, true) != rules.NudgeUntested || rules.NudgeFor(false, false) != rules.Nudge || rules.NudgeFor(false, true) != rules.NudgeEdited {
		t.Fatal("NudgeFor")
	}
	if err := trace.CheckBenchSubmission(a.RunDir); err != nil {
		t.Fatal(err)
	}
	// A harness without the state nudges sends its one nudge in every state.
	old, _ := harness.Load("0.2.2-dev")
	if old.Bench.NudgeFor(true, false) != old.Bench.Nudge || old.Bench.NudgeFor(false, true) != old.Bench.Nudge {
		t.Fatal("0.2.2-dev must keep its one nudge")
	}
}

// thinkingReply has no tool call but writes one inside its thinking, as qwen3:14b did in
// run 20261129T002006-0df4790faba6926f.
func thinkingReply(thinking string) string {
	b, _ := json.Marshal(map[string]any{"role": "assistant", "content": "", "thinking": thinking})
	return string(b)
}

// A reply whose only tool call is inside its thinking gets the same nudge, counted the same
// way, opened by a sentence saying that call was not run. The call is never run, and a plain
// empty reply or a reply that only names a tool keeps the plain nudge.
func TestNudgeSaysTheToolCallWasInsideTheThinking(t *testing.T) {
	inThinking := thinkingReply("I should run the tests.\n<tool_call>\n{\"name\": \"run_tests\", \"arguments\": {}}\n</tool_call>")
	empty := `{"role":"assistant","content":""}`
	prose := thinkingReply("I should call run_tests next, then read_file on src/useProfile.ts.")
	f := newFakeOllama(t, func(i int) string {
		return []string{inThinking, empty, prose, stopReply}[min(i, 4)-1]
	})
	a, rules := benchAgent(t, f.URL)
	nudges, err := Converse(context.Background(), a, minimal(t), rules)
	if err != nil || nudges != 3 || len(f.messages) != 4 || a.LastTest != nil {
		t.Fatalf("nudges %d, err %v, requests %d, last test %+v", nudges, err, len(f.messages), a.LastTest)
	}
	if _, err := a.EndWith("done", map[string]any{"nudges": nudges}); err != nil {
		t.Fatal(err)
	}
	evs := events(t, a.RunDir)
	if count(evs, "tool.call") != 0 {
		t.Fatalf("tool calls %d", count(evs, "tool.call"))
	}
	untested := "nudge: The tests have not run yet. Run them and keep working until they all pass."
	opened := "nudge: Your tool call was inside your thinking, so it was not run. Call the tool outside your thinking. The tests have not run yet. Run them and keep working until they all pass."
	got := harnessMessages(evs)
	if len(got) != 4 || got[1] != opened || got[2] != untested || got[3] != untested {
		t.Fatalf("harness messages %q", got)
	}
	if err := trace.CheckBenchSubmission(a.RunDir); err != nil {
		t.Fatal(err)
	}
}

// Before 0.2.4-dev a tool call inside the thinking gets the plain nudge.
func TestThinkingCallKeepsThePlainNudgeBefore024(t *testing.T) {
	cfg, err := harness.Load("0.2.3-dev")
	if err != nil || cfg.Bench.NudgeThinkingCall != "" {
		t.Fatalf("0.2.3-dev: %q %v", cfg.Bench.NudgeThinkingCall, err)
	}
	inThinking := thinkingReply(`{"name": "run_tests", "arguments": {}}`)
	f := newFakeOllama(t, func(i int) string { return []string{inThinking, stopReply}[min(i, 2)-1] })
	client, err := ollama.New(f.URL, "fake:latest", cfg)
	if err != nil {
		t.Fatal(err)
	}
	a, err := agent.NewBench(context.Background(), loadABC(t), cfg, client, t.TempDir(), agent.Bench{Preset: minimal(t), Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	rules := *cfg.Bench
	rules.MaxNudges = 1
	if nudges, err := Converse(context.Background(), a, minimal(t), rules); err != nil || nudges != 1 || len(f.messages) != 2 || f.messages[1][1] != cfg.Bench.NudgeUntested {
		t.Fatalf("nudges %d, err %v, messages %q", nudges, err, f.messages)
	}
}
