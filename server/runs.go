package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const maxTrace = 5 * 1024 * 1024
const maxPatch = 256 * 1024
const maxMultipart = 6 * 1024 * 1024

// freestyleClosed is the message a refused freestyle upload gets; the CLI prints it.
const freestyleClosed = "ModelPuddle now ranks benchmark runs only, so runs played with your own prompts are no longer accepted. Run the benchmark with CLI 0.4.0 or newer: puddle bench --preset minimal --challenge <id> --submit"

type score struct {
	In, Out, Total, Turns         int64
	Model, Quant, Digest, Harness string
	Inference                     inferenceTiming
	Hardware                      sql.NullString
	Think                         bool // the run used thinking (run.start think), the player\'s choice
	// TotalParams and ActiveParams are the model's parameter counts from the identity (null when
	// the CLI could not measure them); nominal compute is 2 × ActiveParams × Total.
	TotalParams, ActiveParams sql.NullInt64
	ModelBytes                sql.NullInt64
	// EndReason is run.end reason; ThinkSetting is run.start think_setting when present.
	EndReason    string
	ThinkSetting sql.NullString
	// ThinkEffort and ThinkDefault are a bench run's run.start think_effort (the reasoning
	// effort level the run sent, null at the model's default) and think_default (the default
	// level the engine named, null when none); validateBench checks them.
	ThinkEffort, ThinkDefault sql.NullString
	// Bench is a run.start with bench: true; Start keeps the raw run.start fields and
	// UserMessages and HarnessMessages every user.msg and harness.msg event, for bench
	// validation (bench.go).
	Bench           bool
	Start           map[string]json.RawMessage
	UserMessages    []string
	HarnessMessages []harnessMessage
	// FirstReply is the trace line of the first llm.response (0 when there is none),
	// HumanLike the names of events that look like human input other than user.msg, and
	// Interrupts the number of user.interrupt events.
	FirstReply int
	HumanLike  []string
	Interrupts int
	// MaxPromptEval and MaxEval are the largest llm.response counts, and ThinkingSeen whether
	// a reply carried thinking or reasoning (any non-empty JSON value), which bench validation
	// checks against run.start.
	MaxPromptEval, MaxEval int64
	ThinkingSeen           bool
	// Replies are the llm.response events that carry both counts, LastReply and
	// LastToolResult the trace lines of the last llm.response and tool.result (0 when there is
	// none), and EndCap run.end's cap, for the context window check of harness 0.2.1-dev on
	// (bench.go).
	Replies                   []replyWindow
	LastReply, LastToolResult int
	EndCap                    string
	// Machine is a bench run's run.end machine and quiet_gate (nil when the CLI sent neither),
	// and Memory its run.end engine_memory (nil when the CLI sent none).
	Machine *benchRecord
	Memory  *engineMemory
	// RepairReport is, on a repair upload (attempt 2), the report the server sent for attempt
	// 1, which the trace must send the model exactly once (validateBench); "" otherwise.
	RepairReport string
	// Tools are a bench run's tool.call and tool.result events in trace order, for the
	// repeated-failure and error_kind checks of harness 0.3.1-dev on (run_records.go).
	Tools []toolEvent
	// Compaction is what the compaction checks of harness 0.3.2-dev on read (compaction.go):
	// the trace's events in order, its context.compact events and summary replies, and
	// run.end totals.compactions.
	Compaction compactionTrace
}

// replyWindow is one counted reply at trace line Line: its prompt and reply token counts.
// Summary is a summary reply of a compaction (harness 0.3.2-dev on).
type replyWindow struct {
	Line         int
	Prompt, Eval int64
	Summary      bool
}

// harnessMessage is a message the CLI sent itself (kind "preset" or "nudge"), never a human's,
// at trace line Line.
type harnessMessage struct {
	Kind, Text string
	Line       int
}

