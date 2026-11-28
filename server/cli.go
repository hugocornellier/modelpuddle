package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type connectRequest struct {
	port                    int
	state, challenge, label string
}

func parseConnect(r *http.Request) (connectRequest, bool) {
	q := r.URL.Query()
	p, e := strconv.Atoi(q.Get("port"))
	if e != nil || p < 1 || p > 65535 || strconv.Itoa(p) != q.Get("port") {
		return connectRequest{}, false
	}
	s, c, l := q.Get("state"), q.Get("code_challenge"), q.Get("label")
	if len(s) < 16 || len(s) > 256 || len(c) != 43 || len(l) > 100 || l == "" || strings.ContainsAny(l, "\x00\r\n") {
		return connectRequest{}, false
	}
	if _, e = base64.RawURLEncoding.DecodeString(s); e != nil {
		return connectRequest{}, false
	}
	b, e := base64.RawURLEncoding.DecodeString(c)
	if e != nil || len(b) != 32 || base64.RawURLEncoding.EncodeToString(b) != c {
		return connectRequest{}, false
	}
	return connectRequest{p, s, c, l}, true
}
func loopback(c connectRequest, vals url.Values) string {
	vals.Set("state", c.state)
	return "http://127.0.0.1:" + strconv.Itoa(c.port) + "/callback?" + vals.Encode()
}
func (a *app) connectPage(w http.ResponseWriter, r *http.Request) {
	c, ok := parseConnect(r)
	if !ok {
		fail(w, 400, "invalid connection request")
		return
	}
	u, signed := a.session(r)
	if !signed {
		http.Redirect(w, r, "/auth/google/start?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Security-Policy", strings.Replace(w.Header().Get("Content-Security-Policy"), "form-action 'self';", "form-action 'self' http://127.0.0.1:"+strconv.Itoa(c.port)+";", 1))
	a.renderPage(w, r, "Connect CLI", `<div class="narrow"><p class="eyebrow">≋ puddle login</p><div class="connect-card"><h1>Connect this CLI to {{.Email}}?</h1><dl class="device-facts mono"><div><dt>Device</dt><dd>{{.Label}}</dd></div><div><dt>Access</dt><dd>Submit runs as you</dd></div></dl><p class="muted">This lets puddle submit runs as you. You can revoke it any time in Connected CLIs.</p><form data-turbo="false" method="post" action="/cli/connect"><input type="hidden" name="port" value="{{.Port}}"><input type="hidden" name="state" value="{{.State}}"><input type="hidden" name="code_challenge" value="{{.Challenge}}"><input type="hidden" name="label" value="{{.Label}}"><input type="hidden" name="csrf" value="{{.CSRF}}"><div class="button-row"><button class="primary" name="decision" value="connect">Connect</button><button name="decision" value="cancel">Cancel</button></div></form></div><details><summary>What will happen?</summary><pre>puddle login → browser approval → signed device connection → return to terminal</pre></details></div>`, map[string]any{"Email": u.Email, "Label": c.label, "Port": c.port, "State": c.state, "Challenge": c.challenge, "CSRF": a.csrf(w, r)})
}
func (a *app) connectPost(w http.ResponseWriter, r *http.Request) {
	if !a.checkCSRF(r) {
		fail(w, 403, "invalid CSRF token")
		return
	}
	u, ok := a.session(r)
	if !ok {
		fail(w, 401, "sign in required")
		return
	}
	if r.ContentLength > 4096 {
		fail(w, 413, "request too large")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		fail(w, 400, "invalid form")
		return
	}
	r.URL.RawQuery = r.Form.Encode()
	c, ok := parseConnect(r)
	if !ok {
		fail(w, 400, "invalid connection request")
		return
	}
	decision := r.Form.Get("decision")
	if decision == "cancel" {
		http.Redirect(w, r, loopback(c, url.Values{"error": {"access_denied"}}), http.StatusSeeOther)
		return
	}
	if decision != "connect" {
		fail(w, 400, "invalid decision")
		return
	}
	code := random(32)
	_, err := a.db.Exec("INSERT INTO cli_auth_codes(code_hash,user_id,challenge,label,expires_at) VALUES(?,?,?,?,?)", hash(code), u.ID, c.challenge, c.label, now()+60)
	if err != nil {
		fail(w, 500, "connection failed")
		return
	}
	http.Redirect(w, r, loopback(c, url.Values{"code": {code}}), http.StatusSeeOther)
}
func (a *app) cliToken(w http.ResponseWriter, r *http.Request) {
	if !a.limited(r, "token", 20) {
		fail(w, 429, "too many requests")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var req struct {
		Code     string `json:"code"`
		Verifier string `json:"code_verifier"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || req.Code == "" || req.Verifier == "" {
		apiError(w, 400, "invalid_request")
		return
	}
	if dec.Decode(new(any)) != io.EOF {
		apiError(w, 400, "invalid_request")
		return
	}
	if len(req.Verifier) < 43 || len(req.Verifier) > 128 {
		apiError(w, 400, "invalid_request")
		return
	}
	challengeBytes := sha256.Sum256([]byte(req.Verifier))
	challenge := base64.RawURLEncoding.EncodeToString(challengeBytes[:])
	tx, err := a.db.Begin()
	if err != nil {
		apiError(w, 500, "server_error")
		return
	}
	defer tx.Rollback()
	var uid, want, label string
	var expires int64
	err = tx.QueryRow("SELECT user_id,challenge,label,expires_at FROM cli_auth_codes WHERE code_hash=?", hash(req.Code)).Scan(&uid, &want, &label, &expires)
	if err == sql.ErrNoRows || err == nil && (expires <= now() || subtle.ConstantTimeCompare([]byte(challenge), []byte(want)) != 1) {
		apiError(w, 400, "invalid_grant")
		return
	}
	if err != nil {
		apiError(w, 500, "server_error")
		return
	}
	if _, err = tx.Exec("DELETE FROM cli_auth_codes WHERE code_hash=?", hash(req.Code)); err != nil {
		apiError(w, 500, "server_error")
		return
	}
	token := "pud_" + random(32)
	if _, err = tx.Exec("INSERT INTO cli_tokens(token_hash,user_id,label,created_at) VALUES(?,?,?,?)", hash(token), uid, label, now()); err != nil {
		apiError(w, 500, "server_error")
		return
	}
	if err = tx.Commit(); err != nil {
		apiError(w, 500, "server_error")
		return
	}
	jsonReply(w, 200, map[string]any{"token": token, "token_type": "Bearer"})
}
func (a *app) bearer(r *http.Request) (user, bool) {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return user{}, false
	}
	token := strings.TrimPrefix(h, "Bearer ")
	if !strings.HasPrefix(token, "pud_") || len(token) != 47 {
		return user{}, false
	}
	var u user
	err := a.db.QueryRow("SELECT users.id,users.email,users.name FROM cli_tokens JOIN users ON users.id=cli_tokens.user_id WHERE cli_tokens.token_hash=? AND cli_tokens.revoked_at IS NULL", hash(token)).Scan(&u.ID, &u.Email, &u.Name)
	if err != nil {
		return user{}, false
	}
	a.db.Exec("UPDATE cli_tokens SET last_used_at=? WHERE token_hash=?", now(), hash(token))
	return u, true
}
func (a *app) me(w http.ResponseWriter, r *http.Request) {
	u, ok := a.bearer(r)
	if !ok {
		apiError(w, 401, "unauthorized")
		return
	}
	jsonReply(w, 200, map[string]string{"id": u.ID, "name": u.Name, "email": u.Email})
}
func apiError(w http.ResponseWriter, status int, code string) {
	jsonReply(w, status, map[string]any{"error": map[string]string{"code": code, "message": strings.ReplaceAll(code, "_", " ")}})
}
func apiErrorMessage(w http.ResponseWriter, status int, code, message string) {
	jsonReply(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
func jsonReply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (a *app) settings(w http.ResponseWriter, r *http.Request) {
	u, ok := a.session(r)
	if !ok {
		http.Redirect(w, r, "/auth/google/start?next=%2Fsettings%2Fcli", http.StatusSeeOther)
		return
	}
	rows, err := a.db.Query("SELECT token_hash,label,created_at,last_used_at FROM cli_tokens WHERE user_id=? AND revoked_at IS NULL ORDER BY created_at DESC", u.ID)
	if err != nil {
		fail(w, 500, "settings unavailable")
		return
	}
	defer rows.Close()
	type item struct {
		Hash, Label string
		Created     string
		Last        string
	}
	var items []item
	for rows.Next() {
		var x item
		var last sql.NullInt64
		var created int64
		if rows.Scan(&x.Hash, &x.Label, &created, &last) != nil {
			fail(w, 500, "settings unavailable")
			return
		}
		x.Created = time.Unix(created, 0).UTC().Format("2006-01-02 UTC")
		if last.Valid {
			x.Last = time.Unix(last.Int64, 0).UTC().Format("2006-01-02 UTC")
		} else {
			x.Last = "Never"
		}
		items = append(items, x)
	}
	a.renderPage(w, r, "Connected CLIs", `<div class="narrow"><a class="mono" href="/settings">← back to settings</a><p class="eyebrow">settings / cli</p><h1>Connected CLIs</h1><div class="settings-list"><div class="device-row section-label"><span>Device</span><span>Actions</span></div>{{range .Items}}<div class="device-row"><div><p class="mono">{{.Label}}</p><small>Created {{.Created}} · Last used {{.Last}}</small></div><form data-turbo="false" method="post" action="/settings/cli/revoke"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="token_hash" value="{{.Hash}}"><button class="danger">Revoke</button></form></div>{{else}}<p class="muted">No connected CLIs. Run <code>puddle login</code> on your computer to connect one.</p>{{end}}</div></div>`, map[string]any{"Items": items, "CSRF": a.csrf(w, r)})
}
func (a *app) revoke(w http.ResponseWriter, r *http.Request) {
	if !a.checkCSRF(r) {
		fail(w, 403, "invalid CSRF token")
		return
	}
	u, ok := a.session(r)
	if !ok {
		fail(w, 401, "sign in required")
		return
	}
	h := r.FormValue("token_hash")
	if len(h) != 64 {
		fail(w, 400, "invalid token")
		return
	}
	_, err := a.db.Exec("UPDATE cli_tokens SET revoked_at=? WHERE token_hash=? AND user_id=? AND revoked_at IS NULL", now(), h, u.ID)
	if err != nil {
		fail(w, 500, "revoke failed")
		return
	}
	http.Redirect(w, r, "/settings/cli", http.StatusSeeOther)
}
