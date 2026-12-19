package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestDesignShellAndCSP(t *testing.T) {
	c, db, _ := deleteFixture(t)
	c.env = "dev"
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	a.c.baseURL = srv.URL
	guest, e := http.Get(srv.URL + "/")
	if e != nil {
		t.Fatal(e)
	}
	body, _ := io.ReadAll(guest.Body)
	guest.Body.Close()
	if strings.Contains(string(body), `>Sign in</a>`) || strings.Contains(string(body), "Connected CLIs") || !strings.Contains(string(body), "easy") || !strings.Contains(string(body), "Title") {
		t.Fatal("guest shell or real challenge fields missing")
	}
	csp := guest.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "style-src 'self'") || !strings.Contains(csp, "font-src 'self'") || !strings.Contains(csp, "form-action 'self'") || strings.Contains(csp, "unsafe-inline") || strings.Contains(csp, "https:") {
		t.Fatalf("CSP: %q", csp)
	}
	if strings.Contains(pageWithoutStyle(string(body)), "<script") || strings.Contains(string(body), " style=") {
		t.Fatal("inline script or style in home")
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	login, e := client.Get(srv.URL + "/dev/login?as=alice")
	if e != nil {
		t.Fatal(e)
	}
	login.Body.Close()
	if login.StatusCode != 303 {
		t.Fatalf("login %d", login.StatusCode)
	}
	signed, e := client.Get(srv.URL + "/")
	if e != nil {
		t.Fatal(e)
	}
	signedBody, _ := io.ReadAll(signed.Body)
	signed.Body.Close()
	// The header has no account menu (Dec 12); signing out is on /settings.
	if strings.Contains(string(signedBody), `aria-label="Account menu"`) || strings.Contains(string(signedBody), "Connected CLIs") || strings.Contains(string(signedBody), "alice@localhost") {
		t.Fatal("signed-in shell shows an account menu or exposed email")
	}
	settingsPage, e := client.Get(srv.URL + "/settings")
	if e != nil {
		t.Fatal(e)
	}
	signedBody, _ = io.ReadAll(settingsPage.Body)
	settingsPage.Body.Close()
	csrf := regexp.MustCompile(`action="/signout" data-turbo="false"><input type="hidden" name="csrf" value="([^"]+)"`).FindSubmatch(signedBody)
	if len(csrf) != 2 {
		t.Fatal("signout CSRF absent")
	}
	form := url.Values{"csrf": {string(csrf[1])}}
	req, _ := http.NewRequest("POST", srv.URL+"/signout", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", srv.URL)
	out, e := client.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	out.Body.Close()
	if out.StatusCode != 303 {
		t.Fatalf("signout %d", out.StatusCode)
	}
	after, e := client.Get(srv.URL + "/")
	if e != nil {
		t.Fatal(e)
	}
	afterBody, _ := io.ReadAll(after.Body)
	after.Body.Close()
	if strings.Contains(string(afterBody), "Connected CLIs") {
		t.Fatal("signout left session active")
	}
	for _, path := range []string{"/missing", "/c/missing", "/r/missing"} {
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		page, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 404 || !strings.Contains(string(page), "That page does not exist.") {
			t.Fatalf("404 design for %s: %d", path, res.StatusCode)
		}
	}
}

func TestRecordHistoryAndLedger(t *testing.T) {
	c, db, id := deleteFixture(t)
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	if _, e := db.Exec("UPDATE runs SET mode='blind',tokens_total=100,submitted_at=10,completed_at=10 WHERE id=?", id); e != nil {
		t.Fatal(e)
	}
	for _, row := range []struct {
		id         string
		tokens, at int64
	}{{strings.Repeat("b", 24), 90, 20}, {strings.Repeat("c", 24), 90, 30}, {strings.Repeat("d", 24), 70, 40}} {
		if _, e := db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,mode,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at,completed_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", row.id, "abc-001", "user", "passed", "blind", row.tokens, 0, row.tokens, 1, "model", "Q4", "digest", "v1", row.at, row.at); e != nil {
			t.Fatal(e)
		}
	}
	asBoardRuns(t, db)
	records, e := a.recordHistory("abc-001")
	if e != nil {
		t.Fatal(e)
	}
	if len(records) != 3 || records[0].Tokens != "100" || records[1].Improvement != "10" || records[2].Improvement != "20" {
		t.Fatalf("records: %+v", records)
	}
	trace := []byte("{\"event\":\"user.msg\",\"text\":\"<script>user</script>\"}\n{\"event\":\"llm.response\",\"text\":\"<b>model</b>\",\"prompt_eval_count\":1200,\"eval_count\":34}\n{\"event\":\"llm.response\",\"text\":\"second\",\"prompt_eval_count\":200,\"eval_count\":6}\n")
	if e := os.WriteFile(filepath.Join(c.dataDir, "runs", id, "trace.jsonl"), trace, 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(c.dataDir, "runs", id, "final.patch"), []byte(fixPatch), 0600); e != nil {
		t.Fatal(e)
	}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	for path, wants := range map[string][]string{"/c/abc-001?sort=tokens": {"Record history", "(-10)", "(-20)", "<th>Rank</th>"}, "/r/" + id: {"prompt 1,200", "completion 34", "total so far 1,234", "prompt 200", "completion 6", "total so far 1,440", "&lt;script&gt;user", "&lt;b&gt;model"}} {
		res, e := http.Get(srv.URL + path)
		if e != nil {
			t.Fatal(e)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("%s: %d", path, res.StatusCode)
		}
		for _, want := range wants {
			if !strings.Contains(string(body), want) {
				t.Fatalf("%s lacks %q", path, want)
			}
		}
		if strings.Contains(string(body), "<script>user") || strings.Contains(string(body), "<b>model") {
			t.Fatal("unescaped trace text")
		}
	}
}

