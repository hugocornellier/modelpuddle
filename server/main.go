package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

type user struct {
	ID, Email, Name string
	Avatar          avatarView
}
type authPending struct {
	verifier, nonce, next string
	expires               time.Time
}
type bucket struct {
	count int
	reset time.Time
}
type app struct {
	c        config
	db       *sql.DB
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
	mu       sync.Mutex
	pending  map[string]authPending
	limits   map[string]bucket
	commands commandRunner
	effort   effortCache // the reasoning effort picks (effort.go), under mu
	boards   boardCache  // the full boards (board_cache.go), under their own lock
}

func main() {
	if len(os.Args) < 2 {
		log.Fatal("usage: modelpuddle-server serve | grader | admin <command>")
	}
	role := os.Args[1]
	if role != "serve" && role != "grader" && role != "admin" {
		log.Fatal("unknown role")
	}
	c, err := loadBaseConfig()
	if err != nil {
		log.Fatal(err)
	}
	if err = setBenchFloor(os.Getenv("PUDDLE_BENCH_MIN_HARNESS"), os.Getenv("PUDDLE_BENCH_MIN_HARNESS_MODE")); err != nil {
		log.Fatal(err)
	}
	if err = setV2Rounds(os.Getenv("PUDDLE_V2_QUALIFYING"), os.Getenv("PUDDLE_V2_CHALLENGES"), os.Getenv("PUDDLE_V2_CUT")); err == nil {
		err = setV2Extra(os.Getenv("PUDDLE_V2_EXTRA"))
	}
	setV2Running(os.Getenv("PUDDLE_V2_RUNNING"))
	if err != nil {
		log.Fatal(err)
	}
	if err = setV2Floor(os.Getenv("PUDDLE_V2_MIN_HARNESS")); err != nil {
		log.Fatal(err)
	}
	if err = setBenchCeiling(os.Getenv("PUDDLE_BENCH_MAX_HARNESS")); err != nil {
		log.Fatal(err)
	}
	if err = setBenchMaxSeed(os.Getenv("PUDDLE_BENCH_MAX_SEED")); err != nil {
		log.Fatal(err)
	}
	if err = setBenchTimeAllSeeds(os.Getenv("PUDDLE_BENCH_TIME_ALL_SEEDS")); err != nil {
		log.Fatal(err)
	}
	if err = setBenchPartialCredit(os.Getenv("PUDDLE_BENCH_PARTIAL_CREDIT")); err != nil {
		log.Fatal(err)
	}
	if err = requireDataDir(c.dataDir); err != nil {
		log.Fatal(err)
	}
	if role == "serve" {
		c, err = loadConfig()
		if err != nil {
			log.Fatal(err)
		}
	}
	db, err := openDB(c.dataDir)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if err = applyRemovedChallenges(db); err != nil {
		log.Fatal(err)
	}
	if role == "admin" {
		if err := adminCommand(context.Background(), c, db, os.Args[1:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if role == "grader" {
		g := &grader{c: c, db: db, commands: osCommandRunner{}}
		log.Print("grading worker started")
		g.loop(context.Background())
		return
	}
	a, err := newApp(context.Background(), c, db, "https://accounts.google.com")
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("listening on %s", c.addr)
	log.Fatal(http.ListenAndServe(c.addr, a.routes()))
}

func newApp(ctx context.Context, c config, db *sql.DB, issuer string) (*app, error) {
	p, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, err
	}
	return &app{c: c, db: db, oauth: oauth2.Config{ClientID: c.clientID, ClientSecret: c.clientSecret, Endpoint: p.Endpoint(), RedirectURL: c.baseURL + "/auth/google/callback", Scopes: []string{oidc.ScopeOpenID, "email"}}, verifier: p.Verifier(&oidc.Config{ClientID: c.clientID}), pending: map[string]authPending{}, limits: map[string]bucket{}, commands: osCommandRunner{}}, nil
}

func random(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
func validNext(s string) bool {
	if s == "" {
		return true
	}
	u, e := url.Parse(s)
	if e != nil || u.IsAbs() || u.Host != "" || u.User != nil || !strings.HasPrefix(u.Path, "/") {
		return false
	}
	p := u.EscapedPath()
	for i := 0; i < 3; i++ {
		p, e = url.PathUnescape(p)
		if e != nil {
			return false
		}
		if strings.HasPrefix(p, "//") || strings.ContainsAny(p, "\\\r\n\x00") {
			return false
		}
	}
	return !strings.ContainsAny(s, "\r\n\x00")
}
func fail(w http.ResponseWriter, status int, message string) { http.Error(w, message, status) }

func (a *app) routes() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /", a.home)
	m.HandleFunc("GET /static/logo.svg", a.logo)
	m.HandleFunc("GET /static/icon.svg", a.icon)
	m.HandleFunc("GET /static/avatar-mark.svg", a.avatarMark)
	m.HandleFunc("GET /favicon.ico", a.favicon)
	m.HandleFunc("GET /apple-touch-icon.png", a.appleTouchIcon)
	m.HandleFunc("GET /avatars/{file}", a.avatarImage)
	m.HandleFunc("GET /static/style.css", a.style)
	m.HandleFunc("GET /static/turbo-8.0.23.js", a.turboScript)
	m.HandleFunc("GET /static/logos/{name}", a.familyLogo)
	m.HandleFunc("GET /static/{name}", a.font)
	m.HandleFunc("GET /privacy", a.privacy)
	m.HandleFunc("GET /about", a.about)
	m.HandleFunc("GET /challenges", a.challengesPage)
	m.HandleFunc("GET /search", a.search)
	m.HandleFunc("GET /search.json", a.searchJSON)
	m.HandleFunc("GET /leaderboard", a.leaderboard)
	m.HandleFunc("GET /leaderboard/qualifying", a.qualifyingBoard)
	m.HandleFunc("GET /leaderboard/v2", a.v2Board)
	m.HandleFunc("GET /api/rounds", a.roundsAPI)
	m.HandleFunc("GET /install.sh", a.installScript)
	m.HandleFunc("GET /auth/google/start", a.authStart)
	m.HandleFunc("GET /auth/google/callback", a.authCallback)
	m.HandleFunc("POST /signout", a.signout)
	m.HandleFunc("GET /dev/login", a.devLogin)
	m.HandleFunc("GET /cli/connect", a.connectPage)
	m.HandleFunc("POST /cli/connect", a.connectPost)
	m.HandleFunc("POST /api/cli/token", a.cliToken)
	m.HandleFunc("GET /api/me", a.me)
	m.HandleFunc("GET /api/challenges", a.listChallenges)
	m.HandleFunc("GET /settings/cli", a.settings)
	m.HandleFunc("GET /settings", a.nameSettings)
	m.HandleFunc("POST /settings/name", a.nameSettingsPost)
	m.HandleFunc("POST /settings/avatar", a.avatarUpload)
	m.HandleFunc("POST /settings/avatar/remove", a.avatarRemove)
	m.HandleFunc("POST /settings/cli/revoke", a.revoke)
	m.HandleFunc("POST /api/runs", a.submitRun)
	m.HandleFunc("GET /api/runs/{id}", a.getRun)
	m.HandleFunc("GET /c/{id}", a.challengePage)
	m.HandleFunc("GET /c/{id}/code", a.challengeCodePage)
	m.HandleFunc("GET /c/{id}/license", a.challengeLicensePage)
	m.HandleFunc("GET /bench", a.benchPage)
	m.HandleFunc("GET /bench/custom", a.benchCustomPage)
	m.HandleFunc("GET /r/{id}", a.runPage)
	m.HandleFunc("GET /u/{name}", a.profile)
	m.HandleFunc("GET /model/{name...}", a.modelPage)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self' 'sha256-"+themeHash+"'; connect-src 'self'; style-src 'self' 'sha256-"+styleHash+"' 'sha256-"+turboStyleHash+"'; img-src 'self'; font-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		if (r.Method == http.MethodGet || r.Method == http.MethodHead) && (r.URL.Path == "/download" || strings.HasPrefix(r.URL.EscapedPath(), "/download/")) {
			a.download(w, r)
			return
		}
		m.ServeHTTP(w, r)
	})
}

