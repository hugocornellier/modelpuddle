package work

import "encoding/json"

// The outcomes of an edit job.
const (
	StatusPass    = "pass"    // the check passes on the model's change, and so does the hidden one
	StatusPartial = "partial" // the check passes, the hidden one still fails after the repair round
	StatusFail    = "fail"    // the check does not pass, or the model changed nothing
	StatusLimit   = "limit"   // the time ran out first
	StatusError   = "error"   // the job could not run or finish
)

// Check is one run of a command: passed or not, and its exit code (-1 when it was stopped).
type Check struct {
	Pass     bool `json:"pass"`
	ExitCode int  `json:"exit_code"`
}

// Result is what an edit job reports, as one line of JSON.
type Result struct {
	Status      string   `json:"status"`
	CheckBefore *Check   `json:"check_before"`
	CheckAfter  *Check   `json:"check_after"`
	VerifyAfter *Check   `json:"verify_after"` // null when the hidden check did not run on the final change
	Repaired    bool     `json:"repaired"`     // the repair round was used, whatever came of it
	Retried     bool     `json:"retried"`
	Files       []Change `json:"files"`
	Patch       string   `json:"patch,omitempty"`
	Protected   int      `json:"protected"` // how many files the model could not change
	// CheckChangedFiles is true when running the check itself changed tracked files in the
	// copy; they were put back and are not in the patch.
	CheckChangedFiles bool   `json:"check_command_changed_files"`
	Model             string `json:"model,omitempty"`
	Seconds           int    `json:"seconds"`
	LocalTokens       int    `json:"local_tokens"`
	Log               string `json:"log,omitempty"`
	Error             string `json:"error,omitempty"`
}

// Line is the result as one line of JSON, without a line break.
func (r Result) Line() string {
	b, err := json.Marshal(r)
	if err != nil {
		return `{"status":"error","error":"the result could not be written"}`
	}
	return string(b)
}
