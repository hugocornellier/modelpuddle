package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type traceBlock struct {
	Kind, Text, Detail, Tool, Path, In, Out, Running string
	New                                              string        // under token_count "new", the reply's prompt tokens not counted before
	HTML                                             template.HTML // a model message as safe Markdown
	ThinkingHTML                                     template.HTML // its thinking, as the same safe Markdown
	Inference                                        string
	Thinking                                         string
	Estimate                                         bool
	User, Model, ToolCall, Test, HasLedger           bool
	Empty                                            bool // a reply with no text, thinking or tool calls, and 0 tokens out
	Unreported                                       bool // a reply with content whose engine reported 0 tokens in and out
	Failed                                           bool // a tool call whose result was an error ("error: ...")
	TimedOut                                         bool // an empty last reply of a run that ended on the time limit
}

// reportHidden stands in for the reviewer's report on the run page for anyone but the run's
// owner: the report names the failing hidden tests and quotes their messages, which would
// teach the hidden suite to anyone who reads it.
const reportHidden = "The reviewer's report names the failing hidden tests, so only the run's owner can see it."

// traceBlocks is the run page's conversation. showReport is whether the viewer may read the
// reviewer's report (the run's owner); for anyone else its harness message is reportHidden.
func traceBlocks(b []byte, showReport bool) []traceBlock {
	var blocks []traceBlock
	var running int64
	// Under the bench rule token_count "new" (harness 0.3.0-dev on) the ledger counts each
	// prompt token once, as the run's totals do: the last counted reply's counts, if any.
	countNew, counted := false, false
	var lastPrompt, lastEval int64
	// fullBlock is the "context window full" block of the latest reply that filled the window
	// (-1 when none), which a compaction right after it (harness 0.3.2-dev on) rewords.
	fullBlock := -1
	for _, line := range bytes.Split(b, []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var v map[string]json.RawMessage
		if json.Unmarshal(line, &v) != nil {
			continue
		}
		switch field(v, "event") {
		case "run.start":
			// The system prompt holds the challenge's ticket (its description) and the file
			// list: show what the model was given, the file list folded.
			var rules struct {
				TokenCount string `json:"token_count"`
			}
			if json.Unmarshal(v["bench_rules"], &rules) == nil && rules.TokenCount == tokenCountNew {
				countNew = true
			}
			if prompt := field(v, "system_prompt"); prompt != "" {
				text, files, _ := strings.Cut(prompt, "\n\nFiles:\n")
				blocks = append(blocks, traceBlock{Kind: "❯ SYSTEM PROMPT · THE TICKET", Text: text, Detail: files, User: true})
			}
		case "user.msg":
			blocks = append(blocks, traceBlock{Kind: "❯ YOU", Text: field(v, "text"), User: true})
		case "harness.msg":
			text := field(v, "text")
			if field(v, "kind") == "repair" && !showReport {
				text = reportHidden
			}
			blocks = append(blocks, traceBlock{Kind: "❯ HARNESS · " + strings.ToUpper(field(v, "kind")), Text: text, User: true})
		case "llm.reply_cut":
			// Harness 0.2.3-dev on: the reply cap cut a reply before any tool call, and the
			// harness told the model so instead of ending its turn.
			blocks = append(blocks, traceBlock{Kind: "❯ HARNESS · REPLY CUT", Text: field(v, "text"), User: true})
		case "llm.response":
			block := traceBlock{Kind: "MODEL", Text: strings.TrimSpace(field(v, "text")), Detail: strings.TrimSpace(field(v, "thinking")), Model: true}
			if summaryFlag(v) {
				block.Kind = "MODEL · SUMMARY FOR COMPACTION"
			}
			block.HTML = modelMarkdown(block.Text)
			block.ThinkingHTML = modelMarkdown(block.Detail)
			timing := replyInference(v)
			block.Inference, block.Estimate = formatInference(timing.MS, timing.Source)
			var in, out int64
			if json.Unmarshal(v["prompt_eval_count"], &in) == nil && json.Unmarshal(v["eval_count"], &out) == nil {
				if countNew {
					if !jsonNull(v["prompt_eval_count"]) && !jsonNull(v["eval_count"]) {
						fresh := newPromptTokens(!counted, in, lastPrompt, lastEval)
						running += fresh + out
						block.New = formatCount(fresh)
						lastPrompt, lastEval, counted = in, out, true
					}
				} else {
					running += in + out
				}
				block.In, block.Out, block.Running = formatCount(in), formatCount(out), formatCount(running)
				block.HasLedger = true
				var calls []json.RawMessage
				json.Unmarshal(v["tool_calls"], &calls)
				block.Empty = out == 0 && block.Text == "" && block.Detail == "" && len(calls) == 0
				block.Unreported = in == 0 && out == 0 && !block.Empty
			}
			if thinking := replyThinking(v); thinking > 0 {
				block.Thinking = "~" + formatCount(thinking)
			}
			blocks = append(blocks, block)
			if string(v["context_full"]) == "true" && !summaryFlag(v) {
				fullBlock = len(blocks)
				blocks = append(blocks, traceBlock{Kind: "CONTEXT WINDOW FULL", Text: "The context window is full: the run ended here, and this reply's tool calls were not run", Test: true})
			}
			if string(v["repeat_abort"]) == "true" {
				blocks = append(blocks, traceBlock{Kind: "REPLY STOPPED", Text: "The engine stopped this reply because the model repeated the same token more than 100 times in a row: the run ended here, and the patch it had was graded", Test: true})
			}
		case "context.compact":
			if field(v, "trigger") == "context_full" && fullBlock >= 0 {
				blocks[fullBlock].Text = "The context window is full: this reply was dropped and its tool calls were not run"
			}
			fullBlock = -1
			blocks = append(blocks, traceBlock{Kind: "CONTEXT COMPACTED", Text: compactionText(v), Test: true})
			if notice := field(v, "notice"); notice != "" {
				blocks = append(blocks, traceBlock{Kind: "❯ HARNESS · CONTEXT NOTICE", Text: notice, User: true})
			}
		case "tool.call":
			var args map[string]json.RawMessage
			json.Unmarshal(v["arguments"], &args)
			pretty, _ := json.MarshalIndent(args, "", "  ")
			blocks = append(blocks, traceBlock{Kind: "TOOL CALL", Tool: field(v, "name"), Path: field(args, "path"), Detail: "Arguments:\n" + string(pretty), ToolCall: true})
		case "tool.result":
			name, output := field(v, "name"), field(v, "output")
			if len(blocks) > 0 && blocks[len(blocks)-1].ToolCall && blocks[len(blocks)-1].Tool == name {
				blocks[len(blocks)-1].Detail += "\nResult:\n" + output
				blocks[len(blocks)-1].Failed = toolFailed(output)
			} else {
				blocks = append(blocks, traceBlock{Kind: "TOOL RESULT", Tool: name, Detail: output, ToolCall: true, Failed: toolFailed(output)})
			}
		case "test.run":
			blocks = append(blocks, traceBlock{Kind: "TEST RESULT", Text: "Included tests ran", Test: true})
		case "repair.start":
			// Harness 0.3.0-dev on: attempt 1 ended, the server graded it, and its hidden tests
			// failed, so the conversation goes on with the reviewer's report (the next block).
			blocks = append(blocks, traceBlock{Kind: "ATTEMPT 2 · REPAIR", Text: "Attempt 2, the repair round. Attempt 1 ended here and was graded: its included tests passed, but the reviewer's hidden tests failed. The harness sends the model the reviewer's report once, and the model goes on in the same conversation.", Test: true})
		case "run.end":
			// A run cut off by the time limit while the model was still working ends on an
			// empty reply: say so where the reply would be.
			if field(v, "reason") == "timeout" {
				for i := len(blocks) - 1; i >= 0; i-- {
					if blocks[i].Model {
						blocks[i].TimedOut = blocks[i].Empty
						break
					}
				}
			}
		}
	}
	return blocks
}

