package main

// The repair round (bench harness 0.3.0-dev on). A local model is judged as a worker a
// frontier "boss" hands a task to and may send back once:
//
//	CLI: attempt 1 ends ──upload──▶ server: run stored, queued (claimed first, the CLI waits)
//	                                  │ grade
//	                                  ▼
//	        attempt 1 ended for a trigger reason, public tests pass, hidden tests fail?
//	          no  ─▶ repair_state none; the grade stands (first try = final)
//	          yes ─▶ status failed, repair_state offered, repair_id + bug report stored
//	                                  │ GET /api/runs/<id> (owner only) returns repair{id,report}
//	CLI: same conversation, report sent once (harness.msg kind repair), up to the
//	     harness's repair wall_seconds (450 s; 600 s from 0.3.2-dev)
//	     ──upload with repair_of=<id>, repair_id=<id>──▶ server: checks the offer, the
//	        trace prefix (attempt 1 as stored) and the report; the same row is requeued
//	        (repair_state submitted) and graded again (repair_state graded).
//
// The Score and boards read the row's status, which after a repair is attempt 2's grade; a run
// solved only after the repair counts repairCredit in the Score instead of 1 (repairedSolve).
// Attempt 1's grade stays in the attempt1_* columns (first-try solve rate). A repair that
// never comes back leaves the run failed, as attempt 1 was graded; after repairWindow the
// offer is closed (repair_state reads expired).

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// repairWindow is how long an offered repair waits for its upload. The CLI starts the repair
// as soon as it reads the offer and has its harness's repair wall_seconds for it (450 s, 600 s
// from 0.3.2-dev), so a day only matters for an upload that failed and is retried later
// (puddle submit --bench --all-unsubmitted).
var repairWindow = 24 * time.Hour

// repairMessageBytes caps one failure message in the report, and repairNameBytes its name.
const repairMessageBytes, repairNameBytes = 300, 200

// repairHarnesses lists, as SQL, the bench harnesses with a repair round (server constants).
func repairHarnesses() string {
	in := []string{"''"}
	for version, rules := range benchHarnesses {
		if rules.Repair != nil {
			in = append(in, "'"+version+"'")
		}
	}
	sort.Strings(in)
	return "(" + strings.Join(in, ",") + ")"
}

var ansiEscape = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

// stackLine is a failure message line that points into test code rather than saying what
// failed: a stack frame, a code frame line ("12 | expect(...)", "> 12 |", "^"), or a file
// location. Dropped, so the report carries the assertion and not the hidden test's source.
var stackLine = regexp.MustCompile(`^\s*(at |❯|→|>|\^|\d+\s*\||\|\s|File "|package:|[^\s]*\.(test|spec)\.[a-z]+:\d+)`)

// noiseLine is a runner's framing that says nothing about the failure and would use up the
// message's bytes before the assertion: Python's ndiff marker lines ("?   ^^") and its
// "Traceback (most recent call last):", Go's test event lines ("=== RUN", "--- FAIL:"), Dart
// stack frames ("#4  main...", "test/x_test.dart 12:5  main", "<asynchronous suspension>",
// "(elided 2 frames from ...)"), file URLs, and Flutter's boilerplate ("Test failed. See
// exception logs above.", "The test description was: ...", the "══╡ EXCEPTION CAUGHT BY ...
// ╞══" banner and its rules).
var noiseLine = regexp.MustCompile(`^(\?(\s[\s^+-]*)?$|=== (RUN|PAUSE|CONT|NAME)\b|--- (FAIL|PASS|SKIP):|#\d+\s+\S.*\(.*\)$|<asynchronous suspension>$|\(elided .*\)$|file://|[^\s]+\.dart \d+:\d+(\s|$)|Traceback \(most recent call last\):$|Test failed\. See exception logs above\.$|The test description was: |The following TestFailure (object )?was thrown running a test:?$|═*╡.*╞═*$)`)

// ruleLine ends a Flutter error block; tailStart starts the part of one that only says where
// it was thrown (the stack, the expectation's file and line, the test's name again), which is
// dropped up to the block's closing rule.
var ruleLine = regexp.MustCompile(`^[═─━]+$`)
var tailStart = regexp.MustCompile(`^(When the exception was thrown, this was the stack|This was caught by the test expectation|The test description was:?$)`)

