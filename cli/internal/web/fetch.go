// Package web reads pages and searches the web for work mode. Pages are
// downloaded on this computer and only from public addresses; searches go
// through Ollama.
package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Version names this puddle build in the User-Agent; main sets it.
var Version = "dev"

const (
	maxURLLength = 2000
	maxRedirects = 10
	cacheTTL     = 15 * time.Minute
	cacheBytes   = 50 << 20
)

// Page is a fetched page as readable text.
type Page struct {
	URL         string
	Title       string
	ContentType string
	Text        string
}

// RedirectError reports a redirect to another site. It is not followed, so the
// caller can ask about the new site before fetching it.
type RedirectError struct {
	From, To string
	Status   int
}

func (e *RedirectError) Error() string {
	return fmt.Sprintf("%s redirects to %s (HTTP %d)", e.From, e.To, e.Status)
}

// Normalize checks that a URL may be fetched, adds https:// when the scheme is
// missing and upgrades http to https.
func Normalize(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) > maxURLLength {
		return nil, errors.New("URL is longer than 2,000 characters")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	switch u.Scheme {
	case "https":
	case "http":
		u.Scheme = "https"
	default:
		return nil, errors.New("only http and https URLs can be fetched")
	}
	if u.User != nil {
		return nil, errors.New("URLs with a username or password cannot be fetched")
	}
	if !strings.Contains(u.Hostname(), ".") {
		return nil, fmt.Errorf("%q is not a public hostname", u.Hostname())
	}
	u.Fragment, u.RawFragment = "", ""
	return u, nil
}

// SiteName is the host a permission covers: lower case, without a leading www.
func SiteName(host string) string {
	return strings.TrimPrefix(strings.ToLower(host), "www.")
}

type fetcher struct {
	client   *http.Client
	maxBytes int
	now      func() time.Time
	mu       sync.Mutex
	cache    map[string]cachedPage
	size     int
}

type cachedPage struct {
	page    Page
	expires time.Time
}

var shared = newFetcher(publicTransport())

// Fetch downloads a page and converts it to readable text. It follows
// redirects within the same site and returns a *RedirectError for any other.
// Pages are cached for 15 minutes per URL.
func Fetch(ctx context.Context, raw string) (Page, error) { return shared.fetch(ctx, raw) }

func newFetcher(transport http.RoundTripper) *fetcher {
	return &fetcher{
		client: &http.Client{
			Transport:     transport,
			Timeout:       60 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		maxBytes: 10 << 20,
		now:      time.Now,
		cache:    map[string]cachedPage{},
	}
}

// publicTransport connects only to public addresses. The check runs on the
// address actually dialled, after DNS, so names that resolve to this computer,
// the local network or cloud metadata are refused too. Proxies from the
// environment are not used because they would hide the real destination.
func publicTransport() *http.Transport {
	dialer := &net.Dialer{Timeout: 30 * time.Second, Control: refusePrivate}
	return &http.Transport{
		DialContext:            dialer.DialContext,
		ForceAttemptHTTP2:      true,
		TLSHandshakeTimeout:    15 * time.Second,
		ResponseHeaderTimeout:  30 * time.Second,
		MaxResponseHeaderBytes: 1 << 20,
	}
}

func refusePrivate(network, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return err
	}
	if !public(ip) {
		return fmt.Errorf("%s is a private or local address", ip)
	}
	return nil
}

var nonPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001:db8::/32"),
}

// NAT64 addresses carry an IPv4 address in their last 32 bits.
var nat64 = netip.MustParsePrefix("64:ff9b::/96")

func public(ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	if nat64.Contains(ip) {
		b := ip.As16()
		ip = netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]})
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	for _, prefix := range nonPublic {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

// sameSite reports whether a redirect stays on one site: same scheme, port and
// host, ignoring a leading www.
func sameSite(from, to *url.URL) bool {
	return from.Scheme == to.Scheme && from.Port() == to.Port() && to.User == nil && SiteName(from.Hostname()) == SiteName(to.Hostname())
}

func (f *fetcher) fetch(ctx context.Context, raw string) (Page, error) {
	u, err := Normalize(raw)
	if err != nil {
		return Page{}, err
	}
	key := u.String()
	if page, ok := f.lookup(key); ok {
		return page, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	for hops := 0; ; hops++ {
		resp, err := f.get(ctx, u)
		if err != nil {
			return Page{}, err
		}
		switch resp.StatusCode {
		case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
			resp.Body.Close()
			location := resp.Header.Get("Location")
			next, err := u.Parse(location)
			if location == "" || err != nil {
				return Page{}, fmt.Errorf("%s returned HTTP %d without a usable Location header", u, resp.StatusCode)
			}
			next.Fragment, next.RawFragment = "", ""
			if !sameSite(u, next) {
				return Page{}, &RedirectError{From: u.String(), To: next.String(), Status: resp.StatusCode}
			}
			if hops+1 >= maxRedirects {
				return Page{}, fmt.Errorf("%s redirected more than %d times", key, maxRedirects)
			}
			u = next
			continue
		}
		page, err := f.read(resp, u)
		if err != nil {
			return Page{}, err
		}
		f.store(key, page)
		return page, nil
	}
}

func (f *fetcher) get(ctx context.Context, u *url.URL) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/markdown, text/html, */*")
	req.Header.Set("User-Agent", "Puddle-User ("+Version+"; +https://modelpuddle.com)")
	return f.client.Do(req)
}

func (f *fetcher) read(resp *http.Response, u *url.URL) (Page, error) {
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return Page{}, fmt.Errorf("%s returned HTTP %d", u, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(f.maxBytes)+1))
	if err != nil {
		return Page{}, err
	}
	if len(body) > f.maxBytes {
		return Page{}, fmt.Errorf("%s is larger than the %d MB limit", u, f.maxBytes>>20)
	}
	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = http.DetectContentType(body)
	}
	mediaType, _, _ := mime.ParseMediaType(contentType)
	page := Page{URL: u.String(), ContentType: mediaType}
	switch {
	case mediaType == "text/html" || mediaType == "application/xhtml+xml":
		page.Title, page.Text = toMarkdown(body, u)
	case readable(mediaType):
		page.Text = string(body)
	default:
		return Page{}, fmt.Errorf("%s is %s, which web_fetch cannot read", u, mediaType)
	}
	page.Text = strings.ToValidUTF8(page.Text, "�")
	return page, nil
}

func readable(mediaType string) bool {
	return strings.HasPrefix(mediaType, "text/") || mediaType == "application/json" || strings.HasSuffix(mediaType, "+json") ||
		mediaType == "application/xml" || strings.HasSuffix(mediaType, "+xml") || mediaType == "application/javascript"
}

func (f *fetcher) lookup(key string) (Page, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	entry, ok := f.cache[key]
	if !ok || f.now().After(entry.expires) {
		return Page{}, false
	}
	return entry.page, true
}

func (f *fetcher) store(key string, page Page) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if old, ok := f.cache[key]; ok {
		f.size -= len(old.page.Text)
		delete(f.cache, key)
	}
	now := f.now()
	for k, entry := range f.cache {
		if now.After(entry.expires) || f.size+len(page.Text) > cacheBytes {
			f.size -= len(entry.page.Text)
			delete(f.cache, k)
		}
	}
	if len(page.Text) <= cacheBytes {
		f.cache[key] = cachedPage{page, now.Add(cacheTTL)}
		f.size += len(page.Text)
	}
}
