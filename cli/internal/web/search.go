package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ollama/ollama/api"
	"golang.org/x/net/html"
)

// searchEndpoint is Ollama's hosted web search, used with an Ollama API key.
var searchEndpoint = "https://ollama.com/api/web_search"

// duckDuckGoEndpoint is DuckDuckGo's HTML search, which needs no account or key.
var duckDuckGoEndpoint = "https://html.duckduckgo.com/html/"

// Result is one search hit.
type Result struct {
	Title, URL, Content string
}

// Search needs no account. It uses Ollama's web search when that is available,
// through the selected Ollama when it is signed in to an Ollama account or
// with an Ollama API key from key, and DuckDuckGo otherwise. Puddle-managed
// models run with OLLAMA_NO_CLOUD, so for them only the key reaches Ollama.
func Search(ctx context.Context, ollamaURL, query string, max int, key func() string) ([]Result, error) {
	results, err := searchLocal(ctx, ollamaURL, query, max)
	if err == nil {
		return results, nil
	}
	if errors.Is(err, context.Canceled) {
		return nil, err
	}
	if key != nil {
		if apiKey := key(); apiKey != "" {
			if results, err := SearchDirect(ctx, apiKey, query, max); err == nil {
				return results, nil
			}
		}
	}
	return searchDuckDuckGo(ctx, query, max)
}

func searchLocal(ctx context.Context, ollamaURL, query string, max int) ([]Result, error) {
	u, err := url.Parse(ollamaURL)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	resp, err := api.NewClient(u, http.DefaultClient).WebSearchExperimental(ctx, &api.WebSearchRequest{Query: query, MaxResults: max})
	var auth api.AuthorizationError
	if errors.As(err, &auth) && auth.StatusCode == http.StatusUnauthorized {
		return nil, errors.New("Ollama is not signed in")
	}
	if err != nil {
		return nil, err
	}
	return results(resp.Results), nil
}

// SearchDirect calls Ollama's hosted web search with an API key.
func SearchDirect(ctx context.Context, apiKey, query string, max int) ([]Result, error) {
	body, err := json.Marshal(api.WebSearchRequest{Query: query, MaxResults: max})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, searchEndpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, errors.New("Ollama rejected the API key")
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("Ollama web search returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data[:min(len(data), 200)])))
	}
	var parsed api.WebSearchResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("Ollama web search: %w", err)
	}
	return results(parsed.Results), nil
}

func results(in []api.WebSearchResult) []Result {
	out := make([]Result, 0, len(in))
	for _, r := range in {
		out = append(out, Result{Title: r.Title, URL: r.URL, Content: r.Content})
	}
	return out
}

func searchDuckDuckGo(ctx context.Context, query string, max int) ([]Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	form := url.Values{"q": {query}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, duckDuckGoEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Puddle-User ("+Version+"; +https://modelpuddle.com)")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("DuckDuckGo search: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("DuckDuckGo search: %w", err)
	}
	limited := errors.New("DuckDuckGo is limiting searches from this network right now; try again in a minute")
	if resp.StatusCode == http.StatusAccepted || resp.StatusCode == http.StatusTooManyRequests {
		return nil, limited
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("DuckDuckGo search returned HTTP %d", resp.StatusCode)
	}
	results := parseDuckDuckGo(body, max)
	if len(results) == 0 && bytes.Contains(bytes.ToLower(body), []byte("anomaly")) {
		return nil, limited
	}
	return results, nil
}

// parseDuckDuckGo reads results from DuckDuckGo's HTML page, skipping ads.
func parseDuckDuckGo(b []byte, max int) []Result {
	doc, err := html.Parse(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	var out []Result
	walk(doc, func(n *html.Node) {
		if len(out) >= max || !element(n, "div") || !hasClass(n, "result") || hasClass(n, "result--ad") {
			return
		}
		link := first(n, func(n *html.Node) bool { return element(n, "a") && hasClass(n, "result__a") })
		if link == nil {
			return
		}
		target := resultURL(attr(link, "href"))
		if target == "" {
			return
		}
		result := Result{Title: strings.Join(strings.Fields(textContent(link)), " "), URL: target}
		if snippet := first(n, func(n *html.Node) bool { return hasClass(n, "result__snippet") }); snippet != nil {
			result.Content = strings.Join(strings.Fields(textContent(snippet)), " ")
		}
		out = append(out, result)
	})
	return out
}

// resultURL unwraps DuckDuckGo's redirect links (//duckduckgo.com/l/?uddg=...)
// and drops its ad links.
func resultURL(href string) string {
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	if host := u.Hostname(); host == "duckduckgo.com" || strings.HasSuffix(host, ".duckduckgo.com") {
		if u.Path != "/l/" {
			return ""
		}
		if u, err = url.Parse(u.Query().Get("uddg")); err != nil {
			return ""
		}
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	return u.String()
}

func hasClass(n *html.Node, class string) bool {
	for _, c := range strings.Fields(attr(n, "class")) {
		if c == class {
			return true
		}
	}
	return false
}
