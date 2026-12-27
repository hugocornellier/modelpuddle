package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

type activityDay struct {
	Title, Date  string
	Count, Level int
	Future       bool
}
type activityWeek struct {
	Month string
	Days  []activityDay
}
type profileBest struct {
	Challenge, Title, Mode, Model, Tokens, Time, RunID string
	Estimate                                           bool
	Badge                                              modelBadge
}
type profileRun struct {
	Date, Challenge, Title, Track, Mode, Result, ResultDetail, Tokens, Time, RunID string
	Estimate                                                                       bool
	Help                                                                           resultHelp // the result's glossary link
	Fail                                                                           failReason // why a failed benchmark run failed
}
type profileData struct {
	Name, Joined                   string
	Avatar                         avatarView
	Demo, Own                      bool
	Runs, Passed, Solved, YearRuns int
	Weeks                          []activityWeek
	ActiveDays                     []activityDay
	Best                           []profileBest
	Recent                         []profileRun
	MoreRecent                     bool
}

// profileRecentLimit caps Recent runs: a benchmark sweep can upload a thousand runs.
const profileRecentLimit = 50

func activityLevel(count int) int {
	switch {
	case count == 0:
		return 0
	case count == 1:
		return 1
	case count <= 3:
		return 2
	case count <= 6:
		return 3
	default:
		return 4
	}
}
func activityWindow(today time.Time, counts map[string]int) ([]activityWeek, []activityDay, int) {
	today = time.Date(today.UTC().Year(), today.UTC().Month(), today.UTC().Day(), 0, 0, 0, 0, time.UTC)
	start := today.AddDate(0, 0, -int(today.Weekday())-52*7)
	weeks := make([]activityWeek, 53)
	var active []activityDay
	total := 0
	for w := 0; w < 53; w++ {
		week := activityWeek{Days: make([]activityDay, 7)}
		for d := 0; d < 7; d++ {
			date := start.AddDate(0, 0, w*7+d)
			if w == 0 || date.Day() == 1 {
				week.Month = date.Format("Jan")
			}
			future := date.After(today)
			count := 0
			if !future {
				count = counts[date.Format("2006-01-02")]
			}
			day := activityDay{Date: date.Format("2006-01-02"), Count: count, Level: activityLevel(count), Future: future}
			label := date.Format("Mon 2 Jan 2006")
			switch count {
			case 0:
				day.Title = "No runs on " + label
			case 1:
				day.Title = "1 run on " + label
			default:
				day.Title = fmt.Sprintf("%d runs on %s", count, label)
			}
			if future {
				day.Title = ""
			}
			week.Days[d] = day
			if count > 0 {
				active = append(active, day)
				total += count
			}
		}
		weeks[w] = week
	}
	for w := range weeks {
		if weeks[w].Month == "" {
			continue
		}
		for next := w + 1; next < len(weeks) && next < w+3; next++ {
			if weeks[next].Month != "" {
				weeks[w].Month = ""
				break
			}
		}
	}
	for i, j := 0, len(active)-1; i < j; i, j = i+1, j-1 {
		active[i], active[j] = active[j], active[i]
	}
	return weeks, active, total
}

