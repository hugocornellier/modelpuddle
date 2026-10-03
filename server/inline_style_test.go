package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func pageWithoutStyle(body string) string {
	start := strings.Index(body, "<style>")
	end := strings.Index(body, "</style>")
	if start >= 0 && end > start {
		body = body[:start] + body[end+len("</style>"):]
	}
	for {
		start = strings.Index(body, "<script")
		end = strings.Index(body, "</script>")
		if start < 0 || end < start {
			break
		}
		body = body[:start] + body[end+len("</script>"):]
	}
	return body
}

func TestInlineStylesheetAndCSP(t *testing.T) {
	c, db, _ := deleteFixture(t)
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	stylesheet, err := assets.ReadFile("static/style.css")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stylesheet, styleBytes) || styleDigest(stylesheet) != styleHash {
		t.Fatal("inline stylesheet or CSP hash differs from embedded bytes")
	}
	mutated := append([]byte(nil), stylesheet...)
	mutated[0] ^= 1
	if styleDigest(mutated) == styleHash {
		t.Fatal("stylesheet hash did not change after a byte changed")
	}
	if !bytes.Contains(stylesheet, []byte("body{min-height:100vh;min-height:100dvh;display:flex;flex-direction:column}")) || !bytes.Contains(stylesheet, []byte("main{width:100%;margin:0 auto;min-width:0;flex:1 0 auto}")) {
		t.Fatal("viewport-height footer layout is missing")
	}
	session := httptest.NewRecorder()
	if err := a.newSession(session, "user"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/c/abc-001", "/r/missing", "/u/Player%20Name", "/settings", "/settings/cli", "/privacy", "/missing"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		for _, cookie := range session.Result().Cookies() {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, req)
		body := w.Body.Bytes()
		start := bytes.Index(body, []byte("<style>"))
		end := bytes.Index(body, []byte("</style>"))
		if start < 0 || end < start || !bytes.Equal(body[start+len("<style>"):end], stylesheet) {
			t.Fatalf("%s does not inline the exact stylesheet", path)
		}
		if !strings.Contains(w.Header().Get("Content-Security-Policy"), "style-src 'self' 'sha256-"+styleHash+"'") || !strings.Contains(w.Header().Get("Content-Security-Policy"), "script-src 'self' 'sha256-"+themeHash+"'") || bytes.Contains(body, []byte(`rel="stylesheet"`)) || bytes.Contains(body, []byte(" style=")) || bytes.Count(body, []byte("<script")) != 2 || !bytes.Contains(body, []byte(`<script src="/static/turbo-8.0.23.js" defer data-turbo-track="reload"></script>`)) {
			t.Fatalf("%s weakened CSP or added forbidden markup", path)
		}
		preloads := regexp.MustCompile(`<link rel="preload"[^>]*>`).FindAll(body, -1)
		if len(preloads) != 3 {
			t.Fatalf("%s has %d font preloads, want exactly three", path, len(preloads))
		}
		for _, font := range []string{"plex-sans-regular.woff2", "plex-sans-semibold.woff2", "plex-mono-regular.woff2"} {
			want := `<link rel="preload" href="/static/` + font + `" as="font" type="font/woff2" crossorigin>`
			if !bytes.Contains(body, []byte(want)) {
				t.Fatalf("%s does not preload %s", path, font)
			}
		}
		if regexp.MustCompile(`(?i)\sstyle\s*=`).Match(body) {
			t.Fatalf("%s has a style attribute", path)
		}
	}
	style := httptest.NewRecorder()
	a.routes().ServeHTTP(style, httptest.NewRequest(http.MethodGet, "/static/style.css", nil))
	if style.Code != 200 || style.Header().Get("Content-Type") != "text/css; charset=utf-8" || style.Header().Get("Cache-Control") != "public, max-age=86400" || !bytes.Equal(style.Body.Bytes(), stylesheet) {
		t.Fatal("legacy stylesheet route changed")
	}
}
