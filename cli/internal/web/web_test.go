package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestNormalizeUpgradesAndRejects(t *testing.T) {
	for raw, want := range map[string]string{
		"http://example.com/a#part": "https://example.com/a",
		"example.com/docs":          "https://example.com/docs",
		"HTTPS://Example.com/x?q=1": "https://Example.com/x?q=1",
	} {
		u, err := Normalize(raw)
		if err != nil || u.String() != want {
			t.Errorf("Normalize(%q) = %v, %v; want %s", raw, u, err, want)
		}
	}
	for _, raw := range []string{"ftp://example.com/file", "https://user:pass@example.com/", "http://localhost:11434/api/tags", "https://intranet/", "https://example.com/" + strings.Repeat("a", 2000)} {
		if u, err := Normalize(raw); err == nil {
			t.Errorf("Normalize(%q) accepted %v", raw, u)
		}
	}
}

func TestOnlyPublicAddressesAreDialled(t *testing.T) {
	for address, want := range map[string]bool{
		"8.8.8.8": true, "1.1.1.1": true, "2606:4700:4700::1111": true, "64:ff9b::808:808": true,
		"127.0.0.1": false, "10.1.2.3": false, "172.16.0.1": false, "192.168.1.1": false, "169.254.169.254": false,
		"100.64.0.1": false, "0.0.0.0": false, "255.255.255.255": false, "::1": false, "fe80::1%en0": false,
		"fd00::1": false, "::ffff:127.0.0.1": false, "64:ff9b::a00:1": false, "224.0.0.1": false,
	} {
		if got := public(netip.MustParseAddr(address)); got != want {
			t.Errorf("public(%s) = %v, want %v", address, got, want)
		}
	}
}

func TestFetchRefusesThisComputer(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("a local server was reached")
	}))
	defer server.Close()
	_, err := Fetch(context.Background(), server.URL)
	if err == nil || !strings.Contains(err.Error(), "private or local address") {
		t.Fatalf("local fetch: %v", err)
	}
}

const page = `<html><head><title> Install   Puddle </title><style>.x{}</style><script>alert("script text")</script></head>
<body><nav><a href="/">Nav home</a></nav>
<main>
<h1>Install <code>puddle</code></h1>
<p>Run the   installer, then read the <a href="/docs/start">getting started guide</a>.</p>
<ul><li>First <b>step</b></li><li>Second step<ol><li>Nested one</li><li>Nested two</li></ol></li></ul>
<pre><code>curl -fsSL https://modelpuddle.com/install.sh | sh
puddle login</code></pre>
<table><tr><th>Model</th><th>Tokens</th></tr><tr><td>qwen3</td><td>4,856</td></tr></table>
<p hidden>hidden text</p><a href="javascript:alert(1)">plain label</a> <a href="#top">Top</a>
</main>
<footer>Footer text</footer></body></html>`

func TestPageBecomesMarkdown(t *testing.T) {
	base, _ := url.Parse("https://example.com/guide")
	title, text := toMarkdown([]byte(page), base)
	if title != "Install Puddle" {
		t.Errorf("title %q", title)
	}
	for _, want := range []string{
		"# Install `puddle`",
		"Run the installer, then read the [getting started guide](https://example.com/docs/start).",
		"- First step\n- Second step\n  1. Nested one\n  2. Nested two",
		"```\ncurl -fsSL https://modelpuddle.com/install.sh | sh\npuddle login\n```",
		"| Model | Tokens |\n| qwen3 | 4,856 |",
		"plain label Top",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("markdown lacks %q:\n%s", want, text)
		}
	}
	for _, unwanted := range []string{"script text", "Nav home", "Footer text", "hidden text", "javascript:", ".x{}"} {
		if strings.Contains(text, unwanted) {
			t.Errorf("markdown keeps %q:\n%s", unwanted, text)
		}
	}
}

func testFetcher(server *httptest.Server) *fetcher { return newFetcher(server.Client().Transport) }

func TestFetchFollowsSameSiteRedirectsAndConverts(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "Puddle-User (") || !strings.HasPrefix(r.Header.Get("Accept"), "text/markdown, text/html") {
			t.Errorf("headers: %v", r.Header)
		}
		switch r.URL.Path {
		case "/old":
			http.Redirect(w, r, "/new", http.StatusMovedPermanently)
		case "/new":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, page)
		case "/away":
			http.Redirect(w, r, "https://example.org/elsewhere", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	f := testFetcher(server)
	got, err := f.fetch(context.Background(), server.URL+"/old")
	if err != nil {
		t.Fatal(err)
	}
	if got.URL != server.URL+"/new" || got.Title != "Install Puddle" || !strings.Contains(got.Text, "# Install `puddle`") {
		t.Fatalf("page: %+v", got)
	}
	_, err = f.fetch(context.Background(), server.URL+"/away")
	var redirect *RedirectError
	if !errors.As(err, &redirect) || redirect.To != "https://example.org/elsewhere" || redirect.Status != http.StatusFound {
		t.Fatalf("cross-site redirect was not returned: %v", err)
	}
	if _, err := f.fetch(context.Background(), server.URL+"/missing"); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("missing page: %v", err)
	}
}

func TestSameSiteIgnoresOnlyWWW(t *testing.T) {
	parse := func(s string) *url.URL { u, _ := url.Parse(s); return u }
	for _, tc := range []struct {
		from, to string
		want     bool
	}{
		{"https://example.com/a", "https://www.example.com/b", true},
		{"https://www.example.com/a", "https://example.com/b", true},
		{"https://example.com/a", "https://docs.example.com/b", false},
		{"https://example.com/a", "http://example.com/b", false},
		{"https://example.com/a", "https://example.com:8443/b", false},
		{"https://example.com/a", "https://evil.com/b", false},
	} {
		if got := sameSite(parse(tc.from), parse(tc.to)); got != tc.want {
			t.Errorf("sameSite(%s, %s) = %v", tc.from, tc.to, got)
		}
	}
}

