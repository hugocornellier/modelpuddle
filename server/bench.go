package main

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Benchmark runs come from `puddle bench`: every model gets the same preset prompt, no human
// messages, and N seeded runs with its own sampler defaults. They are stored on the
// "benchmark" track, the only one the site shows. Freestyle uploads are refused (410
// freestyle_closed); admin demo-submit still stores runs on the "freestyle" track.

// endRepeatAbort is the end reason of a run whose last reply the engine stopped because the model
// repeated one token (the CLI's ollama.RepeatAbort). It is graded like a timeout:
// on the patch the run had then, with no repair round.
const endRepeatAbort = "repeat_abort"

var benchEndReasons = map[string]bool{"done": true, "cap_hit": true, "timeout": true, endRepeatAbort: true}
var benchPresetIDs = map[string]bool{"minimal": true, "guided": true, "custom": true}
var hex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)

const maxPresetText = 64 * 1024

type benchCaps struct {
	MaxTurns                *int64 `json:"max_turns"`
	MaxModelRequestsPerTurn *int64 `json:"max_model_requests_per_turn"`
	MaxTotalTokens          *int64 `json:"max_total_tokens"`
	CommandTimeoutSeconds   *int64 `json:"command_timeout_seconds"`
}

// harnessBase is a harness config's own num_ctx, num_predict and caps, before a challenge's
// overrides. These numbers mirror cli/internal/harness/configs/<version>.json (checked by
// TestHarnessBasesMatchCLIConfigs); a harness version missing here cannot be benchmarked.
type harnessBase struct {
	NumCtx, NumPredict                                                  int64
	MaxTurns, MaxRequestsPerTurn, MaxTotalTokens, CommandTimeoutSeconds int64
}

var harnessBases = map[string]harnessBase{
	"0.1.0-dev": {16384, 2048, 30, 25, 400000, 120},
	"0.1.1-dev": {16384, 2048, 30, 25, 400000, 120},
	"0.1.2-dev": {16384, 2048, 30, 25, 400000, 120},
	"0.1.3-dev": {16384, 2048, 30, 25, 400000, 120},
	"0.2.0-dev": {16384, 2048, 30, 25, 400000, 120},
	"0.2.1-dev": {16384, 2048, 30, 25, 400000, 120},
	"0.2.2-dev": {16384, 2048, 30, 25, 400000, 120},
	"0.2.3-dev": {16384, 2048, 30, 25, 400000, 120},
	"0.2.4-dev": {16384, 2048, 30, 25, 400000, 120},
	"0.2.5-dev": {16384, 2048, 30, 25, 400000, 120},
	"0.3.0-dev": {16384, 2048, 30, 25, 400000, 120},
	"0.3.1-dev": {16384, 2048, 30, 25, 400000, 120},
	"0.3.2-dev": {16384, 2048, 30, 25, 400000, 120},
	"0.3.3-dev": {16384, 2048, 30, 25, 400000, 120},
	"0.3.4-dev": {16384, 2048, 30, 25, 400000, 120},
	"0.3.5-dev": {65536, 2048, 30, 25, 1600000, 120},
	"0.3.6-dev": {65536, 2048, 30, 25, 1600000, 120},
	"0.3.7-dev": {65536, 2048, 30, 25, 1600000, 120},
	"0.3.8-dev": {65536, 2048, 30, 25, 1600000, 120},
}

// contextWindowHarness is the first harness that enforces the context window: the CLI sends
// truncate:false and shift:false and ends the run cap_hit "context window full" when a reply
// fills num_ctx, so prompt plus reply fits num_ctx on every reply but that last one.
const contextWindowHarness = "0.2.1-dev"

// contextFullCap is run.end's cap when the window filled.
const contextFullCap = "context window full"

// benchRules are a bench harness's frozen conversation rules, mirroring the "bench" block of
// cli/internal/harness/configs/<version>.json (checked by TestHarnessBasesMatchCLIConfigs).
// Every bench run uses a bench harness, whatever harness its challenge pins.
type benchRules struct {
	Presets map[string]string
	Nudge   string
	// NudgeUntested and NudgeEdited are the nudges from harness 0.2.3-dev for a run with no
	// finished test run yet, or with edits after the last one; older harnesses send only Nudge.
	NudgeUntested, NudgeEdited string
	// NudgeThinkingCall, from harness 0.2.4-dev, opens a state nudge (with a space between)
	// after a reply whose only tool call was written inside its thinking.
	NudgeThinkingCall                                   string
	MaxNudges, RunTimeoutSeconds, RequestTimeoutSeconds int64
	// Repair, from harness 0.3.0-dev, is the repair round: when attempt 1 ends for one of
	// TriggerReasons (with its public tests passing when RequirePublicPass) and the hidden
	// tests fail, the server writes a bug report from Template (its {{failures}} list at most
	// ReportMaxBytes) and the CLI sends it to the model once, in the same conversation.
	Repair *repairRules
	// TokenCount, from harness 0.3.0-dev, is "new": the run's prompt_tokens count each prompt
	// token once (newPromptTokens), not every reply's whole prompt again. Older harnesses
	// leave it empty and add up prompt_eval_count.
	TokenCount string
	// ReplyCutThinkingChars, from harness 0.3.0-dev, is how many characters of a cut reply's
	// thinking the reply-cut notice quotes back to the model.
	ReplyCutThinkingChars int64
	// RepeatFailure, from harness 0.3.1-dev, is the repeated-failure notice: the Count-th
	// identical failed tool call in a row gets one sentence added to its result
	// (run_records.go checks every tool result against it).
	RepeatFailure *repeatFailureRules
	// WorkspaceAlias, from harness 0.3.1-dev, is the absolute path the tools read as the
	// workspace root (run.start workspace_alias); "" on older harnesses.
	WorkspaceAlias string
	// RunRecords, from harness 0.3.1-dev, is whether the run records error_kind on every
	// failed tool.result and engine_managed and runner in run.start (run_records.go).
	RunRecords bool
	// ThinkReplyCap, from harness 0.3.2-dev, is the reply cap of a run with thinking on (the
	// CLI config's think_reply_cap), and its run.start must report reply_cap; 0 on older
	// harnesses, which use thinkReplyCap and may leave reply_cap out.
	ThinkReplyCap int64
	// Compaction, from harness 0.3.2-dev, is context compaction (compaction.go): the run
	// makes room when the window nears full instead of ending there. Nil on older harnesses.
	Compaction *compactionRules
	// RepairStartWall, from harness 0.3.2-dev, is whether a repair upload's repair.start must
	// state the harness's repair wall_seconds (submitRepair). Older harnesses' CLIs wrote it
	// too, but the server never checked it, so their uploads are taken as before.
	RepairStartWall bool
	// RunTimeoutOverrides, from harness 0.3.5-dev, gives some challenges, by id, a run limit
	// of their own in place of RunTimeoutSeconds; a challenge's run_timeout_seconds in its
	// published challenge.yaml comes before it (runLimit). Nil on older harnesses.
	RunTimeoutOverrides map[string]int64
}

// runLimit is the run limit, in seconds, of a run of challenge id whose challenge.yaml sets
// run_timeout_seconds to own (0 when it does not), computed like the CLI's
// BenchRules.RunLimit: own, else the harness's entry for id, else RunTimeoutSeconds. A
// harness without RunTimeoutOverrides (before 0.3.5-dev) always has RunTimeoutSeconds.
func (r benchRules) runLimit(id string, own int64) int64 {
	if r.RunTimeoutOverrides == nil {
		return r.RunTimeoutSeconds
	}
	if own > 0 {
		return own
	}
	if n, ok := r.RunTimeoutOverrides[id]; ok {
		return n
	}
	return r.RunTimeoutSeconds
}

// thinkCap is the harness's reply cap with thinking on.
func (r benchRules) thinkCap() int64 {
	if r.ThinkReplyCap > 0 {
		return r.ThinkReplyCap
	}
	return thinkReplyCap
}

// tokenCountNew is the bench rule token_count "new" (the CLI's harness.TokenCountNew).
const tokenCountNew = "new"

// newPromptTokens is the CLI's harness.NewPromptTokens: a counted reply's prompt tokens that
// were not counted before. The first counted reply's whole prompt is new; after that, the
// prompt is the previous counted reply's prompt and reply plus what came since (tool results,
// nudges), so that much is new. Templates that drop earlier thinking can make it negative,
// which counts 0.
func newPromptTokens(first bool, prompt, prevPrompt, prevEval int64) int64 {
	if first {
		return prompt
	}
	return max(0, prompt-prevPrompt-prevEval)
}

// countedTokens recounts a run's prompt and reply tokens from its counted replies under
// token_count "new".
func countedTokens(replies []replyWindow) (in, out int64) {
	for i, r := range replies {
		if i == 0 {
			in += newPromptTokens(true, r.Prompt, 0, 0)
		} else {
			in += newPromptTokens(false, r.Prompt, replies[i-1].Prompt, replies[i-1].Eval)
		}
		out += r.Eval
	}
	return in, out
}

// repairRules mirror the CLI config's bench.repair block (harness.RepairRules). The CLI uses
// WallSeconds, MaxNudges, TokenCapPercent and GradeWaitSeconds for its budget; the server
// checks they match and uses the rest to decide and write the report.
type repairRules struct {
	TriggerReasons    []string `json:"trigger_reasons"`
	RequirePublicPass bool     `json:"require_public_pass"`
	Template          string   `json:"template"`
	ReportMaxBytes    int64    `json:"report_max_bytes"`
	WallSeconds       int64    `json:"wall_seconds"`
	MaxNudges         int64    `json:"max_nudges"`
	TokenCapPercent   int64    `json:"token_cap_percent"`
	GradeWaitSeconds  int64    `json:"grade_wait_seconds"`
}

// triggers is whether a run that ended for reason may get a repair round.
func (r repairRules) triggers(reason string) bool {
	for _, t := range r.TriggerReasons {
		if t == reason {
			return true
		}
	}
	return false
}

// isNudge is whether text is one of the harness's frozen nudges, or from 0.2.4-dev one of
// them after NudgeThinkingCall.
func (r benchRules) isNudge(text string) bool {
	if r.NudgeThinkingCall != "" {
		if rest, ok := strings.CutPrefix(text, r.NudgeThinkingCall+" "); ok {
			return r.isStateNudge(rest)
		}
	}
	return r.isStateNudge(text)
}

// isStateNudge is whether text is one of the harness's frozen state nudges.
func (r benchRules) isStateNudge(text string) bool {
	return text == r.Nudge || (r.NudgeUntested != "" && text == r.NudgeUntested) || (r.NudgeEdited != "" && text == r.NudgeEdited)
}

// benchRules020 are the rules of 0.2.0-dev, which 0.2.1-dev and 0.2.2-dev keep.
var benchRules020 = benchRules{
	Presets: map[string]string{
		"minimal": "Fix the issue described in the ticket. Run the tests to confirm your fix.",
		"guided":  "Read the ticket, find the relevant code, explain the root cause, apply the smallest fix, run the tests, and keep going until they pass.",
	},
	Nudge:                 "The tests are not passing yet. Keep working until they all pass.",
	MaxNudges:             3,
	RunTimeoutSeconds:     900,
	RequestTimeoutSeconds: 600,
}

// benchRules023 are the rules of 0.2.3-dev: 0.2.0-dev's, plus a nudge for each test state, so
// a nudge never says the tests fail when no test run has said so.
var benchRules023 = func() benchRules {
	r := benchRules020
	r.NudgeUntested = "The tests have not run yet. Run them and keep working until they all pass."
	r.NudgeEdited = "You edited files after the last test run. Run the tests again and keep working until they all pass."
	return r
}()

