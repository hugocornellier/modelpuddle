package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// v2Rounds sets the v2 settings for one test.
func v2Rounds(t *testing.T, qualifying, challenges, cut string) {
	t.Helper()
	if e := setV2Rounds(qualifying, challenges, cut); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { setV2Rounds("", "", "") })
}

type roundsEnv struct {
	t   *testing.T
	db  *sql.DB
	srv *httptest.Server
	dir string // the data folder
	n   int
}

// newRoundsEnv publishes the challenges ids (rows only, no bundles) and serves the site.
func newRoundsEnv(t *testing.T, ids ...string) *roundsEnv {
	t.Helper()
	c := config{env: "dev", baseURL: "http://example.test", dataDir: t.TempDir()}
	db, e := openDB(c.dataDir)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	env := &roundsEnv{t: t, db: db, dir: c.dataDir}
	for _, id := range ids {
		env.publish(id)
	}
	if _, e = db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('u','sub','u@secret.test','Runner',1)"); e != nil {
		t.Fatal(e)
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}, commands: &denyingRunner{}}
	env.srv = httptest.NewServer(a.routes())
	t.Cleanup(env.srv.Close)
	return env
}

func (env *roundsEnv) publish(id string) {
	env.t.Helper()
	if _, e := env.db.Exec("INSERT INTO challenges(id,title,difficulty,description,content_hash,image,featured_model,harness_version,created_at) VALUES(?,?,'easy','Desc','hash','image','','0.1.0-dev',1)", id, "Fix "+id); e != nil {
		env.t.Fatal(e)
	}
}

// runs adds graded board runs (minimal prompt) of model on challenge: solved of graded pass.
func (env *roundsEnv) runs(model, challenge string, solved, graded int) {
	env.t.Helper()
	for i := 0; i < graded; i++ {
		env.n++
		status := "failed"
		if i < solved {
			status = "passed"
		}
		if _, e := env.db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at,track,preset_id,preset_sha256,seed) VALUES(?,?,'u',?,10,10,20,0,?,'Q4','digest','0.2.0-dev',?,'benchmark','minimal',?,?)", fmt.Sprintf("%024d", env.n), challenge, status, model, env.n, currentPresetSHA("minimal"), env.n); e != nil {
			env.t.Fatal(e)
		}
	}
}

// each adds runs of model on every challenge in ids.
func (env *roundsEnv) each(model string, solved, graded int, ids ...string) {
	for _, id := range ids {
		env.runs(model, id, solved, graded)
	}
}

func (env *roundsEnv) fetch(path string) (int, string) {
	env.t.Helper()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Get(env.srv.URL + path)
	if e != nil {
		env.t.Fatal(e)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		return res.StatusCode, res.Header.Get("Location")
	}
	return res.StatusCode, string(b)
}

func (env *roundsEnv) get(path string) string {
	env.t.Helper()
	status, body := env.fetch(path)
	if status != 200 {
		env.t.Fatalf("%s: %d %s", path, status, body)
	}
	return body
}

// boardLine is one overall board row in short form: "1 alpha", "- beta [v2 in progress, ...]",
// "prov. delta", and a divider as "-- text".
type boardLine string

var (
	boardPlaceRe = regexp.MustCompile(`^<td>(?:<span class="place(?: tie-place)?" title="[^"]*">(=?\d+)</span>|<span class="muted" title="provisional[^"]*">(prov\.)</span>|<span class="muted" title="not placed on the v2 board[^"]*" aria-label="not placed on the v2 board">(-)</span>)</td>`)
	boardNameRe  = regexp.MustCompile(`<a class="model-link" href="[^"]+"><span>([^<]+)</span></a>`)
	boardStageRe = regexp.MustCompile(`<small class="stage"><span class="wide-text">([^<]+)</span><span class="narrow-text">([^<]+)</span></small>`)
	boardNoteRe  = regexp.MustCompile(`<p class="board-note">(.*?)</p>`)
	tagRe        = regexp.MustCompile(`<[^>]+>`)
)

