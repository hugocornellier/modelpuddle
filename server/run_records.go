package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"
)

// Run records and the repeated-failure notice, bench harness 0.3.1-dev on. Older harnesses
// have none of these rules, and checkRunRecords leaves their runs exactly as before.

// repeatFailureRules is the bench rule repeat_failure, mirroring the CLI's
// harness.RepeatFailureRules: the Count-th identical failed tool call in a row gets one
// sentence after its error, NoticeMissingArg (its {{arg}} the missing argument's name) when
// the error is a missing required argument, else Notice.
type repeatFailureRules struct {
	Count            int64  `json:"count"`
	Notice           string `json:"notice"`
	NoticeMissingArg string `json:"notice_missing_arg"`
}

// text is the notice for an error that names missingArg ("" when it is not a missing
// argument).
func (r repeatFailureRules) text(missingArg string) string {
	if missingArg != "" {
		return strings.ReplaceAll(r.NoticeMissingArg, "{{arg}}", missingArg)
	}
	return r.Notice
}

// errorKinds are the values of tool.result error_kind (the CLI's tools.Kind* constants).
var errorKinds = map[string]bool{
	"missing_arg": true, "bad_arg": true, "bad_path": true, "not_found": true, "not_allowed": true,
	"no_match": true, "multi_match": true, "repeated_edit": true, "unknown_tool": true,
	"timeout": true, "test_error": true, "env": true, "other": true,
}

// repeatUncounted are the error kinds that never count toward a repeated failure and end a
// streak as a success does (the CLI's agent.repeatCounts): they depend on the machine or the
// workspace's code, not on the call.
var repeatUncounted = map[string]bool{"timeout": true, "env": true, "test_error": true}

// missingArgOutput reads the missing argument's name back from a missing_arg error's output:
// the CLI's error text starts "missing <name>", then ":" and the details, or ends there.
var missingArgOutput = regexp.MustCompile(`^error: missing ([^\s:]+)(?::|$)`)

// toolEvent is one tool.call (Call) or tool.result event of a bench trace, at trace line Line.
// Args is the call's raw arguments; Output, ErrorKind and RepeatNotice are the result's
// fields, raw where their presence matters.
type toolEvent struct {
	Line         int
	Call         bool
	Name         string
	Args         json.RawMessage
	Output       json.RawMessage
	ErrorKind    json.RawMessage
	RepeatNotice json.RawMessage
}

func toolResultEvent(v map[string]json.RawMessage, line int) toolEvent {
	return toolEvent{Line: line, Name: field(v, "name"), Output: v["output"], ErrorKind: v["error_kind"], RepeatNotice: v["repeat_notice"]}
}