func (a *app) profile(w http.ResponseWriter, r *http.Request) {
	requested := r.PathValue("name")
	var id, name, digest string
	var demo bool
	var joined int64
	var color int
	err := a.db.QueryRow("SELECT users.id,users.name,users.demo,users.created_at,users.avatar_color,COALESCE(avatars.sha256,'') FROM users LEFT JOIN avatars ON avatars.user_id=users.id WHERE users.name=? COLLATE NOCASE", requested).Scan(&id, &name, &demo, &joined, &color, &digest)
	if err == sql.ErrNoRows {
		a.notFound(w, r)
		return
	}
	if err != nil {
		fail(w, 500, "profile unavailable")
		return
	}
	if requested != name {
		http.Redirect(w, r, "/u/"+url.PathEscape(name), http.StatusFound)
		return
	}
	data := profileData{Name: name, Demo: demo, Joined: time.Unix(joined, 0).UTC().Format("Jan 2006"), Avatar: avatarDisplay(color, digest)}
	viewer, ok := a.session(r)
	data.Own = ok && viewer.ID == id
	err = a.db.QueryRow(`SELECT COUNT(*),COUNT(CASE WHEN status='passed' THEN 1 END),COUNT(DISTINCT CASE WHEN status='passed' THEN challenge_id END) FROM runs WHERE user_id=?`, id).Scan(&data.Runs, &data.Passed, &data.Solved)
	if err != nil {
		fail(w, 500, "profile unavailable")
		return
	}
	today := time.Now().UTC()
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	start := today.AddDate(0, 0, -int(today.Weekday())-52*7)
	rows, err := a.db.Query("SELECT submitted_at FROM runs WHERE user_id=? AND submitted_at>=? AND submitted_at<?", id, start.UnixNano(), today.AddDate(0, 0, 1).UnixNano())
	if err != nil {
		fail(w, 500, "profile unavailable")
		return
	}
	counts := map[string]int{}
	for rows.Next() {
		var stamp int64
		if err = rows.Scan(&stamp); err != nil {
			break
		}
		counts[time.Unix(0, stamp).UTC().Format("2006-01-02")]++
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		fail(w, 500, "profile unavailable")
		return
	}
	data.Weeks, data.ActiveDays, data.YearRuns = activityWindow(today, counts)
	badges, err := a.modelBadges()
	if err != nil {
		fail(w, 500, "profile unavailable")
		return
	}
	// Best results: the player's fewest-token passing run on each challenge's board.
	bestRows, err := a.db.Query(`WITH ranked AS (SELECT r.id,r.challenge_id,c.title,r.model_name,r.tokens_total,r.inference_ms,r.inference_source,ROW_NUMBER() OVER (PARTITION BY r.challenge_id ORDER BY r.tokens_total,r.human_turns,r.submitted_at,r.id) AS n FROM runs r JOIN challenges c ON c.id=r.challenge_id WHERE r.user_id=? AND r.status='passed' AND `+a.boardRuns("r")+`) SELECT id,challenge_id,title,model_name,tokens_total,inference_ms,inference_source FROM ranked WHERE n=1 ORDER BY challenge_id`, id)
	if err != nil {
		fail(w, 500, "profile unavailable")
		return
	}
	for bestRows.Next() {
		var x profileBest
		var tokens int64
		var ms sql.NullInt64
		var source sql.NullString
		err = bestRows.Scan(&x.RunID, &x.Challenge, &x.Title, &x.Model, &tokens, &ms, &source)
		x.Mode = presetLabel("minimal")
		if err != nil {
			break
		}
		x.Tokens = formatCount(tokens)
		x.Time, x.Estimate = formatInference(ms, source)
		x.Badge = badges.of(x.Model)
		data.Best = append(data.Best, x)
	}
	if err == nil {
		err = bestRows.Err()
	}
	bestRows.Close()
	if err != nil {
		fail(w, 500, "profile unavailable")
		return
	}
	visibility := " AND status IN ('passed','failed')"
	if data.Own {
		visibility = ""
	}
	suites := suiteSizes(a.db)
	recentRows, err := a.db.Query(`SELECT id,challenge_id,COALESCE((SELECT title FROM challenges c WHERE c.id=runs.challenge_id),''),track,mode,COALESCE(preset_id,''),status,tokens_total,submitted_at,inference_ms,inference_source,public_passed,public_total,hidden_passed,hidden_total,COALESCE(error_code,''),`+failColumns("runs")+` FROM runs WHERE user_id=?`+visibility+` ORDER BY submitted_at DESC,id DESC LIMIT ?`, id, profileRecentLimit+1)
	if err != nil {
		fail(w, 500, "profile unavailable")
		return
	}
	for recentRows.Next() {
		var x profileRun
		var status, track, preset, code string
		var tokens, stamp int64
		var ms, pp, pt, hp, ht sql.NullInt64
		var source sql.NullString
		var facts failFacts
		err = recentRows.Scan(append([]any{&x.RunID, &x.Challenge, &x.Title, &track, &x.Mode, &preset, &status, &tokens, &stamp, &ms, &source, &pp, &pt, &hp, &ht, &code}, facts.scanFail()...)...)
		if err != nil {
			break
		}
		if len(data.Recent) == profileRecentLimit {
			data.MoreRecent = true
			continue
		}
		x.Track = "Freestyle"
		if track == "benchmark" {
			// A bench run is always blind; its board is the preset.
			x.Track, x.Mode = "Benchmark", presetLabel(preset)
		}
		o := outcomeOf(status, code, pp, pt, hp, ht, suites[x.Challenge], editsOf(a.c.dataDir, x.RunID))
		x.Result, x.ResultDetail, x.Help = o.Result, o.Detail, o.Help
		facts.runCaps(a.c.dataDir, x.RunID)
		x.Fail = failReasonOf(facts)
		x.Tokens = formatCount(tokens)
		x.Time, x.Estimate = formatInference(ms, source)
		x.Date = time.Unix(0, stamp).UTC().Format("2006-01-02")
		data.Recent = append(data.Recent, x)
	}
	if err == nil {
		err = recentRows.Err()
	}
	recentRows.Close()
	if err != nil {
		fail(w, 500, "profile unavailable")
		return
	}
	a.renderPage(w, r, name, profileBody, data)
}