// benchRules024 are the rules of 0.2.4-dev: 0.2.3-dev's, plus a line that opens the nudge when
// the model wrote its tool call inside its thinking, where the harness does not run it.
var benchRules024 = func() benchRules {
	r := benchRules023
	r.NudgeThinkingCall = "Your tool call was inside your thinking, so it was not run. Call the tool outside your thinking."
	return r
}()

// benchRules030 are the rules of 0.3.0-dev: 0.2.4-dev's, plus the repair round, prompt
// tokens counted once (token_count "new") and cut thinking quoted back in the reply-cut
// notice (reply_cut_thinking_chars).
var benchRules030 = func() benchRules {
	r := benchRules024
	r.TokenCount = tokenCountNew
	r.ReplyCutThinkingChars = 4000
	r.Repair = &repairRules{
		TriggerReasons:    []string{"done"},
		RequirePublicPass: true,
		Template:          "A reviewer ran more tests on your work. These failed:\n{{failures}}\nFix the code so they pass. You cannot see these tests.",
		ReportMaxBytes:    2048,
		WallSeconds:       450,
		MaxNudges:         3,
		TokenCapPercent:   50,
		GradeWaitSeconds:  900,
	}
	return r
}()

// benchRules031 are the rules of 0.3.1-dev: 0.3.0-dev's, plus the repeated-failure notice,
// the /workspace alias and the run records (error_kind, engine_managed, runner).
var benchRules031 = func() benchRules {
	r := benchRules030
	r.RepeatFailure = &repeatFailureRules{
		Count:            3,
		Notice:           "This exact call has now failed 3 times in a row with the same error and will fail again, so you must change the call.",
		NoticeMissingArg: "This exact call has now failed 3 times in a row with the same error and will fail again, so you must change the call and include the {{arg}} argument.",
	}
	r.WorkspaceAlias = "/workspace"
	r.RunRecords = true
	return r
}()

// benchRules032 are the rules of 0.3.2-dev: 0.3.1-dev's, plus a thinking reply cap of 32,768
// tokens (8,192 cut a reply in about one run of three), context compaction instead of
// ending the run when the window fills, and a 20-minute run limit instead of 15: a request
// may take 800 s (a 32,768-token thinking reply at 40 tokens/s takes about 820 s) and the
// repair round 600 s, still half the run limit. The grade wait stays 900 s.
var benchRules032 = func() benchRules {
	r := benchRules031
	r.RunTimeoutSeconds = 1200
	r.RequestTimeoutSeconds = 800
	repair := *benchRules031.Repair
	repair.TriggerReasons = append([]string(nil), repair.TriggerReasons...)
	repair.WallSeconds = 600
	r.Repair = &repair
	r.RepairStartWall = true
	r.ThinkReplyCap = 32768
	r.Compaction = &compactionRules{
		ThresholdPercent:   90,
		TargetPercent:      50,
		KeepToolResults:    4,
		MaxCompactions:     4,
		Stub:               "[output dropped to save context: {{bytes}} bytes]",
		SummaryPrompt:      "The conversation is too long for the context window, so its older part will be replaced by your summary. Do not call any tools now. Write the summary you will continue from: the task, what you found in the code (files, functions, the root cause), every change you made (file and what changed), the last test results with the tests that still fail, and what is left to do.",
		SummaryReplyCap:    8192,
		SummaryKeepReplies: 2,
		SummaryIntro:       "The older part of this conversation was dropped to save context. Your summary of it:\n\n",
		Notice:             "Your last reply was cut off because the conversation filled the {{window}} context window, so it was dropped and its tool calls were not run. Older tool output was dropped to make room. Go on from where you were and keep your replies short.",
	}
	return r
}()

// benchRules033 are the rules of 0.3.3-dev: 0.3.2-dev's with no limit on a single model
// request (request_timeout_seconds 0, owner 2026-12-16): only the run limit, and the repair
// round's, ends a run, so a long reply that is still streaming is no longer cut on its own.
var benchRules033 = func() benchRules {
	r := benchRules032
	r.RequestTimeoutSeconds = 0
	return r
}()

// benchRules034 are the rules of 0.3.4-dev: 0.3.3-dev's with compaction the way Claude Code
// does it (owner, 2026-12-18): at 80% of the window instead of 90%, the summary first (the
// oldest tool results are stubbed only when the summary request would not fit), stubbing only
// when the summary fails, and then the current contents of the files the run read or edited
// in one message, within 25% of the window and with the conversation after it within 65%.
// The summary prompt and the notice say so.
var benchRules034 = func() benchRules {
	r := benchRules033
	c := *benchRules033.Compaction
	c.ThresholdPercent = 80
	c.SummaryPrompt = "The conversation is close to filling the context window, so its older part will be replaced by your summary, and you will go on from that summary. Do not call any tools now. Write the summary under these seven headings, with exact names and values:\n1. Task: what the ticket asks for, with every rule and example it gives.\n2. Code findings: each file and function that matters, what it does, and the root cause of each defect with the exact expression or line that is wrong.\n3. Changes made: every edit so far (file, function, what it was, what it is now). Write \"none\" if you have not edited anything.\n4. Test results: the last run_tests result, with the name and message of each test that still fails. Write \"not run\" if you have not run the tests.\n5. Dead ends: what you tried that did not work, so that you do not repeat it.\n6. Current step: what you were doing when this message arrived.\n7. Next steps: what is left to do, in order.\nAfter your summary you will be given the current contents of the files you read or edited, so do not copy whole files into it."
	c.SummaryIntro = "The older part of this conversation was replaced by the summary you wrote of it:\n\n"
	c.Notice = "Your last reply was cut off because the conversation filled the {{window}} context window, so it was dropped and its tool calls were not run. Room was made by shortening the older part of the conversation. Go on from where you were and keep your replies short."
	c.SummaryFirst = true
	c.RefreshPercent = 25
	c.RefreshCeilingPercent = 65
	c.RefreshIntro = "Current contents of the files you read or edited, read from the workspace just now (your edits are in them), so you do not need to read them again:"
	c.RefreshOmitted = "Not included, to save context (read them again if you need them): {{paths}}"
	c.RefreshTests = "Output of your last run_tests call:"
	c.RefreshTestsStale = "Output of your last run_tests call (you edited files after it):"
	r.Compaction = &c
	return r
}()

// benchRules035 are the rules of 0.3.5-dev: 0.3.4-dev's with a run limit of 40 minutes for
// the four challenges that need longer (owner, 2026-12-19), and a challenge's own
// run_timeout_seconds before that; every other run keeps 20 minutes. The harness also opens
// with a 65,536-token window (harnessBases), so a challenge without context_window gets what
// one with 65,536 got on 0.3.4-dev.
var benchRules035 = func() benchRules {
	r := benchRules034
	r.RunTimeoutOverrides = map[string]int64{"dart-002": 2400, "decompile-003": 2400, "go-002": 2400, "go-003": 2400}
	return r
}()

// benchRules036 are the rules of 0.3.6-dev: 0.3.5-dev's with 30 minutes for ruby-001, the
// medium challenge, under the 20/30/40 minute rule (owner, 2026-12-20): very easy and easy
// challenges 20 minutes, medium 30, hard and very hard 40. Which challenge gets what is fixed
// in this table when the harness lands; a 0.3.5-dev run of ruby-001 keeps 20 minutes.
var benchRules036 = func() benchRules {
	r := benchRules035
	r.RunTimeoutOverrides = map[string]int64{"dart-002": 2400, "decompile-003": 2400, "go-002": 2400, "go-003": 2400, "ruby-001": 1800}
	return r
}()

var benchHarnesses = map[string]benchRules{
	"0.2.0-dev": benchRules020,
	"0.2.1-dev": benchRules020,
	"0.2.2-dev": benchRules020,
	"0.2.3-dev": benchRules023,
	"0.2.4-dev": benchRules024,
	"0.2.5-dev": benchRules024,
	"0.3.0-dev": benchRules030,
	"0.3.1-dev": benchRules031,
	"0.3.2-dev": benchRules032,
	"0.3.3-dev": benchRules033,
	"0.3.4-dev": benchRules034,
	"0.3.5-dev": benchRules035,
	"0.3.6-dev": benchRules036,
	"0.3.7-dev": benchRules036, // the fixed test time limit is the CLI's; the rules are 0.3.6-dev's
	"0.3.8-dev": benchRules036, // 0.3.7-dev on engine v0.40.26
}

// benchEngines pins the engine a bench harness runs on, for the harnesses that exist to mark
// an engine change. 0.2.5-dev has 0.2.4-dev's rules; what it changes is the managed engine,
// Ollama v0.40.21 (the 0.2.4-dev runs used v0.40.18), so a 0.2.5-dev run must say it ran
// there (run.start engine_version, as the engine's /api/version gives it). The boards count a
// newer harness's run of a seed instead of an older one's (harness_floor.go), which is only
// right when the newer harness really is the newer engine. 0.3.3-dev is the same: 0.3.2-dev's
// rules on Ollama v0.40.22, so a 0.3.2-dev run on v0.40.22 and a 0.3.3-dev run on v0.40.21
// are both refused. 0.3.8-dev is 0.3.7-dev on Ollama v0.40.26 in the same way.
var benchEngines = map[string]string{
	"0.2.5-dev": "0.40.21",
	"0.3.0-dev": "0.40.21",
	"0.3.1-dev": "0.40.21",
	"0.3.2-dev": "0.40.21",
	"0.3.3-dev": "0.40.22",
	"0.3.4-dev": "0.40.22",
	"0.3.5-dev": "0.40.22",
	"0.3.6-dev": "0.40.22",
	"0.3.7-dev": "0.40.22",
	"0.3.8-dev": "0.40.26",
}

// benchPins is what a bench run must match: the challenge's own harness pin (reported as
// challenge_harness_version) and the bench harness's settings after the challenge's
// overrides, computed exactly like the CLI's harness.ForBench.
type benchPins struct {
	ChallengeHarness string
	NumCtx           int64
	NumPredict       int64
	Caps             harnessBase
	// ChallengeID and RunTimeoutSeconds (the published challenge.yaml's, 0 when absent) give
	// the run limit on a harness with RunTimeoutOverrides (benchRules.runLimit).
	ChallengeID       string
	RunTimeoutSeconds int64
}

func loadBenchPins(c config, db *sql.DB, id, benchHarness string) (benchPins, error) {
	var harness string
	var contextWindow int64
	if e := db.QueryRow("SELECT harness_version,context_window FROM challenges WHERE id=?", id).Scan(&harness, &contextWindow); e != nil {
		return benchPins{}, e
	}
	b, e := os.ReadFile(filepath.Join(c.dataDir, "challenges", id, "challenge.yaml"))
	if e != nil {
		return benchPins{}, fmt.Errorf("read published challenge.yaml: %w", e)
	}
	var maxRequests, maxReply, runTimeout int64
	for _, line := range strings.Split(string(b), "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if key != "max_requests_per_turn" && key != "max_reply_tokens" && key != "run_timeout_seconds" {
			continue
		}
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil || n < 0 {
			return benchPins{}, fmt.Errorf("invalid %s in published challenge.yaml", key)
		}
		switch key {
		case "max_requests_per_turn":
			maxRequests = n
		case "max_reply_tokens":
			maxReply = n
		default:
			runTimeout = n
		}
	}
	pins := benchPins{ChallengeHarness: harness, ChallengeID: id, RunTimeoutSeconds: runTimeout}
	base, ok := harnessBases[benchHarness]
	if !ok {
		return pins, nil
	}
	pins.Caps, pins.NumCtx, pins.NumPredict = base, base.NumCtx, base.NumPredict
	if contextWindow > 0 && contextWindow != base.NumCtx {
		if base.NumCtx > 0 {
			pins.Caps.MaxTotalTokens = base.MaxTotalTokens * contextWindow / base.NumCtx
		}
		pins.NumCtx = contextWindow
	}
	if maxRequests > 0 {
		pins.Caps.MaxRequestsPerTurn = maxRequests
	}
	if maxReply > 0 {
		pins.NumPredict = maxReply
	}
	return pins, nil
}

