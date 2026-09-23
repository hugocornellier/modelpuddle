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
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const maxTrace = 5 * 1024 * 1024
const maxPatch = 256 * 1024
const maxMultipart = 6 * 1024 * 1024

type score struct {
	In, Out, Total, Turns         int64
	Model, Quant, Digest, Harness string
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
		} else if event == "schema" || event == "" {
			return score{}, errors.New("invalid trace event")
		}
	}
	if !seenStart || !seenEnd {
		return score{}, errors.New("missing run.start or run.end")
	}
	return result, nil
}

func readSubmission(r *http.Request) (string, []byte, []byte, error) {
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
		if seen[name] || (name != "challenge_id" && name != "trace.jsonl" && name != "final.patch") {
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
		case "trace.jsonl":
			trace = b
		case "final.patch":
			patch = b
		}
	}
	if len(seen) != 3 || !safeID.MatchString(id) {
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
func (a *app) submitRun(w http.ResponseWriter, r *http.Request) {
	u, ok := a.bearer(r)
	if !ok {
		apiError(w, 401, "unauthorized")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxMultipart)
	id, trace, patch, e := readSubmission(r)
	if e != nil {
		if strings.Contains(e.Error(), "too_large") || strings.Contains(e.Error(), "request body too large") {
			apiError(w, 413, "too_large")
		} else {
			apiError(w, 400, "invalid_request")
		}
		return
	}
	var image string
	e = a.db.QueryRow("SELECT image FROM challenges WHERE id=?", id).Scan(&image)
	if e == sql.ErrNoRows {
		apiError(w, 404, "challenge_not_found")
		return
	}
	if e != nil {
		apiError(w, 500, "server_error")
		return
	}
	h := sha256.Sum256(patch)
	patchHash := hex.EncodeToString(h[:])
	s, e := parseTrace(trace, id, patchHash)
	if e != nil {
		apiError(w, 400, "invalid_trace")
		return
	}
	if e = validatePatch(patch, filepath.Join(a.c.dataDir, "challenges", id, "repo")); e != nil {
		apiError(w, 400, "invalid_patch")
		return
	}
	runID := random(18)
	root := filepath.Join(a.c.dataDir, "runs")
	if e = os.MkdirAll(root, os.ModeSetgid|0770); e != nil {
		apiError(w, 500, "server_error")
		return
	}
	tmp, e := os.MkdirTemp(root, ".run-")
	if e != nil {
		apiError(w, 500, "server_error")
		return
	}
	defer os.RemoveAll(tmp)
	if e = os.Chmod(tmp, os.ModeSetgid|0770); e != nil {
		apiError(w, 500, "server_error")
		return
	}
	if e = writeDurable(filepath.Join(tmp, "trace.jsonl"), trace); e == nil {
		e = writeDurable(filepath.Join(tmp, "final.patch"), patch)
	}
	if e != nil {
		apiError(w, 500, "server_error")
		return
	}
	if e = syncDir(tmp); e != nil {
		apiError(w, 500, "server_error")
		return
	}
	final := filepath.Join(root, runID)
	if e = os.Rename(tmp, final); e != nil {
		apiError(w, 500, "server_error")
		return
	}
	if e = syncDir(root); e != nil {
		os.RemoveAll(final)
		apiError(w, 500, "server_error")
		return
	}
	tx, e := a.db.Begin()
	if e != nil {
		os.RemoveAll(final)
		apiError(w, 500, "server_error")
		return
	}
	defer tx.Rollback()
	_, e = tx.Exec("INSERT INTO runs(id,challenge_id,user_id,status,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)", runID, id, u.ID, "queued", s.In, s.Out, s.Total, s.Turns, s.Model, s.Quant, s.Digest, s.Harness, time.Now().UnixNano())
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		os.RemoveAll(final)
		apiError(w, 500, "server_error")
		return
	}
	jsonReply(w, 202, map[string]any{"run_id": runID, "status": "queued", "permalink": a.c.baseURL + "/r/" + runID})
}

type runResult struct {
	ID, Status, ErrorCode                                string
	PublicPassed, PublicTotal, HiddenPassed, HiddenTotal sql.NullInt64
}

func (a *app) getRun(w http.ResponseWriter, r *http.Request) {
	u, ok := a.bearer(r)
	if !ok {
		apiError(w, 401, "unauthorized")
		return
	}
	id := r.PathValue("id")
	var result runResult
	e := a.db.QueryRow("SELECT id,status,COALESCE(error_code,''),public_passed,public_total,hidden_passed,hidden_total FROM runs WHERE id=? AND user_id=?", id, u.ID).Scan(&result.ID, &result.Status, &result.ErrorCode, &result.PublicPassed, &result.PublicTotal, &result.HiddenPassed, &result.HiddenTotal)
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
	response := map[string]any{"run_id": id, "status": status, "permalink": a.c.baseURL + "/r/" + id}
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