const profileBody = `<div class="profile-page"><a class="mono" href="/">← back to home</a><div class="profile-head"><span class="avatar avatar-large {{.Avatar.Class}}"><img src="{{.Avatar.Src}}" alt=""></span><div><p class="eyebrow">player profile</p><h1>{{.Name}}</h1><p class="muted">Joined {{.Joined}}</p></div>{{if .Own}}<a class="button" href="/settings">Change name</a>{{end}}</div><div class="profile-stats"><div><strong>{{.Runs}}</strong><span>Runs</span></div><div><strong>{{.Passed}}</strong><span>Passed</span></div><div><strong>{{.Solved}}</strong><span>Challenges solved</span></div></div><section><h2 class="section-label">Activity</h2><p class="muted">{{.YearRuns}} {{if eq .YearRuns 1}}run{{else}}runs{{end}} in the last year</p><div class="activity-scroll" tabindex="0" role="region" aria-label="Activity chart"><div class="activity-inner"><div class="activity-months">{{range .Weeks}}<span>{{.Month}}</span>{{end}}</div><div class="activity-chart"><div class="activity-days"><span></span><span>Mon</span><span></span><span>Wed</span><span></span><span>Fri</span><span></span></div><div class="activity-weeks">{{range .Weeks}}<div class="activity-week">{{range .Days}}{{if .Future}}<span class="activity-placeholder" aria-hidden="true"></span>{{else}}<span class="activity-cell level-{{.Level}}" title="{{.Title}}" aria-label="{{.Title}}"></span>{{end}}{{end}}</div>{{end}}</div></div></div></div><div class="activity-legend"><span>Less</span><span class="activity-cell level-0"></span><span class="activity-cell level-1"></span><span class="activity-cell level-2"></span><span class="activity-cell level-3"></span><span class="activity-cell level-4"></span><span>More</span></div><details class="activity-list"><summary>Activity by day (UTC)</summary>{{if .ActiveDays}}<ul>{{range .ActiveDays}}<li>{{.Date}} · {{.Count}} {{if eq .Count 1}}run{{else}}runs{{end}}</li>{{end}}</ul>{{else}}<p>No runs in this period.</p>{{end}}</details></section><section><h2 class="section-label table-title">Best results</h2><div class="table-scroll" role="region" aria-label="Best results" tabindex="0"><table class="player-table"><thead><tr><th>Challenge</th><th>Track</th><th>Tokens</th><th>Inference</th><th>Model</th><th>Run</th></tr></thead><tbody>{{range .Best}}<tr><td><a class="cid" href="/c/{{.Challenge}}">{{.Challenge}}</a><small>{{.Title}}</small></td><td>Benchmark · {{.Mode}}</td><td class="mono">{{.Tokens}}</td><td class="mono">{{if .Estimate}}<span title="estimated from wall-clock latency; includes model load">{{.Time}}</span>{{else}}{{.Time}}{{end}}</td><td class="model-name"><span class="model-line">{{badge .Badge}}<span{{with modelAliasTag .Model}} title="Ollama tag: {{.}}"{{end}}>{{modelName .Model}}</span></span></td><td><a href="/r/{{.RunID}}">View</a></td></tr>{{else}}<tr><td colspan="6">No passing runs yet.</td></tr>{{end}}</tbody></table></div></section><section><h2 class="section-label table-title">Recent runs</h2><div class="table-scroll" role="region" aria-label="Recent runs" tabindex="0"><table class="player-table"><thead><tr><th>Challenge</th><th>Result</th><th>Track</th><th>Date (UTC)</th><th>Tokens</th><th>Inference</th><th>Run</th></tr></thead><tbody>{{range .Recent}}<tr><td><a class="cid" href="/c/{{.Challenge}}">{{.Challenge}}</a><small>{{.Title}}</small></td><td class="result-cell">{{if .Help.Anchor}}<a class="result-help" href="/about#{{.Help.Anchor}}" title="{{.Help.Title}}">{{.Result}}</a>{{else}}{{.Result}}{{end}}{{with .Fail}}{{if .Label}}<small title="{{.Detail}}">{{.Label}}</small>{{end}}{{end}}{{if .ResultDetail}}<small>{{.ResultDetail}}</small>{{end}}</td><td>{{.Track}} · {{.Mode}}</td><td class="mono">{{.Date}}</td><td class="mono">{{.Tokens}}</td><td class="mono">{{if .Estimate}}<span title="estimated from wall-clock latency; includes model load">{{.Time}}</span>{{else}}{{.Time}}{{end}}</td><td><a href="/r/{{.RunID}}">View</a></td></tr>{{else}}<tr><td colspan="7">No runs yet.</td></tr>{{end}}</tbody></table></div>{{if .MoreRecent}}<p class="muted">The 50 most recent runs.</p>{{end}}</section></div>`