// goLocation is the "x_test.go:52: " a Go test's log line starts with: where in the hidden
// test it failed, cut so the message starts with what failed.
var goLocation = regexp.MustCompile(`^[\w.-]+_test\.go:\d+: `)

// hiddenSourceLines are the lines of the challenge's hidden tests (secret/tests/grade) that
// are long enough to identify (16 bytes or more, trimmed). A report line that contains one is
// dropped: the model may see what failed, never the test code.
func hiddenSourceLines(challengeDir string) []string {
	var lines []string
	root := filepath.Join(challengeDir, "secret", "tests", "grade")
	filepath.WalkDir(root, func(path string, d fs.DirEntry, e error) error {
		if e != nil || d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		b, e := os.ReadFile(path)
		if e != nil || !utf8.Valid(b) {
			return nil
		}
		for _, line := range strings.Split(string(b), "\n") {
			if line = strings.TrimSpace(line); len(line) >= 16 {
				lines = append(lines, line)
			}
		}
		return nil
	})
	return lines
}

// cleanFailure is one failure message as the report shows it: ANSI colours, stack and code
// frames, runner noise and any line holding hidden test source removed, the rest on one line
// with runs of spaces collapsed, capped.
func cleanFailure(message string, hidden []string) string {
	var kept []string
	inTail := false
	for _, line := range strings.Split(ansiEscape.ReplaceAllString(message, ""), "\n") {
		line = strings.TrimSpace(line)
		if ruleLine.MatchString(line) || tailStart.MatchString(line) {
			inTail = !ruleLine.MatchString(line)
			continue
		}
		if inTail || line == "" || stackLine.MatchString(line) || noiseLine.MatchString(line) || containsAny(line, hidden) {
			continue
		}
		if line = goLocation.ReplaceAllString(line, ""); line != "" {
			kept = append(kept, strings.Join(strings.Fields(line), " "))
		}
	}
	if len(kept) == 0 {
		return "failed"
	}
	return capBytes(strings.Join(kept, " "), repairMessageBytes)
}

func containsAny(line string, hidden []string) bool {
	for _, h := range hidden {
		if strings.Contains(line, h) {
			return true
		}
	}
	return false
}

// capBytes cuts s to at most n bytes on a rune boundary, marking a cut with "...".
func capBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n - 3
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}

// buildRepairReport is the bug report for a run whose hidden tests failed: rules.Template with
// {{failures}} replaced by one "- name: message" line per failed hidden test, the list at most
// rules.ReportMaxBytes, ending "- ... and N more" when it had to stop. It never carries hidden
// test source (cleanFailure).
func buildRepairReport(failures []testFailure, hidden []string, rules repairRules) string {
	var list strings.Builder
	if len(failures) == 0 {
		list.WriteString("- (the failing tests gave no details)")
	}
	const tailReserve = 32 // room for "- ... and N more"
	for i, f := range failures {
		name := capBytes(ansiEscape.ReplaceAllString(strings.Join(strings.Fields(f.Name), " "), ""), repairNameBytes)
		if containsAny(name, hidden) && len(name) >= 16 {
			name = "a hidden test"
		}
		entry := "- " + name + ": " + cleanFailure(f.Message, hidden)
		if list.Len() > 0 {
			entry = "\n" + entry
		}
		rest := len(failures) - i - 1
		reserve := 0
		if rest > 0 {
			reserve = tailReserve
		}
		if int64(list.Len()+len(entry)+reserve) > rules.ReportMaxBytes {
			more := fmt.Sprintf("- ... and %d more", len(failures)-i)
			if list.Len() > 0 {
				more = "\n" + more
			}
			list.WriteString(more)
			break
		}
		list.WriteString(entry)
	}
	return strings.Replace(rules.Template, "{{failures}}", list.String(), 1)
}