func (a *app) limited(r *http.Request, kind string, max int) bool {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	if a.c.env == "prod" && net.ParseIP(ip) != nil && net.ParseIP(ip).IsLoopback() {
		forwarded := r.Header.Get("X-Forwarded-For")
		if forwarded != "" {
			parts := strings.Split(forwarded, ",")
			candidate := strings.TrimSpace(parts[len(parts)-1])
			if parsed := net.ParseIP(candidate); parsed != nil {
				ip = parsed.String()
			}
		}
	}
	return a.limitedKey(kind+":"+ip, max, time.Minute)
}

func (a *app) limitedKey(key string, max int, window time.Duration) bool {
	t := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	b := a.limits[key]
	if b.reset.IsZero() && len(a.limits) >= 10000 {
		for k, v := range a.limits {
			if t.After(v.reset) {
				delete(a.limits, k)
			}
		}
		if len(a.limits) >= 10000 {
			return false
		}
	}
	if t.After(b.reset) {
		b = bucket{reset: t.Add(window)}
	}
	b.count++
	a.limits[key] = b
	if len(a.limits) > 10000 {
		for k, v := range a.limits {
			if t.After(v.reset) {
				delete(a.limits, k)
			}
		}
	}
	return b.count <= max
}

func (a *app) session(r *http.Request) (user, bool) {
	c, err := r.Cookie("puddle_session")
	if err != nil {
		return user{}, false
	}
	var u user
	var color int
	var digest string
	err = a.db.QueryRow("SELECT users.id,users.email,users.name,users.avatar_color,COALESCE(avatars.sha256,'') FROM sessions JOIN users ON users.id=sessions.user_id LEFT JOIN avatars ON avatars.user_id=users.id WHERE sessions.id_hash=? AND sessions.expires_at>?", hash(c.Value), now()).Scan(&u.ID, &u.Email, &u.Name, &color, &digest)
	if err == nil {
		u.Avatar = avatarDisplay(color, digest)
	}
	return u, err == nil
}
func (a *app) newSession(w http.ResponseWriter, uid string) error {
	s := random(32)
	_, err := a.db.Exec("INSERT INTO sessions(id_hash,user_id,expires_at) VALUES(?,?,?)", hash(s), uid, now()+int64((30*24*time.Hour).Seconds()))
	if err == nil {
		http.SetCookie(w, &http.Cookie{Name: "puddle_session", Value: s, Path: "/", HttpOnly: true, Secure: a.c.env == "prod", SameSite: http.SameSiteLaxMode, MaxAge: 30 * 24 * 3600})
	}
	return err
}
func (a *app) csrf(w http.ResponseWriter, r *http.Request) string {
	c, e := r.Cookie("puddle_csrf")
	if e == nil && len(c.Value) == 43 {
		return c.Value
	}
	s := random(32)
	http.SetCookie(w, &http.Cookie{Name: "puddle_csrf", Value: s, Path: "/", HttpOnly: true, Secure: a.c.env == "prod", SameSite: http.SameSiteLaxMode, MaxAge: 30 * 24 * 3600})
	return s
}
func (a *app) checkCSRF(r *http.Request) bool {
	if origin := r.Header.Get("Origin"); origin != "" && origin != a.c.baseURL {
		return false
	}
	c, e := r.Cookie("puddle_csrf")
	return e == nil && same(c.Value, r.FormValue("csrf")) && c.Value != ""
}

