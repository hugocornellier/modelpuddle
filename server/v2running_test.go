package main

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// PUDDLE_V2_RUNNING is a comma list of exact model names: spaces trimmed, empties and repeats
// dropped, unset is none.
func TestV2RunningSettingIsRead(t *testing.T) {
	t.Cleanup(func() { setV2Running("") })
	setV2Running(" gemma4:31b ,,hf.co/org/m:Q4_K_M, gemma4:31b")
	if strings.Join(v2Config.Running, "|") != "gemma4:31b|hf.co/org/m:Q4_K_M" {
		t.Fatalf("running %q", v2Config.Running)
	}
	if setV2Running(""); v2Config.Running != nil {
		t.Fatalf("unset: %q", v2Config.Running)
	}
}

// runningEnv is the live row's board: q-001 and q-002 qualifying, n-001 new, x-001 extra, so a
// model has 3 x (3 + 1) = 12 runs in all. The runs have no time, compute or peak memory, so E
// is 0 and every Score is 0.9 x the mean credit over the challenges it counts.
//   - alpha: 3/3 on every core challenge: 90.00, place 1.
//   - beta: 3/3, 3/3, 1/3 on the core, and 0/2 on x-001, which a placed model's Score counts
//     only from 3 runs: (1 + 1 + 1/3) / 3 x 90 = 70.00, place 2 (with x-001 it would be 52.50).
//   - gamma: 1/3, 0/3, 0/3: (1/3) / 3 x 90 = 10.00, place 3.
//   - delta: 3/3 on q-001 only: provisional, not named in the setting.
//   - gemma4:31b, named in the setting: 1 run on each of q-001 (solved), q-002 (failed),
//     n-001 (solved) and x-001 (solved). Its running Score counts all four, the extra from its
//     first run: (1 + 0 + 1 + 1) / 4 x 90 = 67.50, between beta and gamma; 4 of 12 runs.
func runningEnv(t *testing.T) *roundsEnv {
	env := newRoundsEnv(t, "q-001", "q-002", "n-001", "x-001")
	v2Rounds(t, "q-001,q-002", "q-001,q-002,n-001", "")
	if e := setV2Extra("x-001"); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { setV2Extra(""); setV2Running("") })
	env.each("alpha", 3, 3, "q-001", "q-002", "n-001")
	env.each("beta", 3, 3, "q-001", "q-002")
	env.runs("beta", "n-001", 1, 3)
	env.runs("beta", "x-001", 0, 2)
	env.runs("gamma", "q-001", 1, 3)
	env.each("gamma", 0, 3, "q-002", "n-001")
	env.runs("delta", "q-001", 3, 3)
	env.each("gemma4:31b", 1, 1, "q-001", "n-001", "x-001")
	env.runs("gemma4:31b", "q-002", 0, 1)
	return env
}

var liveCellRe = regexp.MustCompile(`<td><span class="muted" title="([^"]*)">live</span></td>`)

// boardRows is each model's row of a page's overall board, as HTML.
func boardRows(t *testing.T, page string) map[string]string {
	t.Helper()
	section := overallSection(page)
	body := section[strings.Index(section, "<tbody>"):strings.Index(section, "</tbody>")]
	rows := map[string]string{}
	for _, row := range strings.Split(body, "<tr")[1:] {
		if n := boardNameRe.FindStringSubmatch(row); n != nil {
			rows[n[1]] = "<tr" + row
		}
	}
	return rows
}

func roundsModels(t *testing.T, env *roundsEnv, path string) []map[string]any {
	t.Helper()
	var api struct {
		Models []map[string]any `json:"models"`
		Model  map[string]any   `json:"model"`
	}
	if e := json.Unmarshal([]byte(env.get(path)), &api); e != nil {
		t.Fatal(e)
	}
	if api.Model != nil {
		return []map[string]any{api.Model}
	}
	return api.Models
}