// isJSONBool reports whether raw is true or false, and stores it in out.
func isJSONBool(raw json.RawMessage, out *bool) bool {
	t := strings.TrimSpace(string(raw))
	if t != "true" && t != "false" {
		return false
	}
	*out = t == "true"
	return true
}

// humanLikeEvent is an event name that looks like human input: human.* or user.* in any case
// and with surrounding spaces, other than the exact names user.msg (counted as a human message)
// and user.interrupt (counted on its own), so " user.msg" or "User.msg" is refused, not ignored.
func humanLikeEvent(event string) bool {
	name := strings.ToLower(strings.TrimSpace(event))
	return (strings.HasPrefix(name, "human") || strings.HasPrefix(name, "user")) && event != "user.msg" && event != "user.interrupt"
}

// nonEmptyJSON is a value that carries something: anything but a missing field, null, "",
// [] or {}. A number or a boolean counts, so thinking sent in any JSON type is seen.
func nonEmptyJSON(raw json.RawMessage) bool {
	var out bytes.Buffer
	if len(raw) == 0 || json.Compact(&out, raw) != nil {
		return false
	}
	switch out.String() {
	case "null", `""`, "[]", "{}":
		return false
	}
	return true
}

func field(raw map[string]json.RawMessage, key string) string {
	var s string
	json.Unmarshal(raw[key], &s)
	return s
}
func integer(raw map[string]json.RawMessage, key string) (int64, error) {
	var n int64
	e := json.Unmarshal(raw[key], &n)
	if e != nil || n < 0 {
		return 0, errors.New("invalid " + key)
	}
	return n, nil
}

func parseTrace(b []byte, challengeID, patchHash string) (score, error) {
	return parseTraceTrack(b, challengeID, patchHash, false)
}

