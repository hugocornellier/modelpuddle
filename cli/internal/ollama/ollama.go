package ollama

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/harness"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const UnavailableMessage = "Puddle cannot reach the selected model source. Run puddle setup to reconnect or choose another source."

func FriendlyError(err error) error {
	var networkError net.Error
	if errors.As(err, &networkError) || errors.Is(err, context.DeadlineExceeded) {
		return errors.New(UnavailableMessage)
	}
	return err
}

// ErrThinkingNotDisabled is a model that thinks with thinking off: gpt-oss style models
// cannot turn it off, and the server refuses a benchmark run whose replies carry thinking
// text with think false.
var ErrThinkingNotDisabled = errors.New("the model cannot disable thinking")

// ThinkingAlwaysOn reports a model whose thinking Ollama cannot turn off, from its show
// reply: a thinking model that Ollama runs with the harmony parser (gpt-oss), whose
// reasoning is low, medium or high but never none. A reply without capabilities says
// nothing.
func ThinkingAlwaysOn(show *api.ShowResponse) bool {
	thinks := false
	for _, c := range show.Capabilities {
		thinks = thinks || c == "thinking"
	}
	family := show.Details.Family
	return thinks && (family == "gptoss" || family == "gpt-oss") && strings.Contains(show.Template, "<|start|>") && strings.Contains(show.Template, "<|end|>")
}

type Client struct {
	API    *api.Client
	Model  string
	Config harness.Config
	// Setting is the player's thinking choice ("" means auto); Think is the effective value
	// once ResolveThink has seen the model's Capabilities (from Identity).
	Setting      harness.ThinkSetting
	Think        bool
	Capabilities []string
	// Parameters is the model's own parameter block from the show request (Identity).
	Parameters string
	// Sampler, when set, replaces the harness config's sampler (benchmark runs use the
	// model's shipped defaults plus the run's seed).
	Sampler map[string]any
	// StopOnThinking ends a reply at its first thinking text while Think is off, with
	// ErrThinkingNotDisabled (benchmark runs, which the server would refuse).
	StopOnThinking bool
}

func New(raw, model string, c harness.Config) (*Client, error) {
	u, e := url.Parse(raw)
	if e != nil {
		return nil, e
	}
	return &Client{API: api.NewClient(u, http.DefaultClient), Model: model, Config: c}, nil
}
func (c *Client) Identity(ctx context.Context) (map[string]any, error) {
	list, e := c.API.List(ctx)
	if e != nil {
		return nil, e
	}
	show, e := c.API.Show(ctx, &api.ShowRequest{Model: c.Model})
	if e != nil {
		return nil, e
	}
	var templateHash any
	if show.Template != "" {
		sum := sha256.Sum256([]byte(show.Template))
		templateHash = hex.EncodeToString(sum[:])
	}
	var capabilities any
	if show.Capabilities != nil {
		capabilities = show.Capabilities
	}
	c.Parameters = show.Parameters
	c.Capabilities = nil
	for _, capability := range show.Capabilities {
		c.Capabilities = append(c.Capabilities, string(capability))
	}
	identity := map[string]any{"name": c.Model, "digest": nil, "size_bytes": nil, "quantization_level": nullable(show.Details.QuantizationLevel), "parameter_size": nullable(show.Details.ParameterSize), "family": nullable(show.Details.Family), "capabilities": capabilities, "chat_template_sha256": templateHash, "total_params": nil, "active_params": nil}
	if total, active, ok := Params(show); ok {
		identity["total_params"], identity["active_params"] = total, active
	}
	for _, m := range list.Models {
		if m.Name == c.Model || m.Model == c.Model || m.Name == c.Model+":latest" {
			identity["digest"] = m.Digest
			identity["size_bytes"] = m.Size
			break
		}
	}
	return identity, nil
}

// ResolveThink fixes the run's effective thinking from the player's setting and the
// model's capabilities; Identity must have run first.
func (c *Client) ResolveThink() error {
	setting := c.Setting
	if setting == "" {
		setting = harness.ThinkAuto
	}
	on, e := setting.Resolve(c.Capabilities)
	c.Think = on
	return e
}

// ReplyCap is the num_predict of this run's requests: the harness cap, raised to
// harness.ThinkReplyCap when thinking is on.
func (c *Client) ReplyCap() int {
	if c.Think && c.Config.NumPredict < harness.ThinkReplyCap {
		return harness.ThinkReplyCap
	}
	return c.Config.NumPredict
}
func (c *Client) ResetCache(ctx context.Context) error {
	stream := false
	zero := api.Duration{}
	return c.API.Generate(ctx, &api.GenerateRequest{Model: c.Model, Prompt: "", Stream: &stream, KeepAlive: &zero}, func(api.GenerateResponse) error { return nil })
}

// EffectiveSampler is the sampler sent with every request: the override when set, else the
// harness config's.
func (c *Client) EffectiveSampler() map[string]any {
	if c.Sampler != nil {
		return c.Sampler
	}
	return c.Config.Sampler
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
func (c *Client) Request(messages []api.Message) (*api.ChatRequest, string, error) {
	opts := map[string]any{}
	for k, v := range c.EffectiveSampler() {
		opts[k] = v
	}
	opts["num_ctx"] = c.Config.NumCtx
	opts["num_predict"] = c.ReplyCap()
	stream := true
	req := &api.ChatRequest{Model: c.Model, Messages: messages, Stream: &stream, Tools: c.Config.Tools, Options: opts, Think: &api.ThinkValue{Value: c.Think}}
	b, e := json.Marshal(req)
	return req, string(b), e
}
func (c *Client) Chat(ctx context.Context, req *api.ChatRequest, onText func(string)) (api.ChatResponse, time.Duration, int, error) {
	start := time.Now()
	var last api.ChatResponse
	msg := api.Message{Role: "assistant"}
	chunks := 0
	e := c.API.Chat(ctx, req, func(r api.ChatResponse) error {
		chunks++
		if r.Message.Content != "" {
			msg.Content += r.Message.Content
			if onText != nil {
				onText(r.Message.Content)
			}
		}
		msg.Thinking += r.Message.Thinking
		if c.StopOnThinking && !c.Think && r.Message.Thinking != "" {
			return fmt.Errorf("%w: a reply carried thinking text with thinking off", ErrThinkingNotDisabled)
		}
		if len(r.Message.ToolCalls) > 0 {
			msg.ToolCalls = append(msg.ToolCalls, r.Message.ToolCalls...)
		}
		if r.Done {
			last = r
		}
		return nil
	})
	if e != nil {
		last.Message = msg
		return last, time.Since(start), chunks, e
	}
	if !last.Done {
		last.Message = msg
		return last, time.Since(start), chunks, fmt.Errorf("Ollama stream ended without done")
	}
	last.Message = msg
	return last, time.Since(start), chunks, nil
}