// boardLines reads the overall board of a page.
func boardLines(t *testing.T, page string) []string {
	t.Helper()
	section := overallSection(page)
	if section == "" {
		t.Fatalf("no overall board: %.300s", page)
	}
	body := section[strings.Index(section, "<tbody>"):strings.Index(section, "</tbody>")]
	var lines []string
	for _, row := range strings.Split(body, "<tr")[1:] {
		row = row[strings.Index(row, ">")+1:]
		if strings.HasPrefix(row, `<td colspan="7">`) {
			lines = append(lines, "-- "+tagRe.ReplaceAllString(row, ""))
			continue
		}
		p := boardPlaceRe.FindStringSubmatch(row)
		n := boardNameRe.FindStringSubmatch(row)
		if p == nil || n == nil {
			t.Fatalf("unreadable board row: %s", row)
		}
		line := p[1] + p[2] + p[3] + " " + n[1]
		if s := boardStageRe.FindStringSubmatch(row); s != nil {
			line += " [" + s[1] + "]"
		}
		if strings.Contains(row, "<small>qualifying</small>") {
			line += " (q)"
		}
		lines = append(lines, line)
	}
	return lines
}

func boardNote(page string) string {
	m := boardNoteRe.FindStringSubmatch(overallSection(page))
	if m == nil {
		return ""
	}
	return tagRe.ReplaceAllString(m[1], "")
}