// parseTraceTrack parses a trace for the freestyle track (bench false: the run must end with
// done, exactly as before benchmarks) or the benchmark track (bench true: run.start must say
// bench: true, and done, cap_hit, timeout and repeat_abort are all accepted end reasons).
func parseTraceTrack(b []byte, challengeID, patchHash string, bench bool) (score, error) {
	if !utf8.Valid(b) || len(b) == 0 {
		return score{}, errors.New("trace must be UTF-8 JSON Lines")
	}
	lines := bytes.Split(bytes.TrimSuffix(b, []byte("\n")), []byte("\n"))
	if len(lines) < 3 {
		return score{}, errors.New("trace too short")
	}
	var result score
	var claimedInference *int64
	seenStart, seenEnd := false, false
	for i, line := range lines {
		if len(line) == 0 {
			return score{}, errors.New("blank trace line")
		}
		var v map[string]json.RawMessage
		if e := json.Unmarshal(line, &v); e != nil || v == nil {
			return score{}, errors.New("malformed trace JSON")
		}
		event := field(v, "event")
		if i == 0 {
			version, e := integer(v, "version")
			if event != "schema" || e != nil || version != 1 {
				return score{}, errors.New("unknown trace schema")
			}
			continue
		}
		if seenEnd {
			return score{}, errors.New("events after run.end")
		}
		result.Compaction.note(event, v, i)
		if event == "run.start" {
			if seenStart || i != 1 || field(v, "challenge_id") != challengeID {
				return score{}, errors.New("invalid run.start")
			}
			seenStart = true
			result.Harness = field(v, "harness_version")
			result.Start = v
			if raw, present := v["bench"]; present && !isJSONBool(raw, &result.Bench) {
				return score{}, fmt.Errorf("run.start bench must be a JSON boolean, not %s", raw)
			}
			if result.Bench != bench {
				if bench {
					return score{}, errors.New("bench upload but run.start does not say bench: true")
				}
				return score{}, errors.New("bench trace: upload it as a bench run (bench=1)")
			}
			if setting := field(v, "think_setting"); setting != "" {
				result.ThinkSetting = sql.NullString{String: setting, Valid: true}
			}
			if level := field(v, "think_effort"); level != "" {
				result.ThinkEffort = sql.NullString{String: level, Valid: true}
			}
			if level := field(v, "think_default"); level != "" {
				result.ThinkDefault = sql.NullString{String: level, Valid: true}
			}
			var identity map[string]json.RawMessage
			if json.Unmarshal(v["model_identity"], &identity) != nil {
				return score{}, errors.New("missing model identity")
			}
			result.Model = field(identity, "name")
			result.Quant = field(identity, "quantization_level")
			result.Digest = field(identity, "digest")
			result.ModelBytes = identityModelBytes(identity)
			result.Hardware = displayHardware(v["hardware"])
			if raw, present := v["think"]; bench && (!present || !isJSONBool(raw, &result.Think)) {
				return score{}, fmt.Errorf("bench run: run.start think must be a JSON boolean, not %s", rawOrMissing(raw))
			} else if !bench {
				json.Unmarshal(raw, &result.Think)
			}
			var paramsErr error
			if result.TotalParams, result.ActiveParams, paramsErr = identityParams(identity); paramsErr != nil {
				return score{}, paramsErr
			}
			if result.Model == "" || result.Harness == "" {
				return score{}, errors.New("missing model or harness")
			}
		} else if event == "run.end" {
			result.EndReason = field(v, "reason")
			result.EndCap = field(v, "cap")
			if !seenStart || field(v, "final_patch_sha256") != patchHash {
				return score{}, errors.New("invalid run.end or patch hash")
			}
			if !bench && result.EndReason != "done" {
				return score{}, errors.New("invalid run.end or patch hash")
			}
			if bench && !benchEndReasons[result.EndReason] {
				return score{}, fmt.Errorf("bench run end reason %q is not done, cap_hit, timeout or repeat_abort", result.EndReason)
			}
			if bench {
				var e error
				if result.Machine, e = parseMachine(v); e != nil {
					return score{}, e
				}
				if result.Memory, e = parseEngineMemory(v); e != nil {
					return score{}, e
				}
			}
			seenEnd = true
			var totals map[string]json.RawMessage
			if json.Unmarshal(v["totals"], &totals) != nil {
				return score{}, errors.New("missing score totals")
			}
			var e error
			if result.In, e = integer(totals, "prompt_tokens"); e != nil {
				return score{}, e
			}
			if result.Out, e = integer(totals, "completion_tokens"); e != nil {
				return score{}, e
			}
			if result.Total, e = integer(totals, "total_tokens"); e != nil {
				return score{}, e
			}
			if result.Turns, e = integer(totals, "human_turns"); e != nil {
				return score{}, e
			}
			if result.In+result.Out != result.Total {
				return score{}, errors.New("inconsistent token totals")
			}
			if bench {
				if result.Compaction.Total, e = compactionTotal(totals); e != nil {
					return score{}, e
				}
			}
			if raw, ok := totals["inference_ms"]; ok {
				value, present, err := optionalNonnegative(raw)
				if err != nil || !present {
					return score{}, errors.New("invalid inference total")
				}
				claimedInference = &value
			}
		} else if event == "user.msg" {
			result.UserMessages = append(result.UserMessages, field(v, "text"))
		} else if event == "harness.msg" {
			result.HarnessMessages = append(result.HarnessMessages, harnessMessage{Kind: field(v, "kind"), Text: field(v, "text"), Line: i})
		} else if event == "llm.response" {
			if result.FirstReply == 0 {
				result.FirstReply = i
			}
			result.LastReply = i
			// A reply cut off by a time limit has null counts, which leave these unchanged.
			// A compaction's summary reply has its own cap (checkCompaction), not the reply cap.
			summary := summaryFlag(v)
			var in, out int64
			if json.Unmarshal(v["prompt_eval_count"], &in) == nil && in > result.MaxPromptEval {
				result.MaxPromptEval = in
			}
			if json.Unmarshal(v["eval_count"], &out) == nil && out > result.MaxEval && !summary {
				result.MaxEval = out
			}
			if json.Unmarshal(v["prompt_eval_count"], &in) == nil && !jsonNull(v["prompt_eval_count"]) && json.Unmarshal(v["eval_count"], &out) == nil && !jsonNull(v["eval_count"]) {
				result.Replies = append(result.Replies, replyWindow{Line: i, Prompt: in, Eval: out, Summary: summary})
			}
			if nonEmptyJSON(v["thinking"]) || nonEmptyJSON(v["reasoning"]) {
				result.ThinkingSeen = true
			}
		} else if event == "tool.result" {
			result.LastToolResult = i
			if bench {
				result.Tools = append(result.Tools, toolResultEvent(v, i))
			}
		} else if event == "tool.call" {
			if bench {
				result.Tools = append(result.Tools, toolEvent{Line: i, Call: true, Name: field(v, "name"), Args: v["arguments"]})
			}
		} else if event == "user.interrupt" {
			result.Interrupts++
		} else if event == "schema" || event == "" {
			return score{}, errors.New("invalid trace event")
		} else if humanLikeEvent(event) {
			result.HumanLike = append(result.HumanLike, event)
		}
	}
	if !seenStart || !seenEnd {
		return score{}, errors.New("missing run.start or run.end")
	}
	var err error
	result.Inference, err = timingFromTrace(b)
	if err != nil {
		return score{}, err
	}
	if claimedInference != nil && (!result.Inference.MS.Valid || result.Inference.Source.String != "measured" || result.Inference.MS.Int64 != *claimedInference) {
		return score{}, errors.New("inconsistent inference total")
	}
	return result, nil
}

