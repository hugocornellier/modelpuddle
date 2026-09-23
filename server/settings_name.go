package main

import (
	"database/sql"
	"errors"
	"net/http"
	"net/url"
)

const nameSettingsBody = `<div class="narrow"><a class="mono" href="/u/{{.Current}}">← your profile</a><p class="eyebrow">account</p><h1>Change your name</h1><p class="muted">This name appears beside your runs and on the boards.</p>{{if .Error}}<p class="form-error" role="alert">{{.Error}}</p>{{end}}<form method="post" action="/settings/name" class="name-form"><label for="new-name">Name</label><input id="new-name" name="name" value="{{.Proposed}}" minlength="3" maxlength="24" required><input type="hidden" name="csrf" value="{{.CSRF}}"><button class="primary" type="submit">Save name</button></form></div>`

func renameUser(db *sql.DB, id, name string) error {
	if err := validUsername(name); err != nil {
		return err
	}
	var taken int
	if err := db.QueryRow("SELECT count(*) FROM users WHERE name=? COLLATE NOCASE AND id<>?", name, id).Scan(&taken); err != nil {
		return err
	}
	if taken != 0 {
		return errors.New("that name is already taken")
	}
	_, err := db.Exec("UPDATE users SET name=? WHERE id=?", name, id)
	if err != nil {
		return errors.New("that name is already taken")
	}
	return nil
}

func (a *app) nameSettings(w http.ResponseWriter, r *http.Request) {
	u, ok := a.session(r)
	if !ok {
		http.Redirect(w, r, "/auth/google/start?next=%2Fsettings", http.StatusSeeOther)
		return
	}
	a.renderPage(w, r, "Settings", nameSettingsBody, map[string]any{"Current": u.Name, "Proposed": u.Name, "CSRF": a.csrf(w, r)})
}

func (a *app) nameSettingsPost(w http.ResponseWriter, r *http.Request) {
	u, ok := a.session(r)
	if !ok {
		http.Redirect(w, r, "/auth/google/start?next=%2Fsettings", http.StatusSeeOther)
		return
	}
	if !a.checkCSRF(r) {
		fail(w, http.StatusForbidden, "invalid CSRF token")
		return
	}
	name := r.FormValue("name")
	if err := renameUser(a.db, u.ID, name); err != nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		a.renderPage(w, r, "Settings", nameSettingsBody, map[string]any{"Current": u.Name, "Proposed": name, "Error": err.Error(), "CSRF": a.csrf(w, r)})
		return
	}
	http.Redirect(w, r, "/u/"+url.PathEscape(name), http.StatusSeeOther)
}
