package harness

import (
	"reflect"
	"strings"
	"testing"
)

func TestDefaultConfig(t *testing.T) {
	c, e := LoadDefault()
	if e != nil {
		t.Fatal(e)
	}
	if c.Version != "0.1.2-dev" || c.SystemPromptTemplate == "" || !strings.Contains(c.SystemPromptTemplate, "{{description}}") || !strings.Contains(c.SystemPromptTemplate, "{{file_tree}}") {
		t.Fatalf("missing prompt/version: %+v", c)
	}
	if len(c.Tools) != 5 {
		t.Fatalf("got %d tools", len(c.Tools))
	}
	names := map[string]bool{}
	for _, tool := range c.Tools {
		if tool.Type != "function" || tool.Function.Name == "" || tool.Function.Description == "" || tool.Function.Parameters.Type != "object" {
			t.Fatalf("incomplete tool: %+v", tool)
		}
		names[tool.Function.Name] = true
		if tool.Function.Name == "edit_file" {
			oldText, ok := tool.Function.Parameters.Properties.Get("old_text")
			if !ok || !strings.Contains(oldText.Description, "without the \"N: \" line numbers") {
				t.Fatalf("edit_file old_text description: %+v", oldText)
			}
		}
	}
	for _, name := range []string{"list_files", "search", "read_file", "edit_file", "run_tests"} {
		if !names[name] || c.ToolOutputByteCaps[name] <= 0 {
			t.Fatalf("missing tool or cap: %s", name)
		}
	}
	if c.ToolOutputByteCaps["error"] <= 0 || c.NumCtx <= 0 || c.NumPredict != 2048 || c.Think || c.Caps.MaxTurns <= 0 || c.Caps.MaxModelRequestsPerTurn <= 0 || c.Caps.MaxTotalTokens <= 0 || c.Caps.CommandTimeoutSeconds <= 0 {
		t.Fatalf("incomplete limits: %+v", c)
	}
	for _, key := range []string{"temperature", "top_k", "top_p", "seed"} {
		if _, ok := c.Sampler[key]; !ok {
			t.Fatalf("missing sampler %s", key)
		}
	}
}

func TestPreviousConfigStillLoads(t *testing.T) {
	old, err := Load("0.1.0-dev")
	if err != nil || old.Version != "0.1.0-dev" {
		t.Fatalf("previous harness config: %+v, %v", old, err)
	}
}

func TestInferenceHarnessOnlyChangesVersion(t *testing.T) {
	old, err := Load("0.1.1-dev")
	if err != nil {
		t.Fatal(err)
	}
	current, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	old.Version = current.Version
	if !reflect.DeepEqual(old, current) {
		t.Fatal("0.1.2-dev changed prompt, tools, sampler or caps")
	}
}