// compactionText says what a context.compact event did (harness 0.3.2-dev on).
func compactionText(v map[string]json.RawMessage) string {
	var before int64
	json.Unmarshal(v["tokens_before"], &before)
	what := "the oldest tool output was dropped"
	switch field(v, "step") {
	case "summarize":
		what = "the model summarized the older conversation, which was dropped"
	case "elide_all":
		what = "the summary did not work, so all older tool output was dropped"
	}
	return fmt.Sprintf("Context compaction %s: the conversation reached %s tokens, so %s", string(v["compaction"]), formatCount(before), what)
}

// toolFailed is whether a tool result is an error: the CLI's tools answer a call they could
// not carry out (an edit whose old text is not found, a missing file, a refused repeat) with
// "error: ..." (tools.ErrorResult).
func toolFailed(output string) bool {
	return strings.HasPrefix(output, "error:")
}

// runRank is the run's position on its challenge's board in one ranking category (0 when it is
// not ranked there: it is not a board run, another run of its model ranks, or the category
// cannot measure it).
func (a *app) runRank(challengeID, runID, order string) (int, error) {
	category, ok := rankingByKey(order)
	if !ok {
		return 0, fmt.Errorf("unknown ranking %q", order)
	}
	rows, e := a.db.Query(`WITH best AS (SELECT r.id,r.user_id,r.tokens_total,r.human_turns,r.submitted_at,r.inference_ms,r.compute_flops,ROW_NUMBER() OVER (PARTITION BY r.model_name ORDER BY `+prefixed(category.Order, "r")+`) AS model_rank FROM runs r WHERE r.challenge_id=? AND r.status='passed' AND `+category.runs(a.boardRuns("r"))+category.Filter+`) SELECT id FROM best WHERE model_rank=1 ORDER BY `+category.Order, challengeID)
	if e != nil {
		return 0, e
	}
	defer rows.Close()
	rank := 0
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			return 0, e
		}
		rank++
		if id == runID {
			return rank, nil
		}
	}
	return 0, rows.Err()
}

