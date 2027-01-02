package ollama

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/ollama/ollama/api"
	"io"
	"modelpuddle.com/puddle/internal/harness"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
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

// ToolCallParseError reports whether a chat error is the engine failing to parse the
// model's own tool call. The engine's tool-call parser buffers the call, and when the
// model writes it malformed it ends the stream with the parser's error instead of the
// call; the raw call text never reaches the client. Only errors the engine sent count
// (see engineMessage), and only these:
//   - Ollama's XML parser (qwen3-coder, qwen3.5, glm-4.6): encoding/xml's message ("XML
//     syntax error on line 3: element <function> closed by </parameter>", "... unexpected
//     EOF").
//   - Ollama's Qwen3-Coder parser (qwen3-coder, nemotron-cascade-2, model/parsers/qwen3coder.go,
//     parseToolCall): a <tool_call> block that holds no XML element at all, such as a call
//     written as JSON ({"name": ..., "arguments": ...}) or an empty block. The parser hands the
//     block to encoding/xml, which finds no element and returns io.EOF, and the engine sends
//     that error's text as the stream's last line ({"error":"EOF"}, logged as "qwen tool call
//     parsing failed" error=EOF). The client turns that line into a new error with the bare
//     text "EOF". A dropped connection never has that text: net/http wraps a failure before
//     the reply ("Post \"http://...\": EOF"), a stream cut mid-body is "unexpected EOF" or a
//     net error, and bufio.Scanner never returns io.EOF itself. So it counts only exactly, only
//     as a stream's last line (an error status "EOF" before any reply can be the engine
//     failing to read its own files), and never as io.EOF itself.
//   - The same parser, also used for qwen3.5 and qwen4, on a <tool_call> block whose first XML
//     element is not <function>: encoding/xml's "expected element type <function> but have
//     <tool>". Only that parser reads a <function> element, and it is matched whole.
//   - Ollama's Ministral parser ([TOOL_CALLS]name[ARGS]{...}): a call to a tool the request
//     does not have ("tool 'create_directory' not found"), or arguments that are not JSON,
//     sent as encoding/json's bare message ("invalid character 'o' looking for beginning of
//     object key string"). The engine's own JSON failures (its runner's replies) carry a
//     prefix ("error unmarshalling llama-server response: ..."), and a bare JSON message
//     counts only as a stream's last line: an error status before any reply can also be
//     the engine failing to tokenize the prompt.
//   - Ollama's harmony parser (gpt-oss): arguments that are not JSON, as "error parsing tool
//     call: raw='{...}', err=invalid character '\t' in string literal" (harmony/
//     harmonyparser.go). The prefix is the parser's own, so it counts however it came.
//   - Ollama's GLM parser (glm-4.7 and flint, model/parsers/glm46.go): a call whose
//     <arg_key> and <arg_value> tags do not pair up ("mismatched arg_key and arg_value
//     counts: 0 keys, 1 values"), that names no tool or a tool the request does not have,
//     that has an empty argument name or leaves out a required argument, and any of these
//     or an XML error in a call cut off by the end of the reply ("incomplete GLM tool call:
//     ...").
//   - Ollama's Gemma 4 parser (gemma4, model/parsers/gemma4.go, engine v0.40.19 on, which ends
//     the stream with the error where older engines dropped the call): arguments it cannot
//     read even after its repair ("invalid arguments in call to tool \"edit_file\": invalid
//     character 'x' after object key:value pair" and, on the next line, "repair failed to
//     produce valid JSON arguments"), or a call with no "call:" prefix or no '{'. Each is
//     matched whole and is the parser's own, so it counts however it came.
//   - The engine's llama-server runner (llm/llama_server.go, accumulatedToolCalls; the same
//     message in engines v0.40.18, v0.40.21 and v0.40.22): llama-server streams each call's
//     arguments as text, and once the reply is done the runner reads them as JSON; when the model's
//     arguments are not JSON it ends the stream with "llama-server returned invalid tool call
//     arguments for \"edit_file\": unexpected end of JSON input" (a call cut off by the
//     reply cap or the full window) or encoding/json's "invalid character ..." message. The runner reads the arguments only
//     after llama-server finished the reply (a finish_reason), so a dropped connection or a
//     crashed runner never gets here. Matched whole, with only encoding/json's syntax
//     messages after the name, so it counts however it came.
//   - Ollama's NemoChonk parser (nemochonk, model/parsers/nemochonk.go, engine v0.40.26): a
//     call cut off by the end of the reply, such as one that ran into the reply cap
//     ("nemochonk: the response ended inside a tool call"). The parser says so only once the
//     model's reply is done, so a dropped connection or a crashed runner never gets here. Its
//     other messages are the Ministral parser's above.
//   - Ollama's Glimmer parser (muse-glimmer and muse-glimmer-1.5, model/parsers/glimmer.go, engine
//     v0.40.22): a call that names no tool or a tool the request does not have, or whose
//     <atem:function_calls> markup is broken or cut off ("parse Glimmer call to edit_file:
//     missing ATEM function_calls wrapper"). Each is matched whole and is the parser's own, so
//     it counts however it came.
//   - Ollama's Inkling 2 parser (inkling, model/parsers/inkling2.go, engines v0.40.22 and
//     v0.40.26): a call that is not the JSON object it must be ("invalid Inkling2 tool call:
//     invalid character ..."), or whose name is missing or not the one in its header. The
//     prefix is the parser's own, so it counts however it came.
func ToolCallParseError(err error) bool {
	msg, streamed, ok := engineMessage(err)
	if !ok {
		return false
	}
	return strings.Contains(msg, "XML syntax error") || unknownToolMessage.MatchString(msg) || streamed && strings.HasPrefix(msg, "invalid character '") ||
		strings.HasPrefix(msg, harmonyCallPrefix) || glmCallMessage.MatchString(msg) || gemma4CallMessage.MatchString(msg) ||
		llamaServerCallMessage.MatchString(msg) || streamed && msg == "EOF" && !errors.Is(err, io.EOF) ||
		wrongElementMessage.MatchString(msg) || msg == nemoChonkCutCall || glimmerCallMessage.MatchString(msg) || inkling2CallMessage.MatchString(msg)
}

