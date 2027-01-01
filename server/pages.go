package main

import (
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"html/template"
	"net/http"
	"regexp"
	"strings"
)

//go:embed static/* content/privacy.md install.sh
var assets embed.FS

var styleBytes, styleHash = embeddedStyle()
var themeBytes, themeHash = embeddedTheme()

// turboStyleHash is the hash of the one <style> Turbo adds itself, for its progress bar
// (ProgressBar.defaultCSS in static/turbo-8.0.23.js), so the CSP lets it in. A test works it out
// from that file again: a new Turbo version needs a new hash.
const turboStyleHash = "WAyOw4V+FqDc35lQPyRADLBWbuNK8ahvYEaQIYF1+Ps="

// assetVersion changes whenever the inline CSS or script does. Its meta tag is Turbo-tracked,
// so the first Turbo visit after a deploy reloads the page: an open tab would otherwise keep
// the old inline assets, since its CSP only allows the old hashes.
var assetVersion = assetDigest(styleBytes, themeBytes)

func assetDigest(style, theme []byte) string {
	sum := sha256.Sum256(append(append([]byte{}, style...), theme...))
	return hex.EncodeToString(sum[:6])
}

func embeddedStyle() ([]byte, string) {
	b, err := assets.ReadFile("static/style.css")
	if err != nil {
		panic(err)
	}
	return b, styleDigest(b)
}

func styleDigest(b []byte) string {
	sum := sha256.Sum256(b)
	return base64.StdEncoding.EncodeToString(sum[:])
}

func embeddedTheme() ([]byte, string) {
	b, err := assets.ReadFile("static/theme.js")
	if err != nil {
		panic(err)
	}
	return b, styleDigest(b)
}

// siteDescription, which starts with siteTagline, is the meta and og:description of every page
// whose data has no Description of its own (a challenge's page has one).
const (
	siteTagline     = "Local models, real coding bugs, server-graded."
	siteDescription = siteTagline + " Run a local model on real, immutable coding challenges; the server replays each patch and runs the full test suite."
)

