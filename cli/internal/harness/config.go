package harness

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"sort"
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
	// EnforceContextWindow sends truncate:false and shift:false, so the engine never drops or
	// shifts old messages, and ends the run when a reply fills num_ctx (harness 0.2.1-dev on).
	EnforceContextWindow bool `json:"enforce_context_window,omitempty"`
	// ReplyCutNotice tells the model, when a reply hits the reply cap before any tool call,
	// that it ran out of tokens and must call a tool now, and lets the turn go on instead of
	// ending it as if the model had stopped (bench harness 0.2.3-dev on).
	ReplyCutNotice bool `json:"reply_cut_notice,omitempty"`
	// WorkspaceAlias, when set (harness 0.3.1-dev on, "/workspace"), is an absolute path the
	// tools read as the workspace root: "/workspace" and "/workspace/x" are the root and "x".
	// Any other absolute path, and any path that leaves the workspace, is still refused.
	WorkspaceAlias string `json:"workspace_alias,omitempty"`
	// RunRecords (harness 0.3.1-dev on) adds records that change nothing the model sees:
	// tool.result's error_kind on a failed call, and run.start's engine_managed and runner
	// on a bench run.
	RunRecords bool `json:"run_records,omitempty"`
	// ThinkReplyCap (harness 0.3.2-dev on) is the reply cap (num_predict) of a run with
	// thinking on, because thinking tokens count toward it. 0 (older harnesses) means
	// LegacyThinkReplyCap. See ThinkCap.
	ThinkReplyCap int `json:"think_reply_cap,omitempty"`
	// Bench holds the frozen rules of autonomous benchmark runs; only bench harnesses set it.
	Bench *BenchRules `json:"bench,omitempty"`
}

// BenchRules are the frozen parts of a benchmark run: every model gets the same opening
// message (a preset), the same nudge while the tests fail, and the same time limits.
type BenchRules struct {
	Presets map[string]string `json:"presets"`
	Nudge   string            `json:"nudge"`
	// NudgeUntested and NudgeEdited replace Nudge when it would not be true (bench harness
	// 0.2.3-dev on): no test run has finished yet, or files changed after the last one.
	NudgeUntested string `json:"nudge_untested,omitempty"`
	NudgeEdited   string `json:"nudge_edited,omitempty"`
	// NudgeThinkingCall opens the nudge after a reply whose only tool call was written inside
	// its thinking, which the harness does not run (bench harness 0.2.4-dev on).
	NudgeThinkingCall     string `json:"nudge_thinking_call,omitempty"`
	MaxNudges             int    `json:"max_nudges"`
	RunTimeoutSeconds     int    `json:"run_timeout_seconds"`
	RequestTimeoutSeconds int    `json:"request_timeout_seconds"`
	SamplerSource         string `json:"sampler_source"`
	// TokenCount is how the run counts its tokens for the token cap, the repair round's
	// budget and run.end's totals (bench harness 0.3.0-dev on). "" (older harnesses) adds up
	// every reply's prompt_eval_count and eval_count, so the whole conversation is counted
	// again on every request. TokenCountNew counts each prompt token once: see NewPromptTokens.
	TokenCount string `json:"token_count,omitempty"`
	// ReplyCutThinkingChars, when above 0 (bench harness 0.3.0-dev on), makes the reply-cut
	// notice after a reply that was all thinking quote the last this many characters of that
	// thinking, so the model can go on from where it was cut instead of thinking again from
	// the start (chat templates drop a reply's thinking once a user message follows it).
	ReplyCutThinkingChars int `json:"reply_cut_thinking_chars,omitempty"`
	// Repair is the repair round (bench harness 0.3.0-dev on): when attempt 1 ends in a way
	// the rules name and the server's hidden tests fail, the server writes a bug report and
	// the same conversation goes on once more to fix it. Nil on older harnesses.
	Repair *RepairRules `json:"repair,omitempty"`
	// RepeatFailure (bench harness 0.3.1-dev on) adds one sentence to a failed tool call's
	// result when the same call (tool name and arguments) has failed with the same error
	// Count times in a row. Nil on older harnesses.
	RepeatFailure *RepeatFailureRules `json:"repeat_failure,omitempty"`
	// Compaction (bench harness 0.3.2-dev on) makes room in the context window when it is
	// nearly full instead of ending the run: old tool output is dropped first, then the older
	// conversation is summarized. Nil on older harnesses, whose runs end at a full window.
	Compaction *CompactionRules `json:"compaction,omitempty"`
	// RunTimeoutOverrides (bench harness 0.3.5-dev on) gives some challenges, by id, a run
	// limit of their own in place of RunTimeoutSeconds; a challenge's run_timeout_seconds in
	// challenge.yaml comes before it (RunLimit). ForBench sets RunTimeoutSeconds to the
	// limit that applies. Nil on older harnesses, which ignore both.
	RunTimeoutOverrides map[string]int `json:"run_timeout_overrides,omitempty"`
}

