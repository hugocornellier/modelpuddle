package work

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/provider"
)

// The hardest edit work a model may take.
const (
	LevelNone   = "none"
	LevelEasy   = "easy"
	LevelMedium = "medium"
)

//go:embed routing.json
var routingFile []byte

// score is how many tasks a model solved on its first try, and out of how many runs.
type score [2]int

// good is the bar for a level: at least 85% solved.
func (s score) good() bool { return s[1] > 0 && s[0]*100 >= 85*s[1] }

// record is a model's results on the public board, per difficulty.
type record struct{ Easy, Medium, Hard score }

func (r record) level() string {
	switch {
	case !r.Easy.good():
		return LevelNone
	case !r.Medium.good():
		return LevelEasy
	}
	return LevelMedium
}

// routing is the bundled routing file.
type routing struct {
	Date   string
	Models map[string]record
}

var loadRouting = sync.OnceValues(func() (routing, error) {
	var r routing
	err := json.Unmarshal(routingFile, &r)
	return r, err
})

// Fit is what puddle work --fit prints: the model an edit job would use and the hardest work
// to give it.
type Fit struct {
	Model string `json:"model,omitempty"`
	Level string `json:"level"`
	// Tested is false for a model that the public board does not have; its level is none.
	Tested bool   `json:"tested"`
	Easy   *score `json:"easy,omitempty"` // solved on the first try, and runs
	Medium *score `json:"medium,omitempty"`
	Date   string `json:"board_date,omitempty"`
	Error  string `json:"error,omitempty"`
}

// FitOf is what the bundled board results say about a model.
func FitOf(model string) (Fit, error) {
	table, err := loadRouting()
	if err != nil {
		return Fit{Model: model, Level: LevelNone}, err
	}
	f := Fit{Model: model, Level: LevelNone, Date: table.Date}
	if r, ok := table.Models[strings.TrimSuffix(model, ":latest")]; ok {
		f.Level, f.Tested, f.Easy, f.Medium = r.level(), true, &r.Easy, &r.Medium
	}
	return f, nil
}

// Line is the fit as one line of JSON, without a line break.
func (f Fit) Line() string {
	f.Error = cutText(f.Error, 400)
	b, err := json.Marshal(f)
	if err != nil {
		return `{"level":"none","tested":false,"error":"the result could not be written"}`
	}
	return string(b)
}

// ChooseModel picks the installed model an edit job uses: want when it is given, else the
// saved one, else the one that did best on the public board, else the first that can use tools.
func ChooseModel(installed []api.ListModelResponse, want, saved string) (string, error) {
	able := provider.Suitable(installed)
	find := func(models []api.ListModelResponse, name string) string {
		for _, m := range models {
			if name != "" && (m.Name == name || m.Name == name+":latest") {
				return m.Name
			}
		}
		return ""
	}
	if want != "" {
		if name := find(able, want); name != "" {
			return name, nil
		}
		if find(installed, want) != "" {
			return "", fmt.Errorf("the model %s cannot use tools", want)
		}
		return "", fmt.Errorf("the model %s is not installed", want)
	}
	if name := find(able, saved); name != "" {
		return name, nil
	}
	if len(able) == 0 {
		return "", errors.New("no installed model can use tools; run puddle models pull <name>")
	}
	best, most := able[0].Name, 0
	if table, err := loadRouting(); err == nil {
		for _, m := range able {
			r := table.Models[strings.TrimSuffix(m.Name, ":latest")]
			solved := r.Easy[0] + r.Medium[0] + r.Hard[0]
			switch r.level() {
			case LevelEasy:
				solved += 1000
			case LevelMedium:
				solved += 2000
			}
			if solved > most {
				best, most = m.Name, solved
			}
		}
	}
	return best, nil
}
