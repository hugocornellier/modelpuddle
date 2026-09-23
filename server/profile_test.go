package main

import (
	"bytes"
	"database/sql"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestGeneratedNamesAndRenameRules(t *testing.T) {
	if len(nameVerbs) < 150 || len(nameNouns) < 150 {
		t.Fatalf("short lists: %d verbs, %d nouns", len(nameVerbs), len(nameNouns))
	}
	for _, list := range [][]string{nameVerbs, nameNouns} {
		seen := map[string]bool{}
		for _, word := range list {
			if len(word) < 3 || len(word) > 7 || !regexp.MustCompile(`^[A-Z][a-z]+$`).MatchString(word) || seen[word] {
				t.Fatalf("invalid curated word %q", word)
			}
			seen[word] = true
		}
	}
	for _, word := range []string{"Tickle", "Dangle", "Puff"} {
		if slices.Contains(nameVerbs, word) {
			t.Fatalf("removed verb still present: %s", word)
		}
	}
	for _, word := range []string{"Beaver", "Cherry"} {
		if slices.Contains(nameNouns, word) {
			t.Fatalf("removed noun still present: %s", word)
		}
	}
	for _, word := range []string{"Bake", "Hatch", "Sprint"} {
		if !slices.Contains(nameVerbs, word) {
			t.Fatalf("replacement verb missing: %s", word)
		}
	}
	c, db, _ := deleteFixture(t)
	_ = c
	if _, err := db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('taken','sub2','taken@invalid','AmbleAcorn100',1)"); err != nil {
		t.Fatal(err)
	}
	picks := []int{0, 0, 0, 0, 0, 1}
	index := 0
	got, err := generateUniqueName(db, func(max int) (int, error) { v := picks[index]; index++; return v, nil }, nil)
	if err != nil || got != "AmbleAcorn101" || !generatedNamePattern.MatchString(got) {
		t.Fatalf("collision retry: %q %v", got, err)
	}
	for _, name := range []string{"ab", "a" + strings.Repeat("b", 24), "2Start", "With space", "Bad.dot", "éclair", "admin", "ADMIN", "modelpuddle", "logout"} {
		if validUsername(name) == nil {
			t.Fatalf("accepted invalid name %q", name)
		}
	}
	for _, name := range []string{"New_Name", "Dash-7", "Ab3"} {
		if err := validUsername(name); err != nil {
			t.Fatalf("rejected %q: %v", name, err)
		}
	}
	for name := range reservedNames {
		if validUsername(strings.ToUpper(name)) == nil {
			t.Fatalf("accepted reserved name %q", name)
		}
	}
	if err := renameUser(db, "user", "ambleacorn100"); err == nil {
		t.Fatal("case-insensitive duplicate accepted")
	}
	if err := renameUser(db, "user", "New_Name"); err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := db.QueryRow("SELECT name FROM users WHERE id='user'").Scan(&stored); err != nil || stored != "New_Name" {
		t.Fatal("rename did not persist", err)
	}
	if _, err := db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('other','sub3','other@invalid','new_name',1)"); err == nil {
		t.Fatal("case-insensitive unique index missing")
	}
}

func TestAssignGeneratedNames(t *testing.T) {
	_, db, _ := deleteFixture(t)
	if _, err := db.Exec("INSERT INTO users(id,google_sub,email,name,created_at,demo) VALUES('demo','demo:old','old@demo.invalid','OldDemo',2,1)"); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := assignGeneratedNames(db, false, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Player Name -> ") || !strings.Contains(out.String(), "OldDemo -> ") || !strings.Contains(out.String(), "Dry run") {
		t.Fatal(out.String())
	}
	var name string
	if err := db.QueryRow("SELECT name FROM users WHERE id='user'").Scan(&name); err != nil || name != "Player Name" {
		t.Fatal("dry run changed user", err)
	}
	out.Reset()
	if err := assignGeneratedNames(db, true, &out); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query("SELECT name FROM users ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for rows.Next() {
		if err = rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		if !generatedNamePattern.MatchString(name) || seen[strings.ToLower(name)] {
			t.Fatalf("bad assigned name %q", name)
		}
		seen[strings.ToLower(name)] = true
	}
	rows.Close()
	if len(seen) != 2 {
		t.Fatal("not every user renamed")
	}
	if err := assignGeneratedNames(db, true, &out); err != nil {
		t.Fatal("second assignment failed:", err)
	}
	out.Reset()
	if err := demoUserCreate(db, "", &out); err != nil {
		t.Fatal("generated demo name:", err)
	}
	var demoName string
	if err := db.QueryRow("SELECT name FROM users WHERE demo=1 AND id<>'demo'").Scan(&demoName); err != nil || !generatedNamePattern.MatchString(demoName) {
		t.Fatalf("generated demo name: %q %v", demoName, err)
	}
}