// CompactionRules are the frozen settings of context compaction. The server holds the same
// values (server/bench.go) and checks every context.compact event against them.
type CompactionRules struct {
	// ThresholdPercent: before a request, the run compacts when the conversation fills this
	// percent of num_ctx (the last reply's prompt plus reply, or the estimate of the
	// messages about to be sent when that is larger).
	ThresholdPercent int `json:"threshold_percent"`
	// TargetPercent: compaction stops dropping once the estimate is under this percent.
	TargetPercent int `json:"target_percent"`
	// KeepToolResults is how many of the most recent tool results stay intact.
	KeepToolResults int `json:"keep_tool_results"`
	// MaxCompactions is how many compactions one run may make (attempt 1 and its repair
	// round together); after that a full window ends the run as before.
	MaxCompactions int `json:"max_compactions"`
	// Stub replaces a dropped tool result; {{bytes}} is the size of what it replaced.
	Stub string `json:"stub"`
	// SummaryPrompt is the request for a summary when dropping old output is not enough.
	SummaryPrompt string `json:"summary_prompt"`
	// SummaryReplyCap is the summary request's num_predict.
	SummaryReplyCap int `json:"summary_reply_cap"`
	// SummaryKeepReplies is how many of the most recent replies (each with what followed
	// it) stay intact after the summary.
	SummaryKeepReplies int `json:"summary_keep_replies"`
	// SummaryIntro opens the message that carries the summary.
	SummaryIntro string `json:"summary_intro"`
	// Notice is sent after a reply that filled the window was dropped to compact; {{window}}
	// is the window ("64K").
	Notice string `json:"notice"`
	// SummaryFirst (bench harness 0.3.4-dev on) asks for the summary before any tool output
	// is dropped, falls back to dropping tool output only when the summary fails, and then
	// sends the current contents of the files the run read or edited (the refresh). Off, the
	// fields below are absent.
	SummaryFirst bool `json:"summary_first,omitempty"`
	// RefreshPercent caps the refresh message, in tokens, at this percent of num_ctx.
	RefreshPercent int `json:"refresh_percent,omitempty"`
	// RefreshCeilingPercent caps the estimate after the refresh at this percent of num_ctx.
	RefreshCeilingPercent int `json:"refresh_ceiling_percent,omitempty"`
	// RefreshIntro opens the refresh message.
	RefreshIntro string `json:"refresh_intro,omitempty"`
	// RefreshOmitted names the files that did not fit; {{paths}} is their list.
	RefreshOmitted string `json:"refresh_omitted,omitempty"`
	// RefreshTests and RefreshTestsStale head the last run_tests output in the refresh, the
	// stale one when a file was edited after that run.
	RefreshTests      string `json:"refresh_tests,omitempty"`
	RefreshTestsStale string `json:"refresh_tests_stale,omitempty"`
}

// CompactionBytes, CompactionWindow and CompactionPaths are the placeholders of
// CompactionRules' texts.
const (
	CompactionBytes  = "{{bytes}}"
	CompactionWindow = "{{window}}"
	CompactionPaths  = "{{paths}}"
)

