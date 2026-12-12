package main

import (
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// The header's search box searches the whole site: models, challenges and players. As you type,
// theme.js asks /search.json?q= and shows the hits in a dropdown, grouped by category. There is
// no search page (Hugo, Dec 12): a submit without the dropdown (no JS) goes to the top hit.

const searchGroupLimit = 6

type searchItem struct {
	Title string `json:"title"`
	Sub   string `json:"sub,omitempty"` // a short second line: alias, difficulty, run count
	URL   string `json:"url"`
	rank  int
	runs  int
	key   string // last tie-break, the lowercase title unless set
}

type searchGroup struct {
	Label string       `json:"label"`
	Items []searchItem `json:"items"`
	More  int          `json:"more,omitempty"` // matches past the limit
}

// matchRank says how well the query matches any of the names: 0 exact, 1 prefix, 2 every word
// somewhere, -1 no match.
func matchRank(q string, names ...string) int {
	q = strings.ToLower(q)
	words := strings.Fields(q)
	hay := strings.ToLower(strings.Join(names, " "))
	for _, w := range words {
		if !strings.Contains(hay, w) {
			return -1
		}
	}
	best := 2
	for _, n := range names {
		n = strings.ToLower(n)
		if n == q {
			return 0
		}
		if strings.HasPrefix(n, q) {
			best = 1
		}
	}
	return best
}

func sortItems(items []searchItem) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].rank != items[j].rank {
			return items[i].rank < items[j].rank
		}
		if items[i].runs != items[j].runs {
			return items[i].runs > items[j].runs
		}
		ki, kj := items[i].key, items[j].key
		if ki == "" {
			ki = strings.ToLower(items[i].Title)
		}
		if kj == "" {
			kj = strings.ToLower(items[j].Title)
		}
		return ki < kj
	})
}

func countOf(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

func (a *app) searchSite(q string) ([]searchGroup, error) {
	var groups []searchGroup
	add := func(label string, items []searchItem) {
		if len(items) == 0 {
			return
		}
		sortItems(items)
		g := searchGroup{Label: label, Items: items}
		if len(items) > searchGroupLimit {
			g.Items, g.More = items[:searchGroupLimit], len(items)-searchGroupLimit
		}
		groups = append(groups, g)
	}

	var models []searchItem
	rows, e := a.db.Query(`SELECT model_name,count(*) FROM runs WHERE track='benchmark' AND status IN ('passed','failed') GROUP BY model_name`)
	if e != nil {
		return nil, e
	}
	for rows.Next() {
		var tag string
		var n int
		if e := rows.Scan(&tag, &n); e != nil {
			rows.Close()
			return nil, e
		}
		name, alias := modelDisplayName(tag), modelAliasTag(tag)
		if r := matchRank(q, name, tag); r >= 0 {
			sub := countOf(n, "run")
			if alias != "" {
				sub = alias + " · " + sub
			}
			models = append(models, searchItem{Title: name, Sub: sub, URL: modelURL(tag), rank: r, runs: n})
		}
	}
	rows.Close()
	if e := rows.Err(); e != nil {
		return nil, e
	}
	add("Models", models)

	var challenges []searchItem
	rows, e = a.db.Query(`SELECT id,title,difficulty FROM challenges`)
	if e != nil {
		return nil, e
	}
	for rows.Next() {
		var id, title, difficulty string
		if e := rows.Scan(&id, &title, &difficulty); e != nil {
			rows.Close()
			return nil, e
		}
		if r := matchRank(q, id, title); r >= 0 {
			challenges = append(challenges, searchItem{Title: title, Sub: id + " · " + strings.ToLower(difficulty), URL: "/c/" + id, rank: r, key: id})
		}
	}
	rows.Close()
	if e := rows.Err(); e != nil {
		return nil, e
	}
	add("Challenges", challenges)

	// Players: only people who have published a run, so a bare sign-up is never listed.
	var players []searchItem
	rows, e = a.db.Query(`SELECT u.name,count(r.id) FROM users u JOIN runs r ON r.user_id=u.id WHERE r.status IN ('passed','failed') GROUP BY u.id`)
	if e != nil {
		return nil, e
	}
	for rows.Next() {
		var name string
		var n int
		if e := rows.Scan(&name, &n); e != nil {
			rows.Close()
			return nil, e
		}
		if r := matchRank(q, name); r >= 0 {
			players = append(players, searchItem{Title: name, Sub: countOf(n, "run"), URL: profileURL(name), rank: r, runs: n})
		}
	}
	rows.Close()
	if e := rows.Err(); e != nil {
		return nil, e
	}
	add("Players", players)
	return groups, nil
}

func searchQuery(r *http.Request) string {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) > 100 {
		q = q[:100]
	}
	return q
}

// searchJSON feeds the dropdown. An empty query has no hits.
func (a *app) searchJSON(w http.ResponseWriter, r *http.Request) {
	q := searchQuery(r)
	groups := []searchGroup{}
	if q != "" {
		var e error
		if groups, e = a.searchSite(q); e != nil {
			jsonReply(w, 500, map[string]any{"error": "search unavailable"})
			return
		}
		if groups == nil {
			groups = []searchGroup{}
		}
	}
	jsonReply(w, 200, map[string]any{"q": q, "groups": groups})
}

// search answers a plain form submit: straight to the best hit, or back home when nothing matches.
func (a *app) search(w http.ResponseWriter, r *http.Request) {
	q := searchQuery(r)
	if q != "" {
		groups, e := a.searchSite(q)
		if e != nil {
			fail(w, 500, "search unavailable")
			return
		}
		best := ""
		bestRank := 99
		for _, g := range groups {
			if it := g.Items[0]; it.rank < bestRank {
				best, bestRank = it.URL, it.rank
			}
		}
		if best != "" {
			http.Redirect(w, r, best, http.StatusSeeOther)
			return
		}
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func profileURL(name string) string { return "/u/" + url.PathEscape(name) }