func readSubmission(r *http.Request, mode *string, bench *bool, repair *repairUpload) (string, []byte, []byte, error) {
	*mode = "informed"
	*bench = false
	*repair = repairUpload{}
	media, params, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || media != "multipart/form-data" {
		return "", nil, nil, errors.New("multipart/form-data required")
	}
	mr := multipart.NewReader(r.Body, params["boundary"])
	var id string
	var trace, patch []byte
	seen := map[string]bool{}
	for {
		part, e := mr.NextPart()
		if e == io.EOF {
			break
		}
		if e != nil {
			return "", nil, nil, e
		}
		name := part.FormName()
		if seen[name] || (name != "challenge_id" && name != "trace.jsonl" && name != "final.patch" && name != "mode" && name != "bench" && name != "repair_of" && name != "repair_id") {
			part.Close()
			return "", nil, nil, errors.New("duplicate or unknown multipart field")
		}
		seen[name] = true
		limit := int64(65)
		if name == "trace.jsonl" {
			limit = maxTrace
		}
		if name == "final.patch" {
			limit = maxPatch
		}
		b, e := io.ReadAll(io.LimitReader(part, limit+1))
		part.Close()
		if e != nil {
			return "", nil, nil, e
		}
		if int64(len(b)) > limit {
			return "", nil, nil, fmt.Errorf("too_large: %s", name)
		}
		switch name {
		case "challenge_id":
			id = string(b)
		case "mode":
			*mode = string(b)
		case "bench":
			if string(b) != "1" {
				return "", nil, nil, errors.New("invalid bench field")
			}
			*bench = true
		case "repair_of":
			repair.RunID = string(b)
		case "repair_id":
			repair.RepairID = string(b)
		case "trace.jsonl":
			trace = b
		case "final.patch":
			patch = b
		}
	}
	if *bench {
		// A bench run has no human messages, so it is Blind by definition.
		if seen["mode"] && *mode != "blind" {
			return "", nil, nil, errors.New("bench runs are blind")
		}
		*mode = "blind"
	}
	if seen["repair_of"] != seen["repair_id"] || (seen["repair_of"] && (!*bench || repair.RunID == "" || repair.RepairID == "")) {
		return "", nil, nil, errors.New("invalid repair fields: a bench repair upload sends both repair_of and repair_id")
	}
	if !seen["challenge_id"] || !seen["trace.jsonl"] || !seen["final.patch"] || !safeID.MatchString(id) || (*mode != "blind" && *mode != "informed") {
		return "", nil, nil, errors.New("missing or invalid submission field")
	}
	return id, trace, patch, nil
}
func writeDurable(path string, b []byte) error {
	tmp := path + ".tmp"
	f, e := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0660)
	if e != nil {
		return e
	}
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(tmp, path)
}
func syncDir(path string) error {
	d, e := os.Open(path)
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}

