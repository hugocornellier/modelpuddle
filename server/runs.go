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
		if event == "run.start" {
			if seenStart || i != 1 || field(v, "challenge_id") != challengeID {
				return score{}, errors.New("invalid run.start")
			}
			seenStart = true
			result.Harness = field(v, "harness_version")
			var identity map[string]json.RawMessage
			if json.Unmarshal(v["model_identity"], &identity) != nil {
				return score{}, errors.New("missing model identity")
			}
			result.Model = field(identity, "name")
			result.Quant = field(identity, "quantization_level")
			result.Digest = field(identity, "digest")
			result.ModelBytes = identityModelBytes(identity)
			result.Hardware = displayHardware(v["hardware"])
			json.Unmarshal(v["think"], &result.Think)
			var paramsErr error
			if result.TotalParams, result.ActiveParams, paramsErr = identityParams(identity); paramsErr != nil {
				return score{}, paramsErr
			}
			if result.Model == "" || result.Harness == "" {
				return score{}, errors.New("missing model or harness")
			}
		} else if event == "run.end" {
			if !seenStart || field(v, "reason") != "done" || field(v, "final_patch_sha256") != patchHash {
				return score{}, errors.New("invalid run.end or patch hash")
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
			if raw, ok := totals["inference_ms"]; ok {
				value, present, err := optionalNonnegative(raw)
				if err != nil || !present {
					return score{}, errors.New("invalid inference total")
				}
				claimedInference = &value
			}
		} else if event == "schema" || event == "" {
			return score{}, errors.New("invalid trace event")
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

func readSubmission(r *http.Request, mode *string) (string, []byte, []byte, error) {
	*mode = "informed"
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
		if seen[name] || (name != "challenge_id" && name != "trace.jsonl" && name != "final.patch" && name != "mode") {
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
		case "trace.jsonl":
			trace = b
		case "final.patch":
			patch = b
		}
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
}

func (e submissionError) Error() string { return e.code + ": " + e.err.Error() }

func submitValidated(c config, db *sql.DB, userID, id, mode string, trace, patch []byte) (string, error) {
	if !safeID.MatchString(id) || (mode != "blind" && mode != "informed") {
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
	s, err := parseTrace(trace, id, hex.EncodeToString(h[:]))
	if err != nil {
		return "", submissionError{code: "invalid_trace", err: err}
	}
	if err = validatePatchForKind(patch, filepath.Join(c.dataDir, "challenges", id, "repo"), kind); err != nil {
		return "", submissionError{code: "invalid_patch", err: err}
	}
	runID, err := storeRun(c, db, id, userID, "queued", mode, trace, patch, s)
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
	id, trace, patch, e := readSubmission(r, &mode)
	if e != nil {
		if strings.Contains(e.Error(), "too_large") || strings.Contains(e.Error(), "request body too large") {
			apiError(w, 413, "too_large")
		} else {
			apiError(w, 400, "invalid_request")
		}
		return
	}
	runID, e := submitValidated(a.c, a.db, u.ID, id, mode, trace, patch)
	if e != nil {
		var se submissionError
		if !errors.As(e, &se) {
			log.Printf("submit run: %v", e)
			apiError(w, 500, "server_error")
			return
		}
		switch se.code {
		case "challenge_not_found":
			apiError(w, 404, se.code)
		case "too_large":
			apiError(w, 413, se.code)
		case "server_error":
			log.Printf("submit run %s: %v", se.stage, se.err)
			apiError(w, 500, se.code)
		default:
			apiError(w, 400, se.code)
		}
		return
	}
	jsonReply(w, 202, map[string]any{"run_id": runID, "status": "queued", "mode": mode, "permalink": a.c.baseURL + "/r/" + runID})
}

type runResult struct {
	ID, Status, Mode, ErrorCode                          string
	PublicPassed, PublicTotal, HiddenPassed, HiddenTotal sql.NullInt64
	InferenceMS                                          sql.NullInt64
	InferenceSource                                      sql.NullString
	TotalParams, ActiveParams, ComputeFLOPs, ModelBytes  sql.NullInt64
}

func (a *app) getRun(w http.ResponseWriter, r *http.Request) {
	u, ok := a.bearer(r)
	if !ok {
		apiError(w, 401, "unauthorized")
		return
	}
	id := r.PathValue("id")
	var result runResult
	e := a.db.QueryRow("SELECT id,status,mode,COALESCE(error_code,''),public_passed,public_total,hidden_passed,hidden_total,inference_ms,inference_source,total_params,active_params,compute_flops,model_bytes FROM runs WHERE id=? AND user_id=?", id, u.ID).Scan(&result.ID, &result.Status, &result.Mode, &result.ErrorCode, &result.PublicPassed, &result.PublicTotal, &result.HiddenPassed, &result.HiddenTotal, &result.InferenceMS, &result.InferenceSource, &result.TotalParams, &result.ActiveParams, &result.ComputeFLOPs, &result.ModelBytes)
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
	response := map[string]any{"run_id": id, "status": status, "mode": result.Mode, "permalink": a.c.baseURL + "/r/" + id, "inference_ms": nil, "inference_source": nil, "total_params": nil, "active_params": nil, "compute_flops": nil, "model_bytes": nil}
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
	jsonReply(w, 200, response)
}
