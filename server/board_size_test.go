package main

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

var (
	sizeNavRe   = regexp.MustCompile(`<nav class="tabs size-tabs" aria-label="Model size">(.*?)</nav>`)
	sizeTabRe   = regexp.MustCompile(`<a href="([^"]+)"( aria-current="page"| data-turbo-preload)?>([^<]+)</a>`)
	rowScoreRe  = regexp.MustCompile(`<span class="token-value mono">([0-9.]+)</span>`)
	sizeAnyNote = "Models up to 8 GB, the model files as Ollama stores them. The context cache is not included."
)

// sizeTabsOf is a page's size row as "name url" lines, the selected one marked with "*".
func sizeTabsOf(page string) []string {
	m := sizeNavRe.FindStringSubmatch(page)
	if m == nil {
		return nil
	}
	var out []string
	for _, a := range sizeTabRe.FindAllStringSubmatch(m[1], -1) {
		line := a[3] + " " + strings.ReplaceAll(a[1], "&amp;", "&")
		if strings.Contains(a[2], "aria-current") {
			line = "*" + line
		}
		out = append(out, line)
	}
	return out
}

// rowScores is each model's Score text on a page's overall board.
func rowScores(t *testing.T, page string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for model, row := range boardRows(t, page) {
		if m := rowScoreRe.FindStringSubmatch(row); m != nil {
			out[model] = m[1]
		}
	}
	return out
}

// sizeEnv is a qualifying round of two challenges (cut 2) with models of known and unknown
// size: alpha 30 GB and beta 6 GB qualify, zeta (size unknown) is third, gamma (7.5 GB)
// fourth, delta (5 GB) is provisional.
func sizeEnv(t *testing.T) *roundsEnv {
	env := newRoundsEnv(t, "q-001", "q-002", "n-001", "n-002")
	v2Rounds(t, "q-001,q-002", "", "2")
	env.each("alpha", 3, 3, "q-001", "q-002")
	env.runs("beta", "q-001", 3, 3)
	env.runs("beta", "q-002", 2, 3)
	env.each("zeta", 2, 3, "q-001", "q-002")
	env.each("gamma", 1, 3, "q-001", "q-002")
	env.runs("delta", "q-001", 3, 3)
	for model, size := range map[string]int64{"alpha": 30e9, "beta": 6e9, "gamma": 7.5e9, "delta": 5e9} {
		if _, e := env.db.Exec("UPDATE runs SET model_bytes=? WHERE model_name=?", size, model); e != nil {
			t.Fatal(e)
		}
	}
	return env
}

// The three full boards have the challenge page's size row, keeping ?per= and the page, with
// the chosen size marked and its sentence under it; the home page has no row.
func TestBoardSizeTabs(t *testing.T) {
	env := sizeEnv(t)
	for _, path := range []string{"/leaderboard", "/leaderboard/qualifying", "/leaderboard/v2"} {
		sameLines(t, path, sizeTabsOf(env.get(path)), "*Any size "+path, "≤ 4 GB "+path+"?size=4", "≤ 8 GB "+path+"?size=8", "≤ 16 GB "+path+"?size=16", "≤ 24 GB "+path+"?size=24", "≤ 32 GB "+path+"?size=32")
		page := env.get(path + "?size=8&per=25&page=2")
		sameLines(t, path+" at 8 GB", sizeTabsOf(page), "Any size "+path+"?per=25", "≤ 4 GB "+path+"?per=25&size=4", "*≤ 8 GB "+path+"?per=25&size=8", "≤ 16 GB "+path+"?per=25&size=16", "≤ 24 GB "+path+"?per=25&size=24", "≤ 32 GB "+path+"?per=25&size=32")
		if !strings.Contains(page, `<p class="board-explanation">`+sizeAnyNote+`</p>`) {
			t.Errorf("%s at 8 GB lacks the size sentence", path)
		}
		if strings.Contains(env.get(path), `<p class="board-explanation">`) {
			t.Errorf("%s under Any size has the size sentence", path)
		}
	}
	for _, path := range []string{"/", "/?size=4"} {
		if page := env.get(path); strings.Contains(page, `<nav class="tabs size-tabs"`) || strings.Contains(page, `<p class="board-explanation">`) {
			t.Errorf("home page %s has the size row", path)
		}
	}
	// The links between the boards keep the size.
	note := boardNote(env.get("/leaderboard/qualifying?size=8"))
	page := env.get("/leaderboard/qualifying?size=8")
	for _, link := range []string{`href="/leaderboard?size=8"`, `href="/leaderboard/v2?size=8"`} {
		if !strings.Contains(page, link) {
			t.Errorf("qualifying board at 8 GB lacks %s: %s", link, note)
		}
	}
	if !strings.Contains(env.get("/leaderboard?size=8"), `href="/leaderboard/v2?size=8"`) {
		t.Error("main board at 8 GB: the v2 link drops the size")
	}
}