type benchPreset struct {
	ID     string `json:"id"`
	SHA256 string `json:"prompt_sha256"`
	Text   string `json:"text"`
}

// checkRepairRules checks run.start bench_rules.repair against the harness's repair rules:
// exactly equal on a repair harness, and absent on the others.
func checkRepairRules(s score, rules benchRules) error {
	var reported struct {
		Repair json.RawMessage `json:"repair"`
	}
	json.Unmarshal(s.Start["bench_rules"], &reported)
	if rules.Repair == nil {
		if len(reported.Repair) != 0 || s.RepairReport != "" {
			return fmt.Errorf("bench run: harness %s has no repair round", s.Harness)
		}
		return nil
	}
	var got repairRules
	dec := json.NewDecoder(bytes.NewReader(reported.Repair))
	dec.DisallowUnknownFields()
	if len(reported.Repair) == 0 || dec.Decode(&got) != nil || !reflect.DeepEqual(got, *rules.Repair) {
		return fmt.Errorf("bench run: bench_rules.repair does not match harness %s", s.Harness)
	}
	return nil
}

func startPreset(s score) (benchPreset, error) {
	var p benchPreset
	raw, ok := s.Start["preset"]
	if !ok || json.Unmarshal(raw, &p) != nil {
		return p, errors.New("bench run: run.start has no preset {id, prompt_sha256, text}")
	}
	return p, nil
}

func startInt(s score, key string) (int64, bool) {
	raw, ok := s.Start[key]
	if !ok {
		return 0, false
	}
	var n int64
	if json.Unmarshal(raw, &n) != nil {
		return 0, false
	}
	return n, true
}

// thinkReplyCap is the reply cap of a run with thinking on (the CLI's harness.ThinkReplyCap)
// up to harness 0.3.1-dev: num_predict, raised to this when it is lower. Harness 0.3.2-dev
// on sets its own (benchRules.ThinkReplyCap).
const thinkReplyCap = 8192

// validateBench checks a bench trace against the challenge's pins. Every message names the
// field that did not match, because the CLI shows it to the player.
func validateBench(s score, pins benchPins) error {
	preset, e := startPreset(s)
	if e != nil {
		return e
	}
	if !benchPresetIDs[preset.ID] {
		return fmt.Errorf("bench run: preset id %q is not minimal, guided or custom", preset.ID)
	}
	if preset.Text == "" || len(preset.Text) > maxPresetText {
		return fmt.Errorf("bench run: preset text must be 1 to %d bytes", maxPresetText)
	}
	sum := sha256.Sum256([]byte(preset.Text))
	if preset.SHA256 != hex.EncodeToString(sum[:]) {
		return errors.New("bench run: preset prompt_sha256 does not match the preset text")
	}
	rules, known := benchHarnesses[s.Harness]
	if !known {
		return fmt.Errorf("bench run: harness_version %q is not a benchmark harness the server knows", s.Harness)
	}
	if preset.ID != "custom" && preset.Text != rules.Presets[preset.ID] {
		return fmt.Errorf("bench run: preset text is not harness %s's %s preset", s.Harness, preset.ID)
	}
	if want, pinned := benchEngines[s.Harness]; pinned {
		if got := field(s.Start, "engine_version"); got != want {
			return fmt.Errorf("bench run: harness %s runs on engine %s, but engine_version is %q", s.Harness, want, got)
		}
	}
	if got := field(s.Start, "challenge_harness_version"); got != pins.ChallengeHarness {
		return fmt.Errorf("bench run: challenge_harness_version %q does not match the challenge's %q", got, pins.ChallengeHarness)
	}
	var reported struct {
		Nudge                 *string `json:"nudge"`
		NudgeUntested         string  `json:"nudge_untested"`
		NudgeEdited           string  `json:"nudge_edited"`
		NudgeThinkingCall     string  `json:"nudge_thinking_call"`
		MaxNudges             *int64  `json:"max_nudges"`
		RunTimeoutSeconds     *int64  `json:"run_timeout_seconds"`
		RequestTimeoutSeconds *int64  `json:"request_timeout_seconds"`
		TokenCount            string  `json:"token_count"`
		ReplyCutThinkingChars int64   `json:"reply_cut_thinking_chars"`
	}
	if raw, ok := s.Start["bench_rules"]; !ok || json.Unmarshal(raw, &reported) != nil || reported.Nudge == nil || *reported.Nudge != rules.Nudge || reported.NudgeUntested != rules.NudgeUntested || reported.NudgeEdited != rules.NudgeEdited || reported.NudgeThinkingCall != rules.NudgeThinkingCall || reported.MaxNudges == nil || *reported.MaxNudges != rules.MaxNudges || reported.RunTimeoutSeconds == nil || reported.RequestTimeoutSeconds == nil || *reported.RequestTimeoutSeconds != rules.RequestTimeoutSeconds {
		return fmt.Errorf("bench run: bench_rules do not match harness %s", s.Harness)
	}
	if want := rules.runLimit(pins.ChallengeID, pins.RunTimeoutSeconds); *reported.RunTimeoutSeconds != want {
		return fmt.Errorf("bench run: bench_rules do not match harness %s: run_timeout_seconds %d, but %d for this challenge", s.Harness, *reported.RunTimeoutSeconds, want)
	}
	if reported.TokenCount != rules.TokenCount || reported.ReplyCutThinkingChars != rules.ReplyCutThinkingChars {
		return fmt.Errorf("bench run: bench_rules token_count or reply_cut_thinking_chars do not match harness %s", s.Harness)
	}
	if e := checkRepairRules(s, rules); e != nil {
		return e
	}
	if e := checkRunRecords(s, rules); e != nil {
		return e
	}
	if e := checkCompaction(s, rules, pins.NumCtx); e != nil {
		return e
	}
	if rules.TokenCount == tokenCountNew {
		if in, out := countedTokens(s.Replies); s.In != in || s.Out != out {
			return fmt.Errorf("bench run: totals prompt_tokens %d and completion_tokens %d do not match the replies' counted tokens %d and %d (token_count %q)", s.In, s.Out, in, out, rules.TokenCount)
		}
	}
	if s.Turns != 0 {
		return fmt.Errorf("bench run: human_turns must be 0, got %d", s.Turns)
	}
	if len(s.UserMessages) != 0 {
		return fmt.Errorf("bench run: has %d human messages; a benchmark run has none", len(s.UserMessages))
	}
	if len(s.HumanLike) != 0 {
		return fmt.Errorf("bench run: event %q looks like human input; a benchmark run has none", s.HumanLike[0])
	}
	if s.Interrupts != 0 && s.EndReason != "timeout" {
		return errors.New("bench run: user.interrupt is allowed only in a run that ended on timeout")
	}
	if len(s.HarnessMessages) == 0 || s.HarnessMessages[0].Kind != "preset" || s.HarnessMessages[0].Text != preset.Text {
		return errors.New("bench run: the opening message is not the preset text")
	}
	if s.FirstReply != 0 && s.HarnessMessages[0].Line > s.FirstReply {
		return errors.New("bench run: the preset message must come before the first model reply")
	}
	nudges, repairNudges := s.HarnessMessages[1:], []harnessMessage(nil)
	if s.RepairReport != "" {
		// A repair upload: attempt 1's nudges, the stored report once, then the repair's.
		at := -1
		for i, m := range nudges {
			if m.Kind == "repair" {
				at = i
				break
			}
		}
		if at < 0 || nudges[at].Text != s.RepairReport {
			return errors.New("bench run: the repair round does not open with the server's report")
		}
		nudges, repairNudges = nudges[:at], nudges[at+1:]
		if int64(len(repairNudges)) > rules.Repair.MaxNudges {
			return fmt.Errorf("bench run: %d repair nudges, harness %s allows %d", len(repairNudges), s.Harness, rules.Repair.MaxNudges)
		}
	}
	if int64(len(nudges)) > rules.MaxNudges {
		return fmt.Errorf("bench run: %d nudges, harness %s allows %d", len(nudges), s.Harness, rules.MaxNudges)
	}
	for _, m := range append(append([]harnessMessage(nil), nudges...), repairNudges...) {
		if m.Kind != "nudge" || !rules.isNudge(m.Text) {
			return errors.New("bench run: a later harness message is not a frozen nudge")
		}
	}
	if n, ok := startInt(s, "num_ctx"); !ok || n != pins.NumCtx {
		return fmt.Errorf("bench run: num_ctx %s does not match the challenge's %d", rawOrMissing(s.Start["num_ctx"]), pins.NumCtx)
	}
	if n, ok := startInt(s, "num_predict"); !ok || n != pins.NumPredict {
		return fmt.Errorf("bench run: num_predict %s does not match the challenge's %d", rawOrMissing(s.Start["num_predict"]), pins.NumPredict)
	}
	var caps benchCaps
	if raw, ok := s.Start["caps"]; !ok || json.Unmarshal(raw, &caps) != nil {
		return errors.New("bench run: run.start has no caps")
	}
	for _, c := range []struct {
		name string
		got  *int64
		want int64
	}{{"max_turns", caps.MaxTurns, pins.Caps.MaxTurns}, {"max_model_requests_per_turn", caps.MaxModelRequestsPerTurn, pins.Caps.MaxRequestsPerTurn}, {"max_total_tokens", caps.MaxTotalTokens, pins.Caps.MaxTotalTokens}, {"command_timeout_seconds", caps.CommandTimeoutSeconds, pins.Caps.CommandTimeoutSeconds}} {
		if c.got == nil || *c.got != c.want {
			got := "missing"
			if c.got != nil {
				got = strconv.FormatInt(*c.got, 10)
			}
			return fmt.Errorf("bench run: caps.%s %s does not match the challenge's %d", c.name, got, c.want)
		}
	}
	seed, ok := startInt(s, "seed")
	if !ok {
		return errors.New("bench run: seed missing or not an integer")
	}
	if seed < 0 {
		return fmt.Errorf("bench run: seed %d is negative", seed)
	}
	if field(s.Start, "sampler_source") != "model-defaults" {
		return errors.New(`bench run: sampler_source must be "model-defaults"`)
	}
	var sampler map[string]json.RawMessage
	if raw, ok := s.Start["sampler"]; !ok || json.Unmarshal(raw, &sampler) != nil || len(sampler) == 0 {
		return errors.New("bench run: sampler must be a non-empty object (the model's own defaults and the seed)")
	}
	var samplerSeed int64
	if json.Unmarshal(sampler["seed"], &samplerSeed) != nil || samplerSeed != seed {
		return fmt.Errorf("bench run: sampler seed %s does not match run.start's seed %d", rawOrMissing(sampler["seed"]), seed)
	}
	for _, key := range []string{"num_ctx", "num_predict"} {
		if _, present := sampler[key]; present {
			return fmt.Errorf("bench run: sampler must not set %s (run.start reports it)", key)
		}
	}
	// The replies must fit the settings run.start reports: Ollama never evaluates a prompt
	// longer than num_ctx or a reply longer than the reply cap, and think false has no thinking.
	replyCap := pins.NumPredict
	if s.Think && replyCap < rules.thinkCap() {
		replyCap = rules.thinkCap()
	}
	if _, present := s.Start["reply_cap"]; present || rules.ThinkReplyCap > 0 {
		if n, ok := startInt(s, "reply_cap"); !ok || n != replyCap {
			return fmt.Errorf("bench run: reply_cap %s does not match %d", rawOrMissing(s.Start["reply_cap"]), replyCap)
		}
	}
	if versionLess(s.Harness, contextWindowHarness) {
		if s.MaxPromptEval > pins.NumCtx {
			return fmt.Errorf("bench run: a reply's prompt_eval_count %d is over num_ctx %d", s.MaxPromptEval, pins.NumCtx)
		}
	} else if e := checkContextWindow(s, pins.NumCtx, compactionExempt(s), rules.Compaction != nil); e != nil {
		return e
	}
	if s.MaxEval > replyCap {
		return fmt.Errorf("bench run: a reply's eval_count %d is over the reply cap %d", s.MaxEval, replyCap)
	}
	if !s.Think && s.ThinkingSeen {
		return errors.New("bench run: think is false but a reply has thinking or reasoning")
	}
	if e := checkThinkEffort(s); e != nil {
		return e
	}
	if s.Digest == "" || s.Quant == "" {
		return errors.New("bench run: model_identity needs digest and quantization_level")
	}
	return nil
}

