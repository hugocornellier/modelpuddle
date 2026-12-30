package main

import (
	"strings"
	"testing"
)

// floor sets the harness floor for one test.
func floor(t *testing.T, version, mode string) {
	t.Helper()
	if e := setBenchFloor(version, mode); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { benchFloor, benchFloorMode = "", "" })
}

// rateOf is a board's Solved column for model, or "" when the model has no row.
func rateOf(rows []parsedRow, model string) string {
	for _, r := range rows {
		if r.model == model {
			return r.rate
		}
	}
	return ""
}

// The floor must name a harness the server knows, and the mode is strict or switch.
func TestHarnessFloorSettingIsChecked(t *testing.T) {
	t.Cleanup(func() { benchFloor, benchFloorMode = "", "" })
	if e := setBenchFloor("0.9.9-dev", ""); e == nil || !strings.Contains(e.Error(), "not a benchmark harness") {
		t.Fatalf("unknown floor: %v", e)
	}
	if e := setBenchFloor("0.2.2-dev", "loose"); e == nil || !strings.Contains(e.Error(), "strict or switch") {
		t.Fatalf("bad mode: %v", e)
	}
	if e := setBenchFloor("0.2.2-dev", ""); e != nil || benchFloorMode != "strict" {
		t.Fatalf("default mode: %v %q", e, benchFloorMode)
	}
	if got := floorHarnesses(); got != "('0.2.2-dev','0.2.3-dev','0.2.4-dev','0.2.5-dev','0.3.0-dev','0.3.1-dev','0.3.2-dev','0.3.3-dev','0.3.4-dev','0.3.5-dev','0.3.6-dev','0.3.7-dev','0.3.8-dev')" {
		t.Fatalf("harnesses at the floor: %s", got)
	}
	if e := setBenchFloor("0.2.3-dev", "switch"); e != nil || floorHarnesses() != "('0.2.3-dev','0.2.4-dev','0.2.5-dev','0.3.0-dev','0.3.1-dev','0.3.2-dev','0.3.3-dev','0.3.4-dev','0.3.5-dev','0.3.6-dev','0.3.7-dev','0.3.8-dev')" {
		t.Fatalf("0.2.3-dev floor: %v %s", e, floorHarnesses())
	}
	if e := setBenchFloor("", ""); e != nil || harnessCounted("r") != "" {
		t.Fatalf("cleared floor: %v %q", e, harnessCounted("r"))
	}
}

// Unset, the boards count every harness as before; strict leaves older runs out of the
// challenge board, /bench, the model page and the run's ranks, and their run pages say so.
func TestHarnessFloorStrict(t *testing.T) {
	env := newBenchEnv(t)
	old1 := env.bench(env.alice, benchOpts{patch: []byte(almostPatch)})
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch)})
	fresh := env.bench(env.alice, benchOpts{patch: []byte(fixPatch), harness: "0.2.2-dev"})
	if rate := rateOf(benchRows(t, env.get("/c/abc-001?preset=minimal")), "qwen3:8b"); rate != "2/3" {
		t.Fatalf("floor unset: challenge board %q, want 2/3", rate)
	}
	if run := env.get("/r/" + old1); strings.Contains(run, "not counted") {
		t.Fatal("floor unset: an older run says not counted")
	}
	floor(t, "0.2.2-dev", "")
	if rate := rateOf(benchRows(t, env.get("/c/abc-001?preset=minimal")), "qwen3:8b"); rate != "1/1" {
		t.Fatalf("strict: challenge board %q, want 1/1", rate)
	}
	if rate := rateOf(benchRows(t, env.get("/bench")), "qwen3:8b"); !strings.HasPrefix(rate, "1/1") {
		t.Fatalf("strict: /bench %q, want 1/1", rate)
	}
	if page := env.get("/model/qwen3:8b"); !strings.Contains(page, `<dt>Solved</dt><dd class="big">1/1</dd>`) {
		t.Fatal("strict: the model page counts older runs")
	}
	if run := env.get("/r/" + old1); !strings.Contains(run, "not counted: older harness (0.2.0-dev); the boards count harness 0.2.2-dev and newer") {
		t.Fatal("strict: the older run's page has no not-counted note")
	}
	if run := env.get("/r/" + fresh); strings.Contains(run, "not counted") || !strings.Contains(run, "#1</a> fewest tokens") {
		t.Fatal("strict: the floor run is not ranked first")
	}
}

