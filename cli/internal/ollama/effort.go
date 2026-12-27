package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// EffortLevels are the reasoning effort levels puddle bench --think-effort takes, the same set
// the server accepts in run.start think_effort. A model offers some of them (Thinking).
var EffortLevels = []string{"off", "low", "medium", "high", "xhigh", "max"}

// KnownEffort reports whether level is one of EffortLevels.
func KnownEffort(level string) bool {
	for _, l := range EffortLevels {
		if l == level {
			return true
		}
	}
	return false
}

// Thinking is a model's reasoning effort levels as the engine's show request lists them in
// "thinking" ({"values":[false,"low",...],"default":"high"}, Ollama 0.40.21 on). The vendored
// api client does not parse that field, so FetchThinking reads the raw JSON. A false value
// (and a string "off") is the level "off"; Default is "" when the model names none.
type Thinking struct {
	Levels   []string
	Default  string
	Renderer string
}

// ParseThinking reads Thinking from a raw show response.
func ParseThinking(raw []byte) (Thinking, error) {
	var show struct {
		Thinking *struct {
			Values  []any `json:"values"`
			Default any   `json:"default"`
		} `json:"thinking"`
		Renderer string `json:"renderer"`
	}
	if e := json.Unmarshal(raw, &show); e != nil {
		return Thinking{}, fmt.Errorf("read the model's thinking levels: %w", e)
	}
	t := Thinking{Renderer: show.Renderer}
	if show.Thinking == nil {
		return t, nil
	}
	for _, v := range show.Thinking.Values {
		if level, ok := effortName(v); ok {
			t.Levels = append(t.Levels, level)
		}
	}
	if level, ok := effortName(show.Thinking.Default); ok {
		t.Default = level
	}
	return t, nil
}

// effortName is a thinking value as a level: false and "off" are "off", any other string
// is itself, and true or anything else is no level.
func effortName(v any) (string, bool) {
	switch x := v.(type) {
	case bool:
		return "off", !x
	case string:
		if x == "" {
			return "", false
		}
		return x, true
	}
	return "", false
}

// FetchThinking asks the engine at base for model's reasoning effort levels (POST /api/show).
func FetchThinking(ctx context.Context, base, model string) (Thinking, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	body, _ := json.Marshal(map[string]string{"model": model})
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/show", bytes.NewReader(body))
	if e != nil {
		return Thinking{}, e
	}
	req.Header.Set("Content-Type", "application/json")
	resp, e := http.DefaultClient.Do(req)
	if e != nil {
		return Thinking{}, e
	}
	defer resp.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if e != nil {
		return Thinking{}, e
	}
	if resp.StatusCode != http.StatusOK {
		return Thinking{}, fmt.Errorf("show %s: HTTP %d: %s", model, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return ParseThinking(raw)
}

// qwen4Aliases are the levels the qwen4 renderer takes but renders as another level
// (model/renderers/qwen4.go: medium is high, max is xhigh). A run at an alias would be a
// second copy of the other level under a different name, so they are refused.
var qwen4Aliases = map[string]string{"medium": "high", "max": "xhigh"}

// CheckEffort refuses a level the model cannot run as asked: a level ModelPuddle does not
// know, a level the model does not list, "off" for a model whose list has no false (gpt-oss
// runs false as "low"), and qwen4's aliases.
func (t Thinking) CheckEffort(model, level string) error {
	if !KnownEffort(level) {
		return fmt.Errorf("--think-effort %q is not one of %s", level, strings.Join(EffortLevels, ", "))
	}
	if len(t.Levels) == 0 {
		return fmt.Errorf("%s lists no reasoning effort levels, so --think-effort cannot be used with it", model)
	}
	listed := false
	for _, l := range t.Levels {
		listed = listed || l == level
	}
	if !listed {
		return fmt.Errorf("%s does not offer reasoning effort %q; it offers %s", model, level, strings.Join(t.Levels, ", "))
	}
	if other, alias := qwen4Aliases[level]; alias && t.qwen4(model) {
		return fmt.Errorf("%s runs reasoning effort %q as %q; run --think-effort %s instead", model, level, other, other)
	}
	return nil
}

func (t Thinking) qwen4(model string) bool {
	return t.Renderer == "qwen4" || strings.HasPrefix(strings.ToLower(model), "qwen4:") || strings.ToLower(model) == "qwen4"
}

// EffortValue is the think value a request sends for level: the bool false for "off" (the
// string "off" is not a level every engine reads as off: qwen4 renders it as high), and the
// level's name for every other level.
func EffortValue(level string) any {
	if level == "off" {
		return false
	}
	return level
}

// ResolveEffort checks the client's Effort against the model's levels and sets Think and
// EffortDefault from it. Without an Effort it changes nothing, so the run is the same as
// before the flag existed. ResolveThink must have run first.
func (c *Client) ResolveEffort(ctx context.Context) error {
	if c.Effort == "" {
		return nil
	}
	fetch := c.FetchThinking
	if fetch == nil {
		fetch = func(ctx context.Context, model string) (Thinking, error) {
			return FetchThinking(ctx, c.URL, model)
		}
	}
	t, e := fetch(ctx, c.Model)
	if e != nil {
		return e
	}
	if e = t.CheckEffort(c.Model, c.Effort); e != nil {
		return e
	}
	c.Think = c.Effort != "off"
	c.EffortDefault = t.Default
	return nil
}