func (a *app) authStart(w http.ResponseWriter, r *http.Request) {
	if !a.limited(r, "auth", 20) {
		fail(w, 429, "too many requests")
		return
	}
	next := r.URL.Query().Get("next")
	if !validNext(next) {
		fail(w, 400, "invalid next path")
		return
	}
	if next == "" {
		next = "/"
	}
	state, verifier, nonce := random(32), random(32), random(32)
	a.mu.Lock()
	if len(a.pending) >= 10000 {
		for k, v := range a.pending {
			if time.Now().After(v.expires) {
				delete(a.pending, k)
			}
		}
		if len(a.pending) >= 10000 {
			a.mu.Unlock()
			fail(w, 429, "too many pending sign-ins")
			return
		}
	}
	a.pending[state] = authPending{verifier, nonce, next, time.Now().Add(10 * time.Minute)}
	a.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: "puddle_oauth_state", Value: state, Path: "/auth/google/callback", HttpOnly: true, Secure: a.c.env == "prod", SameSite: http.SameSiteLaxMode, MaxAge: 600})
	http.Redirect(w, r, a.oauth.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oidc.Nonce(nonce)), http.StatusFound)
}
func (a *app) authCallback(w http.ResponseWriter, r *http.Request) {
	if !a.limited(r, "auth", 20) {
		fail(w, 429, "too many requests")
		return
	}
	state := r.URL.Query().Get("state")
	cookie, e := r.Cookie("puddle_oauth_state")
	a.mu.Lock()
	p, ok := a.pending[state]
	delete(a.pending, state)
	a.mu.Unlock()
	if e != nil || !ok || !same(cookie.Value, state) || time.Now().After(p.expires) {
		fail(w, 400, "invalid state")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "puddle_oauth_state", Path: "/auth/google/callback", MaxAge: -1, HttpOnly: true, Secure: a.c.env == "prod", SameSite: http.SameSiteLaxMode})
	if r.URL.Query().Get("error") != "" {
		fail(w, 400, "Google sign-in declined")
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		fail(w, 400, "missing code")
		return
	}
	tok, err := a.oauth.Exchange(r.Context(), code, oauth2.VerifierOption(p.verifier))
	if err != nil {
		fail(w, 400, "code exchange failed")
		return
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok {
		fail(w, 400, "missing ID token")
		return
	}
	id, err := a.verifier.Verify(r.Context(), raw)
	if err != nil || !same(id.Nonce, p.nonce) {
		fail(w, 400, "invalid ID token")
		return
	}
	var claims struct {
		Sub           string `json:"sub"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
	}
	if id.Claims(&claims) != nil || claims.Sub == "" || claims.Email == "" || !claims.EmailVerified {
		fail(w, 400, "invalid profile")
		return
	}
	uid, err := registerAccount(a.db, hash("google:"+claims.Sub), claims.Sub, claims.Email)
	if err != nil || a.newSession(w, uid) != nil {
		fail(w, 500, "sign-in failed")
		return
	}
	http.Redirect(w, r, p.next, http.StatusSeeOther)
}
func (a *app) devLogin(w http.ResponseWriter, r *http.Request) {
	if a.c.env != "dev" {
		http.NotFound(w, r)
		return
	}
	if !a.limited(r, "auth", 20) {
		fail(w, 429, "too many requests")
		return
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || net.ParseIP(ip) == nil || !net.ParseIP(ip).IsLoopback() {
		http.NotFound(w, r)
		return
	}
	as := r.URL.Query().Get("as")
	if as != "alice" && as != "bob" && as != "carol" {
		fail(w, 400, "unknown dev user")
		return
	}
	uid, err := registerAccount(a.db, hash("dev:"+as), "dev:"+as, as+"@localhost")
	if err != nil || a.newSession(w, uid) != nil {
		fail(w, 500, "login failed")
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
func (a *app) signout(w http.ResponseWriter, r *http.Request) {
	if !a.checkCSRF(r) {
		fail(w, 403, "invalid CSRF token")
		return
	}
	if c, e := r.Cookie("puddle_session"); e == nil {
		a.db.Exec("DELETE FROM sessions WHERE id_hash=?", hash(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: "puddle_session", Path: "/", MaxAge: -1, HttpOnly: true, Secure: a.c.env == "prod", SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
