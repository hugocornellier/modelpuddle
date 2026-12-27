package harness

import (
	"reflect"
	"strings"
	"testing"
)

// 0.3.1-dev is 0.3.0-dev with three model-visible changes and its new records, nothing
// else: the task is called "ticket" in the system prompt and run_tests, as the presets call
// it; "/workspace" paths name the workspace; the repeated-failure notice; and run_records.
// The presets, so their sha256, stay the same.
func TestBench031ChangesOnly(t *testing.T) {
	old, err := Load("0.3.0-dev")
	if err != nil {
		t.Fatal(err)
	}
	c, err := ForChallenge("0.3.1-dev", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if c.Version != "0.3.1-dev" || c.WorkspaceAlias != "/workspace" || !c.RunRecords {
		t.Fatalf("version %q, workspace_alias %q, run_records %v", c.Version, c.WorkspaceAlias, c.RunRecords)
	}
	want := RepeatFailureRules{Count: 3, Notice: "This exact call has now failed 3 times in a row with the same error and will fail again, so you must change the call.", NoticeMissingArg: "This exact call has now failed 3 times in a row with the same error and will fail again, so you must change the call and include the {{arg}} argument."}
	if c.Bench.RepeatFailure == nil || *c.Bench.RepeatFailure != want {
		t.Fatalf("repeat_failure %+v", c.Bench.RepeatFailure)
	}
	if got := want.Text("new_text"); got != "This exact call has now failed 3 times in a row with the same error and will fail again, so you must change the call and include the new_text argument." {
		t.Fatalf("missing-arg notice %q", got)
	}
	if got := want.Text(""); got != want.Notice {
		t.Fatalf("notice %q", got)
	}
	if !strings.Contains(c.SystemPromptTemplate, "\n\nTicket:\n{{description}}\n\n") || !strings.Contains(c.SystemPromptTemplate, "every rule the ticket states") || strings.Contains(strings.ToLower(c.SystemPromptTemplate), "problem") {
		t.Fatalf("system prompt %q", c.SystemPromptTemplate)
	}
	if old.Bench.RepeatFailure != nil || old.WorkspaceAlias != "" || old.RunRecords || !strings.Contains(old.SystemPromptTemplate, "\n\nProblem:\n{{description}}\n\n") {
		t.Fatal("0.3.0-dev changed")
	}
	// Undo the three changes: what is left must be 0.3.0-dev exactly.
	c.Version, c.WorkspaceAlias, c.RunRecords, c.Bench.RepeatFailure = old.Version, "", false, nil
	c.SystemPromptTemplate = strings.NewReplacer("Ticket:", "Problem:", "rule the ticket states", "rule the problem states").Replace(c.SystemPromptTemplate)
	changed := 0
	for i := range c.Tools {
		d := c.Tools[i].Function.Description
		if r := strings.ReplaceAll(d, "rule the ticket states", "rule the problem states"); r != d {
			c.Tools[i].Function.Description = r
			changed++
		}
	}
	if changed != 1 || !reflect.DeepEqual(old, c) {
		t.Fatalf("0.3.1-dev must differ from 0.3.0-dev only by its version, the ticket wording, workspace_alias, run_records and repeat_failure (%d tool descriptions changed)", changed)
	}
}

// The bench rules refuse an incomplete repeat_failure block or a workspace alias that could
// name anything but one absolute directory.
func TestBench031RulesValidated(t *testing.T) {
	ok := RepeatFailureRules{Count: 3, Notice: "n", NoticeMissingArg: "m {{arg}}"}
	for _, bad := range []RepeatFailureRules{{Count: 1, Notice: "n", NoticeMissingArg: "m {{arg}}"}, {Count: 3, NoticeMissingArg: "m {{arg}}"}, {Count: 3, Notice: "n", NoticeMissingArg: "m"}} {
		if validRepeat(&bad) {
			t.Errorf("%+v accepted", bad)
		}
	}
	if !validRepeat(&ok) || !validRepeat(nil) {
		t.Error("valid rules refused")
	}
	for alias, want := range map[string]bool{"": true, "/workspace": true, "workspace": false, "/workspace/": false, "/a/../b": false} {
		if got := validAlias(alias); got != want {
			t.Errorf("alias %q: %v", alias, got)
		}
	}
}