// CutCall is what a ToolCallParseError says about whether the reply ended inside the call.
type CutCall int

const (
	// CallUnreadable: the message says nothing about the reply's end.
	CallUnreadable CutCall = iota
	// CallMaybeCut: a reply that ends inside a call gives this message, but so does a call
	// the model finished and got wrong.
	CallMaybeCut
	// CallCut: only a reply that ends inside a call gives this message.
	CallCut
)

// ToolCallCut reports whether a ToolCallParseError is of a call the end of the reply cut
// off, and the tool that was being called ("" when the message does not name it). No message
// says why the reply ended (the reply cap, the full window or the model itself).
//   - NemoChonk's message is given only for that.
//   - llama-server's arguments that are JSON as far as they go ("unexpected end of JSON
//     input") are cut; those with an invalid character are not.
//   - The GLM parser's "incomplete GLM tool call" is also given for a complete call whose tags
//     do not match (flint:40b sql-002, Dec 9: 11 seconds, far from any limit).
//   - The Glimmer parser's missing function_calls wrapper can be the opening tag or the
//     closing one.
func ToolCallCut(err error) (tool string, cut CutCall) {
	msg, _, ok := engineMessage(err)
	if !ok {
		return "", CallUnreadable
	}
	if msg == nemoChonkCutCall {
		return "", CallCut
	}
	if m := llamaServerCutCall.FindStringSubmatch(msg); m != nil {
		if name, e := strconv.Unquote(m[1]); e == nil {
			tool = name
		}
		return tool, CallCut
	}
	if m := glimmerCutCall.FindStringSubmatch(msg); m != nil {
		return m[1], CallMaybeCut
	}
	if strings.HasPrefix(msg, "incomplete GLM tool call: ") {
		return "", CallMaybeCut
	}
	return "", CallUnreadable
}

// llamaServerCutCall and glimmerCutCall are the messages of llamaServerCallMessage and
// glimmerCallMessage that a call cut off by the end of the reply gives.
var (
	llamaServerCutCall = regexp.MustCompile(`^llama-server returned invalid tool call arguments for ("(?:[^"\\\n]|\\.)*"): unexpected end of JSON input$`)
	glimmerCutCall     = regexp.MustCompile(`^parse Glimmer call to (\S+): missing ATEM function_calls wrapper$`)
)

