package ollama

import (
	"strconv"
	"strings"
)

// DefaultSamplerKeys are the sampling parameters a benchmark run takes from the model's own
// defaults as shipped in Ollama; anything else in the model's parameter block (stop words,
// num_ctx) is left to the harness.
var DefaultSamplerKeys = []string{"temperature", "top_p", "top_k", "min_p", "presence_penalty", "repeat_penalty"}

// ModelDefaults reads the sampler of a model's parameter block, as returned by /api/show
// ("temperature 0.7" one per line), and adds the run's seed. A key the model does not set is
// left out, so Ollama's own default applies to it.
func ModelDefaults(parameters string, seed int) map[string]any {
	out := map[string]any{"seed": seed}
	for _, line := range strings.Split(parameters, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		key, value := fields[0], strings.Trim(fields[1], `"`)
		for _, wanted := range DefaultSamplerKeys {
			if key != wanted {
				continue
			}
			if key == "top_k" {
				if n, err := strconv.Atoi(value); err == nil {
					out[key] = n
				}
			} else if f, err := strconv.ParseFloat(value, 64); err == nil {
				out[key] = f
			}
		}
	}
	return out
}