// finishRepairStep stores the grade of a run on a repair harness. On attempt 1 it keeps the
// grade in attempt1_* too and offers the repair when the run qualifies; on attempt 2 it
// stores the final grade.
func (g *grader) finishRepairStep(job claimedRun, rules repairRules, status, code string, result gradingResult, failures []testFailure, gradeErr error) error {
	var pp, pt, hp, ht any = result.PublicPassed, result.PublicTotal, result.HiddenPassed, result.HiddenTotal
	if gradeErr != nil {
		pp, pt, hp, ht = nil, nil, nil, nil
	}
	done := time.Now().UnixNano()
	if job.repairState.Valid {
		// Attempt 2 (repair_state submitted): its grade is the run's.
		_, e := g.db.Exec("UPDATE runs SET status=?,error_code=?,public_passed=?,public_total=?,hidden_passed=?,hidden_total=?,completed_at=?,repair_state='graded' WHERE id=? AND status='grading' AND claimed_at=?", status, code, pp, pt, hp, ht, done, job.id, job.at)
		return e
	}
	state, repairID, report, offered := "none", any(nil), any(nil), any(nil)
	if offerRepair(rules, job.endReason.String, result, gradeErr) {
		hidden := hiddenSourceLines(filepath.Join(g.c.dataDir, "challenges", job.challengeID))
		state, repairID, report, offered = "offered", random(18), buildRepairReport(failures, hidden, rules), done
	}
	_, e := g.db.Exec("UPDATE runs SET status=?,error_code=?,public_passed=?,public_total=?,hidden_passed=?,hidden_total=?,completed_at=?,attempt1_status=?,attempt1_error_code=?,attempt1_public_passed=?,attempt1_public_total=?,attempt1_hidden_passed=?,attempt1_hidden_total=?,attempt1_end_reason=end_reason,attempt1_tokens_total=tokens_total,attempt1_inference_ms=inference_ms,repair_state=?,repair_id=?,repair_report=?,repair_offered_at=? WHERE id=? AND status='grading' AND claimed_at=?", status, code, pp, pt, hp, ht, done, status, code, pp, pt, hp, ht, state, repairID, report, offered, job.id, job.at)
	return e
}

// offerRepair is whether a graded attempt 1 gets the repair round: it ended for a trigger
// reason, it was graded (no grading error), its public tests all pass when the rules ask
// for that, and its hidden tests fail.
func offerRepair(rules repairRules, endReason string, result gradingResult, gradeErr error) bool {
	if gradeErr != nil || !rules.triggers(endReason) || result.HiddenTotal == 0 || result.HiddenPassed >= result.HiddenTotal {
		return false
	}
	return !rules.RequirePublicPass || (result.PublicTotal > 0 && result.PublicPassed == result.PublicTotal)
}

// repairUpload is the repair_of and repair_id fields of an attempt 2 upload.
type repairUpload struct{ RunID, RepairID string }

// errRepairClosed is a repair upload for a run with no open offer: never offered, already
// repaired, or past repairWindow.
var errRepairClosed = errors.New("repair closed")

// startKeysAllowedToChange are the run.start fields the CLI may rewrite after attempt 1
// (agent.EndWith, when the model thought although think was false).
var startKeysAllowedToChange = []string{"think", "reply_cap", "think_seen"}

