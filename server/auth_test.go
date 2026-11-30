package main

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func jwt(t *testing.T, key *rsa.PrivateKey, issuer, nonce string) string {
	return jwtWithName(t, key, issuer, nonce, "Alice")
}
func jwtWithName(t *testing.T, key *rsa.PrivateKey, issuer, nonce, name string) string {
	t.Helper()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"test","typ":"JWT"}`))
	b, _ := json.Marshal(map[string]any{"iss": issuer, "aud": "client-test", "sub": "google-sub-1", "email": "alice@example.com", "email_verified": true, "name": name, "nonce": nonce, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()})
	msg := header + "." + base64.RawURLEncoding.EncodeToString(b)
	digest := sha256.Sum256([]byte(msg))
	sig, e := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if e != nil {
		t.Fatal(e)
	}
	return msg + "." + base64.RawURLEncoding.EncodeToString(sig)
}
func TestOIDCEndToEnd(t *testing.T) {
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	var issuer, callback, challenge, nonce string
	authCount, tokenCount := 0, 0
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			json.NewEncoder(w).Encode(map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/jwks"})
		case "/jwks":
			json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kty": "RSA", "kid": "test", "alg": "RS256", "use": "sig", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes())}}})
		case "/authorize":
			authCount++
			q := r.URL.Query()
			if q.Get("client_id") != "client-test" || q.Get("redirect_uri") != callback || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("scope") != "openid email" || q.Get("state") == "" || q.Get("nonce") == "" {
				t.Errorf("invalid authorization request: %v", q)
				http.Error(w, "bad authorization", 400)
				return
			}
			challenge, nonce = q.Get("code_challenge"), q.Get("nonce")
			http.Redirect(w, r, callback+"?code=fake-code&state="+url.QueryEscape(q.Get("state")), 302)
		case "/token":
			tokenCount++
			w.Header().Set("Content-Type", "application/json")
			r.ParseForm()
			verifier := r.Form.Get("code_verifier")
			h := sha256.Sum256([]byte(verifier))
			clientID, secret, _ := r.BasicAuth()
			if r.Form.Get("code") != "fake-code" || r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("redirect_uri") != callback || base64.RawURLEncoding.EncodeToString(h[:]) != challenge || (clientID != "client-test" && r.Form.Get("client_id") != "client-test") || (secret != "secret-test" && r.Form.Get("client_secret") != "secret-test") {
				t.Error("invalid token request fields")
				http.Error(w, "bad token request", 400)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"access_token": "fake-access", "token_type": "Bearer", "expires_in": 3600, "id_token": jwt(t, key, issuer, nonce)})
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()
	issuer = provider.URL
	var a *app
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { a.routes().ServeHTTP(w, r) }))
	defer srv.Close()
	c := config{env: "dev", baseURL: srv.URL, dataDir: t.TempDir(), clientID: "client-test", clientSecret: "secret-test"}
	callback = srv.URL + "/auth/google/callback"
	db, e := openDB(c.dataDir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	a, e = newApp(context.Background(), c, db, issuer)
	if e != nil {
		t.Fatal(e)
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Host != strings.TrimPrefix(srv.URL, "http://") && req.URL.Host != strings.TrimPrefix(provider.URL, "http://") {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	state := random(32)
	listener := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/callback" || r.URL.Query().Get("state") != state || r.URL.Query().Get("code") == "" {
			t.Errorf("invalid loopback callback")
			w.WriteHeader(400)
			return
		}
		w.WriteHeader(200)
	}))
	defer listener.Close()
	port := strings.TrimPrefix(listener.URL, "http://127.0.0.1:")
	verifier := random(32)
	h := sha256.Sum256([]byte(verifier))
	cliChallenge := base64.RawURLEncoding.EncodeToString(h[:])
	connectURL := srv.URL + "/cli/connect?" + url.Values{"port": {port}, "state": {state}, "code_challenge": {cliChallenge}, "label": {"MacBook"}}.Encode()
	resp, e := client.Get(connectURL)
	if e != nil {
		t.Fatal(e)
	}
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("connect page: %d at %s: %s", resp.StatusCode, resp.Request.URL, b)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Contains(body, []byte("Connect this CLI to alice@example.com?")) {
		t.Fatalf("wrong connect page: %s", body)
	}
	if authCount != 1 || tokenCount != 1 {
		t.Fatalf("OIDC requests: authorization=%d token=%d", authCount, tokenCount)
	}
	csrf := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindSubmatch(body)
	if len(csrf) != 2 {
		t.Fatal("missing CSRF")
	}
	form := url.Values{"port": {port}, "state": {state}, "code_challenge": {cliChallenge}, "label": {"MacBook"}, "csrf": {string(csrf[1])}, "decision": {"connect"}}
	resp, e = client.PostForm(srv.URL+"/cli/connect", form)
	if e != nil {
		t.Fatal(e)
	}
	resp.Body.Close()
	if resp.StatusCode != 303 {
		t.Fatalf("connect redirect: %d", resp.StatusCode)
	}
	loop, e := url.Parse(resp.Header.Get("Location"))
	if e != nil || loop.Host != "127.0.0.1:"+port || loop.Query().Get("state") != state {
		t.Fatalf("wrong loopback redirect: %v", loop)
	}
	code := loop.Query().Get("code")
	if code == "" {
		t.Fatal("missing code")
	}
	// Actually deliver the redirect to the fake local listener.
	lr, e := http.Get(loop.String())
	if e != nil {
		t.Fatal(e)
	}
	lr.Body.Close()
	if lr.StatusCode != 200 {
		t.Fatal("loopback listener rejected redirect")
	}
	postToken := func(code, verifier string) (*http.Response, map[string]any) {
		t.Helper()
		b, _ := json.Marshal(map[string]string{"code": code, "code_verifier": verifier})
		res, e := http.Post(srv.URL+"/api/cli/token", "application/json", bytes.NewReader(b))
		if e != nil {
			t.Fatal(e)
		}
		var v map[string]any
		json.NewDecoder(res.Body).Decode(&v)
		res.Body.Close()
		return res, v
	}
	if res, _ := postToken(code, random(32)); res.StatusCode != 400 {
		t.Fatal("wrong PKCE accepted")
	}
	res, v := postToken(code, verifier)
	if res.StatusCode != 200 {
		t.Fatalf("token exchange: %d %v", res.StatusCode, v)
	}
	token := v["token"].(string)
	if res, _ := postToken(code, verifier); res.StatusCode != 400 {
		t.Fatal("reused code accepted")
	}
	var raw string
	if e = db.QueryRow("SELECT token_hash FROM cli_tokens").Scan(&raw); e != nil || raw != hash(token) || strings.Contains(raw, "pud_") {
		t.Fatal("token not stored only as hash")
	}
	req, _ := http.NewRequest("GET", srv.URL+"/api/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, e = http.DefaultClient.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	var me map[string]string
	json.NewDecoder(res.Body).Decode(&me)
	res.Body.Close()
	if res.StatusCode != 200 || me["email"] != "alice@example.com" {
		t.Fatalf("/api/me: %d %v", res.StatusCode, me)
	}
	settings, e := client.Get(srv.URL + "/settings/cli")
	if e != nil {
		t.Fatal(e)
	}
	page, _ := io.ReadAll(settings.Body)
	settings.Body.Close()
	if !bytes.Contains(page, []byte("MacBook")) {
		t.Fatal("device label missing")
	}
	form = url.Values{"csrf": {string(csrf[1])}, "token_hash": {hash(token)}}
	req, _ = http.NewRequest("POST", srv.URL+"/settings/cli/revoke", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, cookie := range jar.Cookies(req.URL) {
		req.AddCookie(cookie)
	}
	res, e = http.DefaultClient.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
	req, _ = http.NewRequest("GET", srv.URL+"/api/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, e = http.DefaultClient.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatal("revoked token accepted")
	}
	t.Log("validated OIDC authorization and token requests; signed in; connected through loopback; rejected wrong PKCE and reused code; checked /api/me, DB hash, settings label, and revocation")
}

func TestBrowserConnectCSRFOrigin(t *testing.T) {
	c := config{env: "dev", dataDir: t.TempDir()}
	db, e := openDB(c.dataDir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	a.c.baseURL = srv.URL
	jar, e := cookiejar.New(nil)
	if e != nil {
		t.Fatal(e)
	}
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	login, e := client.Get(srv.URL + "/dev/login?as=alice")
	if e != nil {
		t.Fatal(e)
	}
	login.Body.Close()
	if login.StatusCode != http.StatusSeeOther {
		t.Fatalf("dev sign-in: %d", login.StatusCode)
	}
	state := random(32)
	verifier := random(32)
	h := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(h[:])
	form := url.Values{"port": {"65001"}, "state": {state}, "code_challenge": {challenge}, "label": {"Laptop"}, "decision": {"cancel"}}
	page, e := client.Get(srv.URL + "/cli/connect?" + form.Encode())
	if e != nil {
		t.Fatal(e)
	}
	body, e := io.ReadAll(page.Body)
	page.Body.Close()
	if e != nil || page.StatusCode != http.StatusOK {
		t.Fatalf("connect page: %d %v", page.StatusCode, e)
	}
	settings, e := client.Get(srv.URL + "/settings/cli")
	if e != nil {
		t.Fatal(e)
	}
	settings.Body.Close()
	globalCSP := settings.Header.Get("Content-Security-Policy")
	if settings.StatusCode != http.StatusOK || strings.Count(globalCSP, "form-action 'self';") != 1 || strings.Contains(globalCSP, "127.0.0.1:") {
		t.Fatalf("settings CSP changed: %d %q", settings.StatusCode, globalCSP)
	}
	wantCSP := strings.Replace(globalCSP, "form-action 'self';", "form-action 'self' http://127.0.0.1:65001;", 1)
	if got := page.Header.Get("Content-Security-Policy"); got != wantCSP {
		t.Fatalf("connect CSP = %q, want %q", got, wantCSP)
	}
	badForm := url.Values{"port": {"0"}, "state": {state}, "code_challenge": {challenge}, "label": {"Laptop"}}
	invalid, e := client.Get(srv.URL + "/cli/connect?" + badForm.Encode())
	if e != nil {
		t.Fatal(e)
	}
	invalid.Body.Close()
	if invalid.StatusCode != http.StatusBadRequest || invalid.Header.Get("Content-Security-Policy") != globalCSP {
		t.Fatalf("invalid port gained loopback CSP source: %d %q", invalid.StatusCode, invalid.Header.Get("Content-Security-Policy"))
	}
	csrf := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindSubmatch(body)
	if len(csrf) != 2 {
		t.Fatal("connect form lacks CSRF token")
	}
	form.Set("csrf", string(csrf[1]))
	policy := page.Header.Get("Referrer-Policy")
	var browserOrigin string
	switch policy {
	case "no-referrer":
		browserOrigin = "null"
	case "same-origin":
		browserOrigin = srv.URL
	default:
		t.Fatalf("unexpected Referrer-Policy %q", policy)
	}
	post := func(origin string) *http.Response {
		t.Helper()
		req, e := http.NewRequest(http.MethodPost, srv.URL+"/cli/connect", strings.NewReader(form.Encode()))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", origin)
		res, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		res.Body.Close()
		return res
	}
	if res := post(browserOrigin); res.StatusCode != http.StatusSeeOther || !strings.Contains(res.Header.Get("Location"), "error=access_denied") {
		t.Fatalf("browser-derived Origin %q under %q rejected: %d %q", browserOrigin, policy, res.StatusCode, res.Header.Get("Location"))
	}
	if res := post("null"); res.StatusCode != http.StatusForbidden {
		t.Fatalf("Origin: null accepted: %d", res.StatusCode)
	}
	t.Log("Connect CSP permits only its validated loopback port; other pages and invalid requests retain the global CSP; browser Origin succeeds and null remains forbidden")
}

func TestSecurityCases(t *testing.T) {
	if validNext("//evil.example") || validNext("/%2fexample.com") || validNext("/\\evil.example") || !validNext("/settings/cli?x=1") {
		t.Fatal("next validation")
	}
	for _, env := range []string{"dev", "prod"} {
		t.Run(env, func(t *testing.T) {
			c := config{env: env, baseURL: "http://localhost:8080", dataDir: t.TempDir()}
			db, e := openDB(c.dataDir)
			if e != nil {
				t.Fatal(e)
			}
			defer db.Close()
			a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
			req := httptest.NewRequest("GET", "/auth/google/start?next=%2F%2Fevil.example", nil)
			w := httptest.NewRecorder()
			a.routes().ServeHTTP(w, req)
			if w.Code != 400 {
				t.Fatal("open redirect accepted")
			}
			req = httptest.NewRequest("GET", "/dev/login?as=alice", nil)
			req.RemoteAddr = "127.0.0.1:12345"
			w = httptest.NewRecorder()
			a.routes().ServeHTTP(w, req)
			want := 303
			if env == "prod" {
				want = 404
			}
			if w.Code != want {
				t.Fatalf("dev login status %d, want %d", w.Code, want)
			}
			req = httptest.NewRequest("GET", "/auth/google/callback?state=bad&code=x", nil)
			w = httptest.NewRecorder()
			a.routes().ServeHTTP(w, req)
			if w.Code != 400 {
				t.Fatal("bad state accepted")
			}
		})
	}
}
func TestExpiredCode(t *testing.T) {
	db, e := openDB(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	uid := hash("dev:alice")
	db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES(?,?,?,?,?)", uid, "dev:alice", "alice@localhost", "Alice", now())
	code := random(32)
	db.Exec("INSERT INTO cli_auth_codes(code_hash,user_id,challenge,label,expires_at) VALUES(?,?,?,?,?)", hash(code), uid, strings.Repeat("a", 43), "test", now()-1)
	a := &app{db: db, limits: map[string]bucket{}}
	b := fmt.Sprintf(`{"code":%q,"code_verifier":%q}`, code, random(32))
	req := httptest.NewRequest("POST", "/api/cli/token", strings.NewReader(b))
	req.RemoteAddr = "127.0.0.1:" + strconv.Itoa(1234)
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, req)
	if w.Code != 400 {
		t.Fatalf("expired code: %d", w.Code)
	}
}

func TestProductionConfig(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "oauth.json")
	if e := os.WriteFile(file, []byte(`{"web":{"client_id":"fake-id","client_secret":"fake-secret","redirect_uris":["https://modelpuddle.com/auth/google/callback"]}}`), 0600); e != nil {
		t.Fatal(e)
	}
	t.Setenv("PUDDLE_ENV", "prod")
	t.Setenv("PUDDLE_ADDR", "")
	t.Setenv("PUDDLE_DATA_DIR", dir)
	t.Setenv("PUDDLE_GOOGLE_OAUTH_FILE", file)
	t.Setenv("PUDDLE_BASE_URL", "http://modelpuddle.com")
	if _, e := loadConfig(); e == nil {
		t.Fatal("production HTTP accepted")
	}
	t.Setenv("PUDDLE_BASE_URL", "https://modelpuddle.com")
	c, e := loadConfig()
	if e != nil || c.addr != "127.0.0.1:8080" {
		t.Fatalf("valid production config rejected: %v", e)
	}
	t.Setenv("PUDDLE_GOOGLE_OAUTH_FILE", "")
	if _, e := loadConfig(); e == nil {
		t.Fatal("missing OAuth file accepted")
	}
}

func TestRateLimitForwardedIP(t *testing.T) {
	prod := &app{c: config{env: "prod"}, limits: map[string]bucket{}}
	request := func(remote, xff string) *http.Request {
		r := httptest.NewRequest("GET", "/auth/google/start", nil)
		r.RemoteAddr = remote
		r.Header.Set("X-Forwarded-For", xff)
		return r
	}
	if !prod.limited(request("127.0.0.1:8080", "198.51.100.1"), "auth", 1) || !prod.limited(request("127.0.0.1:8080", "198.51.100.2"), "auth", 1) {
		t.Fatal("distinct Caddy clients shared a rate bucket")
	}
	if prod.limited(request("127.0.0.1:8080", "198.51.100.1"), "auth", 1) {
		t.Fatal("same Caddy client escaped rate limit")
	}
	if prod.limited(request("127.0.0.1:8080", "203.0.113.99, 198.51.100.1"), "auth", 1) {
		t.Fatal("spoofed first forwarded address escaped rate limit")
	}
	if !prod.limited(request("203.0.113.7:1234", "198.51.100.3"), "auth", 1) || prod.limited(request("203.0.113.7:1234", "198.51.100.4"), "auth", 1) {
		t.Fatal("untrusted forwarded header accepted")
	}
	dev := &app{c: config{env: "dev"}, limits: map[string]bucket{}}
	if !dev.limited(request("127.0.0.1:8080", "198.51.100.1"), "auth", 1) || dev.limited(request("127.0.0.1:8080", "198.51.100.2"), "auth", 1) {
		t.Fatal("development trusted forwarded header")
	}
}

var generatedNamePattern = regexp.MustCompile(`^[A-Z][a-z]{2,6}[A-Z][a-z]{2,6}[1-9][0-9]{2,3}$`)

func TestGoogleNamesNeverBlockSignIn(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ label, name string }{
		{"trim", "  Hugo  "},
		{"empty", ""},
		{"multibyte", strings.Repeat("é", 75)},
		{"control", "A\x00B\nC"},
	}
	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			var issuer, callback, challenge, nonce string
			authCount, tokenCount := 0, 0
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/.well-known/openid-configuration":
					json.NewEncoder(w).Encode(map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/jwks"})
				case "/jwks":
					json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kty": "RSA", "kid": "test", "alg": "RS256", "use": "sig", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes())}}})
				case "/authorize":
					authCount++
					q := r.URL.Query()
					if q.Get("client_id") != "client-test" || q.Get("redirect_uri") != callback || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("scope") != "openid email" || q.Get("state") == "" || q.Get("nonce") == "" {
						t.Errorf("invalid authorization request: %v", q)
						http.Error(w, "bad authorization", 400)
						return
					}
					challenge, nonce = q.Get("code_challenge"), q.Get("nonce")
					http.Redirect(w, r, callback+"?code=fake-code&state="+url.QueryEscape(q.Get("state")), 302)
				case "/token":
					tokenCount++
					if err := r.ParseForm(); err != nil {
						t.Error(err)
						http.Error(w, "bad form", 400)
						return
					}
					verifier := r.Form.Get("code_verifier")
					h := sha256.Sum256([]byte(verifier))
					clientID, secret, _ := r.BasicAuth()
					if r.Form.Get("code") != "fake-code" || r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("redirect_uri") != callback || base64.RawURLEncoding.EncodeToString(h[:]) != challenge || (clientID != "client-test" && r.Form.Get("client_id") != "client-test") || (secret != "secret-test" && r.Form.Get("client_secret") != "secret-test") {
						t.Error("invalid token request fields")
						http.Error(w, "bad token request", 400)
						return
					}
					w.Header().Set("Content-Type", "application/json")
					json.NewEncoder(w).Encode(map[string]any{"access_token": "fake-access", "token_type": "Bearer", "expires_in": 3600, "id_token": jwtWithName(t, key, issuer, nonce, tc.name)})
				default:
					http.NotFound(w, r)
				}
			}))
			defer provider.Close()
			issuer = provider.URL
			var a *app
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { a.routes().ServeHTTP(w, r) }))
			defer srv.Close()
			c := config{env: "dev", baseURL: srv.URL, dataDir: t.TempDir(), clientID: "client-test", clientSecret: "secret-test"}
			callback = srv.URL + "/auth/google/callback"
			db, err := openDB(c.dataDir)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			a, err = newApp(context.Background(), c, db, issuer)
			if err != nil {
				t.Fatal(err)
			}
			jar, _ := cookiejar.New(nil)
			client := &http.Client{Jar: jar}
			res, err := client.Get(srv.URL + "/auth/google/start")
			if err != nil {
				t.Fatal(err)
			}
			page, err := io.ReadAll(res.Body)
			res.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			if res.StatusCode != 200 || authCount != 1 || tokenCount != 1 {
				t.Fatalf("sign-in failed: status %d, auth %d, token %d, body %s", res.StatusCode, authCount, tokenCount, page)
			}
			var got, email string
			if err = db.QueryRow("SELECT name,email FROM users WHERE google_sub='google-sub-1'").Scan(&got, &email); err != nil {
				t.Fatal(err)
			}
			if !generatedNamePattern.MatchString(got) || got == email || got == tc.name || !utf8.ValidString(got) {
				t.Fatalf("stored name %q, Google claim %q, email %q", got, tc.name, email)
			}
			if !strings.Contains(string(page), "<strong>"+got+"</strong>") || !strings.Contains(string(page), `<a href="/u/`+got+`" >Profile</a>`) || strings.Contains(string(page), email) || (tc.name != "" && strings.Contains(string(page), tc.name)) {
				t.Fatalf("generated display name wrong: %s", page)
			}
			if _, err = db.Exec("UPDATE users SET name='ChosenName' WHERE google_sub='google-sub-1'"); err != nil {
				t.Fatal(err)
			}
			res, err = client.Get(srv.URL + "/auth/google/start")
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if err = db.QueryRow("SELECT name FROM users WHERE google_sub='google-sub-1'").Scan(&got); err != nil || got != "ChosenName" {
				t.Fatalf("second sign-in changed name: %q %v", got, err)
			}
		})
	}
}
