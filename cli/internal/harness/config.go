package harness

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ollama/ollama/api"
)

//go:embed configs/*.json
var configs embed.FS

type Caps struct {
	MaxTurns                int `json:"max_turns"`
	MaxModelRequestsPerTurn int `json:"max_model_requests_per_turn"`
	MaxTotalTokens          int `json:"max_total_tokens"`
	CommandTimeoutSeconds   int `json:"command_timeout_seconds"`
}
type Config struct {
	Version              string         `json:"version"`
	SystemPromptTemplate string         `json:"system_prompt_template"`
	Tools                api.Tools      `json:"tools"`
	Sampler              map[string]any `json:"sampler"`
	NumCtx               int            `json:"num_ctx"`
	NumPredict           int            `json:"num_predict"`
	Think                bool           `json:"think"` // legacy: thinking is the player's per-run choice (ThinkSetting)
	Caps                 Caps           `json:"caps"`
	ToolOutputByteCaps   map[string]int `json:"tool_output_byte_caps"`
	// LoopGuard refuses an edit_file call that repeats an earlier applied edit exactly.
	LoopGuard bool `json:"loop_guard"`
}

func LoadDefault() (Config, error) { return Load("0.1.2-dev") }

func Load(version string) (Config, error) {
	b, e := configs.ReadFile("configs/" + version + ".json")
	if e != nil {
		return Config{}, fmt.Errorf("harness %s: %w", version, e)
	}
	var c Config
	e = json.Unmarshal(b, &c)
	return c, e
}

// Overrides are the harness settings a challenge may set for itself in challenge.yaml;
// a zero value keeps the harness config's own setting.
type Overrides struct {
	ContextWindow      int // num_ctx, in tokens
	MaxRequestsPerTurn int // caps.max_model_requests_per_turn
	MaxReplyTokens     int // num_predict, in tokens
	MaxTotalTokens     int // caps.max_total_tokens, in tokens; replaces the window-scaled cap
	// Sampler replaces these sampler settings (temperature, top_k, top_p, min_p, seed) and
	// keeps the config's others; nil keeps the config's sampler.
	Sampler map[string]any
}

// ForChallenge loads the harness config a challenge pins ("TBD" means the current
// default) with the challenge's own overrides applied.
func ForChallenge(version string, o Overrides) (Config, error) {
	var c Config
	var e error
	if version == "TBD" {
		c, e = LoadDefault()
	} else {
		c, e = Load(version)
	}
	if e != nil {
		return Config{}, e
	}
	c = c.WithContextWindow(o.ContextWindow)
	if o.MaxRequestsPerTurn > 0 {
		c.Caps.MaxModelRequestsPerTurn = o.MaxRequestsPerTurn
	}
	if o.MaxReplyTokens > 0 {
		c.NumPredict = o.MaxReplyTokens
	}
	if o.MaxTotalTokens > 0 {
		c.Caps.MaxTotalTokens = o.MaxTotalTokens
	}
	if len(o.Sampler) > 0 {
		s := make(map[string]any, len(c.Sampler)+len(o.Sampler))
		for k, v := range c.Sampler {
			s[k] = v
		}
		for k, v := range o.Sampler {
			s[k] = v
		}
		c.Sampler = s
	}
	return c, nil
}

// WithContextWindow returns the config with num_ctx set to n tokens; n <= 0 keeps the
// config's own window. The run's total-token cap scales by the same factor, because every
// request resends the whole conversation, so a larger window spends tokens faster.
func (c Config) WithContextWindow(n int) Config {
	if n <= 0 || n == c.NumCtx {
		return c
	}
	if c.NumCtx > 0 {
		c.Caps.MaxTotalTokens = int(int64(c.Caps.MaxTotalTokens) * int64(n) / int64(c.NumCtx))
	}
	c.NumCtx = n
	return c
}

// Tokens formats a token count the way context windows are usually written: 65536 is
// "64K" and 15755 is "15.4K" (K = 1024 tokens); counts under 1K stay exact.
func Tokens(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d", n)
	}
	if n%1024 == 0 {
		return fmt.Sprintf("%dK", n/1024)
	}
	return fmt.Sprintf("%.1fK", float64(n)/1024)
}

// ThinkSetting is the player's thinking choice for a run: "auto" (on when the model reports
// the thinking capability; the default), "on" or "off". It is the player's call on every
// challenge, recorded in the trace and shown on the board.
type ThinkSetting string

const (
	ThinkAuto ThinkSetting = "auto"
	ThinkOn   ThinkSetting = "on"
	ThinkOff  ThinkSetting = "off"
)

// ThinkReplyCap is the reply cap (num_predict) of a run with thinking on, because thinking
// tokens count toward it; with thinking off the harness config's own cap applies.
const ThinkReplyCap = 8192

// ParseThink reads a setting as typed or saved: empty means auto; true/false are accepted.
func ParseThink(s string) (ThinkSetting, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "auto":
		return ThinkAuto, nil
	case "on", "true":
		return ThinkOn, nil
	case "off", "false":
		return ThinkOff, nil
	}
	return "", fmt.Errorf("thinking must be auto, on or off, not %q", s)
}

// Resolve decides whether thinking is on for a model with the given capabilities.
func (t ThinkSetting) Resolve(capabilities []string) (bool, error) {
	supports := false
	for _, c := range capabilities {
		if c == "thinking" {
			supports = true
		}
	}
	switch t {
	case ThinkOn:
		if !supports {
			return false, fmt.Errorf("thinking is on, but this model does not support thinking; choose another model or turn thinking off")
		}
		return true, nil
	case ThinkOff:
		return false, nil
	}
	return supports, nil
}

// Next cycles auto -> on -> off -> auto.
func (t ThinkSetting) Next() ThinkSetting {
	switch t {
	case ThinkOn:
		return ThinkOff
	case ThinkOff:
		return ThinkAuto
	}
	return ThinkOn
}

// Label describes the setting for players.
func (t ThinkSetting) Label() string {
	switch t {
	case ThinkOn:
		return "on"
	case ThinkOff:
		return "off"
	}
	return "auto (on when the model supports it)"
}
