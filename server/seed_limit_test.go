package main

import (
	"strings"
	"testing"
)

// maxSeed sets the seed limit for one test.
func maxSeed(t *testing.T, value string) {
	t.Helper()
	if e := setBenchMaxSeed(value); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { benchMaxSeed = 0 })
}

// The seed limit is a whole number from 1 up, and unset it adds no condition.
func TestSeedLimitSettingIsChecked(t *testing.T) {
	t.Cleanup(func() { benchMaxSeed = 0 })
	for _, bad := range []string{"0", "-1", "three", "3.5", " 3"} {
		if e := setBenchMaxSeed(bad); e == nil || !strings.Contains(e.Error(), "PUDDLE_BENCH_MAX_SEED must be a whole number from 1 up") {
			t.Fatalf("%q: %v", bad, e)
		}
	}
	if e := setBenchMaxSeed("3"); e != nil || seedCond("r") != "r.seed<=3" || harnessCounted("r") != " AND r.seed<=3" {
		t.Fatalf("limit 3: %v %q %q", e, seedCond("r"), harnessCounted("r"))
	}
	if e := setBenchMaxSeed(""); e != nil || seedCond("r") != "" || harnessCounted("r") != "" {
		t.Fatalf("cleared: %v %q %q", e, seedCond("r"), harnessCounted("r"))
	}
}

// With production's floor (0.3.1-dev, strict) and a seed limit of 3, a model's seeds 4 and 5
// leave the challenge board, /bench and the model page, and their run pages say why; seeds 1
// to 3 count as before, a newer harness's run of one of them still replaces the older one, and
// without the limit every seed counts again.
func TestSeedLimitCountsOnlyTheFirstSeeds(t *testing.T) {
	env := newBenchEnv(t)
	floor(t, "0.3.1-dev", "")
	board := func() string { return rateOf(benchRows(t, env.get("/c/abc-001?preset=minimal")), "qwen3:8b") }
	var first string
	for seed := int64(1); seed <= 3; seed++ {
		id := env.bench(env.alice, on031(benchOpts{patch: []byte(fixPatch), seed: seed}))
		if seed == 1 {
			first = id
		}
	}
	fourth := env.bench(env.alice, on031(benchOpts{patch: []byte(almostPatch), seed: 4}))
	env.bench(env.alice, on031(benchOpts{patch: []byte(almostPatch), seed: 5}))
	if rate := board(); rate != "3/5" {
		t.Fatalf("no limit: challenge board %q, want 3/5", rate)
	}
	if run := env.get("/r/" + fourth); strings.Contains(run, "not counted") {
		t.Fatal("no limit: the seed 4 run says not counted")
	}
	maxSeed(t, "3")
	if rate := board(); rate != "3/3" {
		t.Fatalf("limit 3: challenge board %q, want 3/3", rate)
	}
	if rate := rateOf(benchRows(t, env.get("/bench")), "qwen3:8b"); !strings.HasPrefix(rate, "3/3") {
		t.Fatalf("limit 3: /bench %q, want 3/3", rate)
	}
	if page := env.get("/model/qwen3:8b"); !strings.Contains(page, `<dt>Solved</dt><dd class="big">3/3</dd>`) {
		t.Fatal("limit 3: the model page counts seeds 4 and 5")
	}
	if run := env.get("/r/" + fourth); !strings.Contains(run, "not counted: seed 4; the boards count seeds up to 3 of each challenge") {
		t.Fatal("limit 3: the seed 4 run's page has no not-counted note")
	}
	if run := env.get("/r/" + first); strings.Contains(run, "not counted") {
		t.Fatal("limit 3: the seed 1 run says not counted")
	}
	rerun := on032(benchOpts{seed: 2})
	rerun.patch = []byte(almostPatch)
	env.bench(env.alice, rerun)
	env.bench(env.alice, on032(benchOpts{patch: []byte(fixPatch), seed: 4}))
	if rate := board(); rate != "2/3" {
		t.Fatalf("limit 3, seed 2 rerun: challenge board %q, want 2/3 (seed 2 replaced by its failed 0.3.2-dev run, seed 4 still out)", rate)
	}
	benchMaxSeed = 0
	if rate := board(); rate != "3/5" {
		t.Fatalf("limit cleared: challenge board %q, want 3/5 (seeds 1 and 3 on 0.3.1-dev, seed 4 on 0.3.2-dev)", rate)
	}
}

// The seed limit works with no harness floor too, and /api/rounds reports it.
func TestSeedLimitWithoutAFloor(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch), seed: 3})
	late := env.bench(env.alice, benchOpts{patch: []byte(almostPatch), seed: 4})
	if page := env.get("/api/rounds"); !strings.Contains(page, `"max_seed":0`) {
		t.Fatalf("no limit: /api/rounds %s", page)
	}
	maxSeed(t, "3")
	if rate := rateOf(benchRows(t, env.get("/c/abc-001?preset=minimal")), "qwen3:8b"); rate != "1/1" {
		t.Fatalf("limit 3, no floor: challenge board %q, want 1/1", rate)
	}
	if run := env.get("/r/" + late); !strings.Contains(run, "not counted: seed 4; the boards count seeds up to 3 of each challenge") {
		t.Fatal("limit 3, no floor: the seed 4 run's page has no not-counted note")
	}
	if page := env.get("/api/rounds"); !strings.Contains(page, `"max_seed":3`) {
		t.Fatalf("limit 3: /api/rounds %s", page)
	}
}