const shell = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>{{.Title}} · ModelPuddle</title><meta name="description" content="{{.Description}}"><meta property="og:description" content="{{.Description}}"><link rel="icon" href="/favicon.ico" sizes="48x48"><link rel="icon" type="image/svg+xml" href="/static/icon.svg?v=2"><link rel="apple-touch-icon" href="/apple-touch-icon.png"><link rel="preload" href="/static/SourceSans3-latin-wght.woff2" as="font" type="font/woff2" crossorigin><meta name="asset-version" content="{{.AssetVersion}}" data-turbo-track="reload"><script>{{.InlineThemeJS}}</script><style>{{.InlineCSS}}</style><script src="/static/turbo-8.0.23.js" defer data-turbo-track="reload"></script>{{if .Signed}}<meta name="turbo-cache-control" content="no-cache">{{end}}</head><body data-nav="{{.Nav}}">
<header id="site-header" class="status-bar" data-turbo-permanent><a class="brand" href="/">≋ modelpuddle</a><form class="site-search" method="get" action="/search" role="search"><input type="search" name="q" placeholder="Search models, challenges, players…" aria-label="Search models, challenges and players" autocomplete="off" spellcheck="false" role="combobox" aria-autocomplete="list" aria-expanded="false" aria-controls="search-pop"><div id="search-pop" class="search-pop" role="listbox"></div></form><nav aria-label="Primary"><a href="/" {{if .HomeCurrent}}aria-current="page"{{end}}>Home</a><a href="/leaderboard" {{if .BenchCurrent}}aria-current="page"{{end}}>Leaderboard</a><a href="/challenges" {{if .ChallengesCurrent}}aria-current="page"{{end}}>Challenges</a><a href="/about" {{if .AboutCurrent}}aria-current="page"{{end}}>About</a></nav><button id="theme-toggle" class="theme-toggle" type="button" aria-label="Toggle theme" title="Toggle theme">☀</button></header>
<main>{{template "body" .Data}}</main><footer><span>server-graded, self-reported</span><a href="/privacy">privacy</a></footer></body></html>`

// pageFuncs are the helpers every page template can call.
var pageFuncs = template.FuncMap{"modelURL": modelURL, "noActiveParams": func() string { return noActiveParams }, "scoreMeaning": func() string { return withPartialCredit(scoreMeaning) }, "repairCredit": func() string { return creditText(repairCredit) }, "challengeScoreMeaning": func() string { return withPartialCredit(challengeScoreMeaning) }, "partialCredit": partialCreditShown, "peakMeaning": func() string { return peakMeaning }, "typicalMeaning": func() string { return typicalMeaning }, "computeMeaning": func() string { return computeMeaning }, "cids": cids, "badge": func(b modelBadge) template.HTML { return badgeHTML(b, "") }, "badgeSized": badgeHTML, "familyTitle": familyTitle, "ticketMarkdown": ticketMarkdown, "modelName": modelDisplayName, "modelAliasTag": modelAliasTag}

// inlineCID is a challenge ID inside running text (safeID with at least one hyphen, as every
// challenge ID has): "sql-001", "webdev-001".
var inlineCID = regexp.MustCompile(`\b[a-z0-9]+(?:-[a-z0-9]+)+\b`)

// cids escapes text and keeps each challenge ID in it on one line, so "only 2 runs on sql-001"
// never breaks as "sql-" and "001". It is for element text, never an attribute.
func cids(text string) template.HTML {
	return template.HTML(inlineCID.ReplaceAllString(template.HTMLEscapeString(text), `<span class="cid">$0</span>`))
}

func (a *app) renderPage(w http.ResponseWriter, r *http.Request, title, body string, data any) {
	u, signed := a.session(r)
	m, _ := data.(map[string]any)
	description, _ := m["Description"].(string)
	if description == "" {
		description = siteDescription
	}
	csrf := ""
	if signed {
		csrf, _ = m["CSRF"].(string)
		if csrf == "" {
			csrf = a.csrf(w, r)
		}
	}
	t := template.Must(template.New("page").Funcs(pageFuncs).Parse(shell + `{{define "body"}}` + body + `{{end}}{{define "leaderboard"}}` + leaderboardBody + `{{end}}{{define "overall"}}` + overallBody + `{{end}}{{define "unranked"}}` + unrankedBody + `{{end}}` + scoreDefs + roundNote + historyDefs))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	path := r.URL.Path
	current := map[string]bool{
		"home":       path == "/",
		"challenges": path == "/challenges" || strings.HasPrefix(path, "/c/") || strings.HasPrefix(path, "/r/"),
		"bench":      path == "/bench" || strings.HasPrefix(path, "/bench/") || strings.HasPrefix(path, "/model/") || path == "/leaderboard" || strings.HasPrefix(path, "/leaderboard/"),
		"about":      path == "/about",
		"profile":    strings.HasPrefix(path, "/u/"),
		"settings":   strings.HasPrefix(path, "/settings"),
	}
	// The header is permanent across Turbo visits, so theme.js copies the marks named on <body
	// data-nav> onto it; the server stays the only place that decides them.
	var nav []string
	for _, name := range []string{"home", "bench", "challenges", "about", "profile", "settings"} {
		if current[name] {
			nav = append(nav, name)
		}
	}
	t.Execute(w, map[string]any{"Title": title, "Description": description, "InlineCSS": template.CSS(styleBytes), "InlineThemeJS": template.JS(themeBytes), "AssetVersion": assetVersion, "Signed": signed, "Name": u.Name, "Avatar": u.Avatar, "CSRF": csrf, "Data": data, "Nav": strings.Join(nav, " "), "HomeCurrent": current["home"], "ChallengesCurrent": current["challenges"], "AboutCurrent": current["about"], "ProfileCurrent": current["profile"], "SettingsCurrent": current["settings"], "BenchCurrent": current["bench"]})
}

func renderLeaderboardFrame(w http.ResponseWriter, data any) {
	t := template.Must(template.New("leaderboard").Funcs(pageFuncs).Parse(leaderboardBody + scoreDefs))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Vary", "Turbo-Frame")
	if err := t.Execute(w, data); err != nil {
		return
	}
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
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Write(styleBytes)
}
func (a *app) turboScript(w http.ResponseWriter, r *http.Request) {
	b, err := assets.ReadFile("static/turbo-8.0.23.js")
	if err != nil {
		http.Error(w, "Turbo unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Write(b)
}
func (a *app) font(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	switch name {
	case "SourceSans3-latin-wght.woff2":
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

const homeBody = `<div class="home-layout">{{template "overall" .Overall}}<section id="challenges"><div class="section-head"><h2 class="section-label table-title">Challenges</h2></div><form class="filter-bar" method="get" action="/" data-filter-form aria-label="Filter challenges">{{range $g := .Filters}}<details class="filter-menu" data-filter-group="{{$g.Key}}"><summary><span class="filter-label">{{$g.Label}}</span> <span class="filter-summary{{if $g.Active}} active{{end}}">{{$g.Summary}}</span></summary><div class="filter-dropdown" role="group" aria-label="{{$g.Label}}"><div class="filter-actions"><button type="button" data-filter-set="all">Select all</button><button type="button" data-filter-set="none">Deselect all</button></div>{{range $g.Options}}{{with .Heading}}<p class="filter-heading">{{.}}</p>{{end}}<label class="filter-option"><input type="checkbox" name="{{$g.Key}}" value="{{.Value}}" data-name="{{.Name}}"{{if .Checked}} checked{{end}}><span>{{.Name}}</span></label>{{end}}</div></details>{{end}}<button type="submit" class="filter-apply">Apply</button><a class="filter-reset{{if not .FilterActive}} filtered-out{{end}}" href="/#challenges" data-filter-reset>Clear filters</a><span class="filter-count muted mono{{if not .FilterActive}} filtered-out{{end}}" data-filter-count>{{.Shown}} of {{len .Cards}}</span></form><div class="table-scroll stacks" role="region" aria-label="Challenges" tabindex="0"><table class="challenge-table"><thead><tr><th>ID</th><th>Challenge</th><th>Difficulty</th><th>Acceptance</th><th>Fastest</th><th>Least compute</th><th>Fewest tokens</th></tr></thead><tbody>{{range .Cards}}<tr data-facets="{{.Facets}}"{{if .Hidden}} class="filtered-out"{{end}}><td class="mono"><a class="cid" href="/c/{{.ID}}">{{.ID}}</a></td><td><a class="strong-link" href="/c/{{.ID}}">{{.Title}}</a>{{if .Tags}}<div class="model-tags">{{range .Tags}}<a class="tag" href="/?tag={{.ID}}">{{.Name}}</a>{{end}}</div>{{end}}</td><td><span class="tag {{.DifficultyClass}}">{{.Difficulty}}</span></td><td class="mono">{{.Acceptance}}{{if .Submitted}}<small>{{.Passed}} of {{.Submitted}} passed</small>{{end}}</td><td class="mono">{{.Fastest}}</td><td class="mono">{{.LeastCompute}}</td><td class="mono">{{.BestShort}}{{if .BestTime}}<small>in {{if .BestEstimate}}<span title="estimated from wall-clock latency; includes model load">{{.BestTime}}</span>{{else}}{{.BestTime}}{{end}}{{if .BestBusy}} (<a href="/about#quiet" title="run on a busy machine, so the Fastest column leaves it out">busy</a>){{end}}</small>{{end}}</td></tr>{{end}}<tr class="empty{{if .Shown}} filtered-out{{end}}" data-filter-empty><td colspan="7">No challenges match this selection.</td></tr></tbody></table></div></section></div>`

func (a *app) home(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		a.notFound(w, r)
		return
	}
	cards, e := a.challengeCards()
	if e != nil {
		fail(w, 500, "challenges unavailable")
		return
	}
	cards, filters, shown := filterChallengeCards(cards, r.URL.Query())
	active := false
	for _, f := range filters {
		active = active || f.Active
	}
	full, e := a.fullBoardOf(boardHome)
	if e != nil {
		fail(w, 500, "challenges unavailable")
		return
	}
	overall, _ := full.shown(0)
	if board := overall["Rows"].([]overallRow); len(board) > homeBoardRows {
		rounds := overall["Rounds"]
		overall = topOverall(board, overall["Challenges"].(int), homeBoardRows)
		overall["Rounds"] = rounds
	}
	overall["SeeMore"] = true // a grey "See more" under the top rows, to the whole board on /leaderboard
	a.renderPage(w, r, "Home", homeBody, map[string]any{"Cards": cards, "Filters": filters, "FilterActive": active, "Shown": shown, "Overall": overall})
}

// challengesBody is /challenges: the home page's challenge table and filters on a page of their own.
var challengesBody = func() string {
	i := strings.Index(homeBody, `<section id="challenges">`)
	sec := homeBody[i : strings.LastIndex(homeBody, `</section>`)+len(`</section>`)]
	sec = strings.NewReplacer(`action="/"`, `action="/challenges"`, `href="/#challenges"`, `href="/challenges"`, `href="/?tag=`, `href="/challenges?tag=`, `<h2 class="section-label table-title">Challenges</h2>`, `<h1 class="page-title">Challenges</h1>`).Replace(sec)
	return `<div class="home-layout">` + sec + `</div>`
}()

func (a *app) challengesPage(w http.ResponseWriter, r *http.Request) {
	cards, e := a.challengeCards()
	if e != nil {
		fail(w, 500, "challenges unavailable")
		return
	}
	cards, filters, shown := filterChallengeCards(cards, r.URL.Query())
	active := false
	for _, f := range filters {
		active = active || f.Active
	}
	a.renderPage(w, r, "Challenges", challengesBody, map[string]any{"Cards": cards, "Filters": filters, "FilterActive": active, "Shown": shown})
}

const fullBoardBody = `<div class="home-layout"><a class="mono" href="/">← back to home</a>{{template "overall" .Overall}}{{if .ShowUnranked}}{{template "unranked" .Unranked}}{{end}}</div>`

// leaderboard is the whole overall board, /leaderboard: the home page shows only its top rows.
func (a *app) leaderboard(w http.ResponseWriter, r *http.Request) {
	a.fullBoard(w, r, boardHome, "Leaderboard")
}

// qualifyingBoard is /leaderboard/qualifying, the whole qualifying round's board, and v2Board
// /leaderboard/v2, the whole v2 board, also before the home page shows it. With no rounds
// (PUDDLE_V2_QUALIFYING unset) both go to /leaderboard.
func (a *app) qualifyingBoard(w http.ResponseWriter, r *http.Request) {
	a.fullBoard(w, r, boardQualifying, "Qualifying round")
}

func (a *app) v2Board(w http.ResponseWriter, r *http.Request) {
	a.fullBoard(w, r, boardV2, "v2 leaderboard")
}

func (a *app) fullBoard(w http.ResponseWriter, r *http.Request, which, title string) {
	if which != boardHome && !v2On() {
		http.Redirect(w, r, "/leaderboard", http.StatusFound)
		return
	}
	board, e := a.fullBoardOf(which)
	if e != nil {
		fail(w, 500, "leaderboard unavailable")
		return
	}
	size := modelSizeClass(r.URL.Query().Get("size"))
	overall, unranked := board.shown(size)
	overall["SizeTabs"], overall["SizeExplanation"] = boardSizeTabs(r.URL.Path, r.URL.Query(), size), sizeExplanation(size)
	last := true
	if rows, ok := overall["Rows"].([]overallRow); ok {
		var pg *boardPager
		rows, pg = paginateBoard(rows, r.URL.Path, r.URL.Query())
		overall["Rows"] = rows
		if pg != nil {
			overall["Pager"], last = pg, pg.Next == ""
		}
	}
	a.renderPage(w, r, title, fullBoardBody, map[string]any{"Overall": overall, "Unranked": unranked, "ShowUnranked": last})
}

type privacyPart struct {
	Text string
	Bold bool
}

type privacyItem struct {
	Text  string
	Parts []privacyPart
}

type privacyBlock struct {
	Kind, Text string
	Parts      []privacyPart
	Items      []privacyItem
}

func privacyParts(text string) []privacyPart {
	text = strings.Trim(strings.ReplaceAll(text, "`", ""), "_")
	var parts []privacyPart
	for text != "" {
		start := strings.Index(text, "**")
		if start < 0 {
			parts = append(parts, privacyPart{Text: text})
			break
		}
		end := strings.Index(text[start+2:], "**")
		if end < 0 {
			parts = append(parts, privacyPart{Text: text})
			break
		}
		if start > 0 {
			parts = append(parts, privacyPart{Text: text[:start]})
		}
		parts = append(parts, privacyPart{Text: text[start+2 : start+2+end], Bold: true})
		text = text[start+2+end+2:]
	}
	return parts
}

