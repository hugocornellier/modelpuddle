package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type traceBlock struct {
	Kind, Text, Detail, Tool, Path, In, Out, Running string
	Inference                                        string
	Thinking                                         string
	Estimate                                         bool
	User, Model, ToolCall, Test, HasLedger           bool
}

func traceBlocks(b []byte) []traceBlock {
	var blocks []traceBlock
	var running int64
	for _, line := range bytes.Split(b, []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var v map[string]json.RawMessage
		if json.Unmarshal(line, &v) != nil {
			continue
		}
		switch field(v, "event") {
		case "user.msg":
			blocks = append(blocks, traceBlock{Kind: "❯ YOU", Text: field(v, "text"), User: true})
		case "harness.msg":
			blocks = append(blocks, traceBlock{Kind: "❯ HARNESS · " + strings.ToUpper(field(v, "kind")), Text: field(v, "text"), User: true})
		case "llm.response":
			block := traceBlock{Kind: "MODEL", Text: field(v, "text"), Detail: field(v, "thinking"), Model: true}
			timing := replyInference(v)
			block.Inference, block.Estimate = formatInference(timing.MS, timing.Source)
			var in, out int64
			if json.Unmarshal(v["prompt_eval_count"], &in) == nil && json.Unmarshal(v["eval_count"], &out) == nil {
				running += in + out
				block.In, block.Out, block.Running = formatCount(in), formatCount(out), formatCount(running)
				block.HasLedger = true
			}
			var thinking int64
			if json.Unmarshal(v["thinking_tokens_est"], &thinking) == nil && thinking > 0 {
				block.Thinking = "~" + formatCount(thinking)
			}
			blocks = append(blocks, block)
		case "tool.call":
			var args map[string]json.RawMessage
			json.Unmarshal(v["arguments"], &args)
			pretty, _ := json.MarshalIndent(args, "", "  ")
			blocks = append(blocks, traceBlock{Kind: "TOOL CALL", Tool: field(v, "name"), Path: field(args, "path"), Detail: "Arguments:\n" + string(pretty), ToolCall: true})
		case "tool.result":
			name := field(v, "name")
			if len(blocks) > 0 && blocks[len(blocks)-1].ToolCall && blocks[len(blocks)-1].Tool == name {
				blocks[len(blocks)-1].Detail += "\nResult:\n" + field(v, "output")
			} else {
				blocks = append(blocks, traceBlock{Kind: "TOOL RESULT", Tool: name, Detail: field(v, "output"), ToolCall: true})
			}
		case "test.run":
			blocks = append(blocks, traceBlock{Kind: "TEST RESULT", Text: "Included tests ran", Test: true})
		}
	}
	return blocks
}