// splitRepairTrace checks a repair upload's trace against attempt 1's stored trace and
// returns the scoring view: the whole conversation with attempt 1's run.end and the
// repair.start line left out, so it parses as one run whose run.end has the final totals.
func splitRepairTrace(trace, stored []byte, runID, repairID, report string) ([]byte, error) {
	lines := bytes.Split(bytes.TrimSuffix(trace, []byte("\n")), []byte("\n"))
	old := bytes.Split(bytes.TrimSuffix(stored, []byte("\n")), []byte("\n"))
	if len(old) < 3 || len(lines) < len(old)+2 {
		return nil, errors.New("repair trace is shorter than attempt 1")
	}
	for i := range old {
		if i == 1 {
			if !sameStart(lines[i], old[i]) {
				return nil, errors.New("repair trace run.start differs from attempt 1")
			}
			continue
		}
		if !bytes.Equal(lines[i], old[i]) {
			return nil, fmt.Errorf("repair trace line %d differs from attempt 1", i+1)
		}
	}
	var start struct {
		Event        string `json:"event"`
		RemoteRunID  string `json:"remote_run_id"`
		RepairID     string `json:"repair_id"`
		ReportSHA256 string `json:"report_sha256"`
	}
	if json.Unmarshal(lines[len(old)], &start) != nil || start.Event != "repair.start" {
		return nil, errors.New("repair trace: attempt 1 must be followed by repair.start")
	}
	sum := sha256.Sum256([]byte(report))
	if start.RemoteRunID != runID || start.RepairID != repairID || start.ReportSHA256 != hex.EncodeToString(sum[:]) {
		return nil, errors.New("repair trace: repair.start does not name this run's offer")
	}
	view := make([][]byte, 0, len(lines)-2)
	view = append(view, lines[:len(old)-1]...)
	view = append(view, lines[len(old)+1:]...)
	for _, line := range view[len(old)-1:] {
		var v struct {
			Event string `json:"event"`
		}
		if json.Unmarshal(line, &v) == nil && v.Event == "repair.start" {
			return nil, errors.New("repair trace: a second repair.start")
		}
	}
	return append(bytes.Join(view, []byte("\n")), '\n'), nil
}

// checkRepairStartWall checks, from harness 0.3.2-dev (RepairStartWall), that a repair
// upload's repair.start (the line after attempt 1, as splitRepairTrace found it) states the
// harness's repair wall_seconds, the budget the CLI gave the round.
func checkRepairStartWall(trace, stored []byte, rules benchRules) error {
	if !rules.RepairStartWall || rules.Repair == nil {
		return nil
	}
	lines := bytes.Split(bytes.TrimSuffix(trace, []byte("\n")), []byte("\n"))
	at := len(bytes.Split(bytes.TrimSuffix(stored, []byte("\n")), []byte("\n")))
	var start struct {
		WallSeconds json.RawMessage `json:"wall_seconds"`
	}
	var wall int64
	if at >= len(lines) || json.Unmarshal(lines[at], &start) != nil || json.Unmarshal(start.WallSeconds, &wall) != nil || wall != rules.Repair.WallSeconds {
		return fmt.Errorf("bench run: repair.start wall_seconds is not the harness's %d", rules.Repair.WallSeconds)
	}
	return nil
}

// sameStart is whether two run.start lines match but for startKeysAllowedToChange.
func sameStart(a, b []byte) bool {
	var x, y map[string]any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	for _, k := range startKeysAllowedToChange {
		delete(x, k)
		delete(y, k)
	}
	return reflect.DeepEqual(x, y)
}

