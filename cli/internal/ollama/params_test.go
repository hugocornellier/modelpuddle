package ollama

import (
	"testing"

	"github.com/ollama/ollama/api"
)

func TestParamsDenseMoEAndVision(t *testing.T) {
	dense := &api.ShowResponse{ModelInfo: map[string]any{"general.architecture": "qwen3"}, Tensors: []api.Tensor{
		{Name: "token_embd.weight", Shape: []uint64{100, 8}},
		{Name: "blk.0.attn_q.weight", Shape: []uint64{8, 8}},
	}}
	if total, active, ok := Params(dense); !ok || total != 864 || active != 864 {
		t.Fatalf("dense: %d %d %v", total, active, ok)
	}
	moe := &api.ShowResponse{ModelInfo: map[string]any{"general.architecture": "qwen3moe", "qwen3moe.expert_count": float64(8), "qwen3moe.expert_used_count": float64(2)}, Tensors: []api.Tensor{
		{Name: "blk.0.attn_q.weight", Shape: []uint64{10, 10}},           // 100, always active
		{Name: "blk.0.ffn_gate_exps.weight", Shape: []uint64{8, 10, 10}}, // 800 total, 200 active
		{Name: "blk.0.ffn_up_shexp.weight", Shape: []uint64{10, 10}},     // shared expert, always active
		{Name: "v.blk.0.attn_q.weight", Shape: []uint64{10, 10}},         // vision, never active for text
		{Name: "mm.0.weight", Shape: []uint64{10, 10}},                   // projector, never active
	}}
	if total, active, ok := Params(moe); !ok || total != 1200 || active != 400 {
		t.Fatalf("moe: %d %d %v", total, active, ok)
	}
	// Expert tensors without expert metadata count fully (unknown routing is not guessed).
	noMeta := &api.ShowResponse{Tensors: []api.Tensor{{Name: "blk.0.ffn_gate_exps.weight", Shape: []uint64{8, 10, 10}}}}
	if _, active, _ := Params(noMeta); active != 800 {
		t.Fatalf("no metadata: active %d", active)
	}
	if _, _, ok := Params(&api.ShowResponse{}); ok {
		t.Fatal("no tensors must not be ok")
	}
}
