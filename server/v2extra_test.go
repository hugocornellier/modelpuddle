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

// A model's runs on an extra challenge show in its Solved count, so the board mixes /9 and
// /12, but the Score and places stay over the v2 challenges: alpha is not ranked down for
// failing the harder new challenge beta has not run, and beta stays placed without it.
func TestV2ExtraChallengesShowButDoNotRank(t *testing.T) {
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

	for _, path := range []string{"/", "/leaderboard", "/leaderboard/v2"} {
		page := env.get(path)
		lines := boardLines(t, page)
		if len(lines) < 2 || lines[0] != "1 alpha" || lines[1] != "2 beta" {
			t.Fatalf("%s: %v", path, lines)
		}
		section := overallSection(page)
		if !strings.Contains(section, `title="includes 0/3 on 1 new challenge, not in the Score until every model has run it"><span class="token-value mono">9/12</span><small class="mono">75% solved`) {
			t.Fatalf("%s: alpha's Solved cell must count x-001: %s", path, section)
		}
		if !strings.Contains(section, `<td><span class="token-value mono">8/9</span><small class="mono">89% solved`) {
			t.Fatalf("%s: beta's Solved cell: %s", path, section)
		}
	}
	rows := benchRows(t, env.get("/bench"))
	if len(rows) != 2 || rows[0].model != "alpha" || rows[0].rate != "9/12" || rows[1].rate != "8/9" {
		t.Fatalf("/bench: %+v", rows)
	}
	if p := env.get("/model/alpha"); !strings.Contains(p, `<dd class="big">9/12</dd>`) || !strings.Contains(p, "<dd>includes 0/3 on 1 new challenge, not in the Score") {
		t.Fatal("alpha's profile must show the extra runs")
	}
	if c := env.get("/c/x-001"); !strings.Contains(c, "v2") {
		t.Fatal("the extra challenge's page must mark it a v2 challenge")
	}

	var api struct {
		Extra  []string `json:"v2_extra_challenges"`
		V2     []string `json:"v2_challenges"`
		Models []struct {
			Model   string
			Done    int `json:"v2_extra_done"`
			Solved  int `json:"v2_extra_solved"`
			Graded  int `json:"v2_extra_graded"`
			V2Place int `json:"v2_place"`
		} `json:"models"`
	}
	if e := json.Unmarshal([]byte(env.get("/api/rounds")), &api); e != nil {
		t.Fatal(e)
	}
	if strings.Join(api.Extra, ",") != "x-001" || len(api.V2) != 3 || len(api.Models) != 2 {
		t.Fatalf("/api/rounds: %+v", api)
	}
	for _, m := range api.Models {
		want := map[string][4]int{"alpha": {1, 0, 3, 1}, "beta": {0, 0, 0, 2}}[m.Model]
		if [4]int{m.Done, m.Solved, m.Graded, m.V2Place} != want {
			t.Fatalf("/api/rounds %s: %+v", m.Model, m)
		}
	}
}
