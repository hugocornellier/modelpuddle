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
			blocks = append(blocks, traceBlock{Kind: "TEST RESULT", Text: field(v, "summary"), Test: true})
		}
	}
	return blocks
}

func (a *app) runRank(challengeID, mode, model, runID string) (int, error) {
	rows, e := a.db.Query(`WITH best AS (SELECT r.id,r.user_id,r.tokens_total,r.human_turns,r.submitted_at,ROW_NUMBER() OVER (PARTITION BY r.user_id ORDER BY r.tokens_total,r.human_turns,r.submitted_at,r.id) AS player_rank FROM runs r WHERE r.challenge_id=? AND r.mode=? AND r.model_name=? AND r.status='passed') SELECT id FROM best WHERE player_rank=1 ORDER BY tokens_total,human_turns,submitted_at,id`, challengeID, mode, model)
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
	var pp, pt, hp, ht, inferenceMS sql.NullInt64
	var inferenceSource, hardware sql.NullString
	e := a.db.QueryRow(`SELECT u.name,u.demo,r.user_id,r.challenge_id,r.model_name,r.model_quant,r.status,r.mode,r.harness_version,r.tokens_in,r.tokens_out,r.tokens_total,r.human_turns,r.submitted_at,r.public_passed,r.public_total,r.hidden_passed,r.hidden_total,r.inference_ms,r.inference_source,r.hardware FROM runs r JOIN users u ON u.id=r.user_id WHERE r.id=?`, id).Scan(&name, &demo, &owner, &challengeID, &model, &quant, &status, &mode, &harness, &in, &out, &total, &turns, &submitted, &pp, &pt, &hp, &ht, &inferenceMS, &inferenceSource, &hardware)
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
	var firstRun string
	a.db.QueryRow("SELECT id FROM runs WHERE challenge_id=? AND mode=? AND status='passed' ORDER BY completed_at,submitted_at,id LIMIT 1", challengeID, mode).Scan(&firstRun)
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
	rank := 0
	if status == "passed" {
		rank, e = a.runRank(challengeID, mode, model, id)
		if e != nil {
			fail(w, 500, "run unavailable")
			return
		}
	}
	modeTitle := strings.ToUpper(mode[:1]) + mode[1:]
	turnUnit := "turns"
	if turns == 1 {
		turnUnit = "turn"
	}
	inferenceText, estimate := formatInference(inferenceMS, inferenceSource)
	verdict := strings.ToUpper(status)
	if pt.Valid {
		verdict = fmt.Sprintf("%s · public %d/%d · hidden %d/%d", verdict, pp.Int64, pt.Int64, hp.Int64, ht.Int64)
	}
	verdictClass := "wait"
	if status == "passed" {
		verdictClass = "pass"
	} else if status == "failed" {
		verdictClass = "fail"
	}
	a.renderPage(w, r, "Run "+id, runBody, map[string]any{"ID": id, "Player": name, "Demo": demo, "Challenge": challengeID, "Model": model, "Quant": quant, "Mode": mode, "ModeTitle": modeTitle, "Status": status, "Verdict": verdict, "VerdictClass": verdictClass, "Total": formatCount(total), "In": formatCount(in), "Out": formatCount(out), "Turns": turns, "TurnUnit": turnUnit, "Inference": inferenceText, "Estimate": estimate, "Hardware": hardware.String, "Date": time.Unix(0, submitted).UTC().Format("2006-01-02"), "Harness": harness, "Rank": rank, "First": id == firstRun, "Blocks": traceBlocks(trace), "Patch": string(patch)})
}
