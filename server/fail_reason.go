package main

import (
	"database/sql"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// Why a failed benchmark run failed, in plain words. A run fails either because its fix was
// wrong (the first try ended on its own and its patch failed the tests) or because it ran out
// of budget first (time, the context window, or another of the bench's caps), or because the
// engine stopped a reply that repeated one token (repeat_abort, graded like a run that ran out of
// time: solved when the patch it had passes every test). The label goes by the first try: a run
// whose first try ended on its own with a wrong patch is a wrong fix whatever its repair round
// did, and the detail says how the repair round ended.

// The failure kinds, in the order the challenge page lists them.
const (
	failWrongFix = "wrong_fix"
	failTime     = "time"
	failContext  = "context"
	failRequests = "requests"
	failTokens   = "tokens"
	failTurns    = "turns"
	failCap      = "cap"
	failRepeat   = "repeat"
	failUnknown  = "unknown"
)

var failKinds = []string{failWrongFix, failTime, failContext, failRequests, failTokens, failTurns, failCap, failRepeat, failUnknown}

// failLabels are the kinds' labels, as the pages show them.
var failLabels = map[string]string{
	failWrongFix: "Wrong fix",
	failTime:     "Ran out of time",
	failContext:  "Ran out of context",
	failRequests: "Hit the request limit",
	failTokens:   "Hit the token limit",
	failTurns:    "Hit the turn limit",
	failCap:      "Hit a limit",
	failRepeat:   "Got stuck repeating",
	failUnknown:  "Reason not recorded",
}

// The run.end caps the CLI writes (cli/internal/agent and bench.EndReason).
const (
	requestCap = "model request cap reached"
	tokenCap   = "token cap reached"
	turnCap    = "turn cap reached"
)

// capKinds map a run.end cap to its kind; any other cap, or none, is failCap.
var capKinds = map[string]string{contextFullCap: failContext, requestCap: failRequests, tokenCap: failTokens, turnCap: failTurns}

// failReason is why a failed run failed: Kind (one of failKinds), its Label, and Detail, one
// sentence on how it ended. The zero value (no Kind) is a run that did not fail.
type failReason struct{ Kind, Label, Detail string }

// failFacts are the stored columns failReasonOf reads (failColumns), plus the run.end caps of
// the first try and of the repair round, which only the trace holds (runCaps).
type failFacts struct {
	Track, Status, Harness             string
	EndReason, ErrorCode               sql.NullString
	A1Status, A1EndReason, A1ErrorCode sql.NullString
	RepairState                        sql.NullString
	OfferedAt                          sql.NullInt64
	FirstCap, RepairCap                string
}

// failColumns are the columns of runs alias that scanFail reads, in its order.
func failColumns(alias string) string {
	cols := []string{"track", "status", "harness_version", "end_reason", "error_code", "attempt1_status", "attempt1_end_reason", "attempt1_error_code", "repair_state", "repair_offered_at"}
	for i, c := range cols {
		cols[i] = alias + "." + c
	}
	return strings.Join(cols, ",")
}

// scanFail is the destinations of failColumns, to append to a query's Scan arguments.
func (f *failFacts) scanFail() []any {
	var track, harness sql.NullString
	return []any{&nullInto{&track, &f.Track}, &f.Status, &nullInto{&harness, &f.Harness}, &f.EndReason, &f.ErrorCode, &f.A1Status, &f.A1EndReason, &f.A1ErrorCode, &f.RepairState, &f.OfferedAt}
}

// nullInto scans a nullable text column into a plain string ("" for NULL).
type nullInto struct {
	n   *sql.NullString
	out *string
}

func (s *nullInto) Scan(v any) error {
	e := s.n.Scan(v)
	*s.out = s.n.String
	return e
}

// firstTry is how the first try ended: its end reason and error code. ok is false when the
// record does not say (a repaired run whose first try was not kept).
func (f failFacts) firstTry() (end, code string, ok bool) {
	if f.A1Status.Valid {
		return f.A1EndReason.String, f.A1ErrorCode.String, f.A1EndReason.Valid
	}
	if f.RepairState.String == "submitted" || f.RepairState.String == "graded" {
		return "", "", false
	}
	return f.EndReason.String, f.ErrorCode.String, f.EndReason.Valid
}

// repaired is whether the run's final result is its repair round's.
func (f failFacts) repaired() bool { return f.RepairState.String == "graded" && f.A1Status.Valid }

// failReasonOf classifies a failed benchmark run. Any other run gets the zero failReason.
func failReasonOf(f failFacts) failReason {
	if f.Status != "failed" || f.Track != "benchmark" {
		return failReason{}
	}
	end, code, ok := f.firstTry()
	of := func(kind, detail string) failReason { return failReason{kind, failLabels[kind], detail} }
	if !ok {
		return of(failUnknown, "This run's record does not say how its first try ended.")
	}
	noPatch := code == "no_patch"
	switch end {
	case "done":
		return of(failWrongFix, wrongFixDetail(f, code))
	case "timeout":
		if noPatch {
			return of(failTime, "It ran out of time before it had a patch.")
		}
		return of(failTime, "It ran out of time, and the patch it had then failed the tests.")
	case endRepeatAbort:
		if noPatch {
			return of(failRepeat, repeatStopped+" before it had a patch.")
		}
		return of(failRepeat, repeatStopped+", and the patch it had then failed the tests.")
	case "cap_hit":
		kind := capKinds[f.FirstCap]
		if kind == "" {
			kind = failCap
		}
		detail := map[string]string{
			failContext:  "The conversation filled the model's context window",
			failRequests: "It used up its model requests for a turn",
			failTokens:   "It used up its token budget",
			failTurns:    "It used up its turns",
			failCap:      "It reached one of the bench's caps",
		}[kind]
		if noPatch {
			return of(kind, detail+" before it had a patch.")
		}
		return of(kind, detail+", and the patch it had then failed the tests.")
	}
	return of(failUnknown, "This run's record does not say how its first try ended.")
}

// repeatStopped is how a repeat_abort run ended. The engine's limit is 100 (Ollama's token repeat
// limit).
const repeatStopped = "The engine stopped the reply because the model repeated the same token more than 100 times in a row"

// repeatSolved is what the run page says above a solved repeat_abort run. It has no Kind, so the
// run is in no count of failures.
var repeatSolved = failReason{Label: failLabels[failRepeat], Detail: repeatStopped + ", but the patch it had then passed every test."}

// wrongFixDetail says how a wrong fix failed, and for a run sent back, how the repair round
// ended. Only a run whose included tests passed and hidden tests failed is sent back.
func wrongFixDetail(f failFacts, code string) string {
	if code == "no_patch" {
		return "It stopped on its own without a patch."
	}
	if patchGradeErrors[code] {
		return "It stopped on its own, but its patch broke the tests, so they could not run."
	}
	const first = "It stopped on its own, but its patch failed the hidden tests"
	if f.repaired() {
		switch f.EndReason.String {
		case "done":
			if f.ErrorCode.String == "no_patch" {
				return first + ", and the repair round ended without a patch."
			}
			return first + ", and the repair round's fix failed too."
		case "timeout":
			return first + ", and the repair round ran out of time."
		case endRepeatAbort:
			return first + ", and in the repair round the model got stuck repeating one token, so the engine stopped it."
		case "cap_hit":
			ending, ok := map[string]string{
				failContext:  "filled the context window",
				failRequests: "hit the request limit",
				failTokens:   "hit the token limit",
				failTurns:    "hit the turn limit",
			}[capKinds[f.RepairCap]]
			if !ok {
				ending = "hit a limit"
			}
			return first + ", and the repair round " + ending + "."
		}
		return first + ", and the repair round failed too."
	}
	switch repairStateNow(f.Harness, f.RepairState, f.OfferedAt, f.Status) {
	case "offered":
		return first + ". A repair round is open."
	case "expired":
		return first + ", and the repair round never came back."
	}
	return "It stopped on its own, but its patch failed the tests."
}

// runFailReason is why run id failed (the zero failReason when it did not).
func (a *app) runFailReason(id string) failReason {
	var f failFacts
	if a.db.QueryRow("SELECT "+failColumns("r")+" FROM runs r WHERE r.id=?", id).Scan(f.scanFail()...) != nil {
		return failReason{}
	}
	f.runCaps(a.c.dataDir, id)
	return failReasonOf(f)
}

// failSplit counts failed runs by kind, for a one-line split.
type failSplit map[string]int

// String is the split as a line, kinds in failKinds order: "29 wrong fix, 11 ran out of time".
func (s failSplit) String() string {
	var parts []string
	for _, k := range failKinds {
		if s[k] > 0 {
			parts = append(parts, strconv.Itoa(s[k])+" "+strings.ToLower(failLabels[k]))
		}
	}
	return strings.Join(parts, ", ")
}

// failSplitOf counts the runs r that where keeps by why they failed.
func (a *app) failSplitOf(where string, args ...any) (failSplit, error) {
	rows, e := a.db.Query("SELECT r.id,"+failColumns("r")+" FROM runs r WHERE "+where, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	split := failSplit{}
	for rows.Next() {
		var id string
		var f failFacts
		if e = rows.Scan(append([]any{&id}, f.scanFail()...)...); e != nil {
			return nil, e
		}
		f.runCaps(a.c.dataDir, id)
		if why := failReasonOf(f); why.Kind != "" {
			split[why.Kind]++
		}
	}
	return split, rows.Err()
}

// runEndCaps caches runCaps: a run's traces change only when its repair round comes in, so
// the key holds the repair state.
var runEndCaps sync.Map

// runCaps reads, for a failed run whose first try or repair round hit a cap, the run.end cap
// of each from its traces: the first try's from attempt1.trace.jsonl once the repair round is
// in, else from trace.jsonl. A trace it cannot read gives "".
func (f *failFacts) runCaps(dataDir, runID string) {
	if f.Status != "failed" || f.Track != "benchmark" {
		return
	}
	end, _, _ := f.firstTry()
	firstCap, repairCap := end == "cap_hit", f.repaired() && f.EndReason.String == "cap_hit"
	if !firstCap && !repairCap {
		return
	}
	key := dataDir + "\x00" + runID + "\x00" + f.RepairState.String
	if v, ok := runEndCaps.Load(key); ok {
		caps := v.([2]string)
		f.FirstCap, f.RepairCap = caps[0], caps[1]
		return
	}
	dir := filepath.Join(dataDir, "runs", runID)
	if firstCap {
		name := "trace.jsonl"
		if f.repaired() {
			name = "attempt1.trace.jsonl"
		}
		f.FirstCap = traceTailCap(filepath.Join(dir, name))
	}
	if repairCap {
		f.RepairCap = traceTailCap(filepath.Join(dir, "trace.jsonl"))
	}
	runEndCaps.Store(key, [2]string{f.FirstCap, f.RepairCap})
}

// traceTailCap is the cap of the run.end that ends the trace at path, read from the file's
// tail so a long trace is not read whole.
func traceTailCap(path string) string {
	file, e := os.Open(path)
	if e != nil {
		return ""
	}
	defer file.Close()
	const tail = 64 << 10
	if info, e := file.Stat(); e == nil && info.Size() > tail {
		file.Seek(-tail, io.SeekEnd)
	}
	b, _ := io.ReadAll(file)
	b = []byte(strings.TrimSpace(string(b)))
	if i := strings.LastIndexByte(string(b), '\n'); i >= 0 {
		b = b[i+1:]
	}
	var v map[string]json.RawMessage
	if json.Unmarshal(b, &v) != nil || field(v, "event") != "run.end" {
		return ""
	}
	return field(v, "cap")
}