// wrongElementMessage is encoding/xml's message when the Qwen3-Coder parser's block opens with
// an element other than <function> (model/parsers/qwen3coder.go, parseToolCall).
var wrongElementMessage = regexp.MustCompile(`^expected element type <function> but have <[^<>\s]+>$`)

// nemoChonkCutCall is the NemoChonk parser's message for a call the reply's end cut off
// (model/parsers/nemochonk.go, unfinished).
const nemoChonkCutCall = "nemochonk: the response ended inside a tool call"

// glimmerCallMessage is the Glimmer parser's messages for a call it cannot take
// (model/parsers/glimmer.go, parseToolCall and parseGlimmerATEM). The names are Go-quoted (%q),
// but for the tool name after "parse Glimmer call to", which is one the request has.
var glimmerCallMessage = regexp.MustCompile(`^(?:empty Glimmer function name` +
	`|undeclared Glimmer function "(?:[^"\\\n]|\\.)*"` +
	`|parse Glimmer call to \S+: (?:missing ATEM (?:function_calls|invoke) wrapper|malformed ATEM invoke name` +
	`|malformed ATEM parameter(?: name)?|unterminated ATEM parameter "(?:[^"\\\n]|\\.)*")` +
	`|Glimmer recipient "(?:[^"\\\n]|\\.)*" does not match ATEM invoke "(?:[^"\\\n]|\\.)*")$`)

// inkling2CallMessage is the Inkling 2 parser's messages for a call it cannot take
// (model/parsers/inkling2.go, Add): encoding/json's error for the call's text, or a tool name
// that is missing or differs from the header's, both Go-quoted (%q).
var inkling2CallMessage = regexp.MustCompile(`^(?s:invalid Inkling2 tool call: .+` +
	`|missing Inkling2 tool name for header "(?:[^"\\\n]|\\.)*"` +
	`|invalid Inkling2 tool name "(?:[^"\\\n]|\\.)*" for header "(?:[^"\\\n]|\\.)*")$`)

// llamaServerCallMessage is the llama-server runner's message for a call whose arguments are
// not JSON (llm/llama_server.go, accumulatedToolCalls: fmt.Errorf("llama-server returned
// invalid tool call arguments for %q: %w", name, err)). The tool name is Go-quoted (%q), and
// the error is encoding/json's syntax error: "unexpected end of JSON input" for arguments
// cut short, "invalid character 'x' ..." for any other malformed text. Anything else after
// the name is not the model's JSON and does not count.
var llamaServerCallMessage = regexp.MustCompile(`^llama-server returned invalid tool call arguments for "(?:[^"\\\n]|\\.)*": ` +
	`(?:unexpected end of JSON input|invalid character '(?:[^'\n]+|\\')' [^\n]+)$`)

// gemma4CallMessage is the Gemma 4 parser's messages for a call it cannot take
// (model/parsers/gemma4.go, parseGemma4ToolCall): the tool name is Go-quoted (%q), and the
// arguments error joins encoding/json's error and the repair's with a newline (errors.Join).
var gemma4CallMessage = regexp.MustCompile(`^(?s:invalid arguments in call to tool "(?:[^"\\\n]|\\.)*": .+\nrepair failed to produce valid JSON arguments` +
	`|expected 'call:' prefix` +
	`|expected '\{' in tool call)$`)

// harmonyCallPrefix opens the harmony parser's message for tool-call arguments that are
// not JSON (harmony/harmonyparser.go, HarmonyMessageHandler.Add).
const harmonyCallPrefix = "error parsing tool call: raw='"

// glmCallMessage is the GLM parser's messages for a call it cannot take
// (model/parsers/glm46.go: parseGLM46ToolCall, validateFinalGLM46ToolCall, and Add's
// "incomplete GLM tool call" for a call the reply's end cut off). Each is matched whole.
var glmCallMessage = regexp.MustCompile(`^(?s:incomplete GLM tool call: .+` +
	`|mismatched arg_key and arg_value counts: \d+ keys, \d+ values` +
	`|tool ".*" is not declared` +
	`|required argument ".*" is missing for tool ".*"` +
	`|empty function name` +
	`|empty argument name)$`)

