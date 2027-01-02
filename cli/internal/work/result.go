package work

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// The outcomes of an edit job.
const (
	StatusPass    = "pass"    // the check passes on the model's change, and so does the hidden one
	StatusPartial = "partial" // the check passes, the hidden one still fails after the repair round
	StatusFail    = "fail"    // the check does not pass, or the model changed nothing
	StatusLimit   = "limit"   // the time ran out first
	StatusBusy    = "busy"    // another job is using the local model
	StatusError   = "error"   // the job could not run or finish
	// StatusBadCheck is a check that cannot pass whatever the model does, for example one that
	// runs in the wrong folder; the model was not asked for anything.
	StatusBadCheck = "bad_check"
)

// ExitCode is the exit code of puddle work --brief for a status.
func ExitCode(status string) int {
	switch status {
	case StatusPass:
		return 0
	case StatusFail:
		return 1
	case StatusLimit:
		return 3
	case StatusBusy:
		return 4
	case StatusPartial:
		return 5
	case StatusBadCheck:
		return 6
	}
	return 2
}

// Check is one run of a command: passed or not, and its exit code (-1 when it was stopped).
type Check struct {
	Pass     bool `json:"pass"`
	ExitCode int  `json:"exit_code"`
}

// StoppedReply is a reply that was stopped before its end: how many tokens had arrived, which
// is an estimate, and how long it had run.
type StoppedReply struct {
	Tokens  int `json:"tokens"`
	Seconds int `json:"seconds"`
}

// Result is what an edit job reports, as one line of JSON.
type Result struct {
	Status      string   `json:"status"`
	CheckBefore *Check   `json:"check_before"`
	CheckAfter  *Check   `json:"check_after"`  // null when the check did not run on the final change
	VerifyAfter *Check   `json:"verify_after"` // the same for the hidden check
	Repaired    bool     `json:"repaired"`     // the repair round was used, whatever came of it
	Retried     bool     `json:"retried"`
	Files       []Change `json:"files"`
	MoreFiles   int      `json:"files_left_out,omitempty"` // changed files that did not fit in the line
	Patch       string   `json:"patch,omitempty"`
	Protected   int      `json:"protected"` // how many files the model could not change
	// CheckChangedFiles is true when running the check itself changed tracked files in the
	// copy; they were put back and are not in the patch.
	CheckChangedFiles bool `json:"check_command_changed_files"`
	// How often the model was told to write a first version, and to test its change.
	DraftNudges    int `json:"draft_nudges"`
	StaleReminders int `json:"stale_reminders"`
	// FirstVersionAt is the model request that wrote a first version, or the last one before
	// the check ran on a smaller change; 0 when there is none.
	FirstVersionAt int `json:"first_version_at"`
	// StoppedReply is the reply the time limit stopped; null when it stopped none. It is not
	// in LocalTokens.
	StoppedReply *StoppedReply `json:"stopped_reply"`
	// The tokens of the largest reply, and how many had more than StepTokens; summaries and
	// the reply the time limit stopped do not count.
	LargestReply int `json:"largest_reply"`
	LongReplies  int `json:"long_replies"`
	// What kept the model going across compactions: how often the reminder to write, the one
	// to test and the end of a long reply were carried over, how often a test file was given
	// again shortened, and how many compactions waited after a long reply.
	DraftCarried       int `json:"draft_carried"`
	StaleCarried       int `json:"stale_carried"`
	TestsShortened     int `json:"tests_shortened"`
	ConclusionsCarried int `json:"conclusions_carried"`
	CompactionsHeld    int `json:"compactions_held"`
	// Summaries that reached their limit, those of them that were still used, and the time all
	// summaries took.
	SummariesCut        int `json:"summaries_cut"`
	SummariesPartlyKept int `json:"summaries_partly_kept"`
	SummarySeconds      int `json:"summary_seconds"`
	FirstReplyStops     int `json:"first_reply_stops"` // replies stopped by FirstReplyTokens
	FitReplyStops       int `json:"fit_reply_stops"`   // replies asked for again after a compaction (FitReply)
	// Replies that the engine stopped because they repeated themselves and that were asked for
	// again, and how often the model was told that it makes the same call over and over.
	RepeatRecoveries int `json:"repeat_recoveries"`
	RepeatReminders  int `json:"repeat_reminders"`
	// Compactions has four numbers for each: the tokens before and after, which are estimates,
	// the files given again and the files left out.
	Compactions     [][4]int `json:"compactions"`
	MoreCompactions int      `json:"compactions_left_out,omitempty"` // the oldest, when the line is too long
	Claims          []Claim  `json:"claims,omitempty"`               // the model's own words, not verified
	Model           string   `json:"model,omitempty"`
	Seconds         int      `json:"seconds"`
	LocalTokens     int      `json:"local_tokens"`
	Log             string   `json:"log,omitempty"`
	// Preflight says what is wrong or odd with the check itself, from its run before the model
	// started; it is missing when that run was an ordinary failure.
	Preflight *Preflight `json:"preflight,omitempty"`
	Error     string     `json:"error,omitempty"`
}

// lineBytes is the most a result line takes, its line break included: an agent reads it.
const lineBytes = 2000

// Line is the result as one line of JSON, without a line break and small enough: long texts
// are cut, then compactions, the output of the preflight, claims and files are left out, until it fits.
func (r Result) Line() string {
	r.Files, r.Claims = append([]Change{}, r.Files...), append([]Claim(nil), r.Claims...)
	r.Error, r.Model = cutText(r.Error, 400), cutText(r.Model, 200)
	if r.Preflight != nil {
		p := *r.Preflight
		r.Preflight = &p
	}
	for {
		line := r.json()
		if len(line) < lineBytes {
			return line
		}
		switch n := len(r.Files); {
		case len(r.Compactions) > 0:
			r.Compactions, r.MoreCompactions = r.Compactions[1:], r.MoreCompactions+1
		case r.Preflight != nil && r.Preflight.Output != "":
			r.Preflight.Output = cutWhole(r.Preflight.Output, len(r.Preflight.Output)/2)
		case len(r.Claims) > 0 && len(r.Claims[0].ModelSays) > 60:
			for i := range r.Claims {
				r.Claims[i].ModelSays = cutText(r.Claims[i].ModelSays, 60)
			}
		case len(r.Claims) > 0:
			r.Claims = r.Claims[:len(r.Claims)-1]
		case n > 0:
			r.Files, r.MoreFiles = r.Files[:n-1], r.MoreFiles+1
		case r.Log != "":
			r.Log = ""
		case len(r.Error) > 80:
			r.Error = cutText(r.Error, 80)
		case r.Preflight != nil && len(r.Preflight.Reason) > 80:
			r.Preflight.Reason = cutText(r.Preflight.Reason, 80)
		default:
			return Result{Status: StatusError, Seconds: r.Seconds, LocalTokens: r.LocalTokens, Error: "the path of the patch is too long for the result; set PUDDLE_HOME to a shorter one"}.json()
		}
	}
}

func (r Result) json() string {
	if r.Files == nil {
		r.Files = []Change{}
	}
	if r.Compactions == nil {
		r.Compactions = [][4]int{}
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(r); err != nil {
		return `{"status":"error","error":"the result could not be written"}`
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// cutText is text in one line and at most limit bytes, on a whole character.
func cutText(text string, limit int) string {
	text = strings.Join(strings.Fields(strings.ToValidUTF8(text, "?")), " ")
	if len(text) <= limit {
		return text
	}
	text = text[:limit-3]
	for !utf8.ValidString(text) {
		text = text[:len(text)-1]
	}
	return text + "..."
}