// OmittedText is the refresh line that names the files left out of it.
func (r CompactionRules) OmittedText(paths []string) string {
	return strings.ReplaceAll(r.RefreshOmitted, CompactionPaths, strings.Join(paths, ", "))
}

// StubText is the stub for a dropped tool result of n bytes.
func (r CompactionRules) StubText(n int) string {
	return strings.ReplaceAll(r.Stub, CompactionBytes, fmt.Sprint(n))
}

// IsStub says whether a tool result is already a stub, so that a later compaction never
// stubs a stub (and loses the size of the output it stands for).
func (r CompactionRules) IsStub(s string) bool {
	pre, post, ok := strings.Cut(r.Stub, CompactionBytes)
	if !ok || len(s) <= len(pre)+len(post) || !strings.HasPrefix(s, pre) || !strings.HasSuffix(s, post) {
		return false
	}
	for _, c := range s[len(pre) : len(s)-len(post)] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// NoticeText is the notice after a dropped window-filling reply, for a window of numCtx.
func (r CompactionRules) NoticeText(numCtx int) string {
	return strings.ReplaceAll(r.Notice, CompactionWindow, Tokens(numCtx))
}

// validCompaction: no rules, or a threshold above the target, at least one kept result and
// one compaction, a stub with its placeholder, a summary prompt, cap and intro, and a notice;
// and valid refresh settings with summary_first, none without it.
func validCompaction(r *CompactionRules) bool {
	return r == nil || r.TargetPercent > 0 && r.ThresholdPercent > r.TargetPercent && r.ThresholdPercent < 100 &&
		r.KeepToolResults >= 1 && r.MaxCompactions >= 1 && strings.Contains(r.Stub, CompactionBytes) &&
		r.SummaryPrompt != "" && r.SummaryReplyCap > 0 && r.SummaryKeepReplies >= 1 && r.SummaryIntro != "" && r.Notice != "" &&
		validRefresh(r)
}

// validRefresh: with summary_first, a refresh of 1 to 50 percent of the window, a ceiling
// above the target and below the threshold and above the refresh itself, every text, and the
// omitted line with its placeholder. Without it, no refresh setting at all.
func validRefresh(r *CompactionRules) bool {
	if !r.SummaryFirst {
		return r.RefreshPercent == 0 && r.RefreshCeilingPercent == 0 && r.RefreshIntro == "" && r.RefreshOmitted == "" &&
			r.RefreshTests == "" && r.RefreshTestsStale == ""
	}
	return r.RefreshPercent >= 1 && r.RefreshPercent <= 50 && r.RefreshCeilingPercent > r.TargetPercent &&
		r.RefreshCeilingPercent < r.ThresholdPercent && r.RefreshCeilingPercent > r.RefreshPercent &&
		r.RefreshIntro != "" && strings.Contains(r.RefreshOmitted, CompactionPaths) && r.RefreshTests != "" && r.RefreshTestsStale != ""
}

// RepeatFailureRules are the frozen texts of the repeated-failure notice. The server holds the
// same values (server/bench.go) and checks every tool result against them.
type RepeatFailureRules struct {
	// Count is how many identical failures in a row earn the notice; the notice is sent once
	// per streak, on the Count-th failure.
	Count int `json:"count"`
	// Notice is the sentence added after the error.
	Notice string `json:"notice"`
	// NoticeMissingArg replaces Notice when the error is a missing required argument; its
	// {{arg}} names that argument.
	NoticeMissingArg string `json:"notice_missing_arg"`
}

// RepeatFailureArg is the placeholder in RepeatFailureRules.NoticeMissingArg.
const RepeatFailureArg = "{{arg}}"

// Text is the notice for an error, naming missingArg when the error is a missing required
// argument ("" when it is not).
func (r RepeatFailureRules) Text(missingArg string) string {
	if missingArg != "" {
		return strings.ReplaceAll(r.NoticeMissingArg, RepeatFailureArg, missingArg)
	}
	return r.Notice
}

// RepairRules are the frozen settings of the repair round. The server holds the same values
// (server/bench.go) and builds the report from Template; the CLI only sends the report the
// server returned, so every model gets the same round.
type RepairRules struct {
	// TriggerReasons are the end reasons of attempt 1 that may earn a repair (e.g. "done");
	// a timeout, cap hit or error never does unless it is listed here.
	TriggerReasons []string `json:"trigger_reasons"`
	// RequirePublicPass: attempt 1's own final public test run must have passed in full.
	RequirePublicPass bool `json:"require_public_pass"`
	// Template is the bug report; the server puts the failing hidden tests at {{failures}}.
	Template string `json:"template"`
	// ReportMaxBytes caps the failure list in the report.
	ReportMaxBytes int `json:"report_max_bytes"`
	// WallSeconds is the repair's own wall clock budget.
	WallSeconds int `json:"wall_seconds"`
	// MaxNudges is how many nudges the repair may send while the public tests fail.
	MaxNudges int `json:"max_nudges"`
	// TokenCapPercent is the repair's token budget, in percent of the run's max_total_tokens,
	// on top of what attempt 1 used.
	TokenCapPercent int `json:"token_cap_percent"`
	// GradeWaitSeconds is how long the CLI waits for the server to grade attempt 1.
	GradeWaitSeconds int `json:"grade_wait_seconds"`
}

// Triggers says whether attempt 1's end reason may earn a repair.
func (r RepairRules) Triggers(reason string) bool {
	for _, x := range r.TriggerReasons {
		if x == reason {
			return true
		}
	}
	return false
}

// NudgeFor is the nudge for a run's test state: untested when no test run has finished, edited
// when files changed after the last one (which failed). A harness without the state nudges
// sends its one Nudge whatever the state.
func (r BenchRules) NudgeFor(untested, edited bool) string {
	switch {
	case untested && r.NudgeUntested != "":
		return r.NudgeUntested
	case edited && !untested && r.NudgeEdited != "":
		return r.NudgeEdited
	}
	return r.Nudge
}

// AfterThinkingCall is the nudge to send when the reply that ended the turn wrote its tool
// call inside its thinking: NudgeThinkingCall, then the state nudge. A harness without
// NudgeThinkingCall sends the state nudge alone.
func (r BenchRules) AfterThinkingCall(nudge string) string {
	if r.NudgeThinkingCall == "" {
		return nudge
	}
	return r.NudgeThinkingCall + " " + nudge
}

// TokenCountNew is BenchRules.TokenCount's rule that counts each prompt token once.
const TokenCountNew = "new"

// NewPromptTokens is how many of a reply's prompt tokens the TokenCountNew rule counts: the
// whole prompt for the run's first counted reply (first is true), else the part of the prompt
// beyond the previous counted reply's prompt and generated tokens (prevPrompt + prevEval),
// never below 0. The engine reports the whole prompt on every request (prompt_eval_count), so
// adding those up counts the conversation again each time; this counts what the harness added
// since (tool results, nudges, the chat template's turn markers) once. When a chat template
// drops an earlier reply's thinking, the prompt grows by less than the reply was, and the
// tokens it did add can be counted as 0: the count never goes over the true new tokens.
func NewPromptTokens(first bool, prompt, prevPrompt, prevEval int) int {
	if first {
		return prompt
	}
	return max(0, prompt-prevPrompt-prevEval)
}

// BenchVersion is the harness every benchmark run uses, whatever version its challenge pins.
// 0.2.5-dev has 0.2.4-dev's settings unchanged; it marks the runs made on the managed
// engine Ollama v0.40.21 (0.2.4-dev ran on v0.40.18), so a board can tell them apart.
// 0.3.0-dev adds the repair round (RepairRules) on the same engine, counts each prompt token
// once (TokenCount), quotes the end of a cut reply's thinking back to the model
// (ReplyCutThinkingChars), says the test files are not in the workspace, and says search
// takes plain text.
// 0.3.1-dev adds a notice when the same tool call fails the same way 3 times in a row
// (RepeatFailure), reads "/workspace/..." paths as workspace paths (WorkspaceAlias), and
// calls the task "Ticket", as the presets do, where the system prompt said "Problem".
// 0.3.2-dev raises the reply cap of a thinking run from 8,192 to 32,768 tokens
// (ThinkReplyCap) and compacts the conversation when it nearly fills the window
// (Compaction) instead of ending the run there.
// 0.3.3-dev has 0.3.2-dev's settings unchanged; it marks the runs made on the managed engine
// Ollama v0.40.22 (0.2.5-dev to 0.3.2-dev ran on v0.40.21), so a board can tell them apart.
// 0.3.4-dev compacts at 80% instead of 90%, asks for the summary first (SummaryFirst) under
// a fixed outline, drops tool output only when the summary fails, and then sends the
// current contents of the files the run read or edited, on the same engine.
// 0.3.5-dev opens with a 65,536-token window (num_ctx, and max_total_tokens scaled with it,
// so a challenge without context_window gets what one with 65,536 got on 0.3.4-dev) and
// gives some challenges a run limit of their own (RunTimeoutOverrides, and a challenge's
// run_timeout_seconds), on the same engine.
// 0.3.6-dev has 0.3.5-dev's settings unchanged but one more run limit table entry: ruby-001,
// the medium challenge, gets 1800 s (the 20/30/40 minute rule: 20 for very easy and easy,
// 30 for medium, 40 for hard and very hard), on the same engine.
// 0.3.7-dev has 0.3.6-dev's settings unchanged and marks the fixed test time limit: run_tests
// ends at command_timeout_seconds even when a process the tests started keeps running.
// 0.3.8-dev has 0.3.7-dev's settings unchanged; it marks the runs made on the managed engine
// Ollama v0.40.26 (0.3.3-dev to 0.3.7-dev ran on v0.40.22), the first pinned one that loads
// the NemoChonk (Mistral 5 Nano) models.
const BenchVersion = "0.3.8-dev"

// Preset is the opening message of a benchmark run.
type Preset struct {
	ID     string `json:"id"`
	SHA256 string `json:"prompt_sha256"`
	Text   string `json:"text"`
}

// ForBench loads the benchmark harness with a challenge's own overrides applied.
func ForBench(o Overrides) (Config, error) {
	return ForBenchVersion(BenchVersion, o)
}

// ForBenchVersion is ForBench for an earlier bench harness, such as 0.3.3-dev, with the same
// checks: tests use it to keep an older harness's behaviour pinned.
func ForBenchVersion(version string, o Overrides) (Config, error) {
	c, e := ForChallenge(version, o)
	if e != nil {
		return Config{}, e
	}
	// A request limit of 0 (bench harness 0.3.3-dev on) means none: only the run limit, and
	// the repair round's, ends a run.
	if c.Bench == nil || c.Bench.Nudge == "" || c.Bench.MaxNudges < 0 || c.Bench.RunTimeoutSeconds <= 0 || c.Bench.RequestTimeoutSeconds < 0 {
		return Config{}, fmt.Errorf("harness %s has no complete bench rules", c.Version)
	}
	if (c.Bench.TokenCount != "" && c.Bench.TokenCount != TokenCountNew) || c.Bench.ReplyCutThinkingChars < 0 {
		return Config{}, fmt.Errorf("harness %s has invalid token_count or reply_cut_thinking_chars", c.Version)
	}
	if r := c.Bench.Repair; r != nil && (len(r.TriggerReasons) == 0 || !strings.Contains(r.Template, "{{failures}}") || r.ReportMaxBytes <= 0 || r.WallSeconds <= 0 || r.MaxNudges < 0 || r.TokenCapPercent <= 0 || r.GradeWaitSeconds <= 0) {
		return Config{}, fmt.Errorf("harness %s has incomplete repair rules", c.Version)
	}
	if !validRepeat(c.Bench.RepeatFailure) {
		return Config{}, fmt.Errorf("harness %s has incomplete repeat_failure rules", c.Version)
	}
	if !validCompaction(c.Bench.Compaction) || c.ThinkReplyCap < 0 {
		return Config{}, fmt.Errorf("harness %s has incomplete compaction rules or a bad think_reply_cap", c.Version)
	}
	if !validAlias(c.WorkspaceAlias) {
		return Config{}, fmt.Errorf("harness %s has an invalid workspace_alias %q", c.Version, c.WorkspaceAlias)
	}
	if c.Bench.RunTimeoutOverrides != nil {
		for id, s := range c.Bench.RunTimeoutOverrides {
			if s <= 0 {
				return Config{}, fmt.Errorf("harness %s has an invalid run_timeout_overrides entry for %s", c.Version, id)
			}
		}
		c.Bench.RunTimeoutSeconds = c.Bench.RunLimit(o.ID, o.RunTimeoutSeconds)
	}
	return c, nil
}

// RunLimit is the run limit, in seconds, of a run of challenge id whose challenge.yaml sets
// run_timeout_seconds to own (0 when it does not): own, else the harness's entry for id,
// else RunTimeoutSeconds. A harness without RunTimeoutOverrides (before 0.3.5-dev) always
// has RunTimeoutSeconds.
func (r BenchRules) RunLimit(id string, own int) int {
	if r.RunTimeoutOverrides == nil {
		return r.RunTimeoutSeconds
	}
	if own > 0 {
		return own
	}
	if s, ok := r.RunTimeoutOverrides[id]; ok {
		return s
	}
	return r.RunTimeoutSeconds
}

// validRepeat: no rules, or a count of at least 2 and both notices, the missing-argument one
// with its placeholder.
func validRepeat(r *RepeatFailureRules) bool {
	return r == nil || r.Count >= 2 && r.Notice != "" && strings.Contains(r.NoticeMissingArg, RepeatFailureArg)
}

// validAlias: no alias, or one clean absolute directory ("/workspace", not "/workspace/").
func validAlias(alias string) bool {
	return alias == "" || strings.HasPrefix(alias, "/") && len(alias) > 1 && !strings.HasSuffix(alias, "/") && path.Clean(alias) == alias
}

// ResolvePreset turns --preset into the opening message: a preset name from the bench
// rules, or the path of a text file whose trimmed contents become a "custom" preset.
func (r BenchRules) ResolvePreset(arg string, readFile func(string) ([]byte, error)) (Preset, error) {
	var p Preset
	if text, ok := r.Presets[arg]; ok {
		p = Preset{ID: arg, Text: text}
	} else {
		if arg == "" || !strings.ContainsAny(arg, `/\.`) {
			names := make([]string, 0, len(r.Presets))
			for name := range r.Presets {
				names = append(names, name)
			}
			sort.Strings(names)
			return Preset{}, fmt.Errorf("preset must be %s, or the path of a text file; not %q", strings.Join(names, ", "), arg)
		}
		b, e := readFile(arg)
		if e != nil {
			return Preset{}, fmt.Errorf("read preset: %w", e)
		}
		p = Preset{ID: "custom", Text: strings.TrimSpace(string(b))}
		if p.Text == "" {
			return Preset{}, fmt.Errorf("preset file %s is empty", arg)
		}
	}
	sum := sha256.Sum256([]byte(p.Text))
	p.SHA256 = hex.EncodeToString(sum[:])
	return p, nil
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
	// ID and RunTimeoutSeconds (challenge.yaml run_timeout_seconds) pick a bench run's limit
	// on a harness with run_timeout_overrides (BenchRules.RunLimit); older harnesses ignore them.
	ID                string
	RunTimeoutSeconds int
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

// ThinkReplyCap is the reply cap (num_predict) of a run with thinking on under a harness
// without its own think_reply_cap (every harness before 0.3.2-dev), because thinking tokens
// count toward it; with thinking off the harness config's own cap applies.
const ThinkReplyCap = 8192

// ThinkCap is the config's reply cap for a run with thinking on: its think_reply_cap, or
// ThinkReplyCap when it has none.
func (c Config) ThinkCap() int {
	if c.ThinkReplyCap > 0 {
		return c.ThinkReplyCap
	}
	return ThinkReplyCap
}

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