func TestDesignEscapesPublicNames(t *testing.T) {
	c, db, id := deleteFixture(t)
	if _, e := db.Exec("UPDATE users SET name='<script>name</script>' WHERE id='user'"); e != nil {
		t.Fatal(e)
	}
	if _, e := db.Exec("UPDATE challenges SET title='<b>title</b>',featured_model='<i>model</i>' WHERE id='abc-001'"); e != nil {
		t.Fatal(e)
	}
	if _, e := db.Exec("UPDATE runs SET model_name='<i>model</i>',mode='blind',completed_at=1 WHERE id=?", id); e != nil {
		t.Fatal(e)
	}
	asBoardRuns(t, db)
	if e := os.WriteFile(filepath.Join(c.dataDir, "runs", id, "final.patch"), []byte(fixPatch), 0600); e != nil {
		t.Fatal(e)
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	for _, path := range []string{"/", "/c/abc-001?sort=tokens", "/r/" + id} {
		res, e := http.Get(srv.URL + path)
		if e != nil {
			t.Fatal(e)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("%s: %d", path, res.StatusCode)
		}
		s := string(body)
		if strings.Contains(s, "<script>name") || strings.Contains(s, "<b>title") || strings.Contains(s, "<i>model") {
			t.Fatalf("unescaped content on %s", path)
		}
		if !strings.Contains(s, "&lt;b&gt;title") && path != "/r/"+id {
			t.Fatalf("escaped title missing on %s", path)
		}
		if path != "/" && !strings.Contains(s, "&lt;i&gt;model&lt;/i&gt;") {
			t.Fatalf("escaped model missing on %s", path)
		}
		if path != "/" && !strings.Contains(s, "&lt;script&gt;name&lt;/script&gt;") {
			t.Fatalf("escaped player missing on %s", path)
		}
		if strings.Contains(s, "private@example.test") {
			t.Fatal("email exposed")
		}
	}
}

func TestConnectDesignStillUsesLoopbackPolicy(t *testing.T) {
	c, db, _ := deleteFixture(t)
	c.env = "dev"
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	a.c.baseURL = srv.URL
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Get(srv.URL + "/dev/login?as=alice")
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
	verifier := random(32)
	digest := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(digest[:])
	res, e = client.Get(srv.URL + "/cli/connect?port=65001&state=" + random(32) + "&code_challenge=" + challenge + "&label=Laptop")
	if e != nil {
		t.Fatal(e)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(body), "name=\"decision\" value=\"connect\"") || !strings.Contains(string(body), "Laptop") || !strings.Contains(res.Header.Get("Content-Security-Policy"), "form-action 'self' http://127.0.0.1:65001") {
		t.Fatal("connect form or loopback CSP changed")
	}
}

func TestFailedRunPageIsPublic(t *testing.T) {
	c, db, id := deleteFixture(t)
	if _, err := db.Exec("UPDATE runs SET status='failed',public_passed=3,public_total=3,hidden_passed=5,hidden_total=6 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.dataDir, "runs", id, "final.patch"), []byte(fixPatch), 0600); err != nil {
		t.Fatal(err)
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	res, err := http.Get(srv.URL + "/r/" + id)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(body), "FAILED · 5 of 6 tests passed") || strings.Contains(string(body), "private@example.test") {
		t.Fatalf("public failed run: %d %s", res.StatusCode, body)
	}
}

func TestChallengeFactsDescriptionAndMobileOrder(t *testing.T) {
	c, db, _ := deleteFixture(t)
	if _, err := db.Exec("UPDATE challenges SET harness_version='TBD',description='It should\nrequest it once per user.\n\nSecond paragraph.' WHERE id='abc-001'"); err != nil {
		t.Fatal(err)
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	get := func() string {
		t.Helper()
		res, err := http.Get(srv.URL + "/c/abc-001")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("challenge: %d", res.StatusCode)
		}
		return string(body)
	}
	page := get()
	if strings.Contains(page, "<dt>Harness</dt>") || !strings.Contains(page, "It should request it once per user.\n\nSecond paragraph.") {
		t.Fatalf("TBD harness or description wrapping: %s", page)
	}
	intro := strings.Index(page, `class="challenge-intro"`)
	details := strings.Index(page, `class="challenge-details"`)
	board := strings.Index(page, `class="board-panel"`)
	if intro < 0 || details < intro || board < details ||
		!strings.Contains(page[intro:details], `<h1>Title</h1>`) ||
		!strings.Contains(page[intro:details], `It should request it once per user.`) ||
		!strings.Contains(page[details:board], `>View Codebase and Details</a>`) ||
		!strings.Contains(page[board:], `aria-label="Ranking"`) {
		t.Fatal("challenge intro, board or details markup missing")
	}
	// The facts, the commands and the note now live in the "View Codebase and Details" dialog.
	dialog := strings.Index(page, `<dialog class="info-dialog code-dialog"`)
	dialogEnd := strings.Index(page, `</dialog>`)
	if dialog < details || dialogEnd < dialog || board < dialogEnd ||
		!strings.Contains(page[dialog:dialogEnd], `Challenge facts`) ||
		!strings.Contains(page[dialog:dialogEnd], `Play it`) ||
		!strings.Contains(page[dialog:dialogEnd], `This challenge never changes.`) {
		t.Fatal("challenge facts, commands or note not in the dialog")
	}
	css, err := assets.ReadFile("static/style.css")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(css), ".challenge-layout>aside{display:contents}") ||
		!strings.Contains(string(css), ".challenge-intro{order:1}") ||
		!strings.Contains(string(css), ".challenge-details{order:2}") ||
		!strings.Contains(string(css), ".challenge-layout>.board-panel{order:3}") {
		t.Fatal("mobile intro, details, board order missing")
	}
	if !strings.Contains(string(css), "td:nth-child(6),.challenge-layout") ||
		!strings.Contains(string(css), ".facts dt{color:var(--muted);white-space:nowrap;flex-shrink:0}") {
		t.Fatal("leaderboard compact fields or challenge facts labels can wrap")
	}
	if _, err := db.Exec("UPDATE challenges SET harness_version='' WHERE id='abc-001'"); err != nil {
		t.Fatal(err)
	}
	if page := get(); strings.Contains(page, "Challenge harness") || strings.Contains(page, "not pinned") {
		t.Fatal("unpinned harness line shown")
	}
	if _, err := db.Exec("UPDATE challenges SET harness_version='v1' WHERE id='abc-001'"); err != nil {
		t.Fatal(err)
	}
	if page := get(); strings.Contains(page, "Challenge harness") || strings.Contains(page, "<dd>v1</dd>") {
		t.Fatal("harness line shown on one challenge but not on others")
	}
}