func TestActivityWindow(t *testing.T) {
	css, err := assets.ReadFile("static/style.css")
	if err != nil || !strings.Contains(string(css), ".activity-scroll{width:max-content;max-width:100%;overflow-x:auto;direction:rtl;") || !strings.Contains(string(css), ".activity-inner{direction:ltr;width:max-content}") {
		t.Fatal("activity chart must align left when it fits and open at recent weeks when it scrolls", err)
	}
	today := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	counts := map[string]int{"2025-12-31": 1, "2026-01-01": 3, "2026-09-23": 7}
	weeks, active, total := activityWindow(today, counts)
	if len(weeks) != 53 || len(active) != 3 || total != 11 {
		t.Fatalf("window: %d %d %d", len(weeks), len(active), total)
	}
	cells := 0
	for _, week := range weeks {
		if len(week.Days) != 7 {
			t.Fatal("week not aligned")
		}
		cells += len(week.Days)
	}
	if cells != 371 || weeks[0].Days[0].Date != "2025-09-21" || weeks[52].Days[3].Date != "2026-09-23" || !weeks[52].Days[4].Future {
		t.Fatal("week window or Sunday alignment wrong")
	}
	if weeks[0].Month != "" || weeks[1].Month != "Oct" {
		t.Fatalf("close month labels overlap: %q %q", weeks[0].Month, weeks[1].Month)
	}
	if weeks[14].Days[3].Date != "2025-12-31" || weeks[14].Days[4].Date != "2026-01-01" {
		t.Fatal("year boundary alignment wrong")
	}
	if active[0].Title != "7 runs on Wed 23 Sep 2026" || active[1].Title != "3 runs on Thu 1 Jan 2026" || active[2].Title != "1 run on Wed 31 Dec 2025" {
		t.Fatalf("tooltips: %+v", active)
	}
	if weeks[0].Days[0].Title != "No runs on Sun 21 Sep 2025" {
		t.Fatal("zero day tooltip")
	}
	for count, want := range map[int]int{0: 0, 1: 1, 2: 2, 3: 2, 4: 3, 6: 3, 7: 4, 20: 4} {
		if got := activityLevel(count); got != want {
			t.Fatalf("level %d: %d", count, got)
		}
	}
}