// A size view holds only the models up to the size, placed again from 1 with the Scores and
// the v2 cut of the whole board; an unknown size is no filter; an empty view says so.
func TestBoardSizeView(t *testing.T) {
	env := sizeEnv(t)
	for _, path := range []string{"/leaderboard", "/leaderboard/qualifying"} {
		all := env.get(path)
		sameLines(t, path, boardLines(t, all), "1 alpha [v2 in progress, 0 of 2 new challenges done]", "2 beta [v2 in progress, 0 of 2 new challenges done]", "-- Below the top 2: did not qualify for v2", "3 zeta [did not qualify for v2]", "4 gamma [did not qualify for v2]", "-- Provisional (not placed)", "prov. delta")
		view := env.get(path + "?size=8")
		sameLines(t, path+"?size=8", boardLines(t, view), "1 beta [v2 in progress, 0 of 2 new challenges done]", "-- Below the top 2 of all sizes: did not qualify for v2", "2 gamma [did not qualify for v2]", "-- Provisional (not placed)", "prov. delta")
		scores, want := rowScores(t, view), rowScores(t, all)
		if len(scores) != 3 {
			t.Fatalf("%s?size=8 scores: %v", path, scores)
		}
		for model, score := range scores {
			if score != want[model] {
				t.Errorf("%s?size=8: %s has %s, %s on the whole board", path, model, score, want[model])
			}
		}
		sameLines(t, path+"?size=32", boardLines(t, env.get(path+"?size=32")), "1 alpha [v2 in progress, 0 of 2 new challenges done]", "2 beta [v2 in progress, 0 of 2 new challenges done]", "-- Below the top 2 of all sizes: did not qualify for v2", "3 gamma [did not qualify for v2]", "-- Provisional (not placed)", "prov. delta")
		for _, bad := range []string{"5", "abc", "-8", ""} {
			if got := env.get(path + "?size=" + url.QueryEscape(bad)); got != all {
				t.Errorf("%s?size=%s differs from the whole board", path, bad)
			}
		}
		empty := env.get(path + "?size=4")
		if !strings.Contains(empty, `<p class="board-note">No model up to 4 GB is ranked yet.</p>`) || strings.Contains(overallSection(empty), "<table") {
			t.Errorf("%s?size=4 is not the empty view", path)
		}
		// Under Any size the size row is the only addition: no size in any other link, no sentence.
		if n := strings.Count(all, "size="); n != len(modelSizeClasses) {
			t.Errorf("%s: %d size= links, want %d (the row's)", path, n, len(modelSizeClasses))
		}
	}
	// The not-ranked list follows the size of the models it names.
	if _, e := env.db.Exec("INSERT INTO unranked_models(model,quant,tested,reason,status,detail,updated_at) VALUES('gemma4:12b','Q4','2026-12-01','stuck','final','x',1)"); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(env.get("/leaderboard"), "gemma4:12b") || !strings.Contains(env.get("/leaderboard?size=8"), "gemma4:12b") || strings.Contains(env.get("/leaderboard?size=4"), "gemma4:12b") {
		t.Error("the not-ranked list must show gemma4:12b (7.7 GB) under Any size and 8 GB, not 4 GB")
	}
}

// On the v2 board a size view keeps the live row of a model being benched only when its size
// is known and within the limit, and numbers qualifying places among the models kept.
func TestBoardSizeV2View(t *testing.T) {
	env := runningEnv(t)
	setV2Running("gemma4:31b")
	for model, size := range map[string]int64{"alpha": 20e9, "beta": 6e9, "gamma": 3e9, "gemma4:31b": 19.9e9} {
		if _, e := env.db.Exec("UPDATE runs SET model_bytes=? WHERE model_name=?", size, model); e != nil {
			t.Fatal(e)
		}
	}
	sameLines(t, "whole board", boardLines(t, env.get("/leaderboard/v2")), "1 alpha", "2 beta", "live gemma4:31b [in progress: 4 of 12 runs]", "3 gamma", "-- Provisional (not placed)", "prov. delta (q)")
	at := func(size int64) []string {
		return boardLines(t, env.get(fmt.Sprintf("/leaderboard/v2?size=%d", size)))
	}
	sameLines(t, "32 GB", at(32), "1 alpha", "2 beta", "live gemma4:31b [in progress: 4 of 12 runs]", "3 gamma")
	sameLines(t, "8 GB", at(8), "1 beta", "2 gamma")
	for _, line := range at(16) {
		if strings.Contains(line, "alpha") || strings.Contains(line, "gemma4:31b") {
			t.Errorf("16 GB shows %q", line)
		}
	}
	got := at(24)
	if !strings.Contains(strings.Join(got, "\n"), "live gemma4:31b") {
		t.Errorf("24 GB lacks the live row:\n%s", strings.Join(got, "\n"))
	}
	for _, line := range got {
		if strings.Contains(line, "delta") {
			t.Errorf("24 GB shows delta (size unknown): %q", line)
		}
	}
}

// sizeBoardRows places again among the rows kept, keeps ties, and moves a dropped row's
// divider to the next row kept.
func TestSizeBoardRows(t *testing.T) {
	sizes := map[string]int64{"a": 5e9, "c": 3e9, "d": 3e9, "e": 1e9}
	rows := []overallRow{
		{Model: "a", Rank: 1},
		{Model: "b", Rank: 2, Divider: "x"},
		{Model: "c", Rank: 3, Tied: true},
		{Model: "d", Rank: 3, Tied: true},
		{Model: "big", Rank: 5},
		{Model: "e", Provisional: "p", Divider: "Provisional (not placed)", FirstProvisional: true},
	}
	var got []string
	for _, x := range sizeBoardRows(rows, sizes, 4, nil) {
		got = append(got, fmt.Sprintf("%s %d %t %q %t", x.Model, x.Rank, x.Tied, x.Divider, x.FirstProvisional))
	}
	sameLines(t, "rows", got, `c 1 true "x" false`, `d 1 true "" false`, `e 0 false "Provisional (not placed)" true`)
}
