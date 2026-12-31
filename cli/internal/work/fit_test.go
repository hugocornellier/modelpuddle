package work

import (
	"strings"
	"testing"

	"github.com/ollama/ollama/api"
	"github.com/ollama/ollama/types/model"
)

func TestEditFit(t *testing.T) {
	table, err := loadRouting()
	if err != nil || len(table.Models) < 10 || table.Date == "" {
		t.Fatalf("the bundled routing file: %d models, %v", len(table.Models), err)
	}
	for name, r := range table.Models {
		for _, s := range []score{r.Easy, r.Medium, r.Hard} {
			if s[1] == 0 || s[0] < 0 || s[0] > s[1] {
				t.Errorf("%s: %+v", name, r)
			}
		}
	}
	for want, r := range map[string][]record{
		LevelNone:   {{}, {Easy: score{84, 100}, Medium: score{3, 3}}, {Medium: score{3, 3}}},
		LevelEasy:   {{Easy: score{85, 100}}, {Easy: score{33, 33}, Medium: score{2, 3}, Hard: score{18, 18}}},
		LevelMedium: {{Easy: score{29, 33}, Medium: score{3, 3}}},
	} {
		for _, r := range r {
			if got := r.level(); got != want {
				t.Errorf("%+v: level %q, want %q", r, got, want)
			}
		}
	}
	for model, want := range map[string]string{
		"gemma4:26b":            `{"model":"gemma4:26b","level":"easy","tested":true,"easy":[31,33],"medium":[2,3],"board_date":"2026-12-31"}`,
		"inkling-2-mini:latest": `{"model":"inkling-2-mini:latest","level":"medium","tested":true,"easy":[32,33],"medium":[3,3],"board_date":"2026-12-31"}`,
		"new:7b":                `{"model":"new:7b","level":"none","tested":false,"board_date":"2026-12-31"}`,
	} {
		if f, err := FitOf(model); err != nil || f.Line() != want {
			t.Errorf("%s: %s, %v; want %s", model, f.Line(), err, want)
		}
	}
}

func TestEditChooseModel(t *testing.T) {
	list := func(names string) []api.ListModelResponse {
		var models []api.ListModelResponse
		for _, name := range strings.Fields(names) {
			m := api.ListModelResponse{Name: strings.TrimPrefix(name, "!")}
			if m.Name == name {
				m.Capabilities = []model.Capability{model.CapabilityTools}
			}
			models = append(models, m)
		}
		return models
	}
	// A name with ! cannot use tools.
	for _, c := range []struct{ installed, want, saved, model, err string }{
		{"a:1 gemma4:26b", "a:1", "gemma4:26b", "a:1", ""},
		{"a:latest b:1", "a", "", "a:latest", ""},
		{"a:1 !b:1", "b:1", "", "", "cannot use tools"},
		{"a:1", "c:1", "", "", "is not installed"},
		{"gemma4:31b a:1", "", "a:1", "a:1", ""},
		{"a:1 gemma4:26b", "", "gone:1", "gemma4:26b", ""},
		{"a:1 qwen4:35b-a3b flint-1.1:40b-a2b gpt-oss:20b", "", "", "flint-1.1:40b-a2b", ""},
		{"a:1 !gemma4:31b", "", "", "a:1", ""},
		{"!a:1", "", "", "", "no installed model can use tools"},
	} {
		got, err := ChooseModel(list(c.installed), c.want, c.saved)
		if got != c.model || (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%+v: %q, %v", c, got, err)
		}
	}
}