func sameLines(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("%s:\n%s\nwant:\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The settings are checked at startup: ids, no repeats, v2 adds to the qualifying round, and
// the cut is a whole number of at least 1.
func TestV2RoundSettingsAreChecked(t *testing.T) {
	t.Cleanup(func() { setV2Rounds("", "", "") })
	if e := setV2Rounds("", "", ""); e != nil || v2On() || v2Config.Cut != defaultV2Cut {
		t.Fatalf("unset: %v %+v", e, v2Config)
	}
	if e := setV2Rounds(" sql-001, go-001 ,,dart-001", "", "5"); e != nil || !v2On() || strings.Join(v2Config.Qualifying, ",") != "dart-001,go-001,sql-001" || v2Config.Cut != 5 {
		t.Fatalf("set: %v %+v", e, v2Config)
	}
	for _, bad := range [][3]string{
		{"Go-001", "", ""},
		{"go-001,go-001", "", ""},
		{"go-001", "", "0"},
		{"go-001", "", "twenty"},
		{"go-001", "", "-1"},
		{"", "go-001,go-002", ""},
		{"go-001,sql-001", "go-001,go-002", ""},
		{"go-001", "go-001", ""},
	} {
		if e := setV2Rounds(bad[0], bad[1], bad[2]); e == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if e := setV2Rounds("go-001", "go-001,go-002", ""); e != nil || strings.Join(v2Config.Challenges, ",") != "go-001,go-002" {
		t.Fatalf("explicit v2 list: %v %+v", e, v2Config)
	}
}

// With no rounds set the boards are as before v2: no notes or stages, the round pages go to
// /leaderboard, /api/rounds says it is off and /about has no rounds section.
func TestV2OffLeavesBoardsAsBefore(t *testing.T) {
	env := newRoundsEnv(t, "q-001", "n-001")
	env.each("alpha", 3, 3, "q-001", "n-001")
	env.each("beta", 3, 3, "q-001")
	sameLines(t, "home", boardLines(t, env.get("/")), "1 alpha", "-- Provisional (not placed)", "prov. beta")
	if note := boardNote(env.get("/leaderboard")); note != "" {
		t.Fatalf("note with no rounds: %q", note)
	}
	for _, path := range []string{"/leaderboard/qualifying", "/leaderboard/v2"} {
		if status, to := env.fetch(path); status != 302 || to != "/leaderboard" {
			t.Fatalf("%s: %d %s", path, status, to)
		}
	}
	if body := env.get("/api/rounds"); strings.TrimSpace(body) != `{"bench_harnesses":`+harnessList(t)+`,"enabled":false,"harness_floor":""}` {
		t.Fatalf("/api/rounds: %s", body)
	}
	if about := env.get("/about"); strings.Contains(about, `id="rounds"`) || strings.Contains(about, `id="qualifying"`) {
		t.Fatal("/about explains rounds that are off")
	}
}

// The boards before and after the switch to v2: the qualifying ranking with each model's v2
// stage and a divider at the cut while no model has complete v2 results, then the v2 ranking
// with only the models that finished it, and a line pointing to the boards that list the rest.
// The round pages always show their round, with every model, and /bench's minimal board follows
// the home page.
func TestV2BoardsSwitchOnceAModelCompletes(t *testing.T) {
	env := newRoundsEnv(t, "q-001", "q-002", "n-001", "n-002")
	v2Rounds(t, "q-001,q-002", "", "2")
	qualifying := []string{"q-001", "q-002"}
	env.each("alpha", 3, 3, qualifying...)
	env.each("beta", 2, 3, qualifying...)
	env.each("gamma", 1, 3, qualifying...)
	env.runs("delta", "q-001", 3, 3) // not run on q-002: provisional
	env.runs("alpha", "n-001", 3, 3)
	env.runs("alpha", "n-002", 2, 2) // one run short
	env.runs("beta", "n-001", 3, 3)
	env.runs("beta", "n-002", 1, 1)

	home := env.get("/")
	qualifyingBoard := []string{"1 alpha [v2 in progress, 1 of 2 new challenges done]", "2 beta [v2 in progress, 1 of 2 new challenges done]", "-- Below the top 2: did not qualify for v2", "3 gamma [did not qualify for v2]", "-- Provisional (not placed)", "prov. delta"}
	sameLines(t, "home before the switch", boardLines(t, home), qualifyingBoard...)
	if note := boardNote(home); note != "Ranked on the qualifying round: 2 challenges. The top 2 go on to v2, which adds 2 new challenges. This board switches to v2 once a model has finished v2. v2 board so far" {
		t.Fatalf("home note: %q", note)
	}
	sameLines(t, "/leaderboard before the switch", boardLines(t, env.get("/leaderboard")), qualifyingBoard...)
	page := env.get("/leaderboard/qualifying")
	sameLines(t, "/leaderboard/qualifying", boardLines(t, page), qualifyingBoard...)
	if note := boardNote(page); !strings.HasSuffix(note, "which adds 2 new challenges. Main leaderboard · v2 board") || !strings.Contains(page, "<title>Qualifying round · ModelPuddle</title>") {
		t.Fatalf("qualifying page note %q", note)
	}
	inProgress := "-- v2 in progress: in the top 2 of the qualifying round, shown with their qualifying results"
	below := "-- Did not qualify for v2: below the top 2 of the qualifying round, shown with their qualifying results"
	page = env.get("/leaderboard/v2")
	sameLines(t, "/leaderboard/v2 before the switch", boardLines(t, page), "-- No model has finished v2 yet.", inProgress, "- alpha [v2 in progress, 1 of 2 new challenges done · qualifying place 1] (q)", "- beta [v2 in progress, 1 of 2 new challenges done · qualifying place 2] (q)", below, "- gamma [did not qualify for v2 · qualifying place 3] (q)", "-- Provisional (not placed)", "prov. delta (q)")
	if note := boardNote(page); note != "Ranked on v2: 4 challenges, the 2 qualifying ones and 2 new. Only the top 2 of the qualifying round run the new ones. Not on the home page until a model has finished v2." {
		t.Fatalf("v2 page note: %q", note)
	}
	// /bench ranks the qualifying round too: gamma is placed, not provisional for lack of n-001.
	if rows := benchRows(t, env.get("/bench")); len(rows) != 4 || !strings.Contains(rows[2].rank, ">3<") || rows[2].model != "gamma" {
		t.Fatalf("/bench before the switch: %+v", rows)
	}
	profile := env.get("/model/gamma")
	if strings.Contains(profile, "qualifying challenges run") || !strings.Contains(profile, `3 of 3</dd><dd>did not qualify for v2</dd><dd class="score-summary">Score `) {
		t.Fatalf("gamma's profile: %s", profile[strings.Index(profile, "place</dt>"):][:400])
	}

	env.runs("alpha", "n-002", 1, 1) // alpha finishes v2: home ranks v2
	home = env.get("/")
	sameLines(t, "home after the switch", boardLines(t, home), "1 alpha")
	if note := boardNote(home); strings.Contains(home, "Ranked on") {
		t.Fatalf("home has no round note after the switch: %q", note)
	}
	if note := boardNote(env.get("/leaderboard")); note != "Ranked on v2: 4 challenges, the 2 qualifying ones and 2 new. Only the top 2 of the qualifying round run the new ones." {
		t.Fatalf("/leaderboard note after the switch: %q", note)
	}
	sameLines(t, "/leaderboard after the switch", boardLines(t, env.get("/leaderboard")), "1 alpha")
	sameLines(t, "/leaderboard/v2 after the switch", boardLines(t, env.get("/leaderboard/v2")), "1 alpha", inProgress, "- beta [v2 in progress, 1 of 2 new challenges done · qualifying place 2] (q)", below, "- gamma [did not qualify for v2 · qualifying place 3] (q)", "-- Provisional (not placed)", "prov. delta (q)")
	sameLines(t, "/leaderboard/qualifying after the switch", boardLines(t, env.get("/leaderboard/qualifying")), "1 alpha [v2 complete]", "2 beta [v2 in progress, 1 of 2 new challenges done]", "-- Below the top 2: did not qualify for v2", "3 gamma [did not qualify for v2]", "-- Provisional (not placed)", "prov. delta")
	if rows := benchRows(t, env.get("/bench")); len(rows) != 4 || !strings.Contains(rows[2].rank, "prov.") {
		t.Fatalf("/bench after the switch ranks v2: %+v", rows)
	}
	profile = env.get("/model/gamma")
	if !strings.Contains(profile, ` of runs · 2 of 2 qualifying challenges run</dd>`) || !strings.Contains(profile, `<dd class="big">3 <small>in <a href="/leaderboard/qualifying">qualifying</a></small></dd><dd>did not qualify for v2</dd><dd class="score-summary">Qualifying Score `) {
		t.Fatalf("gamma's profile after the switch: %s", profile[strings.Index(profile, "place</dt>"):][:400])
	}

	env.runs("beta", "n-002", 2, 2)
	v2After := []string{"1 alpha", "2 beta"}
	sameLines(t, "home once beta finishes", boardLines(t, env.get("/")), v2After...)
	sameLines(t, "/leaderboard once beta finishes", boardLines(t, env.get("/leaderboard")), v2After...)
	sameLines(t, "/leaderboard/v2 once beta finishes", boardLines(t, env.get("/leaderboard/v2")), "1 alpha", "2 beta", below, "- gamma [did not qualify for v2 · qualifying place 3] (q)", "-- Provisional (not placed)", "prov. delta (q)")
	if about := env.get("/about"); !strings.Contains(about, `<h2 id="rounds">Qualifying and v2</h2>`) || !strings.Contains(about, `<div id="qualifying"><dt>Qualifying round</dt><dd>The 2 original challenges, which every model runs first: q-001, q-002. The top 2`) || !strings.Contains(about, `<div id="v2"><dt>v2</dt>`) {
		t.Fatal("/about must explain the rounds")
	}
}

// v2 has not started while its challenges are not all published, or while it adds none to the
// qualifying round: no model is complete and home keeps the qualifying ranking.
func TestV2WaitsForItsChallenges(t *testing.T) {
	env := newRoundsEnv(t, "q-001", "n-001")
	v2Rounds(t, "q-001,n-001", "", "5") // every published challenge qualifies: nothing new
	env.each("alpha", 3, 3, "q-001", "n-001")
	sameLines(t, "nothing new", boardLines(t, env.get("/")), "1 alpha [v2 in progress]")
	setV2Rounds("q-001", "q-001,n-001,n-002", "5") // n-002 is not published yet
	sameLines(t, "n-002 unpublished", boardLines(t, env.get("/")), "1 alpha [v2 in progress]")
	env.publish("n-002")
	env.runs("alpha", "n-002", 3, 3)
	sameLines(t, "every v2 challenge published", boardLines(t, env.get("/")), "1 alpha")
}

// GET /api/rounds: the settings, then per model its qualifying Score and place, whether it is
// in the top N (ties at the cut are), and its v2 progress; ?model= gives one model.
func TestV2RoundsAPI(t *testing.T) {
	env := newRoundsEnv(t, "q-001", "q-002", "n-001")
	v2Rounds(t, "q-001,q-002", "", "2")
	env.each("alpha", 3, 3, "q-001", "q-002", "n-001")
	env.each("beta", 2, 3, "q-001", "q-002")
	env.each("beta-twin", 2, 3, "q-001", "q-002") // ties beta at the cut
	env.each("gamma", 1, 3, "q-001", "q-002")
	env.runs("delta", "q-001", 3, 3)
	env.runs("epsilon", "n-001", 3, 3) // v2 runs only
	floor, mode := benchFloor, benchFloorMode
	t.Cleanup(func() { benchFloor, benchFloorMode = floor, mode })
	if e := setBenchFloor("0.2.0-dev", ""); e != nil {
		t.Fatal(e)
	}
	var all struct {
		Enabled              bool          `json:"enabled"`
		BenchHarnesses       []string      `json:"bench_harnesses"`
		HarnessFloor         string        `json:"harness_floor"`
		Cut                  int           `json:"cut"`
		MinModels            int           `json:"min_models"`
		QualifyingChallenges []string      `json:"qualifying_challenges"`
		V2Challenges         []string      `json:"v2_challenges"`
		V2Started            bool          `json:"v2_started"`
		V2Complete           int           `json:"v2_complete_models"`
		HomeBoard            string        `json:"home_board"`
		Models               []roundsModel `json:"models"`
	}
	if e := json.Unmarshal([]byte(env.get("/api/rounds")), &all); e != nil {
		t.Fatal(e)
	}
	if !all.Enabled || all.Cut != 2 || all.MinModels != 1 || strings.Join(all.QualifyingChallenges, ",") != "q-001,q-002" || strings.Join(all.V2Challenges, ",") != "n-001,q-001,q-002" || !all.V2Started || all.V2Complete != 1 || all.HomeBoard != "v2" {
		t.Fatalf("settings: %+v", all)
	}
	if list, _ := json.Marshal(all.BenchHarnesses); string(list) != harnessList(t) || all.HarnessFloor != "0.2.0-dev" || !strings.Contains(string(list), `"0.2.3-dev","0.2.4-dev"`) {
		t.Fatalf("harnesses: %s, floor %q", list, all.HarnessFloor)
	}
	var got []string
	for _, m := range all.Models {
		v2 := ""
		if m.V2Score != nil {
			v2 = fmt.Sprintf(" v2 %.2f #%d", *m.V2Score, m.V2Place)
		}
		got = append(got, fmt.Sprintf("%s q=%t %.2f #%d top=%t %q done=%d complete=%t%s", m.Model, m.QualifyingComplete, m.QualifyingScore, m.QualifyingPlace, m.InTopN, m.Stage, m.V2Done, m.V2Complete, v2))
	}
	alpha := all.Models[0]
	sameLines(t, "models", got,
		fmt.Sprintf(`alpha q=true %.2f #1 top=true "v2 complete" done=3 complete=true v2 %.2f #1`, alpha.QualifyingScore, *alpha.V2Score),
		fmt.Sprintf(`beta q=true %.2f #2 top=true "v2 in progress" done=2 complete=false`, all.Models[1].QualifyingScore),
		fmt.Sprintf(`beta-twin q=true %.2f #2 top=true "v2 in progress" done=2 complete=false`, all.Models[1].QualifyingScore),
		fmt.Sprintf(`gamma q=true %.2f #4 top=false "did not qualify for v2" done=2 complete=false`, all.Models[3].QualifyingScore),
		fmt.Sprintf(`delta q=false %.2f #0 top=false "" done=1 complete=false`, all.Models[4].QualifyingScore),
		`epsilon q=false 0.00 #0 top=false "" done=1 complete=false`)
	if alpha.QualifyingScore <= all.Models[1].QualifyingScore || all.Models[1].QualifyingScore <= all.Models[3].QualifyingScore || all.Models[3].QualifyingScore <= 0 {
		t.Fatalf("scores out of order: %s", got)
	}
	for model, top := range map[string]bool{"beta-twin": true, "gamma": false} {
		var one struct {
			Cut   int         `json:"cut"`
			Model roundsModel `json:"model"`
		}
		if e := json.Unmarshal([]byte(env.get("/api/rounds?model="+model)), &one); e != nil {
			t.Fatal(e)
		}
		if one.Cut != 2 || one.Model.Model != model || one.Model.InTopN != top || !one.Model.QualifyingComplete {
			t.Fatalf("?model=%s: %+v", model, one)
		}
	}
	if status, body := env.fetch("/api/rounds?model=nobody"); status != 404 || !strings.Contains(body, `"code":"model_not_found"`) {
		t.Fatalf("unknown model: %d %s", status, body)
	}
}

// harnessList is every bench harness the server takes, oldest first, as JSON.
func harnessList(t *testing.T) string {
	t.Helper()
	var list []string
	for version := range benchHarnesses {
		list = append(list, version)
	}
	sort.Slice(list, func(i, j int) bool { return versionLess(list[i], list[j]) })
	b, e := json.Marshal(list)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}

// Once the home page ranks v2, it and /leaderboard list only the models with complete v2
// results, placed by their v2 Score: no model in progress, below the cut or provisional. A line
// under the board (on /leaderboard, not on home) counts the others and links the boards that list them. A model profile still
// shows its model on the whole v2 board.
func TestHomeBoardListsOnlyV2CompleteModels(t *testing.T) {
	env := newRoundsEnv(t, "q-001", "q-002", "n-001")
	v2Rounds(t, "q-001,q-002", "", "2")
	env.each("alpha", 3, 3, "q-001", "q-002", "n-001")
	env.each("beta", 2, 3, "q-001", "q-002")  // in progress
	env.each("gamma", 1, 3, "q-001", "q-002") // below the cut
	env.runs("delta", "q-001", 3, 3)          // provisional
	others := func(n int, words string) string {
		return fmt.Sprintf(`<p class="board-note">Only models with results on every v2 challenge are listed. %d more %s partway through v2 or only on the qualifying round: see the <a href="/leaderboard/v2">full v2 board</a> and the <a href="/leaderboard/qualifying">qualifying round</a>.</p>`, n, words)
	}
	check := func(what, note string, rows ...string) {
		t.Helper()
		for _, path := range []string{"/", "/leaderboard"} {
			page := env.get(path)
			section := overallSection(page)
			sameLines(t, what+" "+path, boardLines(t, page), rows...)
			if path == "/" {
				if strings.Contains(section, "Only models with results on every v2 challenge") {
					t.Errorf("%s /: the home page has no line under the board", what)
				}
			} else if note != "" && !strings.Contains(section, note) {
				t.Errorf("%s %s: no line under the board %q: %s", what, path, note, section)
			}
			if note == "" && strings.Contains(section, "Only models with results on every v2 challenge") {
				t.Errorf("%s %s: a line under the board with no model left out", what, path)
			}
			for _, not := range []string{"<small>qualifying</small>", "Provisional models are not yet run", "unranked-head"} {
				if strings.Contains(section, not) {
					t.Errorf("%s %s: the home board shows %q", what, path, not)
				}
			}
		}
	}
	check("alpha done", others(3, "models are"), "1 alpha")
	var api struct {
		HomeBoard string `json:"home_board"`
	}
	if e := json.Unmarshal([]byte(env.get("/api/rounds")), &api); e != nil || api.HomeBoard != "v2" {
		t.Fatalf("/api/rounds home_board: %v %q", e, api.HomeBoard)
	}
	beta := env.get("/model/beta")
	if !strings.Contains(overallSection(beta), "<span>beta</span>") || !strings.Contains(beta, `<dd class="big">2 <small>in <a href="/leaderboard/qualifying">qualifying</a></small></dd>`) {
		t.Errorf("beta's profile keeps its row on the whole board and its qualifying place: %s", beta[strings.Index(beta, "place</dt>"):][:300])
	}

	env.runs("beta", "n-001", 3, 3)
	env.runs("gamma", "n-001", 3, 3) // complete below the cut: still placed on v2
	check("three done", others(1, "model is"), "1 alpha", "2 beta", "3 gamma")
	env.runs("delta", "q-002", 3, 3)
	env.runs("delta", "n-001", 3, 3)
	check("all done", "", "=1 alpha", "=1 delta", "3 beta", "4 gamma")
}
