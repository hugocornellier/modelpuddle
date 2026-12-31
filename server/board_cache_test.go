package main

import (
	"regexp"
	"strings"
	"testing"
)

// The full boards are kept between requests, and a kept board is never an old one: a run
// written by the site, a run written by another process (the grader) and a changed setting
// each show on the next request, on the whole board and on a size view.
func TestBoardCacheFollowsChanges(t *testing.T) {
	env := sizeEnv(t)
	see := func(what, model string, paths map[string]bool) {
		t.Helper()
		for path, want := range paths {
			for i := range 2 { // the second request reads the kept board
				if got := strings.Contains(overallSection(env.get(path)), ">"+model+"<"); got != want {
					t.Errorf("%s, %s request %d: shows %s is %t, want %t", what, path, i+1, model, got, want)
				}
			}
		}
	}
	see("at first", "epsilon", map[string]bool{"/": false, "/leaderboard": false, "/leaderboard?size=8": false})

	env.each("epsilon", 3, 3, "q-001", "q-002")
	see("after new runs", "epsilon", map[string]bool{"/": true, "/leaderboard": true, "/leaderboard?size=8": false, "/leaderboard/qualifying?size=8": false})

	other, e := openDB(env.dir) // another process's connection
	if e != nil {
		t.Fatal(e)
	}
	defer other.Close()
	if _, e = other.Exec("UPDATE runs SET model_bytes=4500000000 WHERE model_name='epsilon'"); e != nil {
		t.Fatal(e)
	}
	see("after another connection's write", "epsilon", map[string]bool{"/leaderboard?size=8": true, "/leaderboard/qualifying?size=8": true, "/leaderboard?size=4": false})
	if _, e = other.Exec("DELETE FROM runs WHERE model_name='epsilon'"); e != nil {
		t.Fatal(e)
	}
	see("after another connection's delete", "epsilon", map[string]bool{"/": false, "/leaderboard": false, "/leaderboard?size=8": false})

	cut := "Below the top 1 of all sizes"
	if strings.Contains(env.get("/leaderboard?size=8"), cut) {
		t.Fatal("the cut is 1 before the setting changed")
	}
	v2Rounds(t, "q-001,q-002", "", "1")
	if !strings.Contains(env.get("/leaderboard?size=8"), cut) {
		t.Error("the size view keeps the old cut after the setting changed")
	}
}

// The kept board is read once per state: a second request finds the same one.
func TestBoardCacheKeepsBoard(t *testing.T) {
	env := sizeEnv(t)
	a := &app{db: env.db}
	read := func(which string) *fullBoard {
		t.Helper()
		b, e := a.fullBoardOf(which)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	read(boardHome) // the first read of all stores the models' colours, which is a change of its own
	home, v2 := read(boardHome), read(boardV2)
	if read(boardHome) != home || read(boardV2) != v2 || home == v2 {
		t.Error("an unchanged board was read again, or two boards share one entry")
	}
	picks, e := a.loadEffortPicks()
	if again, e2 := a.loadEffortPicks(); e != nil || e2 != nil || again != picks {
		t.Error("unchanged effort picks were read again")
	}
	env.runs("alpha", "q-001", 1, 1)
	if read(boardHome) == home {
		t.Error("a new run left the old board")
	}
}

// A size view, a page and a rows-per-page view are cut from the kept board without changing it.
func TestBoardCacheViewsLeaveBoardAlone(t *testing.T) {
	env := sizeEnv(t)
	for _, path := range []string{"/", "/leaderboard", "/leaderboard/qualifying", "/leaderboard/v2"} {
		before := env.get(path)
		for _, q := range []string{"?size=4", "?size=8", "?size=32&per=25", "?per=all", "?page=2", "?size=8"} {
			env.get(path + q)
		}
		if env.get(path) != before {
			t.Errorf("%s changed after its other views were read", path)
		}
	}
}

var preloadRe = regexp.MustCompile(`<a [^>]*href="([^"]+)"[^>]* data-turbo-preload>`)

// The links to a board's other views are loaded ahead, so a click needs no wait; the view on
// screen, and every link that leaves the board, is not.
func TestBoardViewLinksPreload(t *testing.T) {
	env := sizeEnv(t)
	for _, model := range []string{"m1", "m2", "m3", "m4", "m5", "m6", "m7"} {
		env.each(model, 1, 3, "q-001", "q-002")
	}
	links := func(path string) []string {
		var out []string
		for _, m := range preloadRe.FindAllStringSubmatch(env.get(path), -1) {
			out = append(out, strings.ReplaceAll(m[1], "&amp;", "&"))
		}
		return out
	}
	sameLines(t, "whole board", links("/leaderboard"), "/leaderboard?size=4", "/leaderboard?size=8", "/leaderboard?size=16", "/leaderboard?size=24", "/leaderboard?size=32", "/leaderboard?page=2", "/leaderboard?per=25", "/leaderboard?per=50", "/leaderboard?per=all")
	sameLines(t, "8 GB", links("/leaderboard?size=8"), "/leaderboard", "/leaderboard?size=4", "/leaderboard?size=16", "/leaderboard?size=24", "/leaderboard?size=32")
	sameLines(t, "home page", links("/"))
}
