package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// PUDDLE_V2_EXTRA is checked at startup: ids, only with PUDDLE_V2_CHALLENGES, and no challenge
// in both.
func TestV2ExtraSettingsAreChecked(t *testing.T) {
	v2Rounds(t, "q-001", "q-001,n-001", "")
	t.Cleanup(func() { setV2Extra("") })
	for _, bad := range []string{"n-001", "x-001,n-001", "X 1", "x-001,x-001"} {
		if setV2Extra(bad) == nil {
			t.Fatalf("PUDDLE_V2_EXTRA=%q must be refused", bad)
		}
	}
	if e := setV2Extra(" x-002, x-001 "); e != nil || strings.Join(v2Config.Extra, ",") != "x-001,x-002" {
		t.Fatalf("extra %v, %v", v2Config.Extra, e)
	}
	if e := setV2Extra(""); e != nil || v2Config.Extra != nil {
		t.Fatalf("empty extra: %v, %v", v2Config.Extra, e)
	}
	v2Rounds(t, "q-001", "", "")
	if setV2Extra("x-001") == nil {
		t.Fatal("PUDDLE_V2_EXTRA needs PUDDLE_V2_CHALLENGES")
	}
	if setV2Rounds("q-001", "q-001,n-001", ""); v2Config.Extra != nil {
		t.Fatal("setV2Rounds must clear the extra challenges")
	}
}

// A model's Score counts an extra challenge as soon as it has 3 graded runs on it: alpha's
// 0/3 on x-001 counts and puts it below beta. beta's 2 runs on x-001 show in its Solved count
// but not in its Score, so it is not ranked down for a challenge it has not finished, and both
// stay placed.
func TestV2ExtraChallengesCountOnceRun(t *testing.T) {
	env := newRoundsEnv(t, "q-001", "q-002", "n-001", "x-001")
	v2Rounds(t, "q-001,q-002", "q-001,q-002,n-001", "")
	if e := setV2Extra("x-001"); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { setV2Extra("") })
	core := []string{"q-001", "q-002", "n-001"}
	env.each("alpha", 3, 3, core...)
	env.runs("alpha", "x-001", 0, 3)
	env.each("beta", 3, 3, "q-001", "q-002")
	env.runs("beta", "n-001", 2, 3)
	env.runs("beta", "x-001", 1, 2)

	for _, path := range []string{"/", "/leaderboard", "/leaderboard/v2"} {
		page := env.get(path)
		lines := boardLines(t, page)
		if len(lines) < 2 || lines[0] != "1 beta" || lines[1] != "2 alpha" {
			t.Fatalf("%s: %v", path, lines)
		}
		section := overallSection(page)
		if !strings.Contains(section, `title="Score includes 1 new challenge"><span class="token-value mono">9/12</span><small class="mono">75% solved`) {
			t.Fatalf("%s: alpha's Solved cell must count x-001: %s", path, section)
		}
		if !strings.Contains(section, `title="includes 1/2 on 1 new challenge not in the Score until 3 runs"><span class="token-value mono">9/11</span><small class="mono">82% solved`) {
			t.Fatalf("%s: beta's Solved cell: %s", path, section)
		}
	}
	rows := benchRows(t, env.get("/bench"))
	if len(rows) != 2 || rows[0].model != "beta" || rows[0].rate != "9/11" || rows[1].rate != "9/12" {
		t.Fatalf("/bench: %+v", rows)
	}
	if p := env.get("/model/alpha"); !strings.Contains(p, `<dt>Solved</dt><dd class="big">9/12</dd></div>`) || strings.Contains(p, "<dd>Score includes 1 new challenge</dd>") {
		t.Fatal("alpha's profile must show the counted extra in its Solved card, with no line under it")
	}
	// The profile's table lists the extra challenge the Solved card counts, in id order (after
	// q-002), and for beta says that its two runs are not in the Score yet.
	for model, want := range map[string]string{
		"alpha": `<a class="mono cid" href="/c/x-001">x-001</a><small>Fix x-001</small></td><td><span class="token-value mono">0/3</span></td>`,
		"beta":  `<a class="mono cid" href="/c/x-001">x-001</a><small>Fix x-001</small></td><td><span class="token-value mono">1/2</span><small class="muted">not in the Score until 3 runs</small></td>`,
	} {
		p := env.get("/model/" + model)
		if strings.Count(p, `href="/c/x-001">x-001</a><small>`) != 1 || strings.Index(p, `href="/c/x-001">x-001</a><small>`) < strings.Index(p, `href="/c/q-002">q-002</a><small>`) {
			t.Fatalf("%s's profile must list x-001 once, after q-002", model)
		}
		if !strings.Contains(p, want) {
			t.Fatalf("%s's profile row for x-001: want %s in %s", model, want, p[strings.Index(p, `href="/c/x-001">x-001</a><small>`):][:400])
		}
	}
	if c := env.get("/c/x-001"); !strings.Contains(c, "v2") {
		t.Fatal("the extra challenge's page must mark it a v2 challenge")
	}

	var api struct {
		Extra  []string `json:"v2_extra_challenges"`
		V2     []string `json:"v2_challenges"`
		Models []struct {
			Model   string
			Done    int      `json:"v2_extra_done"`
			Solved  int      `json:"v2_extra_solved"`
			Graded  int      `json:"v2_extra_graded"`
			V2Place int      `json:"v2_place"`
			Score   *float64 `json:"v2_score"`
		} `json:"models"`
	}
	if e := json.Unmarshal([]byte(env.get("/api/rounds")), &api); e != nil {
		t.Fatal(e)
	}
	if strings.Join(api.Extra, ",") != "x-001" || len(api.V2) != 3 || len(api.Models) != 2 {
		t.Fatalf("/api/rounds: %+v", api)
	}
	for _, m := range api.Models {
		want := map[string][4]int{"alpha": {1, 0, 3, 2}, "beta": {0, 1, 2, 1}}[m.Model]
		if [4]int{m.Done, m.Solved, m.Graded, m.V2Place} != want {
			t.Fatalf("/api/rounds %s: %+v", m.Model, m)
		}
		// alpha: 3 of 4 challenges solved every run; beta: 1, 1, 2/3 (x-001 not counted).
		low := map[string]float64{"alpha": 0.75 * 0.9, "beta": 8.0 / 9 * 0.9}[m.Model]
		if m.Score == nil || *m.Score < 100*low || *m.Score > 100*low/0.9 {
			t.Fatalf("/api/rounds %s score: %v", m.Model, m.Score)
		}
	}
}