// canonicalJSON is raw decoded and written again (keys sorted, numbers as float64), the form
// the CLI's agent.RepeatStreakKey compares calls in; a missing value is JSON null.
func canonicalJSON(raw json.RawMessage) string {
	var v any
	if len(raw) > 0 && json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// checkRunRecords checks what harness 0.3.1-dev on adds to a bench trace: run.start's
// bench_rules.repeat_failure, workspace_alias, engine_managed and runner, every failed
// tool.result's error_kind, and the repeated-failure notice, which must be on exactly the
// results the rule gives it to and read exactly as the rule says.
func checkRunRecords(s score, rules benchRules) error {
	if rules.RepeatFailure != nil && !rules.RunRecords {
		return fmt.Errorf("bench run: harness %s has repeat_failure without run records", s.Harness)
	}
	if rules.RepeatFailure != nil {
		var reported struct {
			RepeatFailure json.RawMessage `json:"repeat_failure"`
		}
		json.Unmarshal(s.Start["bench_rules"], &reported)
		var got repeatFailureRules
		dec := json.NewDecoder(bytes.NewReader(reported.RepeatFailure))
		dec.DisallowUnknownFields()
		if len(reported.RepeatFailure) == 0 || dec.Decode(&got) != nil || !reflect.DeepEqual(got, *rules.RepeatFailure) {
			return fmt.Errorf("bench run: bench_rules.repeat_failure does not match harness %s", s.Harness)
		}
	}
	if rules.WorkspaceAlias != "" {
		var alias string
		if raw, ok := s.Start["workspace_alias"]; !ok || json.Unmarshal(raw, &alias) != nil || alias != rules.WorkspaceAlias {
			return fmt.Errorf("bench run: workspace_alias %s is not harness %s's %q", rawOrMissing(s.Start["workspace_alias"]), s.Harness, rules.WorkspaceAlias)
		}
	}
	if !rules.RunRecords {
		return nil
	}
	var managed bool
	if raw, ok := s.Start["engine_managed"]; !ok || !isJSONBool(raw, &managed) {
		return fmt.Errorf("bench run: run.start engine_managed must be a JSON boolean, not %s", rawOrMissing(s.Start["engine_managed"]))
	}
	var runner *string
	if raw, ok := s.Start["runner"]; !ok || json.Unmarshal(raw, &runner) != nil || runner == nil {
		return fmt.Errorf("bench run: run.start runner must be a JSON string, not %s", rawOrMissing(s.Start["runner"]))
	}
	var call *toolEvent
	var streakKey string
	var streak int64
	for i := range s.Tools {
		t := &s.Tools[i]
		if t.Call {
			call = t
			continue
		}
		if call == nil || call.Name != t.Name {
			return fmt.Errorf("bench run: tool.result at line %d does not follow its tool.call", t.Line+1)
		}
		args := call.Args
		call = nil
		var output string
		if json.Unmarshal(t.Output, &output) != nil {
			return fmt.Errorf("bench run: tool.result at line %d has no output text", t.Line+1)
		}
		var kind string
		if t.ErrorKind != nil {
			if json.Unmarshal(t.ErrorKind, &kind) != nil || !errorKinds[kind] {
				return fmt.Errorf("bench run: tool.result at line %d has error_kind %s, which is not one the harness sends", t.Line+1, t.ErrorKind)
			}
			if !strings.HasPrefix(output, "error: ") {
				return fmt.Errorf("bench run: tool.result at line %d has an error_kind but its output is not an error", t.Line+1)
			}
		}
		var flagged bool
		if t.RepeatNotice != nil && (!isJSONBool(t.RepeatNotice, &flagged) || !flagged) {
			return fmt.Errorf("bench run: tool.result at line %d has repeat_notice %s; it is true or absent", t.Line+1, t.RepeatNotice)
		}
		if rules.RepeatFailure == nil {
			if flagged {
				return fmt.Errorf("bench run: harness %s sends no repeated-failure notice", s.Harness)
			}
			continue
		}
		base, notice := output, ""
		if flagged {
			at := strings.LastIndex(output, "\n")
			if at < 0 {
				return fmt.Errorf("bench run: tool.result at line %d has repeat_notice but no notice", t.Line+1)
			}
			base, notice = output[:at], output[at+1:]
		}
		if kind == "" || repeatUncounted[kind] {
			streakKey, streak = "", 0
			if flagged {
				return fmt.Errorf("bench run: tool.result at line %d has a repeated-failure notice on a result that does not count as a repeated failure", t.Line+1)
			}
			continue
		}
		b, _ := json.Marshal(base)
		key := t.Name + "\x00" + canonicalJSON(args) + "\x00" + string(b)
		if key != streakKey {
			streakKey, streak = key, 0
		}
		streak++
		if streak != rules.RepeatFailure.Count {
			if flagged {
				return fmt.Errorf("bench run: tool.result at line %d has a repeated-failure notice, but it is failure %d of its streak, not %d", t.Line+1, streak, rules.RepeatFailure.Count)
			}
			continue
		}
		missing := ""
		if kind == "missing_arg" {
			if m := missingArgOutput.FindStringSubmatch(base); m != nil {
				missing = m[1]
			}
		}
		if !flagged || notice != rules.RepeatFailure.text(missing) {
			return fmt.Errorf("bench run: tool.result at line %d is failure %d in a row of the same call and must end with harness %s's repeated-failure notice", t.Line+1, streak, s.Harness)
		}
	}
	return nil
}

// runRecordColumns are the runs.runner and runs.engine_managed values of a validated bench
// run: run.start's runner and engine_managed (1 or 0) on a harness with run records, null
// on older harnesses.
func runRecordColumns(s score) (runner, managed any) {
	if !benchHarnesses[s.Harness].RunRecords {
		return nil, nil
	}
	var name string
	var m bool
	if json.Unmarshal(s.Start["runner"], &name) == nil {
		runner = name
	}
	if isJSONBool(s.Start["engine_managed"], &m) {
		managed = 0
		if m {
			managed = 1
		}
	}
	return runner, managed
}
