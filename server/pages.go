package main

import (
	"embed"
	"html/template"
	"net/http"
	"strings"
)

//go:embed static/* content/privacy.md
var assets embed.FS

const shell = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>{{.Title}} · ModelPuddle</title><link rel="stylesheet" href="/static/style.css"></head><body><header><a href="/"><img src="/static/logo.svg" alt="ModelPuddle"></a><nav><a href="/privacy">Privacy</a><a href="/settings/cli">Connected CLIs</a></nav></header><main>{{template "body" .Data}}</main><footer>ModelPuddle</footer></body></html>`

func render(w http.ResponseWriter, title, body string, data any) {
	t := template.Must(template.New("page").Parse(shell + `{{define "body"}}` + body + `{{end}}`))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	t.Execute(w, map[string]any{"Title": title, "Data": data})
}
func (a *app) logo(w http.ResponseWriter, r *http.Request) {
	b, _ := assets.ReadFile("static/logo.svg")
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Write(b)
}
func (a *app) style(w http.ResponseWriter, r *http.Request) {
	b, _ := assets.ReadFile("static/style.css")
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Write(b)
}
func (a *app) home(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	u, ok := a.session(r)
	cards, e := a.challengeCards()
	if e != nil {
		fail(w, 500, "challenges unavailable")
		return
	}
	if ok {
		render(w, "Home", `<h1>A place to get better at guiding local models.</h1><p>Signed in as {{.Name}}</p><form method="post" action="/signout"><input type="hidden" name="csrf" value="{{.CSRF}}"><button>Sign out</button></form><h2>Challenges</h2>{{range .Cards}}<section><h3><a href="/c/{{.ID}}">{{.Title}}</a></h3><p>{{.Passed}} of {{.Submitted}} submissions passed · Best Blind: {{.Best}}</p></section>{{else}}<p>Challenges and the leaderboard are coming.</p>{{end}}`, map[string]any{"Name": u.Name, "CSRF": a.csrf(w, r), "Cards": cards})
	} else {
		render(w, "Home", `<h1>A place to get better at guiding local models.</h1><p><a class="button" href="/auth/google/start">Sign in with Google</a></p><h2>Challenges</h2>{{range .Cards}}<section><h3><a href="/c/{{.ID}}">{{.Title}}</a></h3><p>{{.Passed}} of {{.Submitted}} submissions passed · Best Blind: {{.Best}}</p></section>{{else}}<p>Challenges and the leaderboard are coming.</p>{{end}}`, map[string]any{"Cards": cards})
	}
}
func (a *app) privacy(w http.ResponseWriter, r *http.Request) {
	b, _ := assets.ReadFile("content/privacy.md")
	// Render the draft as escaped paragraphs; no raw HTML from Markdown reaches the page.
	paragraphs := strings.Split(strings.TrimSpace(string(b)), "\n\n")
	render(w, "Privacy", `<h1>Privacy</h1>{{range .}}<p>{{.}}</p>{{end}}`, paragraphs)
}