type submissionError struct {
	code, stage string
	err         error
	// message, when set, is returned to the client as the error message (bench validation
	// explains exactly which field did not match).
	message string
}

func (e submissionError) Error() string { return e.code + ": " + e.err.Error() }

// maxQueuedBench is how many benchmark runs one user may have waiting for the grader.
var maxQueuedBench = 200

func submitValidated(c config, db *sql.DB, userID, id, mode string, trace, patch []byte) (string, error) {
	return submitValidatedTrack(c, db, userID, id, mode, trace, patch, false)
}

func submitValidatedTrack(c config, db *sql.DB, userID, id, mode string, trace, patch []byte, bench bool) (string, error) {
	if !safeID.MatchString(id) || (mode != "blind" && mode != "informed") || (bench && mode != "blind") {
		return "", submissionError{code: "invalid_request", err: errors.New("invalid challenge or mode")}
	}
	if len(trace) > maxTrace || len(patch) > maxPatch {
		return "", submissionError{code: "too_large", err: errors.New("submission file exceeds size limit")}
	}
	var image, kind string
	if err := db.QueryRow("SELECT image,kind FROM challenges WHERE id=?", id).Scan(&image, &kind); err != nil {
		if err == sql.ErrNoRows {
			return "", submissionError{code: "challenge_not_found", err: err}
		}
		return "", submissionError{code: "server_error", stage: "challenge lookup", err: err}
	}
	h := sha256.Sum256(patch)
	s, err := parseTraceTrack(trace, id, hex.EncodeToString(h[:]), bench)
	if err != nil {
		se := submissionError{code: "invalid_trace", err: err}
		// Freestyle errors stay generic, except the two about the bench flag itself.
		if bench || strings.HasPrefix(err.Error(), "run.start bench ") || strings.HasPrefix(err.Error(), "bench trace: ") {
			se.message = err.Error()
		}
		return "", se
	}
	if bench {
		pins, pinErr := loadBenchPins(c, db, id, s.Harness)
		if pinErr != nil {
			return "", submissionError{code: "server_error", stage: "bench pins", err: pinErr}
		}
		if err = validateBench(s, pins); err != nil {
			return "", submissionError{code: "invalid_bench_run", err: err, message: err.Error()}
		}
	}
	if err = validatePatchForKind(patch, filepath.Join(c.dataDir, "challenges", id, "repo"), kind); err != nil {
		return "", submissionError{code: "invalid_patch", err: err}
	}
	status := "queued"
	if bench && len(patch) == 0 {
		// Nothing to grade: the run changed no file, so it is a failed attempt as it stands.
		status = "failed"
	}
	if bench && status == "queued" {
		// A quick check before the files are written; storeRun's insert enforces the cap.
		var queued int
		if err = db.QueryRow("SELECT COUNT(*) FROM runs WHERE user_id=? AND track='benchmark' AND status='queued'", userID).Scan(&queued); err != nil {
			return "", submissionError{code: "server_error", stage: "bench queue", err: err}
		}
		if queued >= maxQueuedBench {
			return "", submissionError{code: "bench_queue_full", err: errors.New("bench queue full"), message: fmt.Sprintf("you already have %d benchmark runs waiting to be graded; upload the rest later with puddle submit --bench --all-unsubmitted", queued)}
		}
	}
	runID, err := storeRun(c, db, id, userID, status, mode, trace, patch, s)
	if errors.Is(err, errBenchQueueFull) {
		return "", submissionError{code: "bench_queue_full", err: err, message: fmt.Sprintf("you already have %d benchmark runs waiting to be graded; upload the rest later with puddle submit --bench --all-unsubmitted", maxQueuedBench)}
	}
	if errors.Is(err, errDuplicateRun) {
		return "", submissionError{code: "duplicate_run", err: err, message: "this seed was already submitted for this model, thinking setting, reasoning effort, prompt and harness"}
	}
	if err != nil {
		return "", submissionError{code: "server_error", stage: "storage", err: err}
	}
	return runID, nil
}

