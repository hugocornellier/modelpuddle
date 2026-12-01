package main

import (
	"fmt"
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"testing"
)

// TestShotsSeedV2 builds the v2 screenshot data set (ops/shots.sh with SHOTS_SEED=TestShotsSeedV2):
// the 7 qualifying challenges and the 8 new ones, 32 models with 3 seeds per cell. The top 20 of
// the qualifying round run the new ones: 12 finish them all, 5 are part way, the rest not started;
// two models miss a qualifying challenge. Serve it with PUDDLE_V2_QUALIFYING set (see the v2
// publish runbook); PUDDLE_V2_MIN_MODELS 10 shows the v2 board on home, 13 or more the qualifying one.
func TestShotsSeedV2(t *testing.T) {
	out := os.Getenv("PUDDLE_SHOTS_SEED_OUT")
	if out == "" {
		t.Skip("set PUDDLE_SHOTS_SEED_OUT to build the screenshot data set")
	}
	qualifying := []string{"dart-001", "decompile-001", "flutter-001", "go-001", "python-001", "sql-001", "webdev-001"}
	fresh := []string{"dart-002", "decompile-002", "flutter-002", "go-002", "go-003", "python-002", "sql-002", "webdev-002"}
	titles := map[string]string{
		"dart-001": "Durations over an hour look wrong", "decompile-001": "Decompile a PowerPC meter module",
		"flutter-001": "Added items don't show up", "go-001": "Page 2 repeats the last item",
		"python-001": "Keep downloads inside the shared folder", "sql-001": "Customers with no orders show one order",
		"webdev-001": "Stop repeated profile requests", "dart-002": "Imported events lose spaces and backslashes",
		"decompile-002": "Decompile a PowerPC delta codec", "flutter-002": "Sorting or hiding ticked items mixes up the list",
		"go-002": "Timed-out jobs retry forever, and stalled workers still get through", "go-003": "Clients that retry quickly never get back in",
		"python-002": "Shipping overcharged at exact weight limits", "sql-002": "Daily sales report shows the wrong days and revenue",
		"webdev-002": "Formulas show wrong results after edits",
	}
	// How hard each challenge is, taken off a model's strength.
	hard := map[string]float64{"dart-001": .05, "decompile-001": .35, "flutter-001": .1, "go-001": 0, "python-001": .15, "sql-001": .05, "webdev-001": .2,
		"dart-002": .15, "decompile-002": .45, "flutter-002": .25, "go-002": .3, "go-003": .2, "python-002": .1, "sql-002": .25, "webdev-002": .3}
	type model struct {
		name, quant string
		strength    float64
		params      int64 // total parameters, in billions
		active      int64 // active parameters, in billions (MoE)
	}
	models := []model{
		{"qwen3.6:27b", "Q4_K_M", .97, 27, 27}, {"gpt-oss:20b", "MXFP4", .95, 21, 4}, {"qwen3-coder:30b", "Q4_K_M", .93, 31, 3},
		{"nemotron-cascade-2:30b", "nvfp4", .9, 30, 3}, {"devstral-small-2:24b", "Q4_K_M", .88, 24, 24}, {"gemma4:27b", "Q4_K_M", .85, 27, 27},
		{"glm-4.7-flash", "Q4_K_M", .83, 30, 3}, {"qwen3.5:9b", "Q4_K_M", .8, 9, 9}, {"mistral-small3.2:24b", "Q4_K_M", .78, 24, 24},
		{"gemma4:12b", "Q4_K_M", .76, 12, 12}, {"granite4.1:8b", "Q4_K_M", .73, 8, 8}, {"phi4-reasoning:14b", "Q4_K_M", .71, 15, 15},
		{"deepseek-r1:14b", "Q4_K_M", .69, 15, 15}, {"qwen3:8b", "Q4_K_M", .66, 8, 8}, {"ministral-3:14b", "Q4_K_M", .64, 14, 14},
		{"cogito:14b", "Q4_K_M", .62, 15, 15}, {"lfm2.5:8b", "Q4_K_M", .6, 8, 1}, {"olmo-3:7b", "Q4_K_M", .57, 7, 7},
		{"hermes4:14b", "Q4_K_M", .55, 15, 15}, {"exaone4:32b", "Q4_K_M", .53, 32, 32}, {"gemma4:e4b", "Q4_K_M", .5, 8, 4},
		{"deepseek-coder-v2:16b", "Q4_0", .46, 16, 2}, {"qwen3:4b", "Q4_K_M", .43, 4, 4}, {"falcon3:10b", "Q4_K_M", .4, 10, 10},
		{"starcoder2:15b", "Q4_0", .36, 16, 16}, {"codellama:13b", "Q4_0", .32, 13, 13}, {"llama3.2:3b", "Q4_K_M", .28, 3, 3},
		{"phi4-mini", "Q4_K_M", .25, 4, 4}, {"granite4:3b", "Q4_K_M", .22, 3, 3}, {"smollm3:3b", "Q4_K_M", .18, 3, 3},
		{"aya-expanse:8b", "Q4_K_M", .6, 8, 8}, {"bonsai-2", "Q4_K_M", .45, 7, 7},
	}
	missing := map[string]string{"aya-expanse:8b": "decompile-001", "bonsai-2": "flutter-001"}
	env := newRoundsEnv(t, append(append([]string{}, qualifying...), fresh...)...)
	for id, title := range titles {
		if _, e := env.db.Exec("UPDATE challenges SET title=? WHERE id=?", title, id); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := env.db.Exec("UPDATE users SET name='Alice' WHERE id='u'"); e != nil {
		t.Fatal(e)
	}
	at := int64(1_763_000_000_000_000_000)
	roll := func(parts ...any) float64 {
		h := fnv.New64a()
		fmt.Fprint(h, parts...)
		return float64(h.Sum64()%10000) / 10000
	}
	solvedOn := map[string]int{}
	cell := func(m model, challenge string) {
		for seed := range 3 {
			env.n++
			at += 600_000_000_000
			status := "failed"
			if roll(m.name, challenge, seed) < m.strength-hard[challenge]+.1 {
				status = "passed"
				solvedOn[m.name]++
			}
			tokens := int64(8000 + roll(m.name, challenge, seed, "t")*30000)
			ms := int64(float64(m.active)*2500 + roll(m.name, challenge, seed, "ms")*120000)
			if _, e := env.db.Exec(`INSERT INTO runs(id,challenge_id,user_id,status,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at,completed_at,track,preset_id,preset_sha256,seed,
				inference_ms,inference_source,hardware,machine_quiet,total_params,active_params,model_bytes)
				VALUES(?,?,'u',?,?,?,?,0,?,?,?,'0.2.4-dev',?,?,'benchmark','minimal',?,?,?,'measured','Apple M4 Max, 128 GB',1,?,?,?)`,
				fmt.Sprintf("%024x", env.n), challenge, status, tokens*9/10, tokens/10, tokens, m.name, m.quant, fmt.Sprintf("%012x", fnv64(m.name)), at, at, currentPresetSHA("minimal"), env.n,
				ms, m.params*1_000_000_000, m.active*1_000_000_000, m.params*600_000_000); e != nil {
				t.Fatal(e)
			}
		}
	}
	for _, m := range models {
		for _, c := range qualifying {
			if missing[m.name] != c {
				cell(m, c)
			}
		}
	}
	// The top 20 of the qualifying round (by solves; placed models only) go on to the new ones.
	var placed []model
	for _, m := range models {
		if missing[m.name] == "" {
			placed = append(placed, m)
		}
	}
	sort.SliceStable(placed, func(i, j int) bool { return solvedOn[placed[i].name] > solvedOn[placed[j].name] })
	for i, m := range placed[:20] {
		n := len(fresh)
		switch {
		case i >= 17:
			n = 0
		case i >= 12:
			n = 2 + i - 12
		}
		for _, c := range fresh[:n] {
			cell(m, c)
		}
	}
	if _, e := env.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); e != nil {
		t.Fatal(e)
	}
	if b, e := exec.Command("cp", "-R", env.dir, filepath.Join(out, "data")).CombinedOutput(); e != nil {
		t.Fatal(string(b), e)
	}
	if e := os.WriteFile(filepath.Join(out, "runs.txt"), []byte("none 0\n"), 0600); e != nil {
		t.Fatal(e)
	}
}

func fnv64(s string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(s))
	return h.Sum64() >> 16
}