// runRank is the run's position on its board in one ranking category (0 when it is not ranked
// there: another of the player's runs ranks, or the category cannot measure it).
func (a *app) runRank(challengeID, mode, runID, order string) (int, error) {
	category, ok := rankingByKey(order)
	if !ok {
		return 0, fmt.Errorf("unknown ranking %q", order)
	}
	rows, e := a.db.Query(`WITH best AS (SELECT r.id,r.user_id,r.tokens_total,r.human_turns,r.submitted_at,r.inference_ms,r.compute_flops,ROW_NUMBER() OVER (PARTITION BY r.user_id ORDER BY `+prefixed(category.Order, "r")+`) AS player_rank FROM runs r WHERE r.challenge_id=? AND r.mode=? AND r.status='passed' AND r.track='freestyle'`+category.Filter+`) SELECT id FROM best WHERE player_rank=1 ORDER BY `+category.Order, challengeID, mode)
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
	var presetID, presetSHA, endReason, engine, cliVersion, thinkSetting, sampler, machine sql.NullString
	var machineQuiet sql.NullBool
	var seed sql.NullInt64
	e := a.db.QueryRow(`SELECT u.name,u.demo,r.user_id,r.challenge_id,r.model_name,r.model_quant,r.status,r.mode,r.harness_version,r.tokens_in,r.tokens_out,r.tokens_total,r.human_turns,r.submitted_at,r.public_passed,r.public_total,r.hidden_passed,r.hidden_total,r.inference_ms,r.inference_source,r.hardware,r.think,r.total_params,r.active_params,r.compute_flops,r.model_bytes,r.track,COALESCE(r.error_code,''),r.preset_id,r.preset_sha256,r.seed,r.end_reason,r.engine_version,r.cli_version,r.think_setting,r.sampler,r.machine_quiet,r.machine FROM runs r JOIN users u ON u.id=r.user_id WHERE r.id=?`, id).Scan(&name, &demo, &owner, &challengeID, &model, &quant, &status, &mode, &harness, &in, &out, &total, &turns, &submitted, &pp, &pt, &hp, &ht, &inferenceMS, &inferenceSource, &hardware, &think, &totalParams, &activeParams, &flops, &modelBytes, &track, &errorCode, &presetID, &presetSHA, &seed, &endReason, &engine, &cliVersion, &thinkSetting, &sampler, &machineQuiet, &machine)
	if e == sql.ErrNoRows {
		a.notFound(w, r)
		return
	}
	if e != nil {
		fail(w, 500, "run unavailable")
		return
	}
	if status == "queued" || status == "grading" || status == "rejected" {
		viewer, ok := a.session(r)
		if !ok || viewer.ID != owner {
			a.notFound(w, r)
			return
		}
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
	ranks := map[string]int{}
	var bench *benchRunFacts
	backURL := "/c/" + challengeID + "?board=" + mode
	if track == "benchmark" {
		bench = &benchRunFacts{Preset: presetLabel(presetID.String), Seed: "·", Sampler: samplerText(sampler), Engine: orDot(engine), CLI: orDot(cliVersion), EndReason: orDot(endReason), ThinkSetting: orDot(thinkSetting), Quiet: "unknown", Machine: machineText(machine)}
		if machineQuiet.Valid {
			bench.Quiet = map[bool]string{true: "quiet", false: "not quiet"}[machineQuiet.Bool]
		}
		if seed.Valid {
			bench.Seed = fmt.Sprint(seed.Int64)
		}
		if len(presetSHA.String) == 64 {
			bench.PresetShort = presetSHA.String[:12]
			bench.PresetURL = benchURL(challengeID, presetID.String, presetSHA.String)
			backURL = bench.PresetURL
		}
	}
	if status == "passed" && track != "benchmark" {
		for _, category := range rankings {
			if ranks[category.Key], e = a.runRank(challengeID, mode, id, category.Key); e != nil {
				fail(w, 500, "run unavailable")
				return
			}
		}
	}
	params := "parameter count not recorded"
	if activeParams.Valid {
		params = formatParams(activeParams.Int64) + " active params"
		if totalParams.Valid && totalParams.Int64 != activeParams.Int64 {
			params += " of " + formatParams(totalParams.Int64)
		}
	}
	modeTitle := strings.ToUpper(mode[:1]) + mode[1:]
	inferenceText, estimate := formatInference(inferenceMS, inferenceSource)
	result, resultDetail := displayResult(status, pp, pt, hp, ht)
	if status == "failed" && errorCode == "no_patch" {
		result = "No patch: the run changed no file"
	}
	if status == "failed" && patchGradeErrors[errorCode] {
		resultDetail = patchGradeErrorText[errorCode]
	}
	verdict := fmt.Sprintf("%s · %s", strings.ToUpper(status), result)
	verdictClass := "wait"
	if status == "passed" {
		verdictClass = "pass"
	} else if status == "failed" {
		verdictClass = "fail"
	}
	a.renderPage(w, r, "Run "+id, runBody, map[string]any{"ID": id, "Player": name, "Demo": demo, "Challenge": challengeID, "Model": model, "Quant": quant, "Mode": mode, "ModeTitle": modeTitle, "Status": status, "Verdict": verdict, "ResultDetail": resultDetail, "VerdictClass": verdictClass, "Total": formatCount(total), "In": formatCount(in), "Out": formatCount(out), "Turns": turns, "Inference": inferenceText, "Estimate": estimate, "Hardware": hardware.String, "Date": time.Unix(0, submitted).UTC().Format("2006-01-02"), "Harness": harness, "RankTime": ranks["time"], "RankCompute": ranks["compute"], "RankTokens": ranks["tokens"], "ModelSize": formatModelBytes(modelBytes), "Compute": formatCompute(flops), "Params": params, "Blocks": traceBlocks(trace), "Think": think, "ThinkingTotal": thinkingTotalText(trace), "Patch": string(patch), "Bench": bench, "BackURL": backURL})
}

// patchGradeErrorText explains a bench run that failed because its patch broke grading.
var patchGradeErrorText = map[string]string{
	"grading_timeout":     "The tests did not finish within the grading time limit.",
	"output_limit":        "The tests printed more output than the grader keeps.",
	"grading_failed":      "The test container exited with an error.",
	"invalid_test_report": "The tests wrote no usable report.",
	"patch_apply_failed":  "The patch did not apply to the challenge repo.",
}

// thinkingTotalText is the run's estimated thinking tokens (the llm.response
// thinking_tokens_est sum, estimated by the CLI from the thinking and answer text lengths)
// for the summary, or "" when the run reports none.
func thinkingTotalText(trace []byte) string {
	var total int64
	for _, line := range bytes.Split(trace, []byte("\n")) {
		var v map[string]json.RawMessage
		if len(line) == 0 || json.Unmarshal(line, &v) != nil || field(v, "event") != "llm.response" {
			continue
		}
		var n int64
		if json.Unmarshal(v["thinking_tokens_est"], &n) == nil && n > 0 {
			total += n
		}
	}
	if total == 0 {
		return ""
	}
	return "~" + formatCount(total)
}
