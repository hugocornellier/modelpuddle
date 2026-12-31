package work

import (
	"errors"
	"fmt"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/provider"
)

// ChooseModel picks the installed model an edit job uses: want when it is given, else the
// saved one, else the first that can use tools.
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
	return able[0].Name, nil
}