// submitRepair stores a run's repaired upload (attempt 2) in the same row, after checking
// that the uploader owns the run, that its offer is open and matches, and that the trace
// continues attempt 1 as stored and sends the stored report once. It is exempt from the
// queue cap and the duplicate check: it adds no run.
func submitRepair(c config, db *sql.DB, userID, id string, trace, patch []byte, up repairUpload) error {
	if !safeRunID.MatchString(up.RunID) {
		return submissionError{code: "invalid_request", err: errors.New("invalid repair_of")}
	}
	var owner, challenge, harness, kind string
	var state, repairID, report sql.NullString
	var offeredAt sql.NullInt64
	var think bool
	e := db.QueryRow("SELECT r.user_id,r.challenge_id,COALESCE(r.harness_version,''),r.repair_state,r.repair_id,r.repair_report,r.repair_offered_at,r.think,c.kind FROM runs r JOIN challenges c ON c.id=r.challenge_id WHERE r.id=? AND r.track='benchmark'", up.RunID).Scan(&owner, &challenge, &harness, &state, &repairID, &report, &offeredAt, &think, &kind)
	if e == sql.ErrNoRows || (e == nil && owner != userID) {
		return submissionError{code: "run_not_found", err: errors.New("repair of an unknown run")}
	}
	if e != nil {
		return submissionError{code: "server_error", stage: "repair lookup", err: e}
	}
	if challenge != id {
		return submissionError{code: "invalid_request", err: errors.New("repair upload for another challenge"), message: "repair_of names a run of another challenge"}
	}
	if state.String != "offered" || !repairID.Valid || subtle.ConstantTimeCompare([]byte(repairID.String), []byte(up.RepairID)) != 1 || !offeredAt.Valid || time.Since(time.Unix(0, offeredAt.Int64)) > repairWindow {
		return submissionError{code: "repair_closed", err: errRepairClosed, message: "this run has no open repair offer: it was not offered, it was already repaired, or the offer expired"}
	}
	dir := filepath.Join(c.dataDir, "runs", up.RunID)
	stored, e := os.ReadFile(filepath.Join(dir, "trace.jsonl"))
	if e != nil {
		return submissionError{code: "server_error", stage: "repair trace", err: e}
	}
	view, e := splitRepairTrace(trace, stored, up.RunID, up.RepairID, report.String)
	if e != nil {
		return submissionError{code: "invalid_trace", err: e, message: e.Error()}
	}
	h := sha256.Sum256(patch)
	s, e := parseTraceTrack(view, id, hex.EncodeToString(h[:]), true)
	if e != nil {
		return submissionError{code: "invalid_trace", err: e, message: e.Error()}
	}
	if s.Harness != harness {
		return submissionError{code: "invalid_bench_run", err: errors.New("repair harness differs"), message: "the repair upload's harness_version differs from attempt 1's"}
	}
	s.RepairReport = report.String
	pins, e := loadBenchPins(c, db, id, s.Harness)
	if e != nil {
		return submissionError{code: "server_error", stage: "bench pins", err: e}
	}
	if e = validateBench(s, pins); e != nil {
		return submissionError{code: "invalid_bench_run", err: e, message: e.Error()}
	}
	if e = checkRepairStartWall(trace, stored, benchHarnesses[s.Harness]); e != nil {
		return submissionError{code: "invalid_bench_run", err: e, message: e.Error()}
	}
	if e = validatePatchForKind(patch, filepath.Join(c.dataDir, "challenges", id, "repo"), kind); e != nil {
		return submissionError{code: "invalid_patch", err: e}
	}
	// The new files are written beside the old ones first; the row is claimed, then they are
	// moved in, so a failed upload leaves attempt 1 exactly as it was.
	newTrace, newPatch := filepath.Join(dir, "trace.repair.jsonl"), filepath.Join(dir, "final.repair.patch")
	os.Remove(newTrace)
	os.Remove(newPatch)
	defer os.Remove(newTrace)
	defer os.Remove(newPatch)
	if e = writeDurable(newTrace, trace); e == nil {
		e = writeDurable(newPatch, patch)
	}
	if e != nil {
		return submissionError{code: "server_error", stage: "repair files", err: e}
	}
	fillParams(&s)
	fillModelBytes(&s)
	b := benchColumns(s)
	peakSize, peakVRAM, peakContext, peakNumCtx := peakColumns(s)
	tx, e := db.Begin()
	if e != nil {
		return submissionError{code: "server_error", stage: "repair transaction", err: e}
	}
	defer tx.Rollback()
	status, completed, errorCode := "queued", any(nil), any(nil)
	if len(patch) == 0 {
		status, completed, errorCode = "failed", time.Now().UnixNano(), "no_patch"
	}
	nextState := "submitted"
	if status == "failed" {
		nextState = "graded"
	}
	result, e := tx.Exec("UPDATE runs SET status=?,claimed_at=NULL,completed_at=?,error_code=?,public_passed=NULL,public_total=NULL,hidden_passed=NULL,hidden_total=NULL,tokens_in=?,tokens_out=?,tokens_total=?,human_turns=?,inference_ms=?,inference_source=?,end_reason=?,think=?,thinking_seen=?,machine_quiet=?,machine=?,peak_mem_bytes=?,peak_mem_vram_bytes=?,peak_mem_context=?,peak_mem_num_ctx=?,repair_state=?,repair_submitted_at=? WHERE id=? AND user_id=? AND repair_state='offered' AND repair_id=?", status, completed, errorCode, s.In, s.Out, s.Total, s.Turns, s.Inference.MS, s.Inference.Source, s.EndReason, s.Think, s.ThinkingSeen, b.machineQuiet, b.machine, peakSize, peakVRAM, peakContext, peakNumCtx, nextState, time.Now().UnixNano(), up.RunID, userID, up.RepairID)
	if e != nil && strings.Contains(e.Error(), "UNIQUE constraint failed") {
		return submissionError{code: "duplicate_run", err: errDuplicateRun, message: "the repaired run collides with another run of this seed"}
	}
	if e != nil {
		return submissionError{code: "server_error", stage: "repair update", err: e}
	}
	if n, e := result.RowsAffected(); e != nil || n != 1 {
		return submissionError{code: "repair_closed", err: errRepairClosed, message: "this run's repair offer was already used"}
	}
	moves := [][2]string{{"trace.jsonl", "attempt1.trace.jsonl"}, {"final.patch", "attempt1.patch"}, {"trace.repair.jsonl", "trace.jsonl"}, {"final.repair.patch", "final.patch"}}
	for i, m := range moves {
		if e = os.Rename(filepath.Join(dir, m[0]), filepath.Join(dir, m[1])); e != nil {
			for j := i - 1; j >= 0; j-- {
				os.Rename(filepath.Join(dir, moves[j][1]), filepath.Join(dir, moves[j][0]))
			}
			return submissionError{code: "server_error", stage: "repair files", err: e}
		}
	}
	if e = syncDir(dir); e == nil {
		e = tx.Commit()
	}
	if e != nil {
		for j := len(moves) - 1; j >= 0; j-- {
			os.Rename(filepath.Join(dir, moves[j][1]), filepath.Join(dir, moves[j][0]))
		}
		return submissionError{code: "server_error", stage: "repair commit", err: e}
	}
	runNudges.Delete(c.dataDir + "\x00" + up.RunID) // the trace changed
	runThinking.Delete(c.dataDir + "\x00" + up.RunID)
	return nil
}

