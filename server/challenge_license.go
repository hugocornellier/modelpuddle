package main

import (
	"io"
	"net/http"
	"strings"
)

// Most challenges are under the repository's MIT license. One whose folder has its own LICENSE
// (the rust-rewrite challenges: code from SimulationCraft, GPL-3.0) says so wherever the site
// shows its code: the Codebase tab, and a run's page, whose patch and conversation hold a
// model's changes to that code. GET /c/{id}/license has the texts. All of it is read from the
// stored bundle (bundleLicenseFiles), so other challenges' pages stay as they are.

type codeLicense struct {
	Text, Notice string
}

// readLicense keeps a bundle entry's text when it is one of the license files.
func (l *codeListing) readLicense(name string, r io.Reader) error {
	for _, f := range bundleLicenseFiles {
		if name != f.name {
			continue
		}
		text, err := io.ReadAll(io.LimitReader(r, codeViewLimit))
		if err != nil {
			return err
		}
		if f.source == "LICENSE" {
			if l.License == nil {
				l.License = &codeLicense{}
			}
			l.License.Text = string(text)
		} else if l.License != nil { // entries are sorted: LICENSE comes first
			l.License.Notice = string(text)
		}
	}
	return nil
}

// Name is the license as a sentence names it.
func (l *codeLicense) Name() string {
	head := strings.Join(strings.Fields(l.Text[:min(len(l.Text), 300)]), " ")
	if strings.HasPrefix(head, "GNU GENERAL PUBLIC LICENSE Version 3,") {
		return "the GPL-3.0 license"
	}
	return "its own license"
}

func licenseURL(id string) string { return "/c/" + id + "/license" }

// challengeLicense is the challenge's own license, or nil when it has none.
func (a *app) challengeLicense(id string) *codeLicense {
	l, _, err := a.challengeCode(id)
	if err != nil {
		return nil
	}
	return l.License
}

// challengeLicensePage is GET /c/{id}/license: the challenge's NOTICE.md and LICENSE as plain
// text, 404 for a challenge without its own license.
func (a *app) challengeLicensePage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var l *codeLicense
	if safeID.MatchString(id) {
		l = a.challengeLicense(id)
	}
	if l == nil {
		a.notFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if l.Notice != "" {
		io.WriteString(w, strings.TrimSpace(l.Notice)+"\n\n"+strings.Repeat("-", 72)+"\n\n")
	}
	io.WriteString(w, l.Text)
}
