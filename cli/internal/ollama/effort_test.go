package ollama

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/harness"
)

// The show responses of the two models with levels on Ollama 0.40.21 (scratch-effort probe).
const (
	qwen4Show  = `{"renderer":"qwen4","parser":"qwen4","capabilities":["completion","tools","thinking"],"thinking":{"values":[false,"low","medium","high","xhigh","max"],"default":"high"}}`
	gptOSSShow = `{"capabilities":["completion","tools","thinking"],"thinking":{"values":["low","medium","high"],"default":"medium"}}`
	plainShow  = `{"capabilities":["completion","tools","thinking"]}`
)

func TestParseThinkingReadsLevelsAndDefault(t *testing.T) {
	q, err := ParseThinking([]byte(qwen4Show))
	if err != nil || strings.Join(q.Levels, ",") != "off,low,medium,high,xhigh,max" || q.Default != "high" || q.Renderer != "qwen4" {
		t.Fatalf("qwen4: %+v %v", q, err)
	}
	g, err := ParseThinking([]byte(gptOSSShow))
	if err != nil || strings.Join(g.Levels, ",") != "low,medium,high" || g.Default != "medium" {
		t.Fatalf("gpt-oss: %+v %v", g, err)
	}
	p, err := ParseThinking([]byte(plainShow))
	if err != nil || len(p.Levels) != 0 || p.Default != "" {
		t.Fatalf("no thinking field: %+v %v", p, err)
	}
	off, err := ParseThinking([]byte(`{"thinking":{"values":[true,false,"off",""],"default":false}}`))
	if err != nil || strings.Join(off.Levels, ",") != "off,off" || off.Default != "off" {
		t.Fatalf("false and \"off\" are off, true and \"\" are no level: %+v %v", off, err)
	}
	if _, err := ParseThinking([]byte(`{"thinking":`)); err == nil {
		t.Fatal("malformed show JSON was read")
	}
}

func TestCheckEffortRefusesWhatTheModelCannotRun(t *testing.T) {
	q, _ := ParseThinking([]byte(qwen4Show))
	g, _ := ParseThinking([]byte(gptOSSShow))
	p, _ := ParseThinking([]byte(plainShow))
	// qwen4 without its renderer in the show response is still known by name.
	byName := Thinking{Levels: q.Levels, Default: q.Default}
	for _, c := range []struct {
		t       Thinking
		model   string
		level   string
		refused string // "" when allowed, else a word the error must have
	}{
		{q, "qwen4:35b-a3b", "off", ""},
		{q, "qwen4:35b-a3b", "low", ""},
		{q, "qwen4:35b-a3b", "high", ""},
		{q, "qwen4:35b-a3b", "xhigh", ""},
		{q, "qwen4:35b-a3b", "medium", "as \"high\""},
		{q, "qwen4:35b-a3b", "max", "as \"xhigh\""},
		{byName, "qwen4:35b-a3b", "medium", "as \"high\""},
		{byName, "qwen4:35b-a3b", "max", "as \"xhigh\""},
		{q, "qwen4:35b-a3b", "OFF", "not one of"},
		{q, "qwen4:35b-a3b", "minimal", "not one of"},
		{g, "gpt-oss:20b", "low", ""},
		{g, "gpt-oss:20b", "medium", ""},
		{g, "gpt-oss:20b", "high", ""},
		{g, "gpt-oss:20b", "off", "does not offer"},
		{g, "gpt-oss:20b", "xhigh", "does not offer"},
		{g, "gpt-oss:20b", "max", "does not offer"},
		{p, "qwen3:8b", "high", "lists no reasoning effort levels"},
		{p, "qwen3:8b", "off", "lists no reasoning effort levels"},
	} {
		err := c.t.CheckEffort(c.model, c.level)
		if c.refused == "" && err != nil {
			t.Errorf("%s %s refused: %v", c.model, c.level, err)
		}
		if c.refused != "" && (err == nil || !strings.Contains(err.Error(), c.refused)) {
			t.Errorf("%s %s: got %v, want a refusal saying %q", c.model, c.level, err, c.refused)
		}
	}
}

