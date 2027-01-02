package account

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"modelpuddle.com/puddle/internal/inference"
)

// Counts contains only aggregate test results; hidden test details never leave the server.
type Counts struct {
	Passed int `json:"passed"`
	Total  int `json:"total"`
}

// Score is read from the local run.end event and is self-reported by the model runner.
type Score struct {
	PromptTokens     int64
	CompletionTokens int64
	TotalTokens      int64
	HumanTurns       int64
	InferenceMS      int64
	InferenceKnown   bool
}

type SubmissionMode string

const (
	ModeBlind    SubmissionMode = "blind"
	ModeInformed SubmissionMode = "informed"
)

// Verdict combines the server's grade with the local trace score.
type Verdict struct {
	RunID        string         `json:"run_id"`
	Status       string         `json:"status"`
	Mode         SubmissionMode `json:"mode"`
	Permalink    string         `json:"permalink"`
	PublicResult *Counts        `json:"public_result,omitempty"`
	HiddenResult *Counts        `json:"hidden_result,omitempty"`
	Error        *struct {
		Code    string `json:"code"`
		Message string `json:"message,omitempty"`
	} `json:"error,omitempty"`
	// Attempt is 1 or 2 on runs of a harness with a repair round (0.3.0-dev on): which
	// upload of the run the status describes.
	Attempt int `json:"attempt,omitempty"`
	// Repair is the server's offer of a repair round: attempt 1 passed its public tests but
	// failed hidden ones. Report is the bug report to send the model; ID goes back with the
	// repaired upload. Only the run's owner gets it.
	Repair *RepairOffer `json:"repair,omitempty"`
	// RepairState is none, offered, submitted, graded or expired (repair harnesses only).
	RepairState string `json:"repair_state,omitempty"`
	// FirstTry is attempt 1's grade on a run that had a repair round.
	FirstTry *FirstTry `json:"first_try,omitempty"`
	Score    Score     `json:"-"`
}

// RepairOffer is the server's bug report for a repair round.
type RepairOffer struct {
	ID     string `json:"id"`
	Report string `json:"report"`
}

// FirstTry is the grade of a run's attempt 1, kept after its repair.
type FirstTry struct {
	Status       string  `json:"status"`
	PublicResult *Counts `json:"public_result,omitempty"`
	HiddenResult *Counts `json:"hidden_result,omitempty"`
}

// RepairFile is the file in a run's folder that marks its trace as attempt 2: the repair
// round of the server run RemoteRunID, answering the report RepairID.
const RepairFile = "repair.json"

// RepairRecord is the content of RepairFile. Server is informational: the server itself
// refuses a repair of a run that is not the uploader's.
type RepairRecord struct {
	Server      string `json:"server,omitempty"`
	RemoteRunID string `json:"remote_run_id"`
	RepairID    string `json:"repair_id"`
}

// ReadRepair reads a run's RepairFile; ok is false when the run had no repair round.
func ReadRepair(runDir string) (r RepairRecord, ok bool, err error) {
	b, err := os.ReadFile(filepath.Join(runDir, RepairFile))
	if errors.Is(err, os.ErrNotExist) {
		return r, false, nil
	}
	if err != nil {
		return r, false, err
	}
	if err = json.Unmarshal(b, &r); err != nil || r.RemoteRunID == "" || r.RepairID == "" {
		return r, false, fmt.Errorf("invalid %s in %s", RepairFile, runDir)
	}
	return r, true, nil
}

// WriteRepair records that runDir's trace is the repair round of a server run.
func WriteRepair(runDir string, r RepairRecord) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(runDir, RepairFile), append(b, '\n'), 0o644)
}

// Submit uploads a completed local run and waits for a final server verdict.
func Submit(ctx context.Context, server, runDir string, mode SubmissionMode) (Verdict, error) {
	return (&Client{}).Submit(ctx, server, runDir, mode)
}

// SubmitBench uploads a benchmark run (any end reason except error) in blind mode.
func SubmitBench(ctx context.Context, server, runDir string) (Verdict, error) {
	return (&Client{}).SubmitBench(ctx, server, runDir)
}

// BenchEndReasons are the end reasons of benchmark runs that can be submitted; a run that
// ended on an infrastructure error is not the model's result and is rerun instead.
var BenchEndReasons = map[string]bool{"done": true, "cap_hit": true, "timeout": true, "repeat_abort": true}

