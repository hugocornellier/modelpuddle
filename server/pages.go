package main

import (
	"embed"
	"html/template"
	"net/http"
	"strings"
)

//go:embed static/* content/privacy.md
var assets embed.FS

const shell = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>{{.Title}} · ModelPuddle</title><link rel="icon" href="/favicon.ico" sizes="48x48"><link rel="icon" type="image/svg+xml" href="/static/icon.svg?v=2"><link rel="apple-touch-icon" href="/apple-touch-icon.png"><link rel="stylesheet" href="/static/style.css"></head><body><header class="status-bar"><div class="status-left"><div class="breadcrumb"><a class="brand" href="/">≋ modelpuddle</a><span class="crumb-separator">/</span><span>{{.Crumb}}</span></div><nav aria-label="Primary"><a href="/">Challenges</a>{{if .Signed}}<a href="/settings/cli">Connected CLIs</a>{{end}}</nav></div><div class="account">{{if .Signed}}<a href="/u/{{.Name}}">{{.Name}}</a><a href="/settings">Settings</a><form method="post" action="/signout"><input type="hidden" name="csrf" value="{{.CSRF}}"><button class="link-button" type="submit">Sign out</button></form>{{else}}<a href="/auth/google/start">Sign in</a>{{end}}</div></header><main>{{template "body" .Data}}</main><footer><span>server-graded, self-reported</span><a href="/privacy">privacy</a></footer></body></html>`

func (a *app) renderPage(w http.ResponseWriter, r *http.Request, title, body string, data any) {
	crumb := "challenges"
	switch {
	case strings.HasPrefix(r.URL.Path, "/c/"):
		crumb = "challenge"
	case strings.HasPrefix(r.URL.Path, "/r/"):
		crumb = "run"
	case strings.HasPrefix(r.URL.Path, "/cli/"):
		crumb = "connect"
	case r.URL.Path == "/settings":
		crumb = "settings"
	case strings.HasPrefix(r.URL.Path, "/u/"):
		crumb = "player"
	case strings.HasPrefix(r.URL.Path, "/settings/"):
		crumb = "settings / cli"
	case r.URL.Path == "/privacy":
		crumb = "privacy"
	}
	u, signed := a.session(r)
	csrf := ""
	if signed {
		if m, ok := data.(map[string]any); ok {
			csrf, _ = m["CSRF"].(string)
		}
		if csrf == "" {
			csrf = a.csrf(w, r)
		}
	}
	t := template.Must(template.New("page").Parse(shell + `{{define "body"}}` + body + `{{end}}`))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	t.Execute(w, map[string]any{"Title": title, "Crumb": crumb, "Signed": signed, "Name": u.Name, "CSRF": csrf, "Data": data})
}

func (a *app) notFound(w http.ResponseWriter, r *http.Request) {
	csrf := ""
	if _, signed := a.session(r); signed {
		csrf = a.csrf(w, r)
	}
	w.WriteHeader(http.StatusNotFound)
	a.renderPage(w, r, "Not found", `<div class="not-found"><div class="ripple-decoration">≋</div><p class="eyebrow">404 · puddle not found</p><h1>That page does not exist.</h1><a class="button" href="/">Back to challenges</a></div>`, map[string]any{"CSRF": csrf})
}

func (a *app) logo(w http.ResponseWriter, r *http.Request) {
	b, _ := assets.ReadFile("static/logo.svg")
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Write(b)
}
func (a *app) icon(w http.ResponseWriter, r *http.Request) {
	serveIcon(w, "static/icon.svg", "image/svg+xml")
}
func (a *app) favicon(w http.ResponseWriter, r *http.Request) {
	serveIcon(w, "static/favicon.ico", "image/x-icon")
}
func (a *app) appleTouchIcon(w http.ResponseWriter, r *http.Request) {
	serveIcon(w, "static/apple-touch-icon.png", "image/png")
}
func serveIcon(w http.ResponseWriter, path, contentType string) {
	b, err := assets.ReadFile(path)
	if err != nil {
		http.Error(w, "icon unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Write(b)
}
func (a *app) style(w http.ResponseWriter, r *http.Request) {
	b, _ := assets.ReadFile("static/style.css")
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Write(b)
}
func (a *app) font(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	switch name {
	case "plex-sans-regular.woff2", "plex-sans-semibold.woff2", "plex-mono-regular.woff2":
	default:
		a.notFound(w, r)
		return
	}
	b, e := assets.ReadFile("static/" + name)
	if e != nil {
		a.notFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "font/woff2")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Write(b)
}

const homeBody = `<div class="home-layout"><section class="hero"><div><p class="eyebrow">≋ modelpuddle</p><h1>A place to get better at guiding local models.</h1>{{if .Signed}}<p class="muted">Signed in as <a href="/u/{{.Name}}">{{.Name}}</a></p>{{else}}<a class="button primary" href="/auth/google/start">Sign in with Google</a>{{end}}</div><div><h2 class="section-label">Get started</h2><pre>$ puddle login
$ puddle
$ puddle submit --last --blind</pre></div></section><section><h2 class="section-label">How it works</h2><div class="steps"><div><span>01</span><h3>Pick a challenge</h3><p>Choose a real, immutable coding challenge.</p></div><div><span>02</span><h3>Prompt a local model</h3><p>You see code only when the model shows it.</p></div><div><span>03</span><h3>Submit your fix</h3><p>The server replays your patch and runs the full test suite.</p></div><div><span>04</span><h3>Compare runs</h3><p>Passing runs rank by tokens, then prompts, then time.</p></div></div></section><section><div class="section-head"><h2 class="section-label">Challenges</h2><span class="muted mono">{{len .Cards}} total</span></div><div class="table-scroll" role="region" aria-label="Challenges" tabindex="0"><table class="challenge-table"><thead><tr><th>Status</th><th>ID</th><th>Challenge</th><th>Difficulty</th><th>Acceptance</th><th>Best Blind</th><th>Fastest Blind</th></tr></thead><tbody>{{range .Cards}}<tr><td class="good mono">✓</td><td class="mono"><a href="/c/{{.ID}}">{{.ID}}</a></td><td><a class="strong-link" href="/c/{{.ID}}">{{.Title}}</a></td><td><span class="tag {{.DifficultyClass}}">{{.Difficulty}}</span></td><td class="mono">{{.Acceptance}}<small>{{.Passed}} of {{.Submitted}}</small></td><td class="mono">{{.BestShort}}{{if .BestDemo}} <span class="tag demo">demo</span>{{end}}{{if .BestTime}}<small>{{if .BestEstimate}}<span title="estimated from wall-clock latency; includes model load">{{.BestTime}}</span>{{else}}{{.BestTime}}{{end}}</small>{{end}}</td><td class="mono">{{.Fastest}}{{if .FastestDemo}} <span class="tag demo">demo</span>{{end}}</td></tr>{{else}}<tr><td colspan="7">No published challenges yet.</td></tr>{{end}}</tbody></table></div></section></div>`

func (a *app) home(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		a.notFound(w, r)
		return
	}
	u, signed := a.session(r)
	cards, e := a.challengeCards()
	if e != nil {
		fail(w, 500, "challenges unavailable")
		return
	}
	a.renderPage(w, r, "Home", homeBody, map[string]any{"Signed": signed, "Name": u.Name, "Cards": cards})
}

type privacyBlock struct{ Kind, Text string }

func (a *app) privacy(w http.ResponseWriter, r *http.Request) {
	b, _ := assets.ReadFile("content/privacy.md")
	var blocks []privacyBlock
	var paragraph []string
	clean := func(s string) string {
		s = strings.ReplaceAll(s, "**", "")
		s = strings.ReplaceAll(s, "`", "")
		return strings.Trim(s, "_")
	}
	flush := func() {
		if len(paragraph) > 0 {
			blocks = append(blocks, privacyBlock{"text", clean(strings.Join(paragraph, " "))})
			paragraph = nil
		}
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			flush()
			continue
		}
		kind := ""
		switch {
		case strings.HasPrefix(line, "## "):
			kind, line = "heading", strings.TrimPrefix(line, "## ")
		case strings.HasPrefix(line, "# "):
			kind, line = "title", strings.TrimPrefix(line, "# ")
		case strings.HasPrefix(line, "- "):
			kind, line = "list", strings.TrimPrefix(line, "- ")
		}
		if kind != "" {
			flush()
			blocks = append(blocks, privacyBlock{kind, clean(line)})
		} else {
			paragraph = append(paragraph, line)
		}
	}
	flush()
	a.renderPage(w, r, "Privacy", `<article class="privacy-page narrow"><p class="eyebrow">privacy</p>{{range .}}{{if eq .Kind "title"}}<h1>{{.Text}}</h1>{{else if eq .Kind "heading"}}<h2>{{.Text}}</h2>{{else if eq .Kind "list"}}<p class="policy-list">{{.Text}}</p>{{else}}<p>{{.Text}}</p>{{end}}{{end}}</article>`, blocks)
}
