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

func TestChallengeHarnessesHaveNoWebTools(t *testing.T) {
	entries, err := configs.ReadDir("configs")
	if err != nil || len(entries) == 0 {
		t.Fatalf("configs: %v", err)
	}
	for _, entry := range entries {
		c, err := Load(strings.TrimSuffix(entry.Name(), ".json"))
		if err != nil {
			t.Fatal(err)
		}
		for _, tool := range c.Tools {
			if strings.HasPrefix(tool.Function.Name, "web_") {
				t.Fatalf("harness %s offers %s; challenges must not reach the web", c.Version, tool.Function.Name)
			}
		}
	}
}

func TestChallengeContextWindow(t *testing.T) {
	base, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	same, err := ForChallenge("TBD", Overrides{})
	if err != nil || same.NumCtx != base.NumCtx || same.Caps.MaxTotalTokens != base.Caps.MaxTotalTokens {
		t.Fatalf("no window must keep the config: %+v %v", same.Caps, err)
	}
	wide, err := ForChallenge(base.Version, Overrides{ContextWindow: 4 * base.NumCtx})
	if err != nil {
		t.Fatal(err)
	}
	if wide.NumCtx != 4*base.NumCtx || wide.Caps.MaxTotalTokens != 4*base.Caps.MaxTotalTokens {
		t.Fatalf("window %d, token cap %d", wide.NumCtx, wide.Caps.MaxTotalTokens)
	}
	if base.NumCtx != 16384 || base.Caps.MaxTotalTokens != 400000 {
		t.Fatalf("override changed the loaded default: %d %d", base.NumCtx, base.Caps.MaxTotalTokens)
	}
	if _, err := ForChallenge("no-such-version", Overrides{ContextWindow: 65536}); err == nil {
		t.Fatal("unknown harness version must fail")
	}
}

func TestTokensLabel(t *testing.T) {
	for n, want := range map[int]string{0: "0", 900: "900", 1023: "1023", 1024: "1K", 16384: "16K", 65536: "64K", 15755: "15.4K", 262144: "256K"} {
		if got := Tokens(n); got != want {
			t.Errorf("Tokens(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestChallengeOverridesAndLoopGuard(t *testing.T) {
	c, err := ForChallenge("0.1.3-dev", Overrides{MaxRequestsPerTurn: 100, MaxReplyTokens: 8192})
	if err != nil {
		t.Fatal(err)
	}
	if !c.LoopGuard || c.Caps.MaxModelRequestsPerTurn != 100 || c.NumPredict != 8192 || c.NumCtx != 16384 {
		t.Fatalf("overrides: %+v", c)
	}
	base, _ := LoadDefault()
	if base.LoopGuard || base.NumPredict != 2048 || base.Caps.MaxModelRequestsPerTurn != 25 {
		t.Fatalf("default changed: %+v", base)
	}
	plain, _ := ForChallenge("0.1.3-dev", Overrides{})
	if plain.NumPredict != 2048 || plain.Caps.MaxModelRequestsPerTurn != 25 || plain.SystemPromptTemplate != base.SystemPromptTemplate {
		t.Fatalf("0.1.3-dev must differ from 0.1.2-dev only by the loop guard: %+v", plain)
	}
}

func TestChallengeTotalTokenCap(t *testing.T) {
	scaled, err := ForChallenge("0.1.3-dev", Overrides{ContextWindow: 262144})
	if err != nil || scaled.Caps.MaxTotalTokens != 6400000 {
		t.Fatalf("window-scaled cap: %d %v", scaled.Caps.MaxTotalTokens, err)
	}
	raised, err := ForChallenge("0.1.3-dev", Overrides{ContextWindow: 262144, MaxTotalTokens: 24000000})
	if err != nil || raised.Caps.MaxTotalTokens != 24000000 || raised.NumCtx != 262144 {
		t.Fatalf("max_total_tokens must replace the scaled cap: %d %d %v", raised.Caps.MaxTotalTokens, raised.NumCtx, err)
	}
	base, _ := LoadDefault()
	if base.Caps.MaxTotalTokens != 400000 {
		t.Fatalf("override changed the loaded default: %d", base.Caps.MaxTotalTokens)
	}
}

func TestChallengeSampler(t *testing.T) {
	c, err := ForChallenge("0.1.3-dev", Overrides{Sampler: map[string]any{"temperature": 1.0, "top_k": 20.0}})
	if err != nil || c.Sampler["temperature"] != 1.0 || c.Sampler["top_k"] != 20.0 || c.Sampler["top_p"] != 1.0 || c.Sampler["seed"] != 42.0 {
		t.Fatalf("sampler override: %v %v", c.Sampler, err)
	}
	plain, _ := ForChallenge("0.1.3-dev", Overrides{})
	if plain.Sampler["temperature"] != 0.0 || plain.Sampler["top_k"] != 1.0 {
		t.Fatalf("no override must keep greedy decoding: %v", plain.Sampler)
	}
}

func TestThinkSetting(t *testing.T) {
	for in, want := range map[string]ThinkSetting{"": ThinkAuto, "auto": ThinkAuto, "on": ThinkOn, "TRUE": ThinkOn, "off": ThinkOff, "false": ThinkOff} {
		if got, err := ParseThink(in); err != nil || got != want {
			t.Errorf("ParseThink(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := ParseThink("maybe"); err == nil {
		t.Fatal("ParseThink must reject other words")
	}
	thinking, plain := []string{"completion", "tools", "thinking"}, []string{"completion", "tools"}
	if on, err := ThinkAuto.Resolve(thinking); err != nil || !on {
		t.Fatalf("auto with a thinking model: %v %v", on, err)
	}
	if on, err := ThinkAuto.Resolve(plain); err != nil || on {
		t.Fatalf("auto with a plain model: %v %v", on, err)
	}
	if on, err := ThinkOff.Resolve(thinking); err != nil || on {
		t.Fatalf("off: %v %v", on, err)
	}
	if _, err := ThinkOn.Resolve(plain); err == nil {
		t.Fatal("on with a plain model must fail")
	}
	if ThinkAuto.Next() != ThinkOn || ThinkOn.Next() != ThinkOff || ThinkOff.Next() != ThinkAuto {
		t.Fatal("Next cycle")
	}
}