// Switch counts a cell's older runs until the floor harness has as many (up to 3), then only
// the new ones: never both, never an empty cell. A model new at the floor counts at once.
func TestHarnessFloorSwitch(t *testing.T) {
	env := newBenchEnv(t)
	floor(t, "0.2.2-dev", "switch")
	var old []string
	for range 3 {
		old = append(old, env.bench(env.alice, benchOpts{patch: []byte(almostPatch)}))
	}
	env.bench(env.alice, benchOpts{patch: []byte(almostPatch), model: "two-runs"})
	env.bench(env.alice, benchOpts{patch: []byte(almostPatch), model: "two-runs"})
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch), model: "new-model", harness: "0.2.2-dev"})
	board := func() []parsedRow { return benchRows(t, env.get("/c/abc-001?preset=minimal")) }
	if rows := board(); rateOf(rows, "qwen3:8b") != "0/3" || rateOf(rows, "two-runs") != "0/2" || rateOf(rows, "new-model") != "1/1" {
		t.Fatalf("before the rerun: %+v", rows)
	}
	first := env.bench(env.alice, benchOpts{patch: []byte(fixPatch), harness: "0.2.2-dev"})
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch), model: "two-runs", harness: "0.2.2-dev"})
	if rows := board(); rateOf(rows, "qwen3:8b") != "0/3" || rateOf(rows, "two-runs") != "0/2" {
		t.Fatalf("one rerun: %+v", rows)
	}
	if run := env.get("/r/" + first); !strings.Contains(run, "not counted yet: this model&#39;s older-harness runs on this challenge count until it has as many harness 0.2.2-dev runs, up to 3") {
		t.Fatal("switch: a waiting floor run has no not-counted-yet note")
	}
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch), harness: "0.2.2-dev"})
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch), model: "two-runs", harness: "0.2.2-dev"})
	if rows := board(); rateOf(rows, "qwen3:8b") != "0/3" || rateOf(rows, "two-runs") != "2/2" {
		t.Fatalf("two reruns: %+v", rows)
	}
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch), harness: "0.2.2-dev"})
	if rows := board(); rateOf(rows, "qwen3:8b") != "3/3" || rateOf(rows, "two-runs") != "2/2" || rateOf(rows, "new-model") != "1/1" {
		t.Fatalf("rerun done: %+v", rows)
	}
	if run := env.get("/r/" + old[0]); !strings.Contains(run, "not counted: older harness (0.2.0-dev)") {
		t.Fatal("switch: a replaced run has no not-counted note")
	}
	if run := env.get("/r/" + first); strings.Contains(run, "not counted") {
		t.Fatal("switch: a counted floor run says not counted")
	}
	// Once every cell is rerun, strict gives the same board.
	floor(t, "0.2.2-dev", "strict")
	if rows := board(); rateOf(rows, "qwen3:8b") != "3/3" || rateOf(rows, "two-runs") != "2/2" || rateOf(rows, "new-model") != "1/1" {
		t.Fatalf("strict after the rerun: %+v", rows)
	}
}

// A rerun on a newer bench harness may upload a seed already uploaded on an older one; the
// same seed twice on one harness is still a duplicate.
func TestBenchSeedRepeatsOnNewHarness(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{patch: []byte(fixPatch), seed: 7})
	o := benchOpts{patch: []byte(fixPatch), seed: 7, harness: "0.2.2-dev"}
	env.bench(env.alice, o)
	status, v := env.post(env.alice, "abc-001", benchTrace(o), o.patch, "bench", "1")
	if errorBody, _ := v["error"].(map[string]any); status != 409 || errorBody["code"] != "duplicate_run" || !strings.Contains(errorBody["message"].(string), "harness") {
		t.Fatalf("same seed and harness: %d %v, want 409 duplicate_run", status, v)
	}
}

// ceiling sets the harness ceiling for one test.
func ceiling(t *testing.T, version string) {
	t.Helper()
	if e := setBenchCeiling(version); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { benchCeiling = "" })
}

// The ceiling must name a harness the server knows, at the floor or newer.
func TestHarnessCeilingSettingIsChecked(t *testing.T) {
	t.Cleanup(func() { benchCeiling = "" })
	if e := setBenchCeiling("0.9.9-dev"); e == nil || !strings.Contains(e.Error(), "not a benchmark harness") {
		t.Fatalf("unknown ceiling: %v", e)
	}
	floor(t, "0.3.1-dev", "")
	if e := setBenchCeiling("0.3.0-dev"); e == nil || !strings.Contains(e.Error(), "below PUDDLE_BENCH_MIN_HARNESS") {
		t.Fatalf("ceiling below the floor: %v", e)
	}
	v2Floor = "0.3.2-dev"
	e := setBenchCeiling("0.3.1-dev")
	v2Floor = ""
	if e == nil || !strings.Contains(e.Error(), "below PUDDLE_V2_MIN_HARNESS") {
		t.Fatalf("ceiling below the v2 floor: %v", e)
	}
	if e := setBenchCeiling("0.3.1-dev"); e != nil || ceilingCond("r") != "r.harness_version IN ('0.2.0-dev','0.2.1-dev','0.2.2-dev','0.2.3-dev','0.2.4-dev','0.2.5-dev','0.3.0-dev','0.3.1-dev')" {
		t.Fatalf("0.3.1-dev ceiling: %v %s", e, ceilingCond("r"))
	}
	if e := setBenchCeiling(""); e != nil || ceilingCond("r") != "" {
		t.Fatalf("cleared ceiling: %v %q", e, ceilingCond("r"))
	}
}

