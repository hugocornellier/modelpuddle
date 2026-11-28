package gateway

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"example.com/gateway/src/clock"
	"example.com/gateway/src/limit"
)

// DebugPath serves the limits and live buckets as JSON.
const DebugPath = "/debug/limits"

// Options configure a Gateway.
type Options struct {
	Config *Config
	// Upstream serves every request the gateway lets through.
	Upstream http.Handler
	// Clock defaults to the real clock.
	Clock clock.Clock
}

// Gateway limits requests and forwards the allowed ones to Upstream.
type Gateway struct {
	clock     clock.Clock
	upstream  http.Handler
	rules     []rule
	proxies   []*net.IPNet
	keyHeader string
	store     *limit.Store

	mu    sync.Mutex
	stats map[string]*ruleStats
}

type ruleStats struct {
	Allowed int64 `json:"allowed"`
	Refused int64 `json:"refused"`
}

// New builds a Gateway from opts.
func New(opts Options) (*Gateway, error) {
	if opts.Config == nil {
		return nil, errors.New("gateway: no config")
	}
	if opts.Upstream == nil {
		return nil, errors.New("gateway: no upstream")
	}
	rules, proxies, err := compile(opts.Config)
	if err != nil {
		return nil, err
	}
	g := &Gateway{
		clock:     opts.Clock,
		upstream:  opts.Upstream,
		rules:     rules,
		proxies:   proxies,
		keyHeader: opts.Config.KeyHeader,
		store:     limit.NewStore(),
		stats:     map[string]*ruleStats{},
	}
	if g.clock == nil {
		g.clock = clock.Real{}
	}
	if g.keyHeader == "" {
		g.keyHeader = DefaultKeyHeader
	}
	for _, r := range rules {
		g.stats[r.name] = &ruleStats{}
	}
	return g, nil
}

// ServeHTTP limits r by the first rule that matches it and passes it on if
// the client has the tokens. Requests no rule matches are not limited.
func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == DebugPath {
		g.serveDebug(w, r)
		return
	}
	ru := match(g.rules, r.Method, r.URL.Path)
	if ru == nil {
		g.upstream.ServeHTTP(w, r)
		return
	}
	now := g.clock.Now()
	d := g.store.Take(limit.Key{Rule: ru.name, Client: g.clientKey(r)}, ru.limit, ru.cost, now)
	g.count(ru.name, d.Allowed)
	h := w.Header()
	h.Set("X-RateLimit-Limit", strconv.Itoa(ru.limit.Burst))
	h.Set("X-RateLimit-Remaining", strconv.Itoa(d.Remaining))
	if d.Allowed {
		g.upstream.ServeHTTP(w, r)
		return
	}
	secs := retryAfter(d.Wait)
	h.Set("Retry-After", strconv.Itoa(secs))
	writeJSON(w, http.StatusTooManyRequests, map[string]any{
		"error":       "rate_limited",
		"rule":        ru.name,
		"retry_after": secs,
	})
}

// retryAfter turns a wait into the whole seconds sent in Retry-After.
func retryAfter(wait time.Duration) int {
	return int(wait / time.Second)
}

func (g *Gateway) count(name string, allowed bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if allowed {
		g.stats[name].Allowed++
	} else {
		g.stats[name].Refused++
	}
}

// Sweep drops the buckets that are full again and returns how many it
// dropped. gatewayd calls it once a minute to keep memory bounded.
func (g *Gateway) Sweep() int {
	return g.store.Sweep(g.clock.Now())
}

// Buckets is the number of live buckets.
func (g *Gateway) Buckets() int {
	return g.store.Len()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