func (a *app) runPage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var name, owner, challengeID, model, quant, status, mode, harness string
	var demo bool
	var in, out, total, turns, submitted int64
	var pp, pt, hp, ht, inferenceMS, totalParams, activeParams, flops, modelBytes sql.NullInt64
	var inferenceSource, hardware sql.NullString
	var think bool
	var track, errorCode string
	var presetID, presetSHA, endReason, engine, cliVersion, thinkSetting, sampler, machine, thinkEffort, thinkDefault sql.NullString
	var machineQuiet sql.NullBool
	var thinkUsed bool // thinking text seen; runs from before that was recorded fall back to the think flag
	var seed sql.NullInt64
	var rep repairColumns
	e := a.db.QueryRow(`SELECT u.name,u.demo,r.user_id,r.challenge_id,r.model_name,r.model_quant,r.status,r.mode,r.harness_version,r.tokens_in,r.tokens_out,r.tokens_total,r.human_turns,r.submitted_at,r.public_passed,r.public_total,r.hidden_passed,r.hidden_total,r.inference_ms,r.inference_source,r.hardware,r.think,r.total_params,r.active_params,r.compute_flops,r.model_bytes,r.track,COALESCE(r.error_code,''),r.preset_id,r.preset_sha256,r.seed,r.end_reason,r.engine_version,r.cli_version,r.think_setting,r.sampler,r.machine_quiet,r.machine,COALESCE(r.thinking_seen,r.think),r.repair_state,r.repair_report,r.repair_offered_at,r.attempt1_status,COALESCE(r.attempt1_error_code,''),r.attempt1_public_passed,r.attempt1_public_total,r.attempt1_hidden_passed,r.attempt1_hidden_total,r.attempt1_tokens_total,r.attempt1_inference_ms,r.think_effort,r.think_default FROM runs r JOIN users u ON u.id=r.user_id WHERE r.id=?`, id).Scan(&name, &demo, &owner, &challengeID, &model, &quant, &status, &mode, &harness, &in, &out, &total, &turns, &submitted, &pp, &pt, &hp, &ht, &inferenceMS, &inferenceSource, &hardware, &think, &totalParams, &activeParams, &flops, &modelBytes, &track, &errorCode, &presetID, &presetSHA, &seed, &endReason, &engine, &cliVersion, &thinkSetting, &sampler, &machineQuiet, &machine, &thinkUsed, &rep.state, &rep.report, &rep.offeredAt, &rep.status, &rep.errorCode, &rep.pp, &rep.pt, &rep.hp, &rep.ht, &rep.tokens, &rep.inferenceMS, &thinkEffort, &thinkDefault)
	if e == sql.ErrNoRows {
		a.notFound(w, r)
		return
	}
	if e != nil {
		fail(w, 500, "run unavailable")
		return
	}
	viewer, signedIn := a.session(r)
	isOwner := signedIn && viewer.ID == owner
	if isOwner {
		// The owner's page can hold the reviewer's report; no shared cache may keep it.
		w.Header().Set("Cache-Control", "private, no-store")
	}
	if !isOwner && (status == "queued" || status == "grading" || status == "rejected") {
		a.notFound(w, r)
		return
	}
	trace, e := os.ReadFile(filepath.Join(a.c.dataDir, "runs", id, "trace.jsonl"))
	if e != nil {
		fail(w, 500, "run unavailable")
		return
	}
	patch, e := os.ReadFile(filepath.Join(a.c.dataDir, "runs", id, "final.patch"))
	if e != nil {
		fail(w, 500, "run unavailable")
		return
	}
	var nudges int
	var bench *benchRunFacts
	backURL := "/c/" + challengeID
	if track == "benchmark" {
		bench = &benchRunFacts{Preset: presetLabel(presetID.String), Seed: "not recorded", Sampler: samplerText(sampler), Engine: orWords(engine, "not recorded"), EndReason: orWords(endReason, "not recorded"), ThinkSetting: orWords(thinkSetting, "not recorded"), Quiet: "unknown", Machine: machineText(machine), MachineWhy: machineWhy(machine)}
		if engine.Valid && engine.String != "" {
			bench.Engine = "Ollama " + engine.String
		}
		if text, ok := endReasonText[endReason.String]; ok {
			bench.EndReason, bench.EndDetail = endReasonShort[endReason.String], text
		}
		if endReason.String == "cap_hit" {
			if detail, ok := capEndText[traceEndCap(trace)]; ok {
				bench.EndDetail = detail
			}
		}
		if status == "passed" && endReason.String != "done" && endReason.String != "" {
			bench.EndNote = passedAtStop
		}
		nudges = nudgeCount(a.c.dataDir, id)
		bench.CLI, bench.DevBuild, bench.CLIUnnamed = cliBuild(cliVersion)
		bench.CLIRecorded = strings.TrimSpace(cliVersion.String) != ""
		if machineQuiet.Valid {
			bench.Quiet = map[bool]string{true: "quiet", false: "busy"}[machineQuiet.Bool]
		}
		if seed.Valid {
			bench.Seed = fmt.Sprint(seed.Int64)
		}
		if thinkEffort.String != "" {
			bench.Effort = thinkEffort.String
			bench.EffortDetail = "set with --think-effort"
			if thinkDefault.String != "" {
				bench.EffortDetail += "; the model's default is " + thinkDefault.String
			}
		}
		if len(presetSHA.String) == 64 {
			bench.PresetShort = presetSHA.String[:12]
			bench.PresetURL = benchURL(challengeID, presetID.String, presetSHA.String)
		}
	}
	// Board rank, in words where the run has none: why it is not on a board, or why one
	// ranking leaves it out.
	var rankLines []rankLine
	boardRun := track == "benchmark" && presetID.String == "minimal" && presetSHA.String == currentPresetSHA("minimal")
	var harnessLine string
	if track == "benchmark" && (status == "passed" || status == "failed") {
		if harnessLine, e = a.harnessNote(id, harness); e != nil {
			fail(w, 500, "run unavailable")
			return
		}
	}
	switch {
	case track != "benchmark":
		rankLines = []rankLine{{Label: "not ranked: the boards count benchmark runs only"}}
	case harnessLine != "":
		rankLines = []rankLine{{Label: harnessLine}}
	case status != "passed":
		rankLines = []rankLine{{Label: "not ranked: the run did not pass"}}
		// With partial credit on, a failed run the Score counts says what it counts there.
		if benchPartialCredit && boardRun && a.effortShown(challengeID, model) == thinkEffort.String {
			credit, e := runPartialCredit(a.db, id)
			if e != nil {
				fail(w, 500, "run unavailable")
				return
			}
			if credit > 0 {
				rankLines = []rankLine{{Label: "not solved; counts " + partialCreditText(credit) + " in the Score (partial credit)"}}
			}
		}
	case !boardRun:
		rankLines = []rankLine{{Label: "not ranked: the boards count the current minimal prompt only"}}
	case a.effortShown(challengeID, model) != thinkEffort.String:
		rankLines = []rankLine{{Label: "not ranked: the boards show this model at " + effortName(a.effortShown(challengeID, model))}}
	default:
		for _, category := range rankings {
			n, e := a.runRank(challengeID, id, category.Key)
			if e != nil {
				fail(w, 500, "run unavailable")
				return
			}
			line := rankLine{Label: strings.ToLower(category.Name), URL: "/c/" + challengeID + "?sort=" + category.Key}
			switch {
			case n > 0:
				line.Rank = fmt.Sprintf("#%d", n)
			case category.Key == "time" && (!inferenceMS.Valid || inferenceSource.String != "measured"):
				line.Label = "fastest: not ranked, the time was not measured"
			case category.Key == "time" && !machineQuiet.Valid:
				line.Label = "fastest: not ranked, the machine was not checked for quiet"
			case category.Key == "time" && !machineQuiet.Bool:
				line.Label = "fastest: not ranked, the machine was busy"
			case category.Key == "compute" && !activeParams.Valid:
				line.Label = "least compute: not ranked, " + noActiveParams
			default:
				line.Label = strings.ToLower(category.Name) + ": not ranked, another run of this model is its best"
			}
			rankLines = append(rankLines, line)
		}
	}
	params := noActiveParams
	if activeParams.Valid {
		params = formatParams(activeParams.Int64) + " active params"
		if totalParams.Valid && totalParams.Int64 != activeParams.Int64 {
			params += " of " + formatParams(totalParams.Int64)
		}
	}
	modeTitle := strings.ToUpper(mode[:1]) + mode[1:]
	inferenceText, estimate := formatInference(inferenceMS, inferenceSource)
	edits := editsOf(a.c.dataDir, id)
	outcomeWords := outcomeOf(status, errorCode, pp, pt, hp, ht, suiteSize(a.db, challengeID), edits)
	result, resultDetail := outcomeWords.Result, outcomeWords.Detail
	verdict := fmt.Sprintf("%s · %s", strings.ToUpper(status), result)
	why := a.runFailReason(id)
	if status == "passed" && track == "benchmark" && endReason.String == endRepeatAbort {
		why = repeatSolved
	}
	if why.Label != "" {
		verdict = fmt.Sprintf("%s · %s · %s", strings.ToUpper(status), why.Label, result)
	}
	if status == "passed" && rep.state.String == "graded" && rep.status.String != "passed" && benchHarnesses[harness].Repair != nil {
		verdict += " · " + repairedSolveText
	}
	// The headline: which model, on which challenge, and how it went.
	outcome := status
	if (status == "passed" || status == "failed") && inferenceMS.Valid {
		outcome += ", " + strings.ReplaceAll(inferenceText, " ", "\u00a0") // "42.6 s" stays on one line
	}
	computeText := formatCompute(flops)
	if !flops.Valid {
		computeText = "n/a"
	}
	sizeText := formatModelBytes(modelBytes)
	if !modelBytes.Valid {
		sizeText = "not recorded"
	}
	noPatch := "" // why the Final patch box is empty, in the banner's words
	if strings.TrimSpace(string(patch)) == "" {
		noPatch = edits.noPatchWhy()
	}
	verdictClass := "wait"
	if status == "passed" {
		verdictClass = "pass"
	} else if status == "failed" {
		verdictClass = "fail"
	}
	badge := modelBadge{Family: familyOf(model), Colour: -1}
	if badges, e := a.modelBadges(); e == nil {
		badge = badges.of(model)
	}
	a.renderPage(w, r, modelDisplayName(model)+" · "+challengeID, runBody, map[string]any{"Badge": badge, "Outcome": outcome, "RankLines": rankLines, "Nudges": nudges, "ID": id, "Player": name, "Demo": demo, "Challenge": challengeID, "Model": model, "Quant": quant, "Mode": mode, "ModeTitle": modeTitle, "Status": status, "Verdict": verdict, "ResultDetail": resultDetail, "FailDetail": why.Detail, "VerdictClass": verdictClass, "Total": formatCount(total), "In": formatCount(in), "Out": formatCount(out), "Turns": turns, "Inference": inferenceText, "Estimate": estimate, "Hardware": hardware.String, "Date": time.Unix(0, submitted).UTC().Format("2006-01-02 15:04 UTC"), "Harness": harness, "ModelSize": sizeText, "Compute": computeText, "Params": params, "Blocks": traceBlocks(trace, isOwner), "Think": think, "ThinkUsed": thinkUsed, "ThinkingTotal": thinkingTotalText(trace), "Patch": string(patch), "License": a.challengeLicense(challengeID), "LicenseURL": licenseURL(challengeID), "NoPatch": noPatch, "Bench": bench, "BackURL": backURL, "Repair": a.repairFacts(rep, harness, status, challengeID, edits, isOwner)})
}