// unknownToolMessage is the Ministral parser's message for a call to a tool that is not in
// the request (model/parsers/ministral.go, toolByName).
var unknownToolMessage = regexp.MustCompile(`^tool '[^']*' not found$`)

// engineMessage is the message of a chat error the engine sent itself, and whether it came
// as the last line of a stream already under way. The api client returns such a line as
// a plain error with the engine's text, and an error status (sent when nothing was
// streamed yet) as api.StatusError. A reply line the client itself cannot decode comes
// back as encoding/json's own error types, which are never the engine's message even when
// their text is the same, or as the ordered map's message for tool arguments of the wrong
// shape ("Value looks like object, but can't find closing '}' symbol"). The client decodes
// only lines that already parsed as JSON, so none of those has a JSON syntax message; a
// failed connection comes back as a net error. The matches above take none of them.
func engineMessage(err error) (msg string, streamed, ok bool) {
	if err == nil {
		return "", false, false
	}
	var status api.StatusError
	if errors.As(err, &status) {
		return status.ErrorMessage, false, true
	}
	var syntax *json.SyntaxError
	var typ *json.UnmarshalTypeError
	if errors.As(err, &syntax) || errors.As(err, &typ) {
		return "", false, false
	}
	return err.Error(), true, true
}

// RepeatAborted says the engine stopped a reply because the same token came too many times in a
// row ("prediction aborted, token repeat limit reached"). The reply is lost.
func RepeatAborted(err error) bool {
	msg, _, ok := engineMessage(err)
	return ok && strings.Contains(msg, "token repeat limit reached")
}

// PromptTooLong says the engine refused a request because the prompt alone does not fit the
// context window. With shift:false Ollama answers HTTP 400 "the prompt is longer than the
// context length currently available to the model; ..." (llm/llama_server.go, v0.40.18, v0.40.21
// and v0.40.22).
func PromptTooLong(err error) bool {
	return err != nil && strings.Contains(err.Error(), "the prompt is longer than the context length")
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
	// ThinkingSeen is set by a benchmark run when a reply carries thinking text although
	// Think is false (a model can think whatever the request says); the run then counts as
	// a thinking run, with the thinking reply cap from then on.
	ThinkingSeen bool
	// Effort is the run's reasoning effort level (puddle bench --think-effort, one of
	// EffortLevels), "" to leave the model's default; ResolveEffort checks it and
	// EffortDefault is then the model's own default level. With an Effort, requests send
	// EffortValue(Effort) as think instead of the bool.
	Effort, EffortDefault string
	// URL is the engine's base URL (New), for the show request the api client cannot read
	// (FetchThinking); FetchThinking, when set, replaces that request (tests).
	URL           string
	FetchThinking func(ctx context.Context, model string) (Thinking, error)
}