// SelectRun chooses an explicit local run ID, or the newest run when last is true.
func SelectRun(home, runID string, last bool) (string, error) {
	root := filepath.Join(home, "runs")
	if !last {
		if runID == "" || runID == "." || runID == ".." || filepath.Base(runID) != runID || strings.ContainsAny(runID, `/\`) {
			return "", errors.New("invalid run ID")
		}
		path := filepath.Join(root, runID)
		if info, err := os.Lstat(path); err != nil || !info.IsDir() {
			return "", fmt.Errorf("run %q not found", runID)
		}
		return path, nil
	}
	if runID != "" {
		return "", errors.New("choose --last or a run ID")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", fmt.Errorf("read runs: %w", err)
	}
	type candidate struct {
		name string
		time time.Time
	}
	var runs []candidate
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err == nil {
			runs = append(runs, candidate{entry.Name(), info.ModTime()})
		}
	}
	if len(runs) == 0 {
		return "", errors.New("no runs found")
	}
	sort.Slice(runs, func(i, j int) bool {
		if runs[i].time.Equal(runs[j].time) {
			return runs[i].name > runs[j].name
		}
		return runs[i].time.After(runs[j].time)
	})
	return filepath.Join(root, runs[0].name), nil
}

func localRun(runDir string, bench bool) (string, []byte, []byte, Score, error) {
	trace, err := os.ReadFile(filepath.Join(runDir, "trace.jsonl"))
	if err != nil {
		return "", nil, nil, Score{}, fmt.Errorf("read trace: %w", err)
	}
	if len(trace) == 0 || len(trace) > 5<<20 || !utf8.Valid(trace) {
		return "", nil, nil, Score{}, errors.New("invalid trace size or encoding")
	}
	patch, err := os.ReadFile(filepath.Join(runDir, "final.patch"))
	if err != nil {
		return "", nil, nil, Score{}, fmt.Errorf("read final patch: %w", err)
	}
	if len(patch) > 256<<10 || !utf8.Valid(patch) {
		return "", nil, nil, Score{}, errors.New("invalid patch size or encoding")
	}
	lines := bytes.Split(bytes.TrimSuffix(trace, []byte("\n")), []byte("\n"))
	if len(lines) < 3 {
		return "", nil, nil, Score{}, errors.New("run trace is incomplete")
	}
	var schema struct {
		Event   string `json:"event"`
		Version int    `json:"version"`
	}
	var start struct {
		Event          string `json:"event"`
		ChallengeID    string `json:"challenge_id"`
		HarnessVersion string `json:"harness_version"`
		Bench          bool   `json:"bench"`
		ModelIdentity  struct {
			Name string `json:"name"`
		} `json:"model_identity"`
	}
	var end struct {
		Event     string `json:"event"`
		Reason    string `json:"reason"`
		PatchHash string `json:"final_patch_sha256"`
		Totals    struct {
			Prompt     int64  `json:"prompt_tokens"`
			Completion int64  `json:"completion_tokens"`
			Total      int64  `json:"total_tokens"`
			Turns      int64  `json:"human_turns"`
			Inference  *int64 `json:"inference_ms"`
		} `json:"totals"`
	}
	if json.Unmarshal(lines[0], &schema) != nil || schema.Event != "schema" || schema.Version != 1 {
		return "", nil, nil, Score{}, errors.New("invalid trace schema")
	}
	if json.Unmarshal(lines[1], &start) != nil || start.Event != "run.start" || start.ChallengeID == "" || len(start.ChallengeID) > 64 || start.HarnessVersion == "" || start.ModelIdentity.Name == "" {
		return "", nil, nil, Score{}, errors.New("invalid run.start event")
	}
	if start.Bench != bench {
		if bench {
			return "", nil, nil, Score{}, errors.New("not a benchmark run; submit it with --blind or --informed")
		}
		return "", nil, nil, Score{}, errors.New("this is a benchmark run; submit it with puddle submit --bench")
	}
	if json.Unmarshal(lines[len(lines)-1], &end) != nil || end.Event != "run.end" || (!bench && end.Reason != "done") {
		return "", nil, nil, Score{}, errors.New("run is not finished (reason must be done)")
	}
	if bench && !BenchEndReasons[end.Reason] {
		return "", nil, nil, Score{}, fmt.Errorf("benchmark run ended with %q and cannot be submitted; rerun it", end.Reason)
	}
	hash := sha256.Sum256(patch)
	if end.PatchHash != hex.EncodeToString(hash[:]) {
		return "", nil, nil, Score{}, errors.New("final patch does not match the trace")
	}
	t := end.Totals
	if t.Prompt < 0 || t.Completion < 0 || t.Total < 0 || t.Turns < 0 || t.Inference != nil && *t.Inference < 0 || t.Prompt > t.Total || t.Completion != t.Total-t.Prompt {
		return "", nil, nil, Score{}, errors.New("invalid run token totals")
	}
	if bench && t.Turns != 0 {
		return "", nil, nil, Score{}, errors.New("benchmark run has human turns")
	}
	score := Score{PromptTokens: t.Prompt, CompletionTokens: t.Completion, TotalTokens: t.Total, HumanTurns: t.Turns}
	if t.Inference != nil {
		score.InferenceMS = *t.Inference
		score.InferenceKnown = true
	}
	return start.ChallengeID, trace, patch, score, nil
}

func (c *Client) Submit(ctx context.Context, server, runDir string, mode SubmissionMode) (Verdict, error) {
	return c.submit(ctx, server, runDir, mode, false)
}

// Codes the server answers a benchmark upload with when it does not queue the run.
const (
	CodeDuplicateRun   = "duplicate_run"
	CodeBenchQueueFull = "bench_queue_full"
	// CodeRepairClosed answers a repaired upload whose run has no open repair offer: it was
	// already repaired, never offered one, or the offer expired.
	CodeRepairClosed = "repair_closed"
)

// IsRepairClosed reports a 409 repair_closed (see CodeRepairClosed).
func IsRepairClosed(err error) bool {
	return serverCode(err, http.StatusConflict, CodeRepairClosed)
}

// IsDuplicateRun reports a 409 duplicate_run: this seed was already submitted, so the run
// counts as submitted and is not sent again.
func IsDuplicateRun(err error) bool {
	return serverCode(err, http.StatusConflict, CodeDuplicateRun)
}

// IsBenchQueueFull reports a 429 bench_queue_full: the user has the most benchmark runs the
// server will hold waiting to be graded, so the run is uploaded later.
func IsBenchQueueFull(err error) bool {
	return serverCode(err, http.StatusTooManyRequests, CodeBenchQueueFull)
}

func serverCode(err error, status int, code string) bool {
	var se *ServerError
	return errors.As(err, &se) && se.Status == status && se.Code == code
}

// SubmitBench uploads a benchmark run in blind mode with the multipart field bench=1.
func (c *Client) SubmitBench(ctx context.Context, server, runDir string) (Verdict, error) {
	return c.submit(ctx, server, runDir, ModeBlind, true)
}

func (c *Client) submit(ctx context.Context, server, runDir string, mode SubmissionMode, bench bool) (Verdict, error) {
	if mode != ModeBlind && mode != ModeInformed {
		return Verdict{}, errors.New("choose Blind or Informed for this submission")
	}
	server, err := ResolveServer(server)
	if err != nil {
		return Verdict{}, err
	}
	token, err := c.keychain().Get(server)
	if err != nil {
		return Verdict{}, err
	}
	if token == "" {
		return Verdict{}, ErrNotSignedIn
	}
	id, trace, patch, score, err := localRun(runDir, bench)
	if err != nil {
		return Verdict{}, err
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("challenge_id", id); err != nil {
		return Verdict{}, err
	}
	if err := writer.WriteField("mode", string(mode)); err != nil {
		return Verdict{}, err
	}
	var repair RepairRecord
	if bench {
		if err := writer.WriteField("bench", "1"); err != nil {
			return Verdict{}, err
		}
		var repaired bool
		if repair, repaired, err = ReadRepair(runDir); err != nil {
			return Verdict{}, err
		}
		if repaired {
			if err := writer.WriteField("repair_of", repair.RemoteRunID); err != nil {
				return Verdict{}, err
			}
			if err := writer.WriteField("repair_id", repair.RepairID); err != nil {
				return Verdict{}, err
			}
		}
	}
	for _, file := range []struct {
		name string
		data []byte
	}{{"trace.jsonl", trace}, {"final.patch", patch}} {
		part, err := writer.CreateFormFile(file.name, file.name)
		if err != nil {
			return Verdict{}, err
		}
		if _, err := part.Write(file.data); err != nil {
			return Verdict{}, err
		}
	}
	if err := writer.Close(); err != nil {
		return Verdict{}, err
	}
	if body.Len() > 6<<20 {
		return Verdict{}, errors.New("submission exceeds 6 MiB")
	}
	var verdict Verdict
	if err := c.request(ctx, server, http.MethodPost, "/api/runs", token, writer.FormDataContentType(), &body, &verdict); err != nil {
		return Verdict{}, err
	}
	// The server fails a bench upload with an empty patch at once (error no_patch, nothing to
	// grade); the poll below reads that verdict like any other.
	if verdict.RunID == "" || (verdict.Status != "queued" && !(bench && verdict.Status == "failed")) || repair.RemoteRunID != "" && verdict.RunID != repair.RemoteRunID {
		return Verdict{}, errors.New("invalid submission response")
	}
	verdict.Score = score
	interval := c.PollInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	for {
		select {
		case <-ctx.Done():
			return Verdict{}, ctx.Err()
		case <-time.After(interval):
		}
		var next Verdict
		if err := c.request(ctx, server, http.MethodGet, "/api/runs/"+verdict.RunID, token, "", nil, &next); err != nil {
			return Verdict{}, err
		}
		if next.RunID != verdict.RunID {
			return Verdict{}, errors.New("invalid verdict response")
		}
		next.Score = score
		switch next.Status {
		case "queued":
			continue
		case "passed", "failed":
			if next.Mode != mode {
				return Verdict{}, errors.New("verdict mode does not match submission")
			}
			return next, nil
		case "rejected":
			if next.Error != nil && next.Error.Code != "" {
				return next, fmt.Errorf("run rejected: %s", next.Error.Code)
			}
			return next, errors.New("run rejected")
		default:
			return Verdict{}, errors.New("invalid verdict status")
		}
	}
}

// FormatVerdict prints only aggregate test counts, the self-reported score, and permalink.
func FormatVerdict(v Verdict) string {
	turnWord := "turns"
	if v.Score.HumanTurns == 1 {
		turnWord = "turn"
	}
	modeLabel := "Unknown"
	if v.Mode == ModeBlind {
		modeLabel = "Blind"
	} else if v.Mode == ModeInformed {
		modeLabel = "Informed"
	}
	inferenceTime := "inference time unavailable"
	if v.Score.InferenceKnown {
		inferenceTime = inference.Format(v.Score.InferenceMS)
	}
	counts := v.HiddenResult
	if counts == nil {
		counts = v.PublicResult
	}
	result := "Tests could not run"
	if v.Status == "failed" && v.Error != nil && v.Error.Code == "no_patch" {
		// The model changed no file, so nothing was graded: the run page says the same.
		result = "No patch"
	} else if counts != nil && counts.Total > 0 {
		if counts.Passed == counts.Total {
			result = "All tests passed"
		} else {
			result = fmt.Sprintf("%d of %d tests passed", counts.Passed, counts.Total)
		}
	}
	lines := []string{strings.ToUpper(v.Status) + " · " + modeLabel + " · " + result}
	if v.Status == "failed" && v.PublicResult != nil && v.PublicResult.Total > 0 && v.PublicResult.Passed == v.PublicResult.Total {
		lines = append(lines, "Passed the included tests, but not the full suite.")
	}
	if f := v.FirstTry; f != nil && v.Attempt == 2 {
		first := strings.ToUpper(f.Status)
		if f.HiddenResult != nil && f.HiddenResult.Total > 0 {
			first += fmt.Sprintf(", %d of %d tests", f.HiddenResult.Passed, f.HiddenResult.Total)
		}
		lines = append(lines, "After one repair round; first try: "+first+".")
	}
	if v.Repair != nil && v.RepairState == "offered" {
		lines = append(lines, "Repair offered: the bench sends the model the reviewer's report once.")
	}
	lines = append(lines, fmt.Sprintf("Score: %s tokens (%s in / %s out), %d %s, %s", grouped(v.Score.TotalTokens), grouped(v.Score.PromptTokens), grouped(v.Score.CompletionTokens), v.Score.HumanTurns, turnWord, inferenceTime), v.Permalink)
	return strings.Join(lines, "\n")
}

func grouped(n int64) string {
	s := fmt.Sprintf("%d", n)
	start := 0
	if n < 0 {
		start = 1
	}
	for i := len(s) - 3; i > start; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
