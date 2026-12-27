package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"testing"
)

// TestShotsSeed is not a check: ops/shots.sh runs it to build the standard screenshot data set
// (newBenchEnv's abc-001 and abc-002, players Alice and Bob, a spread of bench runs) and copies
// the data dir to $PUDDLE_SHOTS_SEED_OUT/data, with "<name> <run id>" lines in runs.txt.
func TestShotsSeed(t *testing.T) {
	out := os.Getenv("PUDDLE_SHOTS_SEED_OUT")
	if out == "" {
		t.Skip("set PUDDLE_SHOTS_SEED_OUT to build the screenshot data set")
	}
	env := newBenchEnv(t)
	patch := []byte(fixPatch)
	at := int64(1_763_000_000_000_000_000)
	ids := map[string]string{}
	bench := func(name, token string, o benchOpts) {
		id := env.bench(token, o)
		at += 3_600_000_000_000
		if _, e := env.db.Exec("UPDATE runs SET completed_at=?,submitted_at=? WHERE id=?", at, at, id); e != nil {
			t.Fatal(e)
		}
		if name != "" {
			ids[name] = id
		}
	}
	quiet := func(peak float64) map[string]any {
		return map[string]any{"machine": map[string]any{"load_max": 3.0, "load_median": 2.0, "other_cpu_max": peak, "other_cpu_median": 40.0, "samples": 30, "foreign_gpu_procs": 0, "foreign_idle_procs": 1, "quiet": true}, "quiet_gate": map[string]any{"waited_ms": 42000, "timed_out": false}}
	}
	// The seeded runs' readings are shown only from players on the uploader list.
	for _, name := range []string{"Alice", "Bob"} {
		addPeakUploader(t, env.db, name)
	}
	// withPeak adds run.end engine_memory at the 64K bench context (abc-001's context_window).
	withPeak := func(fields map[string]any, size, vram int64) map[string]any {
		fields["engine_memory"] = map[string]any{"size_bytes": size, "size_vram_bytes": vram, "context_length": 65536, "quantization_level": "Q4_K_M", "samples": 10}
		return fields
	}
	busy := func(reason string, peak, median float64) map[string]any {
		return map[string]any{"machine": map[string]any{"load_max": 4.0, "load_median": 3.0, "other_cpu_max": peak, "other_cpu_median": median, "samples": 40, "foreign_gpu_procs": 0, "foreign_idle_procs": 1, "quiet": median < 200}, "quiet_gate": map[string]any{"waited_ms": 600000, "timed_out": true, "reason": reason}}
	}
	bench("", env.alice, benchOpts{model: "gemma4:12b", patch: patch, tokens: 9000, ms: 50000, endFields: withPeak(quiet(120), 11_800_000_000, 11_800_000_000)})
	bench("quiet", env.alice, benchOpts{model: "gemma4:12b", patch: patch, tokens: 6000, ms: 30000, endFields: withPeak(quiet(150), 11_950_000_000, 11_950_000_000)})
	bench("", env.bob, benchOpts{model: "gpt-oss:20b", patch: patch, tokens: 4000, ms: 25000, endFields: withPeak(quiet(90), 16_400_000_000, 14_200_000_000)})
	bench("", env.bob, benchOpts{model: "llama3.2:3b", patch: patch, tokens: 12000, ms: 20000, endFields: quiet(60)})
	bench("", env.alice, benchOpts{model: "qwen3:8b", patch: patch, tokens: 8000, ms: 60000, endFields: busy("other programs use 3.1 cores, needs below 2.0 (busiest pid 9: cpu 130.0%)", 410, 310)})
	bench("busy", env.alice, benchOpts{model: "qwen3:8b", patch: patch, tokens: 7000, ms: 54600, endFields: busy("quiet for 42s of the 1m0s needed", 250, 150)})
	bench("", env.bob, benchOpts{challenge: "abc-002", model: "qwen3:8b", patch: patch, tokens: 3000, ms: 40000, endFields: quiet(100)})
	// A placed thinking model with a long name, every run passed and over a minute each: the
	// widest cells the overall boards get, so /bench at 1440 shows whether the table fits.
	thought := map[string]any{"event": "llm.response", "text": "Checking.", "prompt_eval_count": 0, "eval_count": 0, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0, "thinking": "Let me look."}
	for _, c := range []string{"abc-001", "abc-002"} {
		for i := range 3 {
			bench("", env.alice, benchOpts{challenge: c, model: "nemotron-cascade-2:30b", quant: "nvfp4", think: true, patch: patch, tokens: 12000 + 1000*i, ms: 107000, late: []map[string]any{thought}, endFields: quiet(80)})
		}
	}
	// Two more placed models: qwen3.5:9b passes every run too, so it shares =1 with the cascade
	// (the boards' "=" shows), and glm-4.7-flash passes 2 of 3 seeds of each, so it is 3rd.
	for _, c := range []string{"abc-001", "abc-002"} {
		for i := range 3 {
			bench("", env.bob, benchOpts{challenge: c, model: "qwen3.5:9b", patch: patch, tokens: 5000 + 500*i, ms: 30000, endFields: quiet(90)})
			glm := patch
			if i == 2 {
				glm = []byte(almostPatch)
			}
			bench("", env.bob, benchOpts{challenge: c, model: "glm-4.7-flash", patch: glm, tokens: 7000 + 500*i, ms: 45000, endFields: quiet(90)})
		}
	}
	call := map[string]any{"event": "tool.call", "name": "edit_file", "arguments": map[string]any{"path": "src/a.js", "old_text": "x", "new_text": "y"}}
	failed := map[string]any{"event": "tool.result", "name": "edit_file", "output": "error: old_text not found in src/a.js", "bytes": 38, "truncated": false}
	read := map[string]any{"event": "tool.call", "name": "read_file", "arguments": map[string]any{"path": "src/a.js"}}
	readResult := map[string]any{"event": "tool.result", "name": "read_file", "output": "bug", "bytes": 3, "truncated": false}
	bench("failededits", env.alice, benchOpts{model: "devstral:24b", late: []map[string]any{read, readResult, call, failed, call, failed}, endFields: quiet(100)})
	empty := map[string]any{"event": "llm.response", "text": "", "prompt_eval_count": 0, "eval_count": 0, "prompt_eval_duration_ms": 0, "eval_duration_ms": 0}
	bench("timedout", env.bob, benchOpts{model: "devstral:24b", reason: "timeout", late: []map[string]any{read, readResult, empty}, endFields: quiet(100)})
	// More makers for the badges: three Qwens and two Gemmas in all (one ring colour each within
	// the family), logos on light and dark discs, a logo that fills its disc, and a monogram.
	for i, m := range []string{"qwen3.5:9b", "qwen3.6:27b", "gemma4:e4b", "inkling-2-mini", "flint:40b", "ornith:9b", "bonsai-2", "granite4.1:8b", "lfm2.5:8b", "glm-4.7-flash"} {
		bench("", env.bob, benchOpts{model: m, patch: patch, tokens: 5000 + 700*i, ms: 30000 + 4000*i, endFields: quiet(90)})
	}
	// Tested, not ranked: one final, one retrying, and gpt-oss:20b, which is benched above, so
	// the section leaves it out.
	for _, u := range []unrankedModel{
		{"ministral-3:14b", "Q4_K_M", "2026-11-27", "tool-calls", "final", "Asked to read a file, it answered in plain text instead of calling the read tool."},
		{"gemma4:26b", "nvfp4", "2026-11-27", "stuck", "retrying", "On the short trial task it kept searching the code in a loop until it hit the run limit, and changed no file."},
		{"gpt-oss:20b", "MXFP4", "2026-11-20", "engine-error", "final", "Ollama failed to load it."},
	} {
		if _, e := env.db.Exec("INSERT INTO unranked_models(model,quant,tested,reason,status,detail,updated_at) VALUES(?,?,?,?,?,?,?)", u.Model, u.Quant, u.Tested, u.Reason, u.Status, u.Detail, now()); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := env.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); e != nil {
		t.Fatal(e)
	}
	if b, e := exec.Command("cp", "-R", env.c.dataDir, filepath.Join(out, "data")).CombinedOutput(); e != nil {
		t.Fatal(string(b), e)
	}
	names := make([]string, 0, len(ids))
	for k := range ids {
		names = append(names, k)
	}
	sort.Strings(names)
	var lines string
	for _, k := range names {
		lines += fmt.Sprintf("%s %s\n", k, ids[k])
	}
	if e := os.WriteFile(filepath.Join(out, "runs.txt"), []byte(lines), 0600); e != nil {
		t.Fatal(e)
	}
}
