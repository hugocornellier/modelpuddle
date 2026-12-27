package tui

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/challenge"
)

type entry struct {
	Challenge   challenge.Challenge
	Remote      *challenge.Remote
	PublicCount int
	Status      string
	Best        int
	BestModel   string
}

func scanRemoteChallenges(store challenge.Store) ([]entry, bool, error) {
	items, offline, err := store.List(context.Background())
	if err != nil {
		return nil, offline, err
	}
	out := make([]entry, 0, len(items))
	for i := range items {
		r := items[i]
		e := entry{Challenge: challenge.Challenge{Meta: challenge.Meta{ID: r.ID, Title: r.Title, Difficulty: r.Difficulty, NodeVersion: r.NodeVersion}}, Remote: &r}
		if c, err := store.LoadReady(r); err == nil {
			e.Challenge = c
			e.PublicCount = countPublicTests(c)
		}
		out = append(out, e)
	}
	return out, offline, nil
}

type runRecord struct {
	ChallengeID string
	Model       string
	Solved      bool
	Tokens      int
}

func scanChallenges(dir string) ([]entry, error) {
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []entry
	for _, item := range items {
		if !item.IsDir() {
			continue
		}
		p := filepath.Join(dir, item.Name())
		if _, err := os.Stat(filepath.Join(p, "challenge.yaml")); err != nil {
			continue
		}
		c, err := challenge.Load(p)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", item.Name(), err)
		}
		out = append(out, entry{Challenge: c, PublicCount: countPublicTests(c)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Challenge.Meta.ID < out[j].Challenge.Meta.ID })
	return out, nil
}

var testDeclaration = regexp.MustCompile(`\b(?:it|test)\s*\(`)

// functionTest counts a decompile challenge's tests, one FunctionTest per function.
var functionTest = regexp.MustCompile(`\bFunctionTest\s*\(`)

func countPublicTests(c challenge.Challenge) int {
	if c.Meta.PublicTests != "tests/public" {
		return 0
	}
	path := filepath.Join(c.Dir, c.Meta.PublicTests)
	count := 0
	_ = filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		b, e := os.ReadFile(p)
		if e == nil && strings.HasSuffix(p, ".py") {
			count += len(functionTest.FindAll(b, -1))
		} else if e == nil {
			count += len(testDeclaration.FindAll(b, -1))
		}
		return nil
	})
	return count
}

func scanHistory(home string) []runRecord {
	paths, _ := filepath.Glob(filepath.Join(home, "runs", "*", "trace.jsonl"))
	var out []runRecord
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		var rec runRecord
		var done, passed bool
		previousEvent := ""
		s := bufio.NewScanner(f)
		s.Buffer(make([]byte, 4096), 4*1024*1024)
		for s.Scan() {
			var event struct {
				Event         string `json:"event"`
				ChallengeID   string `json:"challenge_id"`
				ModelIdentity struct {
					Name string `json:"name"`
				} `json:"model_identity"`
				Reason string `json:"reason"`
				Passed int    `json:"passed"`
				Failed int    `json:"failed"`
				Total  int    `json:"total"`
				Totals struct {
					TotalTokens int `json:"total_tokens"`
				} `json:"totals"`
			}
			if json.Unmarshal(s.Bytes(), &event) != nil {
				continue
			}
			switch event.Event {
			case "run.start":
				rec.ChallengeID = event.ChallengeID
				rec.Model = event.ModelIdentity.Name
			case "test.run":
				passed = event.Total > 0 && event.Failed == 0 && event.Passed == event.Total
			case "run.end":
				done = event.Reason == "done" && previousEvent == "test.run"
				rec.Tokens = event.Totals.TotalTokens
			}
			previousEvent = event.Event
		}
		f.Close()
		if rec.ChallengeID != "" {
			rec.Solved = done && passed
			out = append(out, rec)
		}
	}
	return out
}

func applyHistory(entries []entry, records []runRecord) {
	for i := range entries {
		for _, r := range records {
			if r.ChallengeID != entries[i].Challenge.Meta.ID {
				continue
			}
			if entries[i].Status == "" {
				entries[i].Status = "Attempted"
			}
			if r.Solved {
				entries[i].Status = "Solved"
				if entries[i].Best == 0 || r.Tokens < entries[i].Best {
					entries[i].Best = r.Tokens
					entries[i].BestModel = r.Model
				}
			}
		}
	}
}
func bestFor(records []runRecord, id, model string) int {
	best := 0
	for _, r := range records {
		if r.Solved && r.ChallengeID == id && r.Model == model && (best == 0 || r.Tokens < best) {
			best = r.Tokens
		}
	}
	return best
}

type settings struct {
	Model string `json:"model"`
	Think string `json:"think,omitempty"`
}

func loadSettings(home string) settings {
	b, err := os.ReadFile(filepath.Join(home, "settings.json"))
	if err != nil {
		return settings{}
	}
	var s settings
	_ = json.Unmarshal(b, &s)
	return s
}
func LastUsedModel(home string) string { return loadSettings(home).Model }

func RememberModel(home, model string) error {
	s := loadSettings(home)
	s.Model = model
	return saveSettings(home, s)
}

// LastUsedThink is the saved thinking choice ("" when never chosen, which means auto).
func LastUsedThink(home string) string { return loadSettings(home).Think }

func RememberThink(home, think string) error {
	s := loadSettings(home)
	s.Think = think
	return saveSettings(home, s)
}

func InstalledModelNames(rawURL string) ([]string, error) {
	models, err := fetchModels(rawURL)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(models))
	for i, model := range models {
		names[i] = model.Name
	}
	return names, nil
}
func saveSettings(home string, s settings) error {
	if err := os.MkdirAll(home, 0755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(home, "settings.json"), append(b, '\n'), 0644)
}
func fetchModels(rawURL string) ([]api.ListModelResponse, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	client := api.NewClient(u, http.DefaultClient)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	resp, err := client.List(ctx)
	if err != nil {
		return nil, err
	}
	models := resp.Models
	sort.Slice(models, func(i, j int) bool {
		left, right := strings.ToLower(models[i].Name), strings.ToLower(models[j].Name)
		if left == right {
			return models[i].Name < models[j].Name
		}
		return left < right
	})
	return models, nil
}