func (a *app) submitRun(w http.ResponseWriter, r *http.Request) {
	u, ok := a.bearer(r)
	if !ok {
		apiError(w, 401, "unauthorized")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxMultipart)
	var mode string
	var bench bool
	var repair repairUpload
	id, trace, patch, e := readSubmission(r, &mode, &bench, &repair)
	if e != nil {
		if strings.Contains(e.Error(), "too_large") || strings.Contains(e.Error(), "request body too large") {
			apiError(w, 413, "too_large")
		} else if bench || strings.Contains(e.Error(), "bench") {
			apiErrorMessage(w, 400, "invalid_request", e.Error())
		} else {
			apiError(w, 400, "invalid_request")
		}
		return
	}
	// The site ranks benchmark runs only, and a freestyle run would be graded before every
	// queued bench run, so a freestyle upload is refused before anything is stored.
	if !bench {
		apiErrorMessage(w, http.StatusGone, "freestyle_closed", freestyleClosed)
		return
	}
	var runID string
	if repair.RunID != "" {
		if len(trace) > maxTrace || len(patch) > maxPatch {
			e = submissionError{code: "too_large", err: errors.New("submission file exceeds size limit")}
		} else if e = submitRepair(a.c, a.db, u.ID, id, trace, patch, repair); e == nil {
			runID = repair.RunID
		}
	} else {
		runID, e = submitValidatedTrack(a.c, a.db, u.ID, id, mode, trace, patch, bench)
	}
	if e != nil {
		var se submissionError
		if !errors.As(e, &se) {
			log.Printf("submit run: %v", e)
			apiError(w, 500, "server_error")
			return
		}
		switch se.code {
		case "challenge_not_found", "run_not_found":
			apiError(w, 404, se.code)
		case "repair_closed":
			apiErrorMessage(w, 409, se.code, se.message)
		case "too_large":
			apiError(w, 413, se.code)
		case "duplicate_run":
			apiErrorMessage(w, 409, se.code, se.message)
		case "bench_queue_full":
			apiErrorMessage(w, 429, se.code, se.message)
		case "server_error":
			log.Printf("submit run %s: %v", se.stage, se.err)
			apiError(w, 500, se.code)
		default:
			if se.message != "" {
				apiErrorMessage(w, 400, se.code, se.message)
			} else {
				apiError(w, 400, se.code)
			}
		}
		return
	}
	reply := map[string]any{"run_id": runID, "status": "queued", "mode": mode, "permalink": a.c.baseURL + "/r/" + runID}
	if bench {
		reply["track"] = "benchmark"
		if len(patch) == 0 {
			reply["status"] = "failed"
		}
	}
	if repair.RunID != "" {
		reply["attempt"] = 2
	}
	jsonReply(w, 202, reply)
}

type runResult struct {
	ID, Status, Mode, ErrorCode                          string
	PublicPassed, PublicTotal, HiddenPassed, HiddenTotal sql.NullInt64
	InferenceMS                                          sql.NullInt64
	InferenceSource                                      sql.NullString
	TotalParams, ActiveParams, ComputeFLOPs, ModelBytes  sql.NullInt64
	Track                                                string
	EndReason                                            sql.NullString
	Harness                                              string
	RepairState, RepairID, RepairReport, Attempt1Status  sql.NullString
	RepairOfferedAt                                      sql.NullInt64
	A1PublicPassed, A1PublicTotal                        sql.NullInt64
	A1HiddenPassed, A1HiddenTotal                        sql.NullInt64
}