func (a *app) privacy(w http.ResponseWriter, r *http.Request) {
	b, _ := assets.ReadFile("content/privacy.md")
	var blocks []privacyBlock
	var paragraph []string
	flush := func() {
		if len(paragraph) > 0 {
			blocks = append(blocks, privacyBlock{Kind: "text", Text: strings.Join(paragraph, " ")})
			paragraph = nil
		}
	}
	for _, raw := range strings.Split(string(b), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(raw, "  ") && len(paragraph) == 0 && len(blocks) > 0 && blocks[len(blocks)-1].Kind == "list" {
			items := blocks[len(blocks)-1].Items
			items[len(items)-1].Text += " " + line
			blocks[len(blocks)-1].Items = items
			continue
		}
		switch {
		case strings.HasPrefix(line, "## "):
			flush()
			blocks = append(blocks, privacyBlock{Kind: "heading", Text: strings.TrimPrefix(line, "## ")})
		case strings.HasPrefix(line, "# "):
			flush()
			blocks = append(blocks, privacyBlock{Kind: "title", Text: strings.TrimPrefix(line, "# ")})
		case strings.HasPrefix(line, "- "):
			flush()
			if len(blocks) == 0 || blocks[len(blocks)-1].Kind != "list" {
				blocks = append(blocks, privacyBlock{Kind: "list"})
			}
			blocks[len(blocks)-1].Items = append(blocks[len(blocks)-1].Items, privacyItem{Text: strings.TrimPrefix(line, "- ")})
		default:
			paragraph = append(paragraph, line)
		}
	}
	flush()
	for i := range blocks {
		blocks[i].Parts = privacyParts(blocks[i].Text)
		for j := range blocks[i].Items {
			blocks[i].Items[j].Parts = privacyParts(blocks[i].Items[j].Text)
		}
	}
	a.renderPage(w, r, "Privacy", `<article class="privacy-page narrow"><p class="eyebrow">privacy</p>{{range .}}{{if eq .Kind "title"}}<h1>{{range .Parts}}{{if .Bold}}<strong>{{.Text}}</strong>{{else}}{{.Text}}{{end}}{{end}}</h1>{{else if eq .Kind "heading"}}<h2>{{range .Parts}}{{if .Bold}}<strong>{{.Text}}</strong>{{else}}{{.Text}}{{end}}{{end}}</h2>{{else if eq .Kind "list"}}<ul class="policy-list">{{range .Items}}<li>{{range .Parts}}{{if .Bold}}<strong>{{.Text}}</strong>{{else}}{{.Text}}{{end}}{{end}}</li>{{end}}</ul>{{else}}<p>{{range .Parts}}{{if .Bold}}<strong>{{.Text}}</strong>{{else}}{{.Text}}{{end}}{{end}}</p>{{end}}{{end}}</article>`, blocks)
}
