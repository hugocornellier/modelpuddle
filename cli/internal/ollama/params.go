package ollama

import (
	"strings"

	"github.com/ollama/ollama/api"
)

// Params counts a model's parameters from the tensor shapes Ollama reports with the show
// request. total covers every tensor. active is what one generated token runs through:
// vision tensors (v., mm.) are left out, and stacked expert tensors (*_exps) are scaled by
// the experts used per token over the experts present, read from the model's metadata.
// ok is false when Ollama returned no tensors (an old Ollama, or a remote one that hides them).
func Params(show *api.ShowResponse) (total, active int64, ok bool) {
	if show == nil || len(show.Tensors) == 0 {
		return 0, 0, false
	}
	used, count := expertCounts(show.ModelInfo)
	var activeF float64
	for _, t := range show.Tensors {
		n := int64(1)
		for _, d := range t.Shape {
			n *= int64(d)
		}
		total += n
		switch {
		case strings.HasPrefix(t.Name, "v.") || strings.HasPrefix(t.Name, "mm."):
			continue
		case strings.Contains(t.Name, "_exps") && used > 0 && count > 0:
			activeF += float64(n) * float64(used) / float64(count)
		default:
			activeF += float64(n)
		}
	}
	return total, int64(activeF + 0.5), true
}

// expertCounts reads <arch>.expert_used_count and <arch>.expert_count from the metadata;
// both 0 means a dense model.
func expertCounts(info map[string]any) (used, count int64) {
	arch, _ := info["general.architecture"].(string)
	if arch == "" {
		return 0, 0
	}
	return metaInt(info[arch+".expert_used_count"]), metaInt(info[arch+".expert_count"])
}

func metaInt(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case int64:
		return x
	case int:
		return int64(x)
	case uint64:
		return int64(x)
	case uint32:
		return int64(x)
	case int32:
		return int64(x)
	}
	return 0
}