// effortLevels are the reasoning effort levels a bench run's run.start think_effort may name
// (puddle bench --think-effort): short lowercase tokens, "off" the bool false the CLI sends.
var effortLevels = []string{"off", "low", "medium", "high", "xhigh", "max"}

// checkThinkEffort checks run.start think_effort and think_default. Both are optional strings
// (missing or "" is the model's default). A level must be one of effortLevels and match
// think_setting, which the CLI sets to it; "off" sends think false, so think is false unless
// a reply thought anyway (the CLI then records think true, as without a level); any other
// level sends a level string, so think is true.
func checkThinkEffort(s score) error {
	for _, key := range []string{"think_effort", "think_default"} {
		raw, present := s.Start[key]
		if !present {
			continue
		}
		var level string
		if json.Unmarshal(raw, &level) != nil {
			return fmt.Errorf("bench run: run.start %s must be a JSON string, not %s", key, raw)
		}
		if level != "" && !slices.Contains(effortLevels, level) {
			return fmt.Errorf("bench run: run.start %s %q is not one of %s", key, level, strings.Join(effortLevels, ", "))
		}
	}
	level := s.ThinkEffort.String
	switch {
	case level == "":
		if s.ThinkDefault.Valid {
			return errors.New("bench run: run.start think_default needs think_effort")
		}
	case s.ThinkSetting.String != level:
		return fmt.Errorf("bench run: run.start think_setting %q does not match think_effort %q", s.ThinkSetting.String, level)
	case level == "off" && s.Think && !s.ThinkingSeen:
		return errors.New("bench run: think_effort off sends think false, but run.start think is true")
	case level != "off" && !s.Think:
		return fmt.Errorf("bench run: think_effort %q sends thinking, but run.start think is false", level)
	}
	return nil
}

func rawOrMissing(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "missing"
	}
	return string(raw)
}

// benchMachine is a bench run's machine record: how busy the machine was while the model
// worked (run.end machine, from the CLI's bench.Machine) and how its quiet gate went (run.end
// quiet_gate). Both are stored as sent; these are the fields the server checks and shows.
type benchMachine struct {
	LoadMax          float64 `json:"load_max"`
	LoadMedian       float64 `json:"load_median"`
	Samples          int64   `json:"samples"`
	ForeignGPUProcs  int64   `json:"foreign_gpu_procs"`
	ForeignIdleProcs *int64  `json:"foreign_idle_procs"`
	Quiet            bool    `json:"quiet"`
	// Other programs' CPU in percent of one core, which newer CLIs judge quiet by.
	OtherCPUMax    *float64 `json:"other_cpu_max"`
	OtherCPUMedian *float64 `json:"other_cpu_median"`
}

type machineGate struct {
	WaitedMS int64  `json:"waited_ms"`
	TimedOut bool   `json:"timed_out"`
	Reason   string `json:"reason"`
}

// machineRecord is what runs.machine holds: run.end machine and quiet_gate, compacted, with
// any fields the server does not know kept.
type machineRecord struct {
	Machine   json.RawMessage `json:"machine,omitempty"`
	QuietGate json.RawMessage `json:"quiet_gate,omitempty"`
}

// benchRecord is a bench run's parsed machine record. Machine is nil when the CLI did not
// sample the machine, and Gate when it sent no quiet_gate.
type benchRecord struct {
	Machine *benchMachine
	Gate    *machineGate
	Stored  string
}

// quiet is machine_quiet: NULL without a machine record, otherwise whether the machine was
// quiet and the run did not start after the quiet gate timed out.
func (r benchRecord) quiet() any {
	if r.Machine == nil {
		return nil
	}
	return r.Machine.Quiet && (r.Gate == nil || !r.Gate.TimedOut)
}

const maxMachineRecord = 4096

// checkContextWindow is the window rule of harness 0.2.1-dev on: prompt plus reply is at most
// num_ctx on every reply. The one exception is the last reply of a run that ended cap_hit
// "context window full" (the CLI ends the run on it), and no tool result may follow it, since
// the CLI does not run that reply's tool calls. From harness 0.3.2-dev (compacting) the
// replies in exempt (compactionExempt: a full reply the next compaction dropped, and
// summaries) may fill it too, and so may the last counted reply of a run that ended on a
// time limit, again with no tool result after it: the CLI dropped that reply and was
// compacting when time ran out (a summary cut off by the limit has no counts). The same goes for
// a run that ended repeat_abort: the engine stopped the summary.
func checkContextWindow(s score, numCtx int64, exempt map[int]bool, compacting bool) error {
	for i, r := range s.Replies {
		if r.Prompt+r.Eval <= numCtx || exempt[r.Line] {
			continue
		}
		if r.Line == s.LastReply && s.EndReason == "cap_hit" && s.EndCap == contextFullCap && s.LastToolResult < r.Line {
			continue
		}
		if compacting && i == len(s.Replies)-1 && (s.EndReason == "timeout" || s.EndReason == endRepeatAbort) && s.LastToolResult < r.Line {
			continue
		}
		return fmt.Errorf("bench run: a reply's prompt_eval_count %d plus eval_count %d is over num_ctx %d", r.Prompt, r.Eval, numCtx)
	}
	return nil
}

// jsonNull is a field sent as null, which Go's json would read as a zero number or an empty
// string without an error.
func jsonNull(raw json.RawMessage) bool {
	return string(bytes.TrimSpace(raw)) == "null"
}

// parseMachine reads run.end machine and quiet_gate. Either may be missing; one that is
// present must be well formed, and a quiet machine cannot have seen a busy foreign model
// runner or have no samples. Unknown fields are kept.
func parseMachine(end map[string]json.RawMessage) (*benchRecord, error) {
	var record benchRecord
	var stored machineRecord
	if raw, ok := end["machine"]; ok && string(raw) != "null" {
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || fields == nil {
			return nil, errors.New("bench run: run.end machine must be an object")
		}
		m := &benchMachine{}
		if !isJSONBool(fields["quiet"], &m.Quiet) {
			return nil, errors.New("bench run: run.end machine quiet must be a JSON boolean")
		}
		for key, out := range map[string]*float64{"load_max": &m.LoadMax, "load_median": &m.LoadMedian} {
			if jsonNull(fields[key]) || json.Unmarshal(fields[key], out) != nil || *out < 0 {
				return nil, fmt.Errorf("bench run: run.end machine %s must be a non-negative number", key)
			}
		}
		for key, out := range map[string]**float64{"other_cpu_max": &m.OtherCPUMax, "other_cpu_median": &m.OtherCPUMedian} {
			raw, present := fields[key]
			if !present {
				continue
			}
			var v float64
			if jsonNull(raw) || json.Unmarshal(raw, &v) != nil || v < 0 {
				return nil, fmt.Errorf("bench run: run.end machine %s must be a non-negative number", key)
			}
			*out = &v
		}
		var idle int64
		for key, out := range map[string]*int64{"samples": &m.Samples, "foreign_gpu_procs": &m.ForeignGPUProcs, "foreign_idle_procs": &idle} {
			raw, present := fields[key]
			if !present && key == "foreign_idle_procs" {
				continue
			}
			if jsonNull(raw) || json.Unmarshal(raw, out) != nil || *out < 0 {
				return nil, fmt.Errorf("bench run: run.end machine %s must be a non-negative integer", key)
			}
			if key == "foreign_idle_procs" {
				m.ForeignIdleProcs = &idle
			}
		}
		if m.Quiet && (m.Samples == 0 || m.ForeignGPUProcs > 0 || m.LoadMedian > m.LoadMax) {
			return nil, errors.New("bench run: run.end machine says quiet, but it has no samples, a busy foreign model runner or a median load above its maximum")
		}
		record.Machine, stored.Machine = m, raw
	}
	if raw, ok := end["quiet_gate"]; ok && string(raw) != "null" {
		var fields map[string]json.RawMessage
		gate := &machineGate{}
		if json.Unmarshal(raw, &fields) != nil || fields == nil || jsonNull(fields["waited_ms"]) || json.Unmarshal(fields["waited_ms"], &gate.WaitedMS) != nil || gate.WaitedMS < 0 || !isJSONBool(fields["timed_out"], &gate.TimedOut) {
			return nil, errors.New("bench run: run.end quiet_gate must be an object with a non-negative integer waited_ms and a JSON boolean timed_out")
		}
		if reason, present := fields["reason"]; present && (jsonNull(reason) || json.Unmarshal(reason, &gate.Reason) != nil) {
			return nil, errors.New("bench run: run.end quiet_gate reason must be a string")
		}
		record.Gate, stored.QuietGate = gate, raw
	}
	if record.Machine == nil && record.Gate == nil {
		return nil, nil
	}
	b, e := json.Marshal(stored)
	if e != nil {
		return nil, errors.New("bench run: run.end machine and quiet_gate must be JSON")
	}
	var out bytes.Buffer
	if json.Compact(&out, b) != nil || out.Len() > maxMachineRecord {
		return nil, fmt.Errorf("bench run: run.end machine and quiet_gate are over %d bytes", maxMachineRecord)
	}
	record.Stored = out.String()
	return &record, nil
}

// cliBuild is the run page's CLI version, the one form its CLI card and summary both show:
// the version string when the CLI sent one, "unreleased build" for a CLI built from source
// that sent only "dev", and not recorded when it sent none. dev is either kind of source
// build ("dev" or "0.4.2-dev"); unnamed is the one with no version string.
func cliBuild(version sql.NullString) (text string, dev, unnamed bool) {
	v := strings.TrimSpace(version.String)
	switch {
	case v == "":
		return "not recorded", false, false
	case v == "dev":
		return "unreleased build", true, true
	}
	return v, strings.HasSuffix(v, "-dev"), false
}

// The quiet rule, as the CLI applies it (cli/internal/bench/machine.go) and machine_quiet
// records it (benchRecord.quiet). A run is quiet only when both hold:
//   - before it, the quiet gate saw a full quiet minute (bench.QuietHold): checked every 15 s,
//     no other model app busy and other programs under quietCoresLimit at every check for 60 s
//     in a row. A gate that waits its whole --max-wait without that minute lets the run go
//     anyway, and the run is busy however quiet it then was;
//   - during it, no other model app was busy and the median of other programs' CPU over its
//     samples stayed under quietCoresLimit (a peak above it is allowed).
//
// Runs recorded before the core check (no other_cpu fields) were judged the same way by the
// 1-minute system load, under olderQuietLoad.
const (
	quietCoresLimit = 2.0 // bench.QuietCPU, in cores
	olderQuietLoad  = 6   // the older CLIs' bench.QuietLoad
)

// gateQuietFor is the gate reason of a machine that was quiet when its wait ran out, but not
// yet for the full minute: "quiet for 42s of the 1m0s needed".
var gateQuietFor = regexp.MustCompile(`^quiet for (\S+) of the (\S+) needed$`)