// rankLine is one line of a run's board rank: its rank on one board (Rank, linked), or with
// no Rank, why it has none.
type rankLine struct{ Rank, Label, URL string }

// traceEndCap is run.end's cap ("" when the trace has none).
func traceEndCap(b []byte) string {
	lines := bytes.Split(bytes.TrimSpace(b), []byte("\n"))
	var v map[string]json.RawMessage
	if json.Unmarshal(lines[len(lines)-1], &v) != nil || field(v, "event") != "run.end" {
		return ""
	}
	return field(v, "cap")
}

// endReasonContextFull is the end detail of a run that the full context window ended
// (harness 0.2.1-dev on), a cap_hit of its own.
const endReasonContextFull = "the conversation filled the context window"

// capEndText is the end detail of a cap_hit run by run.end's cap, where the trace names it.
var capEndText = map[string]string{
	contextFullCap: endReasonContextFull,
	requestCap:     "it used up its model requests for a turn",
	tokenCap:       "it used up its token budget",
	turnCap:        "it used up its turns",
}

// passedAtStop explains a passed run that a cap, the clock or the engine ended: the server grades
// the patch the run had when it stopped.
const passedAtStop = "the patch it had when it stopped still passed every test"

// endReasonShort and endReasonText say in words why a bench run ended (benchEndReasons).
var (
	endReasonShort = map[string]string{"done": "finished", "cap_hit": "cap hit", "timeout": "timed out", endRepeatAbort: "stuck repeating"}
	endReasonText  = map[string]string{"done": "the model stopped on its own", "cap_hit": "it reached a turn, request or token cap", "timeout": "it ran out of time", endRepeatAbort: "the engine stopped a reply that repeated the same token more than 100 times in a row"}
)

