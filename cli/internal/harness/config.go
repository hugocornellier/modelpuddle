package harness

import (
	"embed"
	"encoding/json"
	"fmt"

	"github.com/ollama/ollama/api"
)

//go:embed configs/*.json
var configs embed.FS

type Caps struct {
	MaxTurns                int `json:"max_turns"`
	MaxModelRequestsPerTurn int `json:"max_model_requests_per_turn"`
	MaxTotalTokens          int `json:"max_total_tokens"`
	CommandTimeoutSeconds   int `json:"command_timeout_seconds"`
}
type Config struct {
	Version              string         `json:"version"`
	SystemPromptTemplate string         `json:"system_prompt_template"`
	Tools                api.Tools      `json:"tools"`
	Sampler              map[string]any `json:"sampler"`
	NumCtx               int            `json:"num_ctx"`
	NumPredict           int            `json:"num_predict"`
	Think                bool           `json:"think"`
	Caps                 Caps           `json:"caps"`
	ToolOutputByteCaps   map[string]int `json:"tool_output_byte_caps"`
}

func LoadDefault() (Config, error) { return Load("0.1.0-dev") }

func Load(version string) (Config, error) {
	b, e := configs.ReadFile("configs/" + version + ".json")
	if e != nil {
		return Config{}, fmt.Errorf("harness %s: %w", version, e)
	}
	var c Config
	e = json.Unmarshal(b, &c)
	return c, e
}