// gateReasonWords rewrite the CLI's other quiet-gate reasons for readers: the rule as the
// card states it, and the busiest program by its cores, never by its process id.
var gateReasonWords = []struct {
	pattern *regexp.Regexp
	words   func([]string) string
}{
	{regexp.MustCompile(`other programs use ([0-9.]+) cores, needs below ([0-9.]+) \(busiest pid \d+: cpu ([0-9.]+)%\)`), func(m []string) string {
		cpu, _ := strconv.ParseFloat(m[3], 64)
		return fmt.Sprintf("other programs were using %s cores (limit %s); busiest other program: %.1f cores", m[1], m[2], cpu/100)
	}},
	{regexp.MustCompile(`(\d+) other busy model runner\(s\) \(pid [^)]*\)`), func(m []string) string {
		n, _ := strconv.Atoi(m[1])
		return fmt.Sprintf("%d other model %s busy", n, plural(n, "app was", "apps were"))
	}},
	{regexp.MustCompile(`load average ([0-9.]+), needs below ([0-9.]+)`), func(m []string) string {
		return "system load (1-min avg) " + m[1] + ", needed below " + m[2]
	}},
	{regexp.MustCompile(` ?\((?:busiest )?pid [^)]*\)`), func([]string) string { return "" }},
}

// gateReasonText is a timed-out gate's reason in the card's words, cut at 200 characters.
func gateReasonText(reason string) string {
	if q := gateQuietFor.FindStringSubmatch(reason); q != nil {
		quietFor, e1 := time.ParseDuration(q[1])
		needed, e2 := time.ParseDuration(q[2])
		if e1 == nil && e2 == nil {
			return "quiet for only " + formatWait(quietFor.Milliseconds()) + " of the " + formatWait(needed.Milliseconds()) + " needed"
		}
	}
	for _, w := range gateReasonWords {
		reason = w.pattern.ReplaceAllStringFunc(reason, func(s string) string { return w.words(w.pattern.FindStringSubmatch(s)) })
	}
	if r := []rune(reason); len(r) > 200 {
		return string(r[:200]) + "..."
	}
	return reason
}

// storedMachine reads a stored machine record with parseMachine, so the page matches field
// names exactly as the upload check did (Go's json would also take "Timed_Out" for timed_out)
// and shows what machine_quiet was computed from. nil when there is none.
func storedMachine(raw sql.NullString) *benchRecord {
	var fields map[string]json.RawMessage
	if !raw.Valid || json.Unmarshal([]byte(raw.String), &fields) != nil {
		return nil
	}
	record, e := parseMachine(fields)
	if e != nil {
		return nil
	}
	return record
}

// machineWhy is the reason under the Machine card's quiet or busy word, by the quiet rule
// above: what kept a busy run from being quiet, or that a quiet run met both parts. "" when
// the run has no machine sample (the card says unknown).
func machineWhy(raw sql.NullString) string {
	record := storedMachine(raw)
	if record == nil || record.Machine == nil {
		return ""
	}
	m, gate := record.Machine, record.Gate
	cores := m.OtherCPUMedian != nil && m.OtherCPUMax != nil
	if gate != nil && gate.TimedOut {
		wait := formatWait(gate.WaitedMS)
		why := "the machine never stayed quiet for a full minute before the run"
		if gateQuietFor.MatchString(gate.Reason) {
			return fmt.Sprintf("%s (%s when the %s wait ran out)", why, gateReasonText(gate.Reason), wait)
		}
		if reason := gateReasonText(gate.Reason); reason != "" {
			why += fmt.Sprintf(": when the %s wait ran out, %s", wait, reason)
		}
		return why
	}
	if !m.Quiet {
		var why []string
		if m.ForeignGPUProcs > 0 {
			why = append(why, fmt.Sprintf("%d other model %s busy", m.ForeignGPUProcs, plural(int(m.ForeignGPUProcs), "app was", "apps were")))
		}
		if cores && *m.OtherCPUMedian >= quietCoresLimit*100 {
			why = append(why, fmt.Sprintf("other programs used %.1f cores (median, limit %.1f)", *m.OtherCPUMedian/100, quietCoresLimit))
		}
		if !cores && m.LoadMedian >= olderQuietLoad {
			why = append(why, fmt.Sprintf("the system load (1-min avg) had a median of %.1f, needed below %d", m.LoadMedian, olderQuietLoad))
		}
		if len(why) == 0 {
			return "it got busy during the run"
		}
		return "it got busy during the run: " + strings.Join(why, " and ")
	}
	var parts []string
	during := "during the run"
	if gate != nil {
		parts = append(parts, "the machine was quiet for a full minute before the run")
		during = "during it"
	}
	switch {
	case !cores:
		parts = append(parts, fmt.Sprintf("the system load (1-min avg) stayed under %d %s, by the older rule", olderQuietLoad, during))
	case *m.OtherCPUMax < quietCoresLimit*100:
		parts = append(parts, fmt.Sprintf("other programs stayed under %.1f cores %s (peak %.1f)", quietCoresLimit, during, *m.OtherCPUMax/100))
	default:
		parts = append(parts, fmt.Sprintf("other programs' median stayed under %.1f cores %s (peak %.1f: short peaks over the limit are allowed)", quietCoresLimit, during, *m.OtherCPUMax/100))
	}
	return strings.Join(parts, ", and ")
}

// machineText is the Machine card's line of what was measured, under machineWhy: other
// programs' cores during the run against the limit, or, for a run recorded before the CLI
// measured them, that the core check did not exist yet; then other model apps and the wait.
func machineText(raw sql.NullString) string {
	record := storedMachine(raw)
	if record == nil {
		return "not recorded"
	}
	var parts []string
	if record.Machine == nil {
		parts = append(parts, "machine not sampled")
	} else {
		m := record.Machine
		samples := fmt.Sprintf("%d %s", m.Samples, plural(int(m.Samples), "sample", "samples"))
		if m.OtherCPUMedian != nil && m.OtherCPUMax != nil {
			parts = append(parts, fmt.Sprintf("during the run: other programs used %.1f cores (median of %s, limit %.1f), peak %.1f cores", *m.OtherCPUMedian/100, samples, quietCoresLimit, *m.OtherCPUMax/100))
		} else {
			parts = append(parts, "recorded before the core check", fmt.Sprintf("system load (1-min avg) median %.1f, peak %.1f over %s", m.LoadMedian, m.LoadMax, samples))
		}
		runners := fmt.Sprintf("other model apps: %d busy", m.ForeignGPUProcs)
		if m.ForeignIdleProcs != nil {
			runners += fmt.Sprintf(", %d idle", *m.ForeignIdleProcs)
		}
		parts = append(parts, runners)
	}
	if gate := record.Gate; gate != nil {
		text := "waited " + formatWait(gate.WaitedMS) + " for a quiet minute"
		if gate.WaitedMS < 1000 && !gate.TimedOut {
			text = "no wait: the machine had already been quiet for a minute"
		}
		if gate.TimedOut {
			text += ", then ran anyway"
			if record.Machine == nil {
				// No machineWhy line to carry the reason.
				if reason := gateReasonText(gate.Reason); reason != "" {
					text += " (" + reason + ")"
				}
			}
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, " · ")
}

// formatWait gives a quiet-gate duration in whole seconds, as the Machine card writes them
// ("42 s", "1 min", "9 min 33 s"), with no-break spaces so it never wraps inside the sentence.
func formatWait(ms int64) string {
	seconds := ms / 1000
	switch {
	case seconds < 60:
		return fmt.Sprintf("%d\u00a0s", seconds)
	case seconds%60 == 0:
		return fmt.Sprintf("%d\u00a0min", seconds/60)
	}
	return fmt.Sprintf("%d\u00a0min\u00a0%d\u00a0s", seconds/60, seconds%60)
}

// benchStored is what storeRun writes for a run's track columns (all null for freestyle).
type benchStored struct {
	track                                  string
	presetID, presetSHA, engine, cli, seed any
	sampler, samplerSHA                    any
	presetText                             string
	machineQuiet, machine                  any // null when the run has no machine record
	runner, engineManaged                  any // null before harness 0.3.1-dev (run_records.go)
}

func benchColumns(s score) benchStored {
	b := benchStored{track: "freestyle"}
	if !s.Bench {
		return b
	}
	b.track = "benchmark"
	if p, e := startPreset(s); e == nil {
		b.presetID, b.presetSHA, b.presetText = p.ID, p.SHA256, p.Text
	}
	if n, ok := startInt(s, "seed"); ok {
		b.seed = n
	}
	if v := field(s.Start, "engine_version"); v != "" {
		b.engine = v
	}
	if v := field(s.Start, "cli_version"); v != "" {
		b.cli = v
	}
	if raw, ok := s.Start["sampler"]; ok {
		var out bytes.Buffer
		if json.Compact(&out, raw) == nil {
			b.sampler = out.String()
		}
		if sha, ok := samplerSHA256(raw); ok {
			b.samplerSHA = sha
		}
	}
	if s.Machine != nil {
		b.machineQuiet, b.machine = s.Machine.quiet(), s.Machine.Stored
	}
	b.runner, b.engineManaged = runRecordColumns(s)
	return b
}

// samplerSHA256 hashes a run's sampler settings without the seed: the canonical JSON (keys
// sorted at every level, numbers in Go's shortest form) of the sampler object minus "seed".
// Two runs share a board row only when their hashes match.
func samplerSHA256(raw []byte) (string, bool) {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return "", false
	}
	delete(m, "seed")
	canonical, e := json.Marshal(m)
	if e != nil {
		return "", false
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), true
}

// Boards.

type benchRun struct {
	id, challenge, model, digest, quant, status, user string
	think                                             bool
	tokens                                            int64
	ms, flops                                         sql.NullInt64
	source, hardware                                  sql.NullString
	quiet                                             sql.NullBool
	sampler, samplerSHA                               sql.NullString
	thinkingSeen                                      sql.NullBool
	repaired                                          bool // solved only after the repair round (repairedSolve)
	seed                                              sql.NullInt64
}

type benchRow struct {
	Rank                              int // the place, shared by a tie group; 0: provisional, not ranked
	Model, Digest, DigestShort, Quant string
	ShowDigest                        bool // the model has rows with different digests
	Think                             bool
	ThinkingSeen                      bool // a run in the row has thinking text: a challenge page shows the thinking tag (/bench leaves it out)
	Solved, Runs, Players, Challenges int
	RowCoverage                       string // "this setup ran 5 of 7 challenges" when the row covers fewer than its model
	Repaired                          int    // of Solved, the runs solved only after the repair round (each counts repairCredit)
	Effort                            string // the reasoning effort level the row shows (effortPick.Label), "" when the model has only its default
	Rate, Percent                     string
	ExtraNote                         string // with PUDDLE_V2_EXTRA, what of Rate is on the extra challenges, "" for none
	ScoreText, Provisional            string // the model's overall score, and why it is not ranked
	ProvisionalDetail                 string // the same, challenge by challenge, as on the profile
	Tied                              bool   // a row of another model has the same place
	FirstProvisional                  bool   // the first provisional row, under the board's divider
	TypicalCompute                    string // typicalCompute of the solved runs, in words when none; one challenge's board shows it with a "~"
	TypicalTime                       string // typicalTime of the quiet solved runs, in words when none
	ComputeChallenges                 int    // challenges TypicalCompute is over
	TimeChallenges, BoardChallenges   int    // challenges TypicalTime is over, and on the board
	SpeedText, ComputeText            string // the model's speed and compute ratings, as on the home page; ComputeText "" without one
	QuietSolved                       int
	Peak                              *peakMemory // nil: not measured at the bench's context
	Hardware, HardwareTitle           string
	SamplerShort, Sampler             string // set only when the model has rows with different samplers
	RunID                             string
	Badge                             modelBadge
	shown                             int     // the model's shown score in its last digit (overallRow.Shown), for places
	order                             float64 // what the model's score orders by (overallRow.order)
	hidden                            float64 // the model's hidden share (hiddenShare), for the order of equal scores
	speed                             int     // the model's shown speed rating (SpeedShown), for the order of equal scores
	time                              int64   // the model's shown typical time (TimeShown), for the order of equal scores
	ranked                            bool
	typicalCompute, tokensPerSolve    int64 // -1: no solves (compute: none with a parameter count)
	bestTokens                        int64
}

