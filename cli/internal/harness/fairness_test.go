package harness

import (
	"strings"
	"testing"
)

// 0.3.0-dev tells the model where the tests are and what search takes, counts each prompt
// token once and quotes a cut reply's thinking. 0.2.5-dev keeps its old text and rules.
func TestBench030FairnessText(t *testing.T) {
	c, err := ForBench(Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if c.Version != "0.3.0-dev" || c.Bench.TokenCount != TokenCountNew || c.Bench.ReplyCutThinkingChars != 4000 {
		t.Fatalf("%s: token_count %q, reply_cut_thinking_chars %d", c.Version, c.Bench.TokenCount, c.Bench.ReplyCutThinkingChars)
	}
	for _, want := range []string{"The test files are not in the workspace.", "run_tests runs the public tests for you.", "Hidden tests then check every rule the problem states"} {
		if !strings.Contains(c.SystemPromptTemplate, want) {
			t.Errorf("system prompt lacks %q", want)
		}
	}
	descriptions := map[string]string{}
	for _, tool := range c.Tools {
		descriptions[tool.Function.Name] = tool.Function.Description
	}
	for tool, wants := range map[string][]string{
		"run_tests": {"Run the public tests", "The test files are not in the workspace", "Hidden tests also check every rule"},
		"search":    {"plain text", "not a regex"},
	} {
		for _, want := range wants {
			if !strings.Contains(descriptions[tool], want) {
				t.Errorf("%s description %q lacks %q", tool, descriptions[tool], want)
			}
		}
	}
	old, err := Load("0.2.5-dev")
	if err != nil || old.Bench == nil || old.Bench.TokenCount != "" || old.Bench.ReplyCutThinkingChars != 0 || strings.Contains(old.SystemPromptTemplate, "not in the workspace") {
		t.Fatalf("0.2.5-dev changed: %+v %v", old.Bench, err)
	}
}

func TestNewPromptTokens(t *testing.T) {
	for _, tc := range []struct {
		first                        bool
		prompt, prevPrompt, prevEval int
		want                         int
	}{
		{true, 900, 0, 0, 900},
		{false, 1300, 900, 100, 300},
		{false, 1200, 1300, 50, 0},
		{false, 1350, 1300, 50, 0},
		{false, 1351, 1300, 50, 1},
	} {
		if got := NewPromptTokens(tc.first, tc.prompt, tc.prevPrompt, tc.prevEval); got != tc.want {
			t.Errorf("NewPromptTokens(%v, %d, %d, %d) = %d, want %d", tc.first, tc.prompt, tc.prevPrompt, tc.prevEval, got, tc.want)
		}
	}
}