func New(raw, model string, c harness.Config) (*Client, error) {
	u, e := url.Parse(raw)
	if e != nil {
		return nil, e
	}
	return &Client{API: api.NewClient(u, http.DefaultClient), Model: model, Config: c, URL: raw}, nil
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

// Loaded is the client's model as the engine holds it in memory (GET /api/ps): Size is the
// whole loaded footprint in bytes (weights, KV cache for ContextLength tokens and runtime
// buffers), SizeVRAM the part of it in GPU memory.
type Loaded struct {
	Size, SizeVRAM int64
	ContextLength  int
	Quant          string
	// Runner is the engine's runner for the model ("llamacpp", "ollama", ...), "" when the
	// engine does not say.
	Runner string
}

// psModel is one model of GET /api/ps, read straight from the JSON: the api package this
// build bundles has no runner field, which newer engines send.
type psModel struct {
	Name          string `json:"name"`
	Model         string `json:"model"`
	Size          int64  `json:"size"`
	SizeVRAM      int64  `json:"size_vram"`
	ContextLength int    `json:"context_length"`
	Details       struct {
		QuantizationLevel string `json:"quantization_level"`
	} `json:"details"`
	Runner string `json:"runner"`
}

// LoadedMemory reports the client's model from GET /api/ps; ok is false while the engine
// does not hold it.
func (c *Client) LoadedMemory(ctx context.Context) (Loaded, bool, error) {
	models, e := c.listRunning(ctx)
	if e != nil {
		return Loaded{}, false, e
	}
	for _, m := range models {
		if m.Name == c.Model || m.Model == c.Model || m.Name == c.Model+":latest" {
			return Loaded{Size: m.Size, SizeVRAM: m.SizeVRAM, ContextLength: m.ContextLength, Quant: m.Details.QuantizationLevel, Runner: m.Runner}, true, nil
		}
	}
	return Loaded{}, false, nil
}

// listRunning is GET /api/ps at the client's URL, or through the api client (which drops
// the runner) for a client made without one.
func (c *Client) listRunning(ctx context.Context) ([]psModel, error) {
	if c.URL == "" {
		ps, e := c.API.ListRunning(ctx)
		if e != nil {
			return nil, e
		}
		out := make([]psModel, len(ps.Models))
		for i, m := range ps.Models {
			out[i] = psModel{Name: m.Name, Model: m.Model, Size: m.Size, SizeVRAM: m.SizeVRAM, ContextLength: m.ContextLength}
			out[i].Details.QuantizationLevel = m.Details.QuantizationLevel
		}
		return out, nil
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.URL, "/")+"/api/ps", nil)
	if e != nil {
		return nil, e
	}
	resp, e := http.DefaultClient.Do(req)
	if e != nil {
		return nil, e
	}
	defer resp.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if e != nil {
		return nil, e
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ps: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var ps struct {
		Models []psModel `json:"models"`
	}
	if e := json.Unmarshal(raw, &ps); e != nil {
		return nil, e
	}
	return ps.Models, nil
}

// EngineVersion is the connected engine's version from GET /api/version, managed or the
// player's own Ollama, or nil when the engine does not report one.
func (c *Client) EngineVersion(ctx context.Context) any {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	v, e := c.API.Version(ctx)
	if e != nil {
		return nil
	}
	return nullable(v)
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
// the harness's think cap (Config.ThinkCap) when thinking is on (or was seen, see
// ThinkingSeen).
func (c *Client) ReplyCap() int {
	if think := c.Config.ThinkCap(); (c.Think || c.ThinkingSeen) && c.Config.NumPredict < think {
		return think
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

// thinkValue is the request's think: the bool Think, or the level's EffortValue when the run
// has an Effort.
func (c *Client) thinkValue() *api.ThinkValue {
	if c.Effort != "" {
		return &api.ThinkValue{Value: EffortValue(c.Effort)}
	}
	return &api.ThinkValue{Value: c.Think}
}

func (c *Client) Request(messages []api.Message) (*api.ChatRequest, string, error) {
	return c.request(messages, c.Config.Tools, c.ReplyCap())
}

// SummaryRequest is a context compaction's summary request (bench harness 0.3.2-dev on): the
// run's sampler, window and thinking, no tools, and its own reply cap.
func (c *Client) SummaryRequest(messages []api.Message, replyCap int) (*api.ChatRequest, string, error) {
	return c.request(messages, nil, replyCap)
}

// RequestWithCap is Request with a reply cap of its own. Its prompt starts like the one before
// it, so the engine reads only what is new. The engine puts the tools at the front of the
// prompt, so a request without them, as SummaryRequest is, has to be read from the start.
func (c *Client) RequestWithCap(messages []api.Message, replyCap int) (*api.ChatRequest, string, error) {
	return c.request(messages, c.Config.Tools, replyCap)
}

func (c *Client) request(messages []api.Message, tools api.Tools, replyCap int) (*api.ChatRequest, string, error) {
	opts := map[string]any{}
	for k, v := range c.EffectiveSampler() {
		opts[k] = v
	}
	opts["num_ctx"] = c.Config.NumCtx
	opts["num_predict"] = replyCap
	stream := true
	req := &api.ChatRequest{Model: c.Model, Messages: messages, Stream: &stream, Tools: tools, Options: opts, Think: c.thinkValue()}
	if c.Config.EnforceContextWindow {
		// The engine must neither drop old messages nor shift the window mid-reply: a full
		// window ends the run instead (see agent.ErrContextFull).
		off := false
		req.Truncate, req.Shift = &off, &off
	}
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
