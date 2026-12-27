package gateway

import (
	"net/http"
	"strings"

	"example.com/gateway/src/limit"
)

type debugRule struct {
	Name    string   `json:"name"`
	Methods []string `json:"methods,omitempty"`
	Prefix  string   `json:"prefix"`
	Rate    string   `json:"rate"`
	Burst   int      `json:"burst"`
	Cost    int      `json:"cost"`
	ruleStats
}

type debugReport struct {
	Rules   []debugRule   `json:"rules"`
	Buckets []limit.Entry `json:"buckets"`
}

// serveDebug answers GET /debug/limits[?rule=NAME] with every rule, its
// counters, and the live buckets. It is meant for operators on the internal
// listener; gatewayd does not expose it on the public one.
func (g *Gateway) serveDebug(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method_not_allowed"})
		return
	}
	only := strings.TrimSpace(r.URL.Query().Get("rule"))
	if only != "" && g.stats[only] == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown_rule", "rule": only})
		return
	}
	rep := debugReport{Rules: []debugRule{}}
	g.mu.Lock()
	for _, ru := range g.rules {
		if only != "" && ru.name != only {
			continue
		}
		dr := debugRule{
			Name:      ru.name,
			Prefix:    ru.prefix,
			Rate:      ru.limit.Rate.String(),
			Burst:     ru.limit.Burst,
			Cost:      ru.cost,
			ruleStats: *g.stats[ru.name],
		}
		for m := range ru.methods {
			dr.Methods = append(dr.Methods, m)
		}
		sortStrings(dr.Methods)
		rep.Rules = append(rep.Rules, dr)
	}
	g.mu.Unlock()
	rep.Buckets = g.store.Snapshot(only, g.clock.Now())
	writeJSON(w, http.StatusOK, rep)
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