func TestFaviconRoutesAndMarkup(t *testing.T) {
	c, db, runID := deleteFixture(t)
	if err := os.WriteFile(filepath.Join(c.dataDir, "runs", runID, "final.patch"), []byte(fixPatch), 0600); err != nil {
		t.Fatal(err)
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	for _, tc := range []struct{ route, file, contentType string }{
		{"/favicon.ico", "static/favicon.ico", "image/x-icon"},
		{"/static/icon.svg", "static/icon.svg", "image/svg+xml"},
		{"/static/avatar-mark.svg", "static/avatar-mark.svg", "image/svg+xml"},
		{"/apple-touch-icon.png", "static/apple-touch-icon.png", "image/png"},
	} {
		want, err := assets.ReadFile(tc.file)
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.Get(srv.URL + tc.route)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != 200 || res.Header.Get("Content-Type") != tc.contentType || res.Header.Get("Cache-Control") != "public, max-age=86400" || res.Header.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(res.Header.Get("Content-Security-Policy"), "img-src 'self'") || !bytes.Equal(body, want) {
			t.Fatalf("GET %s: status %d, type %q, cache %q, bytes %d/%d, error %v", tc.route, res.StatusCode, res.Header.Get("Content-Type"), res.Header.Get("Cache-Control"), len(body), len(want), err)
		}
		req, err := http.NewRequest(http.MethodHead, srv.URL+tc.route, nil)
		if err != nil {
			t.Fatal(err)
		}
		head, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		headBody, err := io.ReadAll(head.Body)
		head.Body.Close()
		if err != nil || head.StatusCode != 200 || head.Header.Get("Content-Type") != tc.contentType || len(headBody) != 0 {
			t.Fatalf("HEAD %s: status %d, type %q, bytes %d, error %v", tc.route, head.StatusCode, head.Header.Get("Content-Type"), len(headBody), err)
		}
	}
	links := []string{
		`<link rel="icon" href="/favicon.ico" sizes="48x48">`,
		`<link rel="icon" type="image/svg+xml" href="/static/icon.svg?v=2">`,
		`<link rel="apple-touch-icon" href="/apple-touch-icon.png">`,
	}
	session := httptest.NewRecorder()
	if err := a.newSession(session, "user"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/c/abc-001", "/r/" + runID, "/u/Player%20Name", "/settings"} {
		req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if path == "/settings" {
			for _, cookie := range session.Result().Cookies() {
				req.AddCookie(cookie)
			}
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("GET %s: status %d, error %v", path, res.StatusCode, err)
		}
		headEnd := strings.Index(string(body), "</head>")
		if headEnd < 0 {
			t.Fatalf("GET %s missing head", path)
		}
		pageHead := string(body[:headEnd])
		previous := -1
		for _, link := range links {
			index := strings.Index(pageHead, link)
			if index <= previous || strings.Count(pageHead, link) != 1 {
				t.Fatalf("GET %s missing or misordered %s", path, link)
			}
			previous = index
		}
	}
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		req, err := http.NewRequest(method, srv.URL+"/static/unknown.svg", nil)
		if err != nil {
			t.Fatal(err)
		}
		unknown, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		unknown.Body.Close()
		if unknown.StatusCode != 404 {
			t.Fatalf("%s unknown static name: %d", method, unknown.StatusCode)
		}
	}
}