// repairStateNow is the repair state a reader sees: an offer past repairWindow is expired,
// and a graded run of a repair harness that never got to the grader (an empty patch) none.
func repairStateNow(harness string, state sql.NullString, offeredAt sql.NullInt64, status string) string {
	if benchHarnesses[harness].Repair == nil {
		return ""
	}
	if state.String == "offered" && offeredAt.Valid && time.Since(time.Unix(0, offeredAt.Int64)) > repairWindow {
		return "expired"
	}
	if !state.Valid && (status == "passed" || status == "failed" || status == "rejected") {
		return "none"
	}
	return state.String
}

// addRepairFields adds a repair harness run's attempt, repair_state and first_try to a
// GET /api/runs/<id> response (the owner's view), and while the offer is open the report.
func addRepairFields(response map[string]any, r runResult) {
	state := repairStateNow(r.Harness, r.RepairState, r.RepairOfferedAt, r.Status)
	if state == "" {
		return
	}
	response["repair_state"] = state
	response["repaired_solve"] = state == "graded" && r.Status == "passed"
	response["attempt"] = 1
	if state == "submitted" || state == "graded" {
		response["attempt"] = 2
	}
	if state == "offered" && r.RepairID.Valid {
		response["repair"] = map[string]any{"id": r.RepairID.String, "report": r.RepairReport.String}
	}
	if r.Attempt1Status.Valid {
		first := map[string]any{"status": r.Attempt1Status.String}
		if r.A1PublicTotal.Valid {
			first["public_result"] = map[string]any{"passed": r.A1PublicPassed.Int64, "total": r.A1PublicTotal.Int64}
		}
		if r.A1HiddenTotal.Valid {
			first["hidden_result"] = map[string]any{"passed": r.A1HiddenPassed.Int64, "total": r.A1HiddenTotal.Int64}
		}
		response["first_try"] = first
	}
}

// repairColumns are a run's repair round columns, as the run page reads them.
type repairColumns struct {
	state, report, status sql.NullString
	errorCode             string
	offeredAt             sql.NullInt64
	pp, pt, hp, ht        sql.NullInt64
	tokens, inferenceMS   sql.NullInt64
}