// orWords is v, or the words when v is empty.
func orWords(v sql.NullString, words string) string {
	if !v.Valid || v.String == "" {
		return words
	}
	return v.String
}

// patchGradeErrorText explains a bench run that failed because its patch broke grading.
var patchGradeErrorText = map[string]string{
	"grading_timeout":     "The tests did not finish within the grading time limit.",
	"output_limit":        "The tests printed more output than the grader keeps.",
	"grading_failed":      "The test container exited with an error.",
	"invalid_test_report": "The patch broke the build or the test setup, so the tests wrote no usable report.",
	"patch_apply_failed":  "The patch did not apply to the challenge repo.",
}

// thinkingTotalText is the run's estimated thinking tokens (replyThinking, summed over its
// replies) for the summary, or "" when the run reports none.
func thinkingTotalText(trace []byte) string {
	var total int64
	for _, line := range bytes.Split(trace, []byte("\n")) {
		var v map[string]json.RawMessage
		if len(line) == 0 || json.Unmarshal(line, &v) != nil || field(v, "event") != "llm.response" {
			continue
		}
		total += replyThinking(v)
	}
	if total == 0 {
		return ""
	}
	return "~" + formatCount(total)
}

// replyThinking estimates one reply's thinking tokens. Ollama counts thinking and answer in one
// eval_count, so the split is by length: thinking over thinking plus answer, where the answer
// is the text and the tool calls (their names and arguments). Earlier CLIs left the tool calls
// out of their thinking_tokens_est, so a reply that only thought and called tools came out as
// all thinking; the estimate is made again here from the trace. A reply with no
// thinking text keeps the CLI's figure.
func replyThinking(v map[string]json.RawMessage) int64 {
	var eval int64
	think := len(field(v, "thinking"))
	if think == 0 {
		var n int64
		if json.Unmarshal(v["thinking_tokens_est"], &n) == nil && n > 0 {
			return n
		}
		return 0
	}
	if json.Unmarshal(v["eval_count"], &eval) != nil || eval <= 0 {
		return 0
	}
	answer := len(field(v, "text"))
	var calls []struct {
		Function struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		} `json:"function"`
	}
	if json.Unmarshal(v["tool_calls"], &calls) == nil {
		for _, c := range calls {
			var compact bytes.Buffer
			if json.Compact(&compact, c.Function.Arguments) != nil {
				compact.Reset()
				compact.Write(c.Function.Arguments)
			}
			answer += len(c.Function.Name) + compact.Len()
		}
	}
	return int64(math.Round(float64(eval) * float64(think) / float64(think+answer)))
}