func TestFetchLimitsSizeAndKind(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/big":
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, strings.Repeat("a", 1<<20+1))
		case "/image":
			w.Header().Set("Content-Type", "image/png")
			fmt.Fprint(w, "\x89PNG")
		}
	}))
	defer server.Close()
	f := testFetcher(server)
	f.maxBytes = 1 << 20
	if _, err := f.fetch(context.Background(), server.URL+"/big"); err == nil || !strings.Contains(err.Error(), "1 MB limit") {
		t.Fatalf("oversized page: %v", err)
	}
	if _, err := f.fetch(context.Background(), server.URL+"/image"); err == nil || !strings.Contains(err.Error(), "cannot read") {
		t.Fatalf("image: %v", err)
	}
}

func TestFetchCachesForFifteenMinutes(t *testing.T) {
	hits := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprintf(w, "version %d", hits)
	}))
	defer server.Close()
	f := testFetcher(server)
	now := time.Now()
	f.now = func() time.Time { return now }
	for range 2 {
		if got, err := f.fetch(context.Background(), server.URL+"/doc"); err != nil || got.Text != "version 1" {
			t.Fatalf("cached fetch: %+v, %v", got, err)
		}
	}
	now = now.Add(16 * time.Minute)
	if got, err := f.fetch(context.Background(), server.URL+"/doc"); err != nil || got.Text != "version 2" {
		t.Fatalf("expired cache: %+v, %v", got, err)
	}
}

const duckDuckGoPage = `<html><body>
<div class="result results_links results_links_deep result--ad"><div class="links_main result__body"><h2 class="result__title"><a class="result__a" href="https://duckduckgo.com/y.js?ad_domain=shop.example">Buy now</a></h2><a class="result__snippet">Ad text</a></div></div>
<div class="result results_links results_links_deep web-result "><div class="links_main links_deep result__body"><h2 class="result__title"><a rel="nofollow" class="result__a" href="https://go.dev/dl/">All releases - The   Go Programming Language</a></h2><div class="result__extras"><a class="result__url" href="https://go.dev/dl/">go.dev/dl/</a></div><a class="result__snippet" href="https://go.dev/dl/">See the <b>release</b> history.</a></div></div>
<div class="result results_links results_links_deep web-result "><div class="links_main links_deep result__body"><h2 class="result__title"><a rel="nofollow" class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fgo.dev%2Fdoc%2Fdevel%2Frelease&amp;rut=abc">Release History</a></h2><a class="result__snippet">Go 1.27 was released.</a></div></div>
</body></html>`

func TestSearchNeedsNoAccount(t *testing.T) {
	signedIn, limited := true, false
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/experimental/web_search" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if !signedIn {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"error":"unauthorized","signin_url":"https://ollama.com/connect"}`)
			return
		}
		fmt.Fprint(w, `{"results":[{"title":"Local","url":"https://ollama.com/local","content":"from the signed-in Ollama"}]}`)
	}))
	defer local.Close()
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"results":[{"title":"Direct","url":"https://ollama.com/direct","content":"with the API key"}]}`)
	}))
	defer direct.Close()
	duckDuckGoQueries := 0
	duck := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		duckDuckGoQueries++
		if r.Method != http.MethodPost || r.FormValue("q") != "ollama" || !strings.HasPrefix(r.Header.Get("User-Agent"), "Puddle-User (") {
			t.Errorf("DuckDuckGo request: %s %v %v", r.Method, r.Form, r.Header)
		}
		if limited {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		fmt.Fprint(w, duckDuckGoPage)
	}))
	defer duck.Close()
	defer func(oldSearch, oldDuck string) { searchEndpoint, duckDuckGoEndpoint = oldSearch, oldDuck }(searchEndpoint, duckDuckGoEndpoint)
	searchEndpoint, duckDuckGoEndpoint = direct.URL, duck.URL
	keyAsked := false
	key := func(k string) func() string { return func() string { keyAsked = true; return k } }

	results, err := Search(context.Background(), local.URL, "ollama", 5, key("good-key"))
	if err != nil || len(results) != 1 || results[0].Title != "Local" || keyAsked || duckDuckGoQueries != 0 {
		t.Fatalf("signed-in Ollama: %+v, %v, key read %v", results, err, keyAsked)
	}
	signedIn = false
	results, err = Search(context.Background(), local.URL, "ollama", 5, key("good-key"))
	if err != nil || len(results) != 1 || results[0].Title != "Direct" || duckDuckGoQueries != 0 {
		t.Fatalf("API key: %+v, %v", results, err)
	}
	want := []Result{
		{Title: "All releases - The Go Programming Language", URL: "https://go.dev/dl/", Content: "See the release history."},
		{Title: "Release History", URL: "https://go.dev/doc/devel/release", Content: "Go 1.27 was released."},
	}
	for _, k := range []string{"", "bad-key"} {
		results, err = Search(context.Background(), local.URL, "ollama", 5, key(k))
		if err != nil || len(results) != 2 || results[0] != want[0] || results[1] != want[1] {
			t.Fatalf("DuckDuckGo with key %q: %+v, %v", k, results, err)
		}
	}
	if results, _ := Search(context.Background(), local.URL, "ollama", 1, nil); len(results) != 1 {
		t.Fatalf("max results ignored: %+v", results)
	}
	limited = true
	if _, err := Search(context.Background(), local.URL, "ollama", 5, nil); err == nil || !strings.Contains(err.Error(), "try again") {
		t.Fatalf("rate limit: %v", err)
	}
}
