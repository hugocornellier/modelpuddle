package main

import (
	"database/sql"
	"errors"
	"net/http"
	"net/url"
)

const nameSettingsBody = `<div class="narrow settings-page"><a class="mono" href="/u/{{.Current}}">← back to your profile</a><p class="eyebrow">account</p><h1>Settings</h1>{{if .Notice}}<p class="form-success" role="status">{{.Notice}}</p>{{end}}{{if .Error}}<p class="form-error" role="alert">{{.Error}}</p>{{end}}<section><h2>Change your name</h2><p class="muted">This name appears beside your runs and on the boards.</p><form data-turbo="false" method="post" action="/settings/name" class="name-form"><label for="new-name">Name</label><input id="new-name" name="name" value="{{.Proposed}}" minlength="3" maxlength="24" required><input type="hidden" name="csrf" value="{{.CSRF}}"><button class="primary" type="submit">Save name</button></form></section><section><h2>Profile picture</h2>{{if .AvatarError}}<p class="form-error" role="alert">{{.AvatarError}}</p>{{end}}<span class="avatar avatar-large {{.Avatar.Class}}"><img src="{{.Avatar.Src}}" alt=""></span><form data-turbo="false" method="post" action="/settings/avatar" enctype="multipart/form-data" class="name-form"><label for="avatar-file">PNG or JPEG, 2 MB maximum</label><input id="avatar-file" type="file" name="avatar" accept="image/png,image/jpeg" required><input type="hidden" name="csrf" value="{{.CSRF}}"><button class="primary" type="submit">Upload</button></form>{{if .Avatar.Custom}}<form data-turbo="false" method="post" action="/settings/avatar/remove"><input type="hidden" name="csrf" value="{{.CSRF}}"><button type="submit">Use default</button></form>{{end}}</section><section><h2>Connected CLIs</h2><p class="muted">Review and revoke devices connected to your account.</p><a href="/settings/cli">Manage connected CLIs</a></section><section><h2>Sign out</h2><form method="post" action="/signout" data-turbo="false"><input type="hidden" name="csrf" value="{{.CSRF}}"><button type="submit">Sign out</button></form></section></div>`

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
	notice := ""
	switch r.URL.Query().Get("saved") {
	case "avatar":
		notice = "Profile picture updated."
	case "default":
		notice = "Default profile picture restored."
	}
	a.renderSettings(w, r, u, u.Name, "", notice, http.StatusOK)
}

func (a *app) renderSettings(w http.ResponseWriter, r *http.Request, u user, proposed, problem, notice string, status int) {
	a.renderSettingsWithAvatarError(w, r, u, proposed, problem, notice, "", status)
}

func (a *app) renderSettingsWithAvatarError(w http.ResponseWriter, r *http.Request, u user, proposed, problem, notice, avatarError string, status int) {
	csrf := a.csrf(w, r)
	if status != http.StatusOK {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
	}
	a.renderPage(w, r, "Settings", nameSettingsBody, map[string]any{"Current": u.Name, "Proposed": proposed, "Error": problem, "Notice": notice, "AvatarError": avatarError, "CSRF": csrf, "Avatar": u.Avatar})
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
		a.renderSettings(w, r, u, name, err.Error(), "", http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/u/"+url.PathEscape(name), http.StatusSeeOther)
}