// A model named in PUDDLE_V2_RUNNING that is still running v2 shows once on the home board,
// /leaderboard and /leaderboard/v2, at its running Score's position among the placed rows,
// marked live, with no place taken from anyone: every placed row is byte for byte what it is
// without the setting. A name with no runs shows nothing.
func TestV2RunningModelShowsLive(t *testing.T) {
	env := runningEnv(t)
	paths := []string{"/", "/leaderboard", "/leaderboard/v2"}
	before := map[string]string{}
	for _, path := range paths {
		before[path] = env.get(path)
		if strings.Contains(overallSection(before[path]), ">live<") {
			t.Fatalf("%s: no live row without the setting", path)
		}
	}
	sameLines(t, "/leaderboard/v2 unset", boardLines(t, before["/leaderboard/v2"]), "1 alpha", "2 beta", "3 gamma", "-- Provisional (not placed)", "prov. delta (q)", "prov. gemma4:31b (q)")
	if strings.Contains(env.get("/about"), `id="live"`) {
		t.Fatal("/about: no Live entry without the setting")
	}

	setV2Running("ghost-model,gemma4:31b")
	want := []string{"1 alpha", "2 beta", "live gemma4:31b [in progress: 4 of 12 runs]", "3 gamma"}
	for _, path := range paths {
		page := env.get(path)
		lines := boardLines(t, page)
		if path == "/leaderboard/v2" {
			sameLines(t, path, lines, append(want, "-- Provisional (not placed)", "prov. delta (q)")...)
		} else {
			sameLines(t, path, lines, want...)
		}
		section := overallSection(page)
		if strings.Count(section, ">gemma4:31b<") != 1 || strings.Contains(section, "ghost-model") {
			t.Fatalf("%s: gemma4:31b must show once, ghost-model never", path)
		}
		rows, old := boardRows(t, page), boardRows(t, before[path])
		for _, m := range []string{"alpha", "beta", "gamma"} {
			if rows[m] == "" || rows[m] != old[m] {
				t.Fatalf("%s: %s's row changed:\n%s\nwas:\n%s", path, m, rows[m], old[m])
			}
		}
		live := rows["gemma4:31b"]
		if c := liveCellRe.FindStringSubmatch(live); c == nil || c[1] != "Still running: 4 of 12 runs in. Not placed until all of them are." {
			t.Fatalf("%s: live cell: %s", path, live)
		}
		// Score 67.50; Solved 3/4 over its runs, the extra included.
		if !strings.Contains(live, `<span class="token-value mono">67.50</span>`) || !strings.Contains(live, `<span class="token-value mono">3/4</span><small class="mono">75% solved`) {
			t.Fatalf("%s: live row's Score or Solved: %s", path, live)
		}
		if !strings.Contains(rows["beta"], `<span class="token-value mono">70.00</span>`) || !strings.Contains(rows["beta"], "not in the Score until 3 runs") {
			t.Fatalf("%s: beta's 2 runs on x-001 must stay out of its Score: %s", path, rows["beta"])
		}
		if strings.Contains(section, "provisional: ") != (path == "/leaderboard/v2") {
			t.Fatalf("%s: the live row is not provisional", path)
		}
	}
	// The home page's board is the same as without the setting, plus the live row.
	home := overallSection(env.get("/"))
	if got := strings.Replace(home, boardRows(t, env.get("/"))["gemma4:31b"], "", 1); got != overallSection(before["/"]) {
		t.Fatalf("home board without its live row:\n%s\nwant:\n%s", got, overallSection(before["/"]))
	}
	if !strings.Contains(env.get("/about"), `<div id="live"><dt>Live</dt><dd>A model whose benchmark is still running.`) {
		t.Fatal("/about: the Live entry")
	}

	models := roundsModels(t, env, "/api/rounds")
	seen := 0
	for _, m := range models {
		name := m["model"].(string)
		if name != "gemma4:31b" {
			for k := range m {
				if strings.HasPrefix(k, "v2_running") {
					t.Fatalf("/api/rounds %s: no %s", name, k)
				}
			}
			continue
		}
		seen++
		for _, got := range []map[string]any{m, roundsModels(t, env, "/api/rounds?model=gemma4:31b")[0]} {
			if got["v2_running"] != true || got["v2_running_score"] != 67.5 || got["v2_running_runs"] != 4.0 || got["v2_running_of"] != 12.0 || got["v2_score"] != nil || got["v2_place"] != nil {
				t.Fatalf("/api/rounds gemma4:31b: %v", got)
			}
		}
	}
	if seen != 1 || len(models) != 5 {
		t.Fatalf("/api/rounds models: %v", models)
	}
	if status, _ := env.fetch("/api/rounds?model=ghost-model"); status != 404 {
		t.Fatalf("/api/rounds?model=ghost-model: %d", status)
	}
	// The profile keeps its board as before: the qualifying results of a model not placed on v2.
	if p := env.get("/model/gemma4:31b"); !strings.Contains(p, `<dt>Solved</dt><dd class="big">1/2</dd>`) {
		t.Fatal("gemma4:31b's profile must keep its qualifying Solved card")
	}
}

// Once the running model has complete v2 results it is placed as any other model, with the
// name still in the setting: no live row, no API keys, and its x-001 single run leaves its
// Score as it does for any placed model.
func TestV2RunningModelIsPlacedOnceComplete(t *testing.T) {
	env := runningEnv(t)
	setV2Running("gemma4:31b")
	// Now 3/3 on q-001, 0/3 on q-002, 3/3 on n-001 (x-001 1/1 not counted): 2/3 x 90 = 60.00.
	env.runs("gemma4:31b", "q-001", 2, 2)
	env.runs("gemma4:31b", "q-002", 0, 2)
	env.runs("gemma4:31b", "n-001", 2, 2)
	for _, path := range []string{"/", "/leaderboard", "/leaderboard/v2"} {
		page := env.get(path)
		lines := boardLines(t, page)
		if len(lines) < 4 || strings.Join(lines[:4], ",") != "1 alpha,2 beta,3 gemma4:31b,4 gamma" {
			t.Fatalf("%s: %v", path, lines)
		}
		section := overallSection(page)
		if strings.Contains(section, ">live<") || strings.Contains(section, "in progress: ") || !strings.Contains(boardRows(t, page)["gemma4:31b"], `<span class="token-value mono">60.00</span>`) {
			t.Fatalf("%s: gemma4:31b must be placed at 60.00 with no live mark: %s", path, boardRows(t, page)["gemma4:31b"])
		}
	}
	for _, m := range roundsModels(t, env, "/api/rounds") {
		for k := range m {
			if strings.HasPrefix(k, "v2_running") {
				t.Fatalf("/api/rounds %s: no %s once complete", m["model"], k)
			}
		}
		if m["model"] == "gemma4:31b" && (m["v2_place"] != 3.0 || m["v2_score"] != 60.0) {
			t.Fatalf("/api/rounds gemma4:31b: %v", m)
		}
	}
}