// With production's floor (0.3.1-dev, strict) and a 0.3.1-dev ceiling, 0.3.2-dev runs are
// taken but change nothing on the boards, not even a seed they rerun; unset, the ceiling
// changes nothing; and the switch is raising the floor with the ceiling unset.
func TestHarnessCeilingHoldsNewRunsBack(t *testing.T) {
	env := newBenchEnv(t)
	floor(t, "0.3.1-dev", "")
	board := func() string { return rateOf(benchRows(t, env.get("/c/abc-001?preset=minimal")), "qwen3:8b") }
	env.bench(env.alice, on031(benchOpts{patch: []byte(fixPatch), seed: 7}))
	env.bench(env.alice, on031(benchOpts{patch: []byte(fixPatch), seed: 8}))
	ceiling(t, "0.3.1-dev")
	rerun := on032(benchOpts{seed: 7})
	rerun.patch = []byte(almostPatch)
	held := env.bench(env.alice, rerun)
	env.bench(env.alice, on032(benchOpts{seed: 9}))
	if rate := board(); rate != "2/2" {
		t.Fatalf("ceiling 0.3.1-dev: challenge board %q, want 2/2 (the 0.3.1-dev runs alone)", rate)
	}
	if run := env.get("/r/" + held); !strings.Contains(run, "not counted yet: harness 0.3.2-dev runs are held back until the boards switch to it") {
		t.Fatal("ceiling: the held-back run's page has no note")
	}
	benchCeiling = ""
	if rate := board(); rate != "2/3" {
		t.Fatalf("no ceiling, floor 0.3.1-dev: challenge board %q, want 2/3 (seed 7 replaced by its failed 0.3.2-dev run)", rate)
	}
	floor(t, "0.3.2-dev", "")
	if rate := board(); rate != "1/2" {
		t.Fatalf("floor 0.3.2-dev: challenge board %q, want 1/2 (the 0.3.2-dev runs alone)", rate)
	}
}

// A held-back run gives no peak memory reading: with production's floor and ceiling, a
// 0.3.2-dev run with a larger reading leaves the shown peak, and every board and Score it
// feeds, exactly as they were without it; with no ceiling it counts.
func TestHarnessCeilingHoldsPeakMemoryBack(t *testing.T) {
	env := newBenchEnv(t)
	floor(t, "0.3.1-dev", "")
	addPeakUploader(t, env.db, "Alice")
	for seed, size := range map[int64]int64{7: 31600000000, 8: 31000000000} {
		env.bench(env.alice, on031(benchOpts{model: "ornith:35b", patch: []byte(fixPatch), seed: seed, endFields: withMemory(true, ornithMemory(size, size, 65536))}))
	}
	env.bench(env.alice, on031(benchOpts{patch: []byte(fixPatch), seed: 7, endFields: withMemory(true, ornithMemory(9000000000, 9000000000, 65536))}))
	paths := []string{"/", "/leaderboard", "/bench", "/c/abc-001?preset=minimal", "/challenges", "/api/challenges", "/api/rounds"}
	pages := func() map[string]string {
		out := map[string]string{}
		for _, path := range paths {
			out[path] = env.get(path)
		}
		return out
	}
	peak := func() peakMemory {
		t.Helper()
		peaks, _, e := peakMemories(env.db)
		if e != nil {
			t.Fatal(e)
		}
		return peaks["ornith:35b"]
	}
	ceiling(t, "0.3.1-dev")
	before, beforePages := peak(), pages()
	if before.Bytes != 31600000000 {
		t.Fatalf("counted peak %+v, want 31.6 GB", before)
	}
	env.bench(env.alice, on032(benchOpts{model: "ornith:35b", seed: 9, endFields: withMemory(true, ornithMemory(33900000000, 33900000000, 65536))}))
	if p := peak(); p != before {
		t.Fatalf("ceiling 0.3.1-dev: peak %+v, want %+v (the held-back run left out)", p, before)
	}
	for path, page := range pages() {
		if page != beforePages[path] {
			t.Errorf("ceiling 0.3.1-dev: %s changed with a held-back run", path)
		}
	}
	benchCeiling = ""
	if p := peak(); p.Bytes != 33900000000 {
		t.Fatalf("no ceiling: peak %+v, want the 0.3.2-dev run's 33.9 GB", p)
	}
	if page := env.get("/leaderboard"); !strings.Contains(page, ">33.9 GB</span>") {
		t.Fatal("no ceiling: /leaderboard does not show the 0.3.2-dev run's peak")
	}
}
