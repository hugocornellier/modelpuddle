// Package gateway is an HTTP rate limiting gateway. Every request that
// matches a rule takes tokens from the bucket of its client for that rule;
// requests without tokens get 429 Too Many Requests.
package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"

	"example.com/gateway/src/limit"
)

// DefaultKeyHeader carries the client's API key unless the config names
// another header.
const DefaultKeyHeader = "X-API-Key"

// Config is the gateway's JSON configuration.
type Config struct {
	// KeyHeader is the request header that holds the client's API key.
	// Requests without one are limited by client IP.
	KeyHeader string `json:"key_header,omitempty"`
	// TrustedProxies are CIDRs whose X-Forwarded-For entries are believed.
	TrustedProxies []string     `json:"trusted_proxies,omitempty"`
	Rules          []RuleConfig `json:"rules"`
}

// RuleConfig is one limit as written in the config file.
type RuleConfig struct {
	Name string `json:"name"`
	// Methods limits the rule to these methods; empty means every method.
	Methods []string `json:"methods,omitempty"`
	// Prefix is a path prefix matched on segment boundaries: "/v1/search"
	// matches "/v1/search" and "/v1/search/recent" but not "/v1/searches".
	Prefix string `json:"prefix"`
	// Rate is how fast tokens come back, like "60/min".
	Rate string `json:"rate"`
	// Burst is how many tokens a bucket holds at most.
	Burst int `json:"burst"`
	// Cost is the tokens one request takes, 1 if unset.
	Cost int `json:"cost,omitempty"`
}

// ParseConfig reads a JSON config. Unknown fields are errors, so a typo does
// not silently drop a limit.
func ParseConfig(data []byte) (*Config, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var cfg Config
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if dec.More() {
		return nil, errors.New("config: trailing data after the JSON object")
	}
	if _, _, err := compile(&cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

type rule struct {
	name    string
	methods map[string]bool
	prefix  string
	limit   limit.Limit
	cost    int
}

var knownMethods = map[string]bool{
	http.MethodGet: true, http.MethodHead: true, http.MethodPost: true, http.MethodPut: true,
	http.MethodPatch: true, http.MethodDelete: true, http.MethodOptions: true,
}

// compile checks cfg and turns it into rules, longest prefix first, and the
// trusted proxy networks.
func compile(cfg *Config) ([]rule, []*net.IPNet, error) {
	if len(cfg.Rules) == 0 {
		return nil, nil, errors.New("config: no rules")
	}
	seen := map[string]bool{}
	rules := make([]rule, 0, len(cfg.Rules))
	for i, rc := range cfg.Rules {
		where := fmt.Sprintf("config: rule %d (%q)", i+1, rc.Name)
		if rc.Name == "" || strings.ContainsAny(rc.Name, " \t/") {
			return nil, nil, fmt.Errorf("%s: name must be non-empty with no spaces or slashes", where)
		}
		if seen[rc.Name] {
			return nil, nil, fmt.Errorf("%s: duplicate name", where)
		}
		seen[rc.Name] = true
		if !strings.HasPrefix(rc.Prefix, "/") {
			return nil, nil, fmt.Errorf("%s: prefix %q must start with /", where, rc.Prefix)
		}
		rate, err := limit.ParseRate(rc.Rate)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", where, err)
		}
		l := limit.Limit{Rate: rate, Burst: rc.Burst}
		if err := l.Validate(); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", where, err)
		}
		cost := rc.Cost
		if cost == 0 {
			cost = 1
		}
		if cost < 1 || cost > rc.Burst {
			return nil, nil, fmt.Errorf("%s: cost %d must be between 1 and burst %d", where, cost, rc.Burst)
		}
		r := rule{name: rc.Name, prefix: strings.TrimSuffix(rc.Prefix, "/"), limit: l, cost: cost}
		if r.prefix == "" {
			r.prefix = "/"
		}
		if len(rc.Methods) > 0 {
			r.methods = map[string]bool{}
			for _, m := range rc.Methods {
				m = strings.ToUpper(m)
				if !knownMethods[m] {
					return nil, nil, fmt.Errorf("%s: unknown method %q", where, m)
				}
				r.methods[m] = true
			}
		}
		rules = append(rules, r)
	}
	// Longest prefix first; among equal prefixes the config order stands.
	sort.SliceStable(rules, func(i, j int) bool { return len(rules[i].prefix) > len(rules[j].prefix) })
	var nets []*net.IPNet
	for _, c := range cfg.TrustedProxies {
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			return nil, nil, fmt.Errorf("config: trusted proxy %q: %w", c, err)
		}
		nets = append(nets, n)
	}
	return rules, nets, nil
}

// matches reports whether r applies to a request with this method and path.
func (r *rule) matches(method, path string) bool {
	if r.methods != nil && !r.methods[method] {
		return false
	}
	if r.prefix == "/" {
		return true
	}
	if !strings.HasPrefix(path, r.prefix) {
		return false
	}
	return len(path) == len(r.prefix) || path[len(r.prefix)] == '/'
}

// match returns the rule for a request, or nil if none applies.
func match(rules []rule, method, path string) *rule {
	for i := range rules {
		if rules[i].matches(method, path) {
			return &rules[i]
		}
	}
	return nil
}
