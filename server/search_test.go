package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// The header's search finds models by any word of their tag or display name, and /challenges
// shows the challenge table with filters that stay on /challenges (Dec 12).
func TestModelSearchAndChallengesPage(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "qwen3.5:9b", patch: []byte(fixPatch)})
	env.bench(env.alice, benchOpts{model: "gemma3:4b", patch: []byte(fixPatch)})
	type group struct {
		Label string
		Items []struct{ Title, Sub, URL string }
	}
	search := func(q string) map[string][]string {
		var out struct {
			Q      string
			Groups []group
		}
		if e := json.Unmarshal([]byte(env.get("/search.json?q="+url.QueryEscape(q))), &out); e != nil {
			t.Fatalf("/search.json?q=%s: %v", q, e)
		}
		got := map[string][]string{}
		for _, g := range out.Groups {
			for _, it := range g.Items {
				got[g.Label] = append(got[g.Label], it.URL)
			}
		}
		return got
	}
	if got := search("QWEN"); len(got["Models"]) != 1 || got["Models"][0] != "/model/qwen3.5:9b" {
		t.Errorf("QWEN models = %v", got)
	}
	if got := search("gemma 4b"); len(got["Models"]) != 1 {
		t.Errorf("gemma 4b = %v", got)
	}
	if got := search("abc-001"); len(got["Challenges"]) != 1 || got["Challenges"][0] != "/c/abc-001" {
		t.Errorf("abc-001 = %v", got)
	}
	if got := search("alice"); len(got["Players"]) != 1 || got["Players"][0] != "/u/Alice" {
		t.Errorf("alice = %v", got)
	}
	if got := search("nothing-at-all"); len(got) != 0 {
		t.Errorf("nothing-at-all = %v", got)
	}
	if got := search(""); len(got) != 0 {
		t.Errorf("empty query = %v", got)
	}
	// There is no search page: a plain submit goes straight to the best hit, or home.
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for q, want := range map[string]string{"qwen": "/model/qwen3.5:9b", "abc-001": "/c/abc-001", "zzzz": "/"} {
		resp, e := c.Get(env.srv.URL + "/search?q=" + url.QueryEscape(q))
		if e != nil {
			t.Fatal(e)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != want {
			t.Errorf("/search?q=%s: %d to %q, want %q", q, resp.StatusCode, resp.Header.Get("Location"), want)
		}
	}
	home := env.get("/")
	if !strings.Contains(home, `placeholder="Search models, challenges, players…"`) || !strings.Contains(home, `id="search-pop"`) || !strings.Contains(home, `class="fastest-table overall-table score-board"`) {
		t.Error("the header must carry the site search and its dropdown, and the board its divider class")
	}
	page := env.get("/challenges")
	if !strings.Contains(page, `<h1 class="page-title">Challenges</h1>`) || !strings.Contains(page, `action="/challenges" data-filter-form`) || !strings.Contains(page, `href="/c/abc-001"`) || strings.Contains(page, `action="/" data-filter-form`) || !strings.Contains(page, `href="/challenges" aria-current="page">Challenges</a>`) {
		t.Error("/challenges must show the challenge table with filters of its own")
	}
}