func TestProfileAndNameSettings(t *testing.T) {
	c, db, id := deleteFixture(t)
	c.baseURL = "http://example.test"
	if _, err := db.Exec("UPDATE users SET name='ProfileUser',created_at=? WHERE id='user'", time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC).Unix()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE users SET demo=1 WHERE id='user'"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE runs SET submitted_at=?,mode='blind',status='passed',hidden_passed=6,hidden_total=6 WHERE id=?", time.Now().UTC().UnixNano(), id); err != nil {
		t.Fatal(err)
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	get := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	if got := get("/u/missing"); got.Code != 404 {
		t.Fatal("missing profile not 404")
	}
	if got := get("/u/profileuser"); got.Code != 302 || got.Header().Get("Location") != "/u/ProfileUser" {
		t.Fatalf("case redirect: %d %s", got.Code, got.Header().Get("Location"))
	}
	page := get("/u/ProfileUser")
	if page.Code != 200 || !strings.Contains(page.Body.String(), "Joined Jan 2025") || !strings.Contains(page.Body.String(), "1 run in the last year") || !strings.Contains(page.Body.String(), "First Solves") || !strings.Contains(page.Body.String(), `class="tag demo"`) || !strings.Contains(page.Body.String(), "Activity by day") || !strings.Contains(page.Body.String(), "/r/"+id) || strings.Contains(page.Body.String(), "style=") {
		t.Fatalf("profile rendering: %d %s", page.Code, page.Body.String())
	}
	if strings.Count(page.Body.String(), `class="activity-week"`) != 53 {
		t.Fatal("profile has wrong heatmap width")
	}
	sessionW := httptest.NewRecorder()
	if err := a.newSession(sessionW, "user"); err != nil {
		t.Fatal(err)
	}
	csrfReq := httptest.NewRequest("GET", "/settings", nil)
	for _, cookie := range sessionW.Result().Cookies() {
		csrfReq.AddCookie(cookie)
	}
	settingsW := httptest.NewRecorder()
	a.routes().ServeHTTP(settingsW, csrfReq)
	if settingsW.Code != 200 || !strings.Contains(settingsW.Body.String(), "Change your name") {
		t.Fatal("settings missing")
	}
	csrf := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(settingsW.Body.String())
	if len(csrf) != 2 {
		t.Fatal("settings CSRF missing")
	}
	post := func(name, token string) *httptest.ResponseRecorder {
		form := url.Values{"name": {name}, "csrf": {token}}
		req := httptest.NewRequest("POST", "/settings/name", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", c.baseURL)
		for _, cookie := range append(sessionW.Result().Cookies(), settingsW.Result().Cookies()...) {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, req)
		return w
	}
	if got := post("NewName", "wrong"); got.Code != 403 {
		t.Fatal("CSRF bypassed")
	}
	if got := post("admin", csrf[1]); got.Code != 400 || !strings.Contains(got.Body.String(), "reserved") {
		t.Fatal("reserved name accepted or unclear error")
	}
	if _, err := db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('other','other-sub','other@invalid','OtherUser',1)"); err != nil {
		t.Fatal(err)
	}
	if got := post("otheruser", csrf[1]); got.Code != 400 || !strings.Contains(got.Body.String(), "already taken") {
		t.Fatal("duplicate name accepted or unclear error")
	}
	if got := post("NewName", csrf[1]); got.Code != 303 || got.Header().Get("Location") != "/u/NewName" {
		t.Fatalf("rename redirect: %d %s", got.Code, got.Header().Get("Location"))
	}
	ownReq := httptest.NewRequest("GET", "/u/NewName", nil)
	for _, cookie := range sessionW.Result().Cookies() {
		ownReq.AddCookie(cookie)
	}
	ownW := httptest.NewRecorder()
	a.routes().ServeHTTP(ownW, ownReq)
	if !strings.Contains(ownW.Body.String(), "Change name") || !strings.Contains(ownW.Body.String(), ">NewName</a>") {
		t.Fatal("own profile does not link settings and name")
	}
}

func TestProfileListsAllFinalRuns(t *testing.T) {
	c, db, _ := deleteFixture(t)
	if _, err := db.Exec("UPDATE users SET name='ProfileUser' WHERE id='user'"); err != nil {
		t.Fatal(err)
	}
	oldest := ""
	for i := 0; i < 21; i++ {
		id := strings.Repeat(string(rune('b'+i)), 24)
		if i == 0 {
			oldest = id
		}
		if _, err := db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,mode,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)", id, "abc-001", "user", "failed", "blind", 80, 20, 100, 1, "model", "Q4", "digest", "v1", int64(i+1)); err != nil {
			t.Fatal(err)
		}
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest("GET", "/u/ProfileUser", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `href="/r/`+oldest+`"`) {
		t.Fatal("profile truncated older final runs")
	}
}

func TestUsernameMigrationDeduplicatesLegacyNames(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "modelpuddle.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TABLE schema_migrations(version TEXT PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"001_auth.sql", "002_runs.sql", "003_grader.sql", "004_run_mode.sql", "005_demo_users.sql", "006_inference.sql"} {
		body, readErr := migrations.ReadFile("migrations/" + name)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if _, err = db.Exec(string(body)); err != nil {
			t.Fatal(name, err)
		}
		if _, err = db.Exec("INSERT INTO schema_migrations(version) VALUES(?)", strings.TrimSuffix(name, ".sql")); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range []struct{ id, name string }{{"aaaa", "Same"}, {"bbbb", "same"}} {
		if _, err = db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES(?,?,?,?,1)", u.id, u.id, u.id+"@invalid", u.name); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	migrated, err := openDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer migrated.Close()
	var first, second string
	if err = migrated.QueryRow("SELECT name FROM users WHERE id='aaaa'").Scan(&first); err != nil {
		t.Fatal(err)
	}
	if err = migrated.QueryRow("SELECT name FROM users WHERE id='bbbb'").Scan(&second); err != nil {
		t.Fatal(err)
	}
	if first != "Same" || !strings.HasPrefix(second, "Legacy") || strings.EqualFold(first, second) {
		t.Fatalf("legacy names: %q %q", first, second)
	}
	if _, err = migrated.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('cccc','cccc','c@invalid','SAME',1)"); err == nil {
		t.Fatal("case-insensitive unique index missing")
	}
}
