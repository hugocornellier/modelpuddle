package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLeaderboardFrameResponse(t *testing.T) {
	c, db, _ := deleteFixture(t)
	asBoardRuns(t, db)
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	get := func(path, frame string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if frame != "" {
			req.Header.Set("Turbo-Frame", frame)
		}
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, req)
		return w
	}
	full := get("/c/abc-001", "")
	fragment := get("/c/abc-001?sort=tokens", "leaderboard")
	if full.Code != http.StatusOK || fragment.Code != http.StatusOK {
		t.Fatalf("full %d, frame %d", full.Code, fragment.Code)
	}
	if !bytes.Contains(full.Body.Bytes(), []byte(`<turbo-frame id="leaderboard"`)) || !bytes.Contains(full.Body.Bytes(), []byte(`data-turbo-frame="leaderboard"`)) {
		t.Fatal("full page lacks navigable leaderboard frame")
	}
	if !bytes.HasPrefix(fragment.Body.Bytes(), []byte(`<turbo-frame id="leaderboard"`)) || !bytes.Contains(fragment.Body.Bytes(), []byte(`href="/c/abc-001?sort=tokens" data-turbo-frame="leaderboard" aria-current="page"`)) || !bytes.Contains(fragment.Body.Bytes(), []byte(`/u/Player`)) {
		t.Fatal("frame response lacks the selected ranking or its rows")
	}
	if bytes.Contains(fragment.Body.Bytes(), []byte("<html")) || bytes.Contains(fragment.Body.Bytes(), []byte("Challenge facts")) || fragment.Body.Len() >= full.Body.Len() {
		t.Fatal("frame response includes the page shell or sidebar")
	}
	if !strings.Contains(fragment.Header().Get("Vary"), "Turbo-Frame") || !strings.Contains(full.Header().Get("Vary"), "Turbo-Frame") {
		t.Fatal("full and frame responses need distinct cache variants")
	}
}

func TestThemeAndTurboAssets(t *testing.T) {
	c, db, _ := deleteFixture(t)
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	page := httptest.NewRecorder()
	a.routes().ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/", nil))
	body := page.Body.Bytes()
	themeStart := bytes.Index(body, []byte("<script>"))
	styleStart := bytes.Index(body, []byte("<style>"))
	if themeStart < 0 || styleStart < 0 || themeStart > styleStart || !bytes.Contains(body, themeBytes) || !bytes.Contains(body, []byte(`id="theme-toggle"`)) {
		t.Fatal("theme must initialize before styles and provide a header toggle")
	}
	if !strings.Contains(page.Header().Get("Content-Security-Policy"), "script-src 'self' 'sha256-"+themeHash+"'") {
		t.Fatal("theme initializer CSP hash missing")
	}
	asset := httptest.NewRecorder()
	a.routes().ServeHTTP(asset, httptest.NewRequest(http.MethodGet, "/static/turbo-8.0.23.js", nil))
	if asset.Code != http.StatusOK || asset.Header().Get("Content-Type") != "text/javascript; charset=utf-8" || asset.Body.Len() < 100000 {
		t.Fatal("pinned Turbo asset unavailable")
	}
}