func (a *app) getRun(w http.ResponseWriter, r *http.Request) {
	u, ok := a.bearer(r)
	if !ok {
		apiError(w, 401, "unauthorized")
		return
	}
	id := r.PathValue("id")
	var result runResult
	e := a.db.QueryRow("SELECT id,status,mode,COALESCE(error_code,''),public_passed,public_total,hidden_passed,hidden_total,inference_ms,inference_source,total_params,active_params,compute_flops,model_bytes,track,end_reason,COALESCE(harness_version,''),repair_state,repair_id,repair_report,repair_offered_at,attempt1_status,attempt1_public_passed,attempt1_public_total,attempt1_hidden_passed,attempt1_hidden_total FROM runs WHERE id=? AND user_id=?", id, u.ID).Scan(&result.ID, &result.Status, &result.Mode, &result.ErrorCode, &result.PublicPassed, &result.PublicTotal, &result.HiddenPassed, &result.HiddenTotal, &result.InferenceMS, &result.InferenceSource, &result.TotalParams, &result.ActiveParams, &result.ComputeFLOPs, &result.ModelBytes, &result.Track, &result.EndReason, &result.Harness, &result.RepairState, &result.RepairID, &result.RepairReport, &result.RepairOfferedAt, &result.Attempt1Status, &result.A1PublicPassed, &result.A1PublicTotal, &result.A1HiddenPassed, &result.A1HiddenTotal)
	if e == sql.ErrNoRows {
		apiError(w, 404, "run_not_found")
		return
	}
	if e != nil {
		apiError(w, 500, "server_error")
		return
	}
	status := result.Status
	if status == "grading" {
		status = "queued"
	}
	response := map[string]any{"run_id": id, "status": status, "mode": result.Mode, "permalink": a.c.baseURL + "/r/" + id, "inference_ms": nil, "inference_source": nil, "total_params": nil, "active_params": nil, "compute_flops": nil, "model_bytes": nil, "track": result.Track, "end_reason": nil}
	if result.EndReason.Valid {
		response["end_reason"] = result.EndReason.String
	}
	if result.ModelBytes.Valid {
		response["model_bytes"] = result.ModelBytes.Int64
	}
	if result.ActiveParams.Valid {
		response["total_params"], response["active_params"], response["compute_flops"] = result.TotalParams.Int64, result.ActiveParams.Int64, result.ComputeFLOPs.Int64
	}
	if result.InferenceMS.Valid {
		response["inference_ms"] = result.InferenceMS.Int64
	}
	if result.InferenceSource.Valid {
		response["inference_source"] = result.InferenceSource.String
	}
	if result.ErrorCode != "" {
		response["error"] = map[string]string{"code": result.ErrorCode}
	}
	if result.PublicTotal.Valid {
		response["public_result"] = map[string]any{"passed": result.PublicPassed.Int64, "total": result.PublicTotal.Int64}
	}
	if result.HiddenTotal.Valid {
		response["hidden_result"] = map[string]any{"passed": result.HiddenPassed.Int64, "total": result.HiddenTotal.Int64}
	}
	if result.Track == "benchmark" && (status == "passed" || status == "failed") {
		// What the run counts in the Score: 1 solved on the first try, repairCredit solved after
		// the repair round, 0 not solved (an open repair offer counts its failed first try).
		// With partial credit on, a failed run counts its partial credit.
		credit := runCredit(status == "passed", result.RepairState.String == "graded" && result.Attempt1Status.String != "passed")
		if status == "failed" && benchPartialCredit {
			partial, e := runPartialCredit(a.db, result.ID)
			if e != nil {
				apiError(w, 500, "run unavailable")
				return
			}
			credit = partial
		}
		response["credit"] = credit
	}
	addRepairFields(response, result)
	jsonReply(w, 200, response)
}