// requestThink is the "think" field of the JSON a client's request sends.
func requestThink(t *testing.T, c *Client) string {
	t.Helper()
	req, _, err := c.Request([]api.Message{{Role: "user", Content: "hi"}})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return string(m["think"])
}

func TestEffortRequestSendsFalseForOffAndTheLevelOtherwise(t *testing.T) {
	cfg := harness.Config{NumCtx: 4096, NumPredict: 1024}
	for level, want := range map[string]string{"off": `false`, "low": `"low"`, "medium": `"medium"`, "high": `"high"`, "xhigh": `"xhigh"`, "max": `"max"`} {
		c := &Client{Model: "m", Config: cfg, Effort: level, Think: level != "off"}
		if got := requestThink(t, c); got != want {
			t.Errorf("effort %s sends think %s, want %s", level, got, want)
		}
	}
	// Without a level the request is the one sent before levels existed: the bool, and the
	// whole request byte for byte.
	for _, think := range []bool{true, false} {
		c := &Client{Model: "m", Config: cfg, Think: think}
		req, _, err := c.Request([]api.Message{{Role: "user", Content: "hi"}})
		if err != nil {
			t.Fatal(err)
		}
		got, _ := json.Marshal(req)
		want := *req
		want.Think = &api.ThinkValue{Value: think}
		wantJSON, _ := json.Marshal(&want)
		if string(got) != string(wantJSON) || requestThink(t, c) != map[bool]string{true: "true", false: "false"}[think] {
			t.Fatalf("no effort changed the request:\n got %s\nwant %s", got, wantJSON)
		}
	}
}

func TestResolveEffortReadsTheRawShowResponse(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct{ Model string }
		json.Unmarshal(body, &req)
		asked = append(asked, r.Method+" "+r.URL.Path+" "+req.Model)
		switch req.Model {
		case "qwen4:35b-a3b":
			io.WriteString(w, qwen4Show)
		case "gpt-oss:20b":
			io.WriteString(w, gptOSSShow)
		default:
			http.Error(w, `{"error":"model not found"}`, http.StatusNotFound)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	cfg := harness.Config{NumCtx: 4096, NumPredict: 1024}

	c, _ := New(srv.URL, "qwen4:35b-a3b", cfg)
	c.Think, c.Effort = true, "off"
	if err := c.ResolveEffort(ctx); err != nil || c.Think || c.EffortDefault != "high" || c.ReplyCap() != 1024 {
		t.Fatalf("qwen4 off: think %v default %q cap %d err %v", c.Think, c.EffortDefault, c.ReplyCap(), err)
	}
	c, _ = New(srv.URL, "qwen4:35b-a3b", cfg)
	c.Effort = "xhigh"
	if err := c.ResolveEffort(ctx); err != nil || !c.Think || c.ReplyCap() != harness.ThinkReplyCap {
		t.Fatalf("qwen4 xhigh: think %v cap %d err %v", c.Think, c.ReplyCap(), err)
	}
	c, _ = New(srv.URL, "gpt-oss:20b", cfg)
	c.Think, c.Effort = true, "off"
	if err := c.ResolveEffort(ctx); err == nil || !strings.Contains(err.Error(), "does not offer") {
		t.Fatalf("gpt-oss off must be refused: %v", err)
	}
	c, _ = New(srv.URL, "missing:1b", cfg)
	c.Effort = "low"
	if err := c.ResolveEffort(ctx); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("a failed show request must fail the run: %v", err)
	}
	before := len(asked)
	c, _ = New(srv.URL, "qwen4:35b-a3b", cfg)
	c.Think = true
	if err := c.ResolveEffort(ctx); err != nil || !c.Think || c.EffortDefault != "" || len(asked) != before {
		t.Fatalf("no effort must change nothing and ask nothing: think %v asked %v err %v", c.Think, asked[before:], err)
	}
	if asked[0] != "POST /api/show qwen4:35b-a3b" {
		t.Fatalf("show request: %q", asked[0])
	}
}