// RepairNote is the solved cell's tooltip when some of the row's solves needed the repair round.
func (x benchRow) RepairNote() string { return repairNote(x.Repaired) }

// SolvedTitle is the solved cell's tooltip: RepairNote and ExtraNote.
func (x benchRow) SolvedTitle() string {
	return strings.TrimPrefix(strings.TrimSuffix(x.RepairNote()+"; "+x.ExtraNote, "; "), "; ")
}

// PlaceTitle words the place cell's tooltip as on the home page.
func (x benchRow) PlaceTitle() string { return placeTitle(x.Tied) }

// TimeTitle is the typical time's tooltip, as on the home page.
func (x benchRow) TimeTitle() string { return typicalTitle(x.TimeChallenges, x.BoardChallenges) }

// ComputeTitle is the typical compute's tooltip, as on the home page.
func (x benchRow) ComputeTitle() string { return computeTitle(x.ComputeChallenges, x.BoardChallenges) }

func median(values []int64) int64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]int64(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	n := len(sorted)
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2] + 1) / 2
}

// benchBoard groups graded bench runs (passed or failed; queued and rejected runs are not
// counted) into one row per model configuration: name, digest, quantization, thinking and
// sampler settings (sampler_sha256, which leaves out the seed). A row is tagged thinking only
// when one of its runs has thinking text (thinking_seen): think true alone, which the CLI sets
// whenever the engine lists the model as able to think, is no sign that it did.
// Solve rate is solved runs over all graded runs. The typical compute and time use the same
// definitions as the home page's overall board: typicalCompute over the row's solved runs, and
// typicalTime over its quiet solved runs with measured inference (a run with no machine record
// counts as not quiet); on one challenge's board each is that challenge's median;
// the speed and compute ratings are the model's, from
// the same overallScores. Rows rank by their model's overall score (overallScores) over
// the same runs, so /bench and the home page agree; places follow the shown score
// (scorePlaces). Models the score leaves provisional come after the ranked ones. Rows are in
// the home page's order (boardBefore: shown score, the model's typical time, speed rating,
// hidden share, name); rows of
// one model go by solve rate, then typical compute, then tokens per solve (for a row with no
// parameter count), then more runs.
// With every the score counts every challenge (as the home page does); otherwise only
// the challenges the runs cover, so a challenge page's board scores that challenge alone.
// With v2 rounds (v2board.go), every means the round the home page ranks, and only its runs.
//
// A model shows once, at one reasoning effort level (effort.go). On the current minimal prompt
// (board) that is the level the home board shows (every) or the challenge's round shows; on
// any other prompt it is the best level over the board's own runs (scopeEffort).
func (a *app) benchBoard(scope string, args []any, colors modelBadges, every, onBoard bool) ([]benchRow, error) {
	var round []string
	var extra []string // with every ranking v2: PUDDLE_V2_EXTRA, whose runs join Rate and, once counted, the Score
	label := func(model, challenge string) string { return "" }
	switch {
	case every:
		var which string
		var e error
		if round, which, e = a.homeRound(); e != nil {
			return nil, e
		}
		if which == boardV2 {
			extra = v2Config.Extra
		}
		if round != nil {
			cond, more := challengeIn("r", append(slices.Clone(round), extra...))
			scope, args = scope+cond, append(append([]any(nil), args...), more...)
		}
		scope += harnessCounted("r") + a.effortCond("r", which)
		labels := a.effortLabels()
		label = func(model, _ string) string { return labels(which, "", model) }
	case onBoard:
		scope += harnessCounted("r") + a.effortCond("r", effortByChallenge)
		labels := a.effortLabels()
		label = func(model, challenge string) string { return labels(effortByChallenge, challenge, model) }
	default:
		scope += harnessCounted("r")
		cond, picks, e := a.scopeEffort(scope, args, !every)
		if e != nil {
			return nil, e
		}
		scope += cond
		label = func(model, _ string) string { return picks[model].Label() }
	}
	rows, e := a.db.Query(`SELECT r.id,r.challenge_id,r.model_name,r.model_digest,r.model_quant,r.think,r.status,r.user_id,r.tokens_total,r.inference_ms,r.inference_source,r.hardware,r.machine_quiet,r.sampler,r.sampler_sha256,r.thinking_seen,r.compute_flops,COALESCE(`+repairedSolve+`,0),r.seed FROM runs r WHERE r.track='benchmark' AND r.status IN ('passed','failed') AND `+timedRuns(scope)+` ORDER BY r.submitted_at,r.id`, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	type group struct {
		row               benchRow
		tokens            []int64            // solved runs' tokens
		flops             map[string][]int64 // challenge -> solved runs' compute
		ms                map[string][]int64 // challenge -> quiet solved runs' measured inference
		users, challenges map[string]bool
		hardware          []string
		seenHardware      map[string]bool
		latest            string
		samplerSHA        string
	}
	groups := map[string]*group{}
	var order []string
	type timed struct {
		key, challenge string
		ms             int64
	}
	var timedOnly []timed // quiet solved runs above the seed limit (timedRuns): their time only
	for rows.Next() {
		var x benchRun
		if e = rows.Scan(&x.id, &x.challenge, &x.model, &x.digest, &x.quant, &x.think, &x.status, &x.user, &x.tokens, &x.ms, &x.source, &x.hardware, &x.quiet, &x.sampler, &x.samplerSHA, &x.thinkingSeen, &x.flops, &x.repaired, &x.seed); e != nil {
			return nil, e
		}
		if !x.samplerSHA.Valid && x.sampler.Valid { // a run stored before migration 020
			x.samplerSHA.String, _ = samplerSHA256([]byte(x.sampler.String))
		}
		key := x.model + "\x00" + x.digest + "\x00" + x.quant + "\x00" + strconv.FormatBool(x.think) + "\x00" + x.samplerSHA.String
		if aboveSeedLimit(x.seed) {
			timedOnly = append(timedOnly, timed{key, x.challenge, x.ms.Int64})
			continue
		}
		g := groups[key]
		if g == nil {
			g = &group{row: benchRow{Model: x.model, Digest: x.digest, Quant: x.quant, Think: x.think, Badge: colors.of(x.model), Sampler: samplerText(x.sampler)}, users: map[string]bool{}, challenges: map[string]bool{}, seenHardware: map[string]bool{}, flops: map[string][]int64{}, ms: map[string][]int64{}, samplerSHA: x.samplerSHA.String}
			groups[key] = g
			order = append(order, key)
		}
		if !x.thinkingSeen.Valid { // a run stored before migration 021 keeps the tag its think gave it
			x.thinkingSeen.Bool = x.think
		}
		g.row.ThinkingSeen = g.row.ThinkingSeen || x.thinkingSeen.Bool
		g.row.Runs++
		if x.status == "passed" {
			g.row.Solved++
			if x.repaired {
				g.row.Repaired++
			}
			g.tokens = append(g.tokens, x.tokens)
			if x.flops.Valid {
				g.flops[x.challenge] = append(g.flops[x.challenge], x.flops.Int64)
			}
			if g.row.RunID == "" || x.tokens < g.row.bestTokens {
				g.row.RunID, g.row.bestTokens = x.id, x.tokens
			}
			if x.quiet.Valid && x.quiet.Bool && x.ms.Valid && x.source.String == "measured" {
				g.row.QuietSolved++
				g.ms[x.challenge] = append(g.ms[x.challenge], x.ms.Int64)
			}
		}
		if x.hardware.Valid && x.hardware.String != "" && !g.seenHardware[x.hardware.String] {
			g.seenHardware[x.hardware.String] = true
			g.hardware = append(g.hardware, x.hardware.String)
		}
		g.users[x.user] = true
		g.challenges[x.challenge] = true
		g.latest = x.id
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	// A higher seed's time joins its row's quiet solves, on a row its counted runs made.
	for _, x := range timedOnly {
		if g := groups[x.key]; g != nil {
			g.row.QuietSolved++
			g.ms[x.challenge] = append(g.ms[x.challenge], x.ms)
		}
	}
	samplers := map[string]map[string]bool{} // model name -> its rows' sampler hashes
	digests := map[string]map[string]bool{}  // model name -> its rows' digests
	for _, g := range groups {
		if samplers[g.row.Model] == nil {
			samplers[g.row.Model], digests[g.row.Model] = map[string]bool{}, map[string]bool{}
		}
		samplers[g.row.Model][g.samplerSHA] = true
		digests[g.row.Model][g.row.Digest] = true
	}
	in, e := a.loadOverallWhere("r.track='benchmark' AND "+scope, args, !every)
	if e != nil {
		return nil, e
	}
	in.splitExtra(extra)
	if round != nil {
		in.Challenges = slices.DeleteFunc(in.Challenges, func(id string) bool { return !slices.Contains(round, id) })
	}
	scores := map[string]overallRow{}
	for _, x := range overallScores(in) {
		scores[x.Model] = x
	}
	board := make([]benchRow, 0, len(order))
	extraShown := map[string]bool{}
	for _, key := range order {
		g := groups[key]
		x := g.row
		if len(samplers[x.Model]) > 1 {
			x.SamplerShort = "sampler " + cmp.Or(g.samplerSHA[:min(6, len(g.samplerSHA))], "unknown")
		} else {
			x.Sampler = ""
		}
		if x.RunID == "" {
			x.RunID = g.latest
		}
		x.Players, x.Challenges = len(g.users), len(g.challenges)
		for challenge := range g.challenges { // one on a challenge's board, where the label needs it
			x.Effort = label(x.Model, challenge)
			break
		}
		solved, runs := x.Solved, x.Runs
		if len(extra) > 0 && !extraShown[x.Model] { // once per model, on its first row
			n, run := in.pendingExtra(x.Model, extra)
			x.ExtraNote = extraNote(len(in.Extra[x.Model]), n, run)
			extraShown[x.Model] = true
		}
		x.Rate = fmt.Sprintf("%d/%d", solved, runs)
		x.Percent = fmt.Sprintf("%.0f%%", 100*float64(solved)/float64(runs))
		score := scores[x.Model]
		x.ScoreText, x.Provisional, x.ranked = score.ScoreText, score.Provisional, score.Provisional == ""
		x.ProvisionalDetail = score.ProvisionalDetail
		if x.Challenges < score.Covered { // another row of the model covers the rest
			x.RowCoverage = fmt.Sprintf("this setup ran %d of %d challenges", x.Challenges, score.Total)
		}
		x.shown, x.order, x.hidden, x.speed, x.time = score.Shown, score.order, score.HiddenShare, score.SpeedShown, score.TimeShown
		x.SpeedText, x.ComputeText = score.SpeedText, score.ComputeText
		x.typicalCompute, x.tokensPerSolve, x.TypicalCompute, x.TypicalTime = -1, -1, "no solves", "no solves"
		if len(g.tokens) > 0 {
			x.tokensPerSolve, x.TypicalCompute, x.TypicalTime = median(g.tokens), "n/a, size unknown", "no quiet solve"
		}
		if flops, n := typicalCompute(g.flops); n > 0 {
			x.typicalCompute, x.ComputeChallenges = flops, n
			x.TypicalCompute = formatComputeShort(flops)
		}
		x.BoardChallenges = score.Total // with the extra challenges its Score counts
		if ms, n := typicalTime(g.ms); n > 0 {
			x.TypicalTime, x.TimeChallenges = formatTypical(ms), n
		}
		x.ShowDigest = len(digests[x.Model]) > 1
		x.DigestShort = strings.TrimPrefix(x.Digest, "sha256:")
		if len(x.DigestShort) > 12 {
			x.DigestShort = x.DigestShort[:12]
		}
		switch len(g.hardware) {
		case 0:
			x.Hardware = "·"
		case 1:
			x.Hardware = g.hardware[0]
		default:
			x.Hardware = fmt.Sprintf("%d machines", len(g.hardware))
			x.HardwareTitle = strings.Join(g.hardware, "; ")
		}
		board = append(board, x)
	}
	sort.SliceStable(board, func(i, j int) bool {
		a, b := board[i], board[j]
		ka := boardKey{Ranked: a.ranked, Score: a.order, Time: a.time, Speed: a.speed, Hidden: a.hidden, Model: a.Model}
		kb := boardKey{Ranked: b.ranked, Score: b.order, Time: b.time, Speed: b.speed, Hidden: b.hidden, Model: b.Model}
		if before, decided := boardBefore(ka, kb); decided {
			return before
		}
		if left, right := int64(a.Solved)*int64(b.Runs), int64(b.Solved)*int64(a.Runs); left != right {
			return left > right
		}
		if pa, pb := uint64(a.typicalCompute), uint64(b.typicalCompute); pa != pb { // -1 (none) sorts last
			return pa < pb
		}
		if pa, pb := uint64(a.tokensPerSolve), uint64(b.tokensPerSolve); pa != pb {
			return pa < pb
		}
		return a.Runs > b.Runs
	})
	keys := make([]placeRow, len(board))
	for i, x := range board {
		keys[i] = placeRow{Model: x.Model, Shown: x.shown, Ranked: x.ranked}
		board[i].FirstProvisional = !x.ranked && (i == 0 || board[i-1].ranked)
	}
	place, shared := scorePlaces(keys)
	for i := range board {
		board[i].Rank, board[i].Tied = place[i], shared[i]
	}
	for i := range board {
		if p, ok := in.Peaks[peakKey(board[i].Model)]; ok {
			board[i].Peak = &p
		}
	}
	return board, nil
}

// benchHardware is the one machine every row of the board ran on, which the board then says
// once in its caption instead of a Hardware column; "" when the rows differ or one is unknown.
func benchHardware(board []benchRow) string {
	same := ""
	for i, x := range board {
		if x.Hardware == "·" || x.HardwareTitle != "" || (i > 0 && x.Hardware != same) {
			return ""
		}
		same = x.Hardware
	}
	return same
}

// setBenchBoard puts the board in the page data, with its common hardware and column count.
func setBenchBoard(data map[string]any, board []benchRow) {
	hardware := benchHardware(board)
	columns := 8
	if hardware == "" {
		columns++
	}
	data["BenchBoard"], data["BenchHardware"], data["BenchColumns"] = board, hardware, columns
	for _, x := range board {
		if x.Effort != "" {
			data["Efforts"] = true // the note on reasoning effort levels, only where a row has one
		}
	}
}

// newestBenchHarness is the highest version in benchHarnesses, compared by versionLess;
// between two equal versions that both have a suffix, the larger string wins.
func newestBenchHarness() string {
	newest := ""
	for version := range benchHarnesses {
		if newest == "" || versionLess(newest, version) || (!versionLess(version, newest) && version > newest) {
			newest = version
		}
	}
	return newest
}

// versionLess compares major.minor.patch numerically; on equal numbers a release ("0.2.0")
// is newer than a version with a "-suffix" ("0.2.0-dev"), and two suffixes tie.
func versionLess(a, b string) bool {
	coreA, _, preA := strings.Cut(a, "-")
	coreB, _, preB := strings.Cut(b, "-")
	pa, pb := strings.Split(coreA, "."), strings.Split(coreB, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x < y
		}
	}
	return preA && !preB
}

// currentPresetSHA is the current prompt version of a built-in preset: the SHA-256 of its
// text in the newest bench harness, whatever the upload times of older versions' runs.
func currentPresetSHA(presetID string) string {
	text, ok := benchHarnesses[newestBenchHarness()].Presets[presetID]
	if !ok {
		return ""
	}
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

type presetVersion struct {
	SHA, Short, URL, Date string
	Selected              bool
}

// presetVersions lists a built-in preset's prompt versions on a challenge: the current one
// first (even before it has runs; none when the newest harness drops the preset), then every
// older version with graded runs the harness floor counts, newest first.
func (a *app) presetVersions(challengeID, presetID string) ([]presetVersion, error) {
	current := currentPresetSHA(presetID)
	var versions []presetVersion
	if current != "" {
		versions = append(versions, presetVersion{SHA: current, Short: shortSHA(current), Date: "current"})
	}
	rows, e := a.db.Query(`SELECT r.preset_sha256,MIN(r.submitted_at) FROM runs r WHERE r.track='benchmark' AND r.challenge_id=? AND r.preset_id=? AND r.status IN ('passed','failed') AND r.preset_sha256!=?`+harnessCounted("r")+` GROUP BY r.preset_sha256 ORDER BY MAX(r.submitted_at) DESC,r.preset_sha256`, challengeID, presetID, current)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var v presetVersion
		var first int64
		if e = rows.Scan(&v.SHA, &first); e != nil {
			return nil, e
		}
		v.Short = shortSHA(v.SHA)
		v.Date = time.Unix(0, first).UTC().Format("2006-01-02")
		versions = append(versions, v)
	}
	return versions, rows.Err()
}

// shortSHA is the first 12 characters of a hash, or all of a shorter one.
func shortSHA(sha string) string {
	return sha[:min(12, len(sha))]
}

func (a *app) presetText(sha string) string {
	var text string
	if a.db.QueryRow("SELECT text FROM bench_presets WHERE sha256=?", sha).Scan(&text) == nil {
		return text
	}
	for _, rules := range benchHarnesses { // a current preset with no runs yet
		for _, preset := range rules.Presets {
			if sum := sha256.Sum256([]byte(preset)); hex.EncodeToString(sum[:]) == sha {
				return preset
			}
		}
	}
	return ""
}

type customPrompt struct {
	SHA, Short, Text, URL string
	Runs, Models          int
	Challenges            []customChallenge
}
type customChallenge struct{ ID, URL string }

// customPrompts lists every custom preset (one board each, by sha), newest first; with a
// challenge ID, only the prompts used on that challenge.
func (a *app) customPrompts(challengeID string) ([]customPrompt, error) {
	filter, args := "", []any{}
	if challengeID != "" {
		filter, args = " AND r.challenge_id=?", append(args, challengeID)
	}
	rows, e := a.db.Query(`SELECT r.preset_sha256,COALESCE(p.text,''),count(*),count(DISTINCT r.model_name||char(0)||r.model_digest||char(0)||r.model_quant),group_concat(DISTINCT r.challenge_id) FROM runs r LEFT JOIN bench_presets p ON p.sha256=r.preset_sha256 WHERE r.track='benchmark' AND r.preset_id='custom' AND r.status IN ('passed','failed')`+filter+harnessCounted("r")+` GROUP BY r.preset_sha256 ORDER BY MAX(r.submitted_at) DESC,r.preset_sha256`, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var prompts []customPrompt
	for rows.Next() {
		var p customPrompt
		var challenges string
		if e = rows.Scan(&p.SHA, &p.Text, &p.Runs, &p.Models, &challenges); e != nil {
			return nil, e
		}
		p.Short = shortSHA(p.SHA)
		p.URL = "/bench?preset=custom&prompt=" + p.SHA
		ids := strings.Split(challenges, ",")
		sort.Strings(ids)
		for _, id := range ids {
			p.Challenges = append(p.Challenges, customChallenge{ID: id, URL: "/c/" + id + "?preset=custom&prompt=" + p.SHA})
		}
		prompts = append(prompts, p)
	}
	return prompts, rows.Err()
}

type benchTab struct {
	Name, URL string
	Selected  bool
}

func presetTabs(base, preset string, customURL string) []benchTab {
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	return []benchTab{{Name: "Minimal prompt", URL: base, Selected: preset == "minimal"}, {Name: "Guided prompt", URL: base + sep + "preset=guided", Selected: preset == "guided"}, {Name: "Custom prompts", URL: customURL, Selected: preset == "custom"}}
}

// benchQuery reads ?preset= and ?prompt=: preset is minimal (default), guided or custom;
// prompt is a preset sha256 (a prompt version of minimal or guided, or the custom prompt).
func benchQuery(r *http.Request) (string, string, bool) {
	preset := r.URL.Query().Get("preset")
	if preset == "" {
		preset = "minimal"
	}
	prompt := r.URL.Query().Get("prompt")
	if !benchPresetIDs[preset] || (prompt != "" && !hex64.MatchString(prompt)) {
		return "", "", false
	}
	return preset, prompt, true
}

// benchExplanation is a template fragment: the boards' shared note on how benchmark runs are
// made and ranked, folded in an info toggle.
var benchExplanation = helpDialog("board", "How this board works", `<p>{{if eq .Preset "custom"}}Custom prompts: a person wrote each one. Each gets its own board, never mixed with Minimal or Guided.{{else if eq .Preset "guided"}}Guided prompt: the task plus a work plan. Find the code, explain the cause, make the smallest fix, test.{{else}}Minimal prompt: the model gets the task and nothing on how to work.{{end}}</p><p>No human help. Every model gets the same fixed <a href="/about#nudges" target="_top">nudges</a>.</p><p>Placed models have at least 3 seeded runs per challenge. Every graded run counts.</p>{{if .Overall}}<p>One row per model, ranked by Score: the share of runs solved, averaged over the challenges. Speed, compute and peak memory move it by up to 10%. The top Score is 99.99.</p><p>Same Score, <a href="/about#tied" target="_top">same place</a> (=2). Each model's profile shows its <a href="/about#interval" target="_top">margin of error</a>.</p><p>Speed: avg time per challenge, <a href="/about#quiet" target="_top">quiet-machine</a> runs only. Compute: typical compute per solve, averaged per challenge.</p>{{else}}<p>One row per model, ranked by Score: the share of runs solved on this challenge. Its speed, compute and peak memory here move it by up to 10%. The top Score is 99.99.</p><p>Same Score, <a href="/about#tied" target="_top">same place</a> (=2). Each model's profile shows its <a href="/about#interval" target="_top">margin of error</a>.</p><p>The speed and compute ratings are not part of the Score. Speed counts only runs on a <a href="/about#quiet" target="_top">quiet machine</a>.</p>{{end}}{{if .Efforts}}<p>A model run at several <a href="/about#effort" target="_top">reasoning effort levels</a> has one row, at its best level, named under it. Levels are never pooled.</p>{{end}}<p>Runs are self-reported. The server grades every one. <a href="/about#uploads" target="_top">Who runs them and what gets uploaded</a>.</p><p class="info-more"><a href="/about#scoring" target="_top">How scoring works</a></p>`)

// benchHelp is the trigger for benchExplanation, at the right of the page title or the preset tabs.
var benchHelp = helpTip("board", "How this board works", "scoring")

// challengeBenchBoard fills the challenge page's Benchmark board for one preset and prompt
// version (/c/<id>?preset=...&prompt=..., linked from /bench and run pages).
func (a *app) challengeBenchBoard(r *http.Request, id string, data map[string]any) error {
	preset, prompt, ok := benchQuery(r)
	if !ok {
		return errBadBenchQuery
	}
	base := "/c/" + id
	data["Bench"] = true
	data["PresetTabs"] = presetTabs(base+"?preset=minimal", preset, base+"?preset=custom")
	data["Preset"] = preset
	colors, e := a.modelBadges()
	if e != nil {
		return e
	}
	if preset == "custom" && prompt == "" {
		prompts, e := a.customPrompts(id)
		if e != nil {
			return e
		}
		for i := range prompts {
			prompts[i].URL = base + "?preset=custom&prompt=" + prompts[i].SHA
		}
		data["CustomList"], data["CustomPrompts"] = true, prompts
		return nil
	}
	if preset != "custom" {
		versions, e := a.presetVersions(id, preset)
		if e != nil {
			return e
		}
		if prompt == "" && len(versions) > 0 {
			prompt = versions[0].SHA
		}
		for i := range versions {
			versions[i].Selected = versions[i].SHA == prompt
			versions[i].URL = base + "?preset=" + preset + "&prompt=" + versions[i].SHA
		}
		if len(versions) > 1 {
			data["PromptVersions"] = versions
		}
	}
	board, e := a.benchBoard("r.challenge_id=? AND r.preset_id=? AND r.preset_sha256=?", []any{id, preset, prompt}, colors, false, preset == "minimal" && prompt == currentPresetSHA("minimal"))
	if e != nil {
		return e
	}
	setBenchBoard(data, board)
	if prompt != "" {
		data["PromptText"], data["PromptShort"] = a.presetText(prompt), shortSHA(prompt)
	}
	return nil
}

var errBadBenchQuery = errors.New("invalid preset")

const benchTableBody = `{{if and (not .BenchBoard) (eq .Preset "guided")}}<p class="empty-state">No runs with the guided prompt yet. Try it:</p><pre class="commands"><span class="ps">$ </span>puddle bench --preset guided \
  --challenges all --submit</pre>{{else}}<div class="table-scroll" role="region" aria-label="Benchmark" tabindex="0"><table class="fastest-table score-board"><thead><tr><th>Place</th><th>Model</th><th title="{{if .Overall}}{{scoreMeaning}}{{else}}{{challengeScoreMeaning}}{{end}}">Score</th><th>Solved</th><th title="{{if .Overall}}{{typicalMeaning}}{{else}}median inference of a quiet solved run, and the speed rating out of 100 from the Fastest boards (100 is best, not part of the Score){{end}}">Speed</th><th title="{{if .Overall}}{{computeMeaning}}{{else}}median nominal compute of a solved run (2 × active parameters × tokens), and the compute rating out of 100 from the Least compute boards (100 is best, not part of the Score){{end}}">Compute</th><th title="{{peakMeaning}}">Peak memory</th><th>Quant</th>{{if not .BenchHardware}}<th>Hardware</th>{{end}}</tr></thead><tbody>{{range .BenchBoard}}{{if .FirstProvisional}}<tr class="unranked-head"><td colspan="{{$.BenchColumns}}">Provisional (not placed)</td></tr>{{end}}<tr><td>{{template "place" .}}</td><td class="model-name"><span class="model-line">{{badge .Badge}}<a class="model-link" href="{{modelURL .Model}}" title="digest {{.Digest}}"><span{{with modelAliasTag .Model}} title="Ollama tag: {{.}}"{{end}}>{{modelName .Model}}</span></a></span>{{if and (not $.Overall) .ThinkingSeen}} <span class="tag thinking">thinking</span>{{end}}{{if .ShowDigest}}<span class="token-split mono score-secondary" title="{{.Digest}}">digest {{.DigestShort}}</span>{{end}}{{if .SamplerShort}}<span class="token-split mono score-secondary sampler-marker" title="{{.Sampler}}">{{.SamplerShort}}</span>{{end}}{{with .Effort}}<small class="stage effort-level">{{.}}</small>{{end}}{{if .Provisional}}<small class="provisional">provisional: {{cids .ProvisionalDetail}}</small>{{end}}{{with .RowCoverage}}<small class="row-coverage">{{.}}</small>{{end}}</td><td>{{template "score" .}}</td><td><span class="token-value mono">{{.Rate}}</span><span class="token-split mono score-secondary"{{with .SolvedTitle}} title="{{.}}"{{end}}>{{.Percent}} solved</span></td><td class="mono">{{if not $.Overall}}{{.TypicalTime}}{{if .QuietSolved}}<small>{{.QuietSolved}} quiet {{if eq .QuietSolved 1}}solve{{else}}solves{{end}}</small>{{end}}<small class="board-place" title="speed rating out of 100, where 100 is best: first on every Fastest board, 0 is last; not part of the Score">speed rating {{.SpeedText}}</small>{{else if .TimeChallenges}}<span title="{{.TimeTitle}}">{{.TypicalTime}}</span><small title="{{.TimeTitle}}">avg per solve</small>{{else}}{{.TypicalTime}}{{end}}</td><td class="mono">{{if eq .TypicalCompute "n/a, size unknown"}}<span class="muted" title="{{noActiveParams}}, so the model's compute cannot be worked out">{{.TypicalCompute}}</span>{{else if eq .TypicalCompute "no solves"}}{{.TypicalCompute}}{{else if $.Overall}}<span title="{{.ComputeTitle}}">{{.TypicalCompute}}</span><small title="{{.ComputeTitle}}">avg per solve</small>{{else}}~{{.TypicalCompute}}<small>per solve</small>{{end}}{{if $.Overall}}{{else if .ComputeText}}<small class="board-place" title="compute rating out of 100, where 100 is best: first on every Least compute board, 0 is last; not part of the Score">compute rating {{.ComputeText}}</small>{{else}}<small class="size-unknown" title="{{noActiveParams}}">no compute rating</small>{{end}}</td><td class="mono">{{template "peak" .Peak}}</td><td class="quant mono">{{.Quant}}</td>{{if not $.BenchHardware}}<td class="hardware-cell"{{if .HardwareTitle}} title="{{.HardwareTitle}}"{{end}}>{{.Hardware}}</td>{{end}}</tr>{{else}}<tr><td colspan="{{$.BenchColumns}}">No benchmark runs for this prompt yet.</td></tr>{{end}}</tbody></table></div>{{with .BenchHardware}}<p class="board-explanation board-common">All runs on {{.}}.</p>{{end}}{{end}}`

const customListBody = `<section><div class="record-history">{{range .CustomPrompts}}<div><span class="mono"><a href="{{.URL}}">{{.Short}}</a></span><span><pre>{{.Text}}</pre>{{if .Challenges}}<small>{{range $i, $c := .Challenges}}{{if $i}} · {{end}}<a class="cid" href="{{$c.URL}}">{{$c.ID}}</a>{{end}}</small>{{end}}</span><span class="muted">{{.Runs}} runs · {{.Models}} models</span></div>{{else}}<p class="muted">No custom prompts yet.</p>{{end}}</div></section>`

const promptBody = `{{if .PromptVersions}}<nav class="tabs" aria-label="Prompt version">{{range .PromptVersions}}<a href="{{.URL}}"{{if $.Frame}} data-turbo-frame="leaderboard"{{end}} {{if .Selected}}aria-current="page"{{end}}>{{.Short}} · {{.Date}}</a>{{end}}</nav>{{end}}{{if .PromptText}}<details><summary>{{if eq .Preset "custom"}}Custom prompt{{else}}Prompt{{end}} {{.PromptShort}}</summary><pre>{{.PromptText}}</pre></details>{{end}}`

var benchPageBody = `<div class="run-page"><a class="mono" href="/">← back to home</a><p class="eyebrow">benchmark</p><div class="help-head page-head"><h1>{{with .Rounds}}{{if eq .Round "v2"}}v2 round{{else}}Qualifying round{{end}}{{else}}All challenges{{end}}</h1>` + benchHelp + `</div><nav class="tabs" aria-label="Preset">{{range .PresetTabs}}<a href="{{.URL}}" {{if .Selected}}aria-current="page"{{end}}>{{.Name}}</a>{{end}}</nav>{{with .Rounds}}{{template "roundNote" .}}{{end}}` + benchExplanation + `{{if .CustomList}}` + customListBody + `{{else}}` + promptBody + benchTableBody + `{{template "unranked" .Unranked}}{{end}}</div>`

func (a *app) benchPage(w http.ResponseWriter, r *http.Request) {
	preset, prompt, ok := benchQuery(r)
	if !ok {
		fail(w, 400, "invalid preset")
		return
	}
	data := map[string]any{"Overall": true, "Preset": preset, "PresetTabs": presetTabs("/bench", preset, "/bench/custom")}
	colors, e := a.modelBadges()
	if e != nil {
		fail(w, 500, "benchmark unavailable")
		return
	}
	var board []benchRow
	switch {
	case preset == "custom" && prompt == "":
		http.Redirect(w, r, "/bench/custom", http.StatusFound)
		return
	case preset == "custom":
		board, e = a.benchBoard("r.preset_id='custom' AND r.preset_sha256=?", []any{prompt}, colors, false, false)
		data["PromptText"], data["PromptShort"] = a.presetText(prompt), shortSHA(prompt)
	default:
		board, e = a.benchBoard("r.preset_id=? AND r.preset_sha256=?", []any{preset, currentPresetSHA(preset)}, colors, preset == "minimal", preset == "minimal")
		if e == nil && preset == "minimal" {
			// Models were tested with the minimal prompt, so the list sits under its board only.
			data["Unranked"], e = a.unrankedModels()
		}
		if e == nil && preset == "minimal" && v2On() {
			// The board ranks the home page's round, so it says which, as the home page does.
			var r *rounds
			if r, e = a.loadRounds(); e == nil {
				data["Rounds"] = r.notes(boardHome)
			}
		}
	}
	if e != nil {
		fail(w, 500, "benchmark unavailable")
		return
	}
	setBenchBoard(data, board)
	a.renderPage(w, r, "Benchmark", benchPageBody, data)
}

func (a *app) benchCustomPage(w http.ResponseWriter, r *http.Request) {
	prompts, e := a.customPrompts("")
	if e != nil {
		fail(w, 500, "benchmark unavailable")
		return
	}
	a.renderPage(w, r, "Custom prompts", benchPageBody, map[string]any{"Overall": true, "Preset": "custom", "PresetTabs": presetTabs("/bench", "custom", "/bench/custom"), "CustomList": true, "CustomPrompts": prompts})
}

// presetLabel names a bench run's board: a custom prompt was written by a person, so it is
// labeled "custom prompt" and never Minimal.
func presetLabel(presetID string) string {
	if presetID == "custom" {
		return "custom prompt"
	}
	return presetID
}

// benchRunFacts are the run page's benchmark facts (nil for freestyle runs).
type benchRunFacts struct {
	Preset, PresetShort, PresetURL, Seed, Sampler, Engine, CLI, EndReason, ThinkSetting string
	EndDetail, Quiet, Machine, MachineWhy                                               string
	EndNote                                                                             string // a passed run that a cap or the clock ended: its last patch passed (passedAtStop)
	DevBuild, CLIUnnamed, CLIRecorded                                                   bool   // from cliBuild: a source build, one with no version string, and any CLI version sent
	// Effort is the run's reasoning effort level (run.start think_effort), "" at the model's
	// default; EffortDetail says it was set and what the default is.
	Effort, EffortDetail string
}

func samplerText(raw sql.NullString) string {
	if !raw.Valid || raw.String == "" {
		return "·"
	}
	var m map[string]json.RawMessage
	if json.Unmarshal([]byte(raw.String), &m) != nil {
		return raw.String
	}
	if len(m) == 0 {
		return "none set"
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		if k != "seed" { // shown as the run's seed
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return "none set"
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+" "+string(m[k])) // "top_p 0.95" never wraps inside itself
	}
	return strings.Join(parts, " · ")
}

func orDot(v sql.NullString) string {
	if !v.Valid || v.String == "" {
		return "·"
	}
	return v.String
}

func benchURL(challengeID, preset, sha string) string {
	if preset == "minimal" {
		return "/c/" + challengeID + "?prompt=" + url.QueryEscape(sha)
	}
	return "/c/" + challengeID + "?preset=" + url.QueryEscape(preset) + "&prompt=" + url.QueryEscape(sha)
}