// runRepairFacts is the run page's Repair round section.
type runRepairFacts struct {
	FirstTry, FirstDetail, State, StateDetail string
	Report                                    string
	ReportHidden                              bool // the report exists but the viewer is not the run's owner
	Attempt1Tokens, Attempt1Inference         string
}

// repairFacts is the Repair round section of a run on a repair harness (nil otherwise). The
// report shows once the repaired trace is in, and only to the run's owner (showReport): it
// names the failing hidden tests and quotes their messages. While the offer is open the owner
// reads it through the API.
func (a *app) repairFacts(r repairColumns, harness, status, challengeID string, edits editTally, showReport bool) *runRepairFacts {
	state := repairStateNow(harness, r.state, r.offeredAt, status)
	if state == "" {
		return nil
	}
	f := &runRepairFacts{FirstTry: "not graded yet"}
	if r.status.Valid {
		first := outcomeOf(r.status.String, r.errorCode, r.pp, r.pt, r.hp, r.ht, suiteSize(a.db, challengeID), edits)
		f.FirstTry, f.FirstDetail = strings.ToUpper(r.status.String)+" · "+first.Result, first.Detail
	}
	switch state {
	case "none":
		f.State, f.StateDetail = "not needed", "the first try is the result: a repair is offered only when a run ends done with its included tests passing and hidden tests failing"
	case "offered":
		f.State, f.StateDetail = "offered", "the reviewer's report is waiting for the model; until a repair comes back, the first try is the result"
	case "expired":
		f.State, f.StateDetail = "not returned", "the repair never came back, so the first try is the result"
	case "submitted":
		f.State, f.StateDetail = "waiting for the grader", "the repaired run is queued; its grade will be the result"
	case "graded":
		f.State, f.StateDetail = "used", "the result above is the repaired run's: still failing after the repair, so it counts 0 in the Score"
		if status == "passed" {
			f.StateDetail = repairedSolveText + ": the result above is the repaired run's"
		}
	}
	if state == "submitted" || state == "graded" {
		if showReport {
			f.Report = r.report.String
		} else {
			f.ReportHidden = r.report.String != ""
		}
		if r.tokens.Valid {
			f.Attempt1Tokens = formatCount(r.tokens.Int64)
			f.Attempt1Inference, _ = formatInference(r.inferenceMS, sql.NullString{String: "measured", Valid: r.inferenceMS.Valid})
		}
	}
	return f
}

// repairedSolveText is what a run page says about a run solved only after the repair round.
var repairedSolveText = "solved after one repair (counts " + creditText(repairCredit) + ")"

// firstTry is a model's first-try record over its board runs: the runs solved on attempt 1
// (a run on a harness without a repair round has only attempt 1), how many of its runs went
// through a repair round, and how many were solved only after it (RepairedSolved, each counting
// repairCredit in the Score). It is shown on the profile and in /api/rounds.
type firstTry struct {
	Solved, Graded, Repaired, RepairedSolved int
}

// firstTryCounts reads every model's first-try record over the board runs (whose result is
// in: a run waiting for its repair's grade is not counted yet).
func (a *app) firstTryCounts() (map[string]firstTry, error) {
	rows, e := a.db.Query(`SELECT r.model_name,count(*),COALESCE(sum(COALESCE(r.attempt1_status,r.status)='passed'),0),COALESCE(sum(r.repair_state='graded'),0),COALESCE(sum(` + repairedSolve + `),0) FROM runs r WHERE r.status IN ('passed','failed') AND ` + a.boardRuns("r") + ` GROUP BY r.model_name`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := map[string]firstTry{}
	for rows.Next() {
		var name string
		var f firstTry
		if e = rows.Scan(&name, &f.Graded, &f.Solved, &f.Repaired, &f.RepairedSolved); e != nil {
			return nil, e
		}
		out[name] = f
	}
	return out, rows.Err()
}

// Text is the profile card's figure: "solved/graded".
func (f firstTry) Text() string { return fmt.Sprintf("%d/%d", f.Solved, f.Graded) }

// Percent is the first-try solve rate in percent, 0 with no runs.
func (f firstTry) Percent() float64 {
	if f.Graded == 0 {
		return 0
	}
	return 100 * float64(f.Solved) / float64(f.Graded)
}
