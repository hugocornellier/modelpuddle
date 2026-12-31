package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestChallengeTagVocabulary(t *testing.T) {
	seen := map[string]bool{}
	prefixes := map[string]string{"Language": "lang-", "Domain": "domain-", "Task": "task-"}
	groups := map[string]int{"Language": 1, "Domain": 2, "Task": 3}
	previous := 0
	if len(challengeTagVocabulary) == 0 {
		t.Fatal("empty vocabulary")
	}
	for _, tag := range challengeTagVocabulary {
		prefix, ok := prefixes[tag.Group]
		if !ok || !strings.HasPrefix(tag.ID, prefix) || strings.TrimSpace(tag.Name) == "" || seen[tag.ID] {
			t.Fatalf("invalid vocabulary entry: %+v", tag)
		}
		if groups[tag.Group] < previous {
			t.Fatal("groups out of order")
		}
		previous = groups[tag.Group]
		seen[tag.ID] = true
	}
}

func tagFixture(t *testing.T) (config, *sql.DB) {
	t.Helper()
	c := config{dataDir: t.TempDir()}
	db, err := openDB(c.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, id := range []string{"dart-001", "web-001", "go-001"} {
		if _, err := db.Exec("INSERT INTO challenges(id,title,difficulty,description,content_hash,image,featured_model,harness_version,created_at,node_version,bundle_sha256,bundle_size) VALUES(?,?,'easy','Description','hash','image','','v1',1,'22.20.0',?,100)", id, id+" title", strings.Repeat("a", 64)); err != nil {
			t.Fatal(err)
		}
	}
	return c, db
}

func storedTags(t *testing.T, db *sql.DB, id string) []string {
	t.Helper()
	tags, err := loadChallengeTags(context.Background(), db, id)
	if err != nil {
		t.Fatal(err)
	}
	return challengeTagIDs(tags[id])
}

func TestAdminChallengeTags(t *testing.T) {
	c, db := tagFixture(t)
	ctx := context.Background()
	run := func(args ...string) error { return adminCommand(ctx, c, db, append([]string{"admin"}, args...)) }
	if err := run("set-tags", "dart-001", "domain-mobile", "lang-dart", "--yes"); err != nil {
		t.Fatal(err)
	}
	old := []string{"lang-dart", "domain-mobile"}
	var preview bytes.Buffer
	if err := setChallengeTags(ctx, db, "dart-001", []string{"task-feature", "lang-go"}, false, &preview); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Current: [lang-dart domain-mobile]", "New: [lang-go task-feature]", "Dry run"} {
		if !strings.Contains(preview.String(), want) {
			t.Fatalf("missing preview %q: %s", want, &preview)
		}
	}
	if err := run("set-tags", "dart-001", "lang-go"); err != nil {
		t.Fatal(err)
	}
	if got := storedTags(t, db, "dart-001"); !reflect.DeepEqual(got, old) {
		t.Fatalf("dry run wrote tags: %v", got)
	}
	for _, tc := range []struct{ id, tag, message string }{
		{"missing-001", "lang-dart", "missing-001"},
		{"dart-001", "banana", "banana"},
	} {
		if err := run("set-tags", tc.id, tc.tag, "--yes"); err == nil || !strings.Contains(err.Error(), tc.message) {
			t.Fatalf("unknown ID not named: %v", err)
		}
		if got := storedTags(t, db, "dart-001"); !reflect.DeepEqual(got, old) {
			t.Fatalf("refusal wrote tags: %v", got)
		}
	}
	if err := run("set-tags", "dart-001", "task-feature", "lang-go", "lang-python", "lang-go", "--yes"); err != nil {
		t.Fatal(err)
	}
	want := []string{"lang-go", "lang-python", "task-feature"}
	if got := storedTags(t, db, "dart-001"); !reflect.DeepEqual(got, want) {
		t.Fatalf("replacement not exact: %v", got)
	}
	var listing bytes.Buffer
	if err := listChallengeTags(ctx, db, "", &listing); err != nil || listing.String() != "dart-001: [lang-go lang-python task-feature]\ngo-001: []\nweb-001: []\n" {
		t.Fatalf("all tags listing: %q %v", &listing, err)
	}
	listing.Reset()
	if err := listChallengeTags(ctx, db, "dart-001", &listing); err != nil || listing.String() != "dart-001: [lang-go lang-python task-feature]\n" {
		t.Fatalf("one challenge listing: %q %v", &listing, err)
	}
	if err := listChallengeTags(ctx, db, "missing", &listing); err == nil {
		t.Fatal("listed unknown challenge")
	}
	for _, args := range [][]string{{"tags"}, {"tags", "dart-001"}} {
		if err := run(args...); err != nil {
			t.Fatal(err)
		}
	}
	// A failed insert must roll back the deletion as well as earlier inserts.
	if _, err := db.Exec("CREATE TRIGGER reject_tag BEFORE INSERT ON challenge_tags WHEN NEW.tag='domain-mobile' BEGIN SELECT RAISE(ABORT,'test failure'); END"); err != nil {
		t.Fatal(err)
	}
	if err := run("set-tags", "dart-001", "lang-dart", "domain-mobile", "--yes"); err == nil {
		t.Fatal("injected failure ignored")
	}
	if got := storedTags(t, db, "dart-001"); !reflect.DeepEqual(got, want) {
		t.Fatalf("failed transaction lost tags: %v", got)
	}
	if err := run("set-tags", "dart-001", "--clear"); err != nil {
		t.Fatal(err)
	}
	if got := storedTags(t, db, "dart-001"); !reflect.DeepEqual(got, want) {
		t.Fatal("clear dry run wrote tags")
	}
	if err := run("set-tags", "dart-001", "--clear", "--yes"); err != nil {
		t.Fatal(err)
	}
	if got := storedTags(t, db, "dart-001"); len(got) != 0 {
		t.Fatalf("clear left tags: %v", got)
	}
	for _, args := range [][]string{{"set-tags"}, {"set-tags", "dart-001"}, {"set-tags", "dart-001", "--yes"}, {"set-tags", "dart-001", "--clear", "lang-go"}, {"set-tags", "dart-001", "--no"}, {"tags", "dart-001", "extra"}} {
		if err := run(args...); err == nil {
			t.Fatalf("bad arguments accepted: %v", args)
		}
	}
}

func tagSection(t *testing.T, page, start, end string) string {
	t.Helper()
	i := strings.Index(page, start)
	if i < 0 {
		t.Fatalf("missing section %q", start)
	}
	page = page[i:]
	j := strings.Index(page, end)
	if j < 0 {
		t.Fatalf("missing section end %q", end)
	}
	return page[:j]
}

func tagLinks(page string) []string {
	links := make([]string, 0)
	for _, match := range regexp.MustCompile(`href="/\?tag=([^"]+)"`).FindAllStringSubmatch(page, -1) {
		links = append(links, match[1])
	}
	return links
}

func TestChallengeTagPagesAndCatalog(t *testing.T) {
	c, db := tagFixture(t)
	for id, tags := range map[string][]string{
		"dart-001": {"task-feature", "domain-mobile", "lang-dart"},
		"web-001":  {"task-bugfix", "lang-typescript", "domain-web"},
		"go-001":   {"domain-systems", "lang-go"},
	} {
		if err := setChallengeTags(context.Background(), db, id, tags, true, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	get := func(path string) string {
		t.Helper()
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 {
			t.Fatalf("%s returned %d: %s", path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	if _, err := db.Exec("UPDATE challenges SET difficulty='Hard' WHERE id='go-001'"); err != nil {
		t.Fatal(err)
	}
	used := []string{"lang-typescript", "lang-dart", "lang-go", "domain-web", "domain-mobile", "domain-systems", "task-bugfix", "task-feature"}
	all := []string{"dart-001", "web-001", "go-001"}
	for _, c := range []struct {
		query                string
		shown                []string
		difficulty, category []string // the checked values, nil for all
	}{
		{"", all, nil, nil},
		{"?tag=", all, nil, nil},
		{"?tag=banana", all, nil, nil},
		{"?tag=lang-sql", all, nil, nil}, // no challenge has it: not an option
		{"?category=banana", all, nil, nil},
		{"?tag=lang-dart", []string{"dart-001"}, nil, []string{"lang-dart"}},
		{"?tag=dart", []string{"dart-001"}, nil, []string{"lang-dart"}},
		{"?tag=sql", all, nil, nil}, // the short name of a tag no challenge has
		{"?tag=lang", all, nil, nil},
		{"?category=lang-dart&category=lang-go", []string{"dart-001", "go-001"}, nil, []string{"lang-dart", "lang-go"}},
		{"?category=lang-dart,domain-web", []string{"dart-001", "web-001"}, nil, []string{"lang-dart", "domain-web"}},
		{"?difficulty=hard", []string{"go-001"}, []string{"hard"}, nil},
		{"?difficulty=easy&category=lang-go,task-feature", []string{"dart-001"}, []string{"easy"}, []string{"lang-go", "task-feature"}},
		{"?difficulty=easy&difficulty=hard", all, nil, nil},
		{"?category=none", nil, nil, []string{}},
		{"?difficulty=none&category=lang-dart", nil, []string{}, []string{"lang-dart"}},
	} {
		page := get("/" + c.query)
		form := tagSection(t, page, `<form class="filter-bar"`, "</form>")
		for key, values := range map[string][]string{"difficulty": {"easy", "hard"}, "category": used} {
			var options, checked []string
			for _, m := range regexp.MustCompile(`name="`+key+`" value="([^"]+)"[^>]*?( checked)?>`).FindAllStringSubmatch(form, -1) {
				options = append(options, m[1])
				if m[2] != "" {
					checked = append(checked, m[1])
				}
			}
			if !reflect.DeepEqual(options, values) {
				t.Fatalf("%s: %s options: %v", c.query, key, options)
			}
			want := map[string][]string{"difficulty": c.difficulty, "category": c.category}[key]
			if want == nil {
				want = values
			}
			if len(want) == 0 {
				want = nil
			}
			if !reflect.DeepEqual(checked, want) {
				t.Fatalf("%s: %s checked %v, want %v", c.query, key, checked, want)
			}
		}
		for heading, first := range map[string]string{"Language": "lang-typescript", "Domain": "domain-web", "Task": "task-bugfix"} {
			if !strings.Contains(form, `<p class="filter-heading">`+heading+`</p><label class="filter-option"><input type="checkbox" name="category" value="`+first+`"`) {
				t.Fatalf("heading %s not before %s: %s", heading, first, form)
			}
		}
		filtered := len(c.shown) != len(all)
		if strings.Contains(form, `filter-reset filtered-out`) == filtered || strings.Contains(form, `mono filtered-out" data-filter-count`) == filtered {
			t.Fatalf("%s: reset and count shown only when filtered: %s", c.query, form)
		}
		if filtered && !strings.Contains(form, fmt.Sprintf(">%d of 3</span>", len(c.shown))) {
			t.Fatalf("%s: count: %s", c.query, form)
		}
		body := tagSection(t, page, `<table class="challenge-table">`, "</tbody>")
		for _, id := range all {
			row := body[:strings.Index(body, `href="/c/`+id+`"`)]
			row = row[strings.LastIndex(row, "<tr "):]
			if strings.Contains(row, ` class="filtered-out">`) == slices.Contains(c.shown, id) {
				t.Fatalf("%s: wrong visibility for %s: %s", c.query, id, row)
			}
		}
		if strings.Contains(body, `<tr class="empty filtered-out" data-filter-empty>`) != (len(c.shown) > 0) || !strings.Contains(body, "No challenges match this selection.") {
			t.Fatalf("%s: empty message: %s", c.query, body)
		}
	}
	home := get("/")
	if !strings.Contains(home, `<tr data-facets="difficulty:easy category:lang-dart category:domain-mobile category:task-feature">`) || !strings.Contains(home, `<tr data-facets="difficulty:hard category:lang-go category:domain-systems">`) {
		t.Fatal("rows lack their facets")
	}
	dartRow := tagSection(t, home, `<a class="strong-link" href="/c/dart-001">`, "</td>")
	if got := tagLinks(dartRow); !reflect.DeepEqual(got, []string{"lang-dart", "domain-mobile", "task-feature"}) {
		t.Fatalf("card chips not ordered links: %v", got)
	}
	if !strings.Contains(get("/?difficulty=easy&difficulty=medium&category=lang-dart"), `<span class="filter-summary active">Easy</span>`) {
		t.Fatal("summary of one checked value")
	}
	page := get("/c/dart-001")
	intro := tagSection(t, page, `class="challenge-intro"`, `class="challenge-details"`)
	if got := tagLinks(intro); !reflect.DeepEqual(got, []string{"lang-dart", "domain-mobile", "task-feature"}) {
		t.Fatalf("challenge chips not ordered links: %v", got)
	}
	for _, name := range []string{"Dart", "Mobile/UI", "Feature"} {
		if !strings.Contains(intro, ">"+name+"</a>") {
			t.Fatalf("display name missing: %s", name)
		}
	}
	if !strings.Contains(intro, `class="tag easy">easy</span>`) {
		t.Fatal("difficulty badge missing")
	}
	// Decode raw JSON to distinguish [] from null and a missing key.
	var catalog struct {
		Challenges []struct {
			ID   string          `json:"id"`
			Tags json.RawMessage `json:"tags"`
		} `json:"challenges"`
	}
	if _, err := db.Exec("DELETE FROM challenge_tags WHERE challenge_id='go-001'"); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(get("/api/challenges")), &catalog); err != nil || len(catalog.Challenges) != 3 {
		t.Fatalf("catalog: %+v %v", catalog, err)
	}
	want := map[string]string{"dart-001": `["lang-dart","domain-mobile","task-feature"]`, "web-001": `["lang-typescript","domain-web","task-bugfix"]`, "go-001": `[]`}
	for _, entry := range catalog.Challenges {
		if string(entry.Tags) != want[entry.ID] {
			t.Fatalf("catalog %s tags = %s", entry.ID, entry.Tags)
		}
	}
}

func TestChallengeTagsRepublish(t *testing.T) {
	c := config{dataDir: t.TempDir()}
	db, err := openDB(c.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	source := fixtureChallenge(t)
	build := func(context.Context, string, string, string) error { return nil }
	if _, err := publishChallenge(context.Background(), c, db, source, build); err != nil {
		t.Fatal(err)
	}
	var beforeHash, beforeBundle string
	if err := db.QueryRow("SELECT content_hash,bundle_sha256 FROM challenges WHERE id='abc-001'").Scan(&beforeHash, &beforeBundle); err != nil {
		t.Fatal(err)
	}
	want := []string{"lang-typescript", "domain-web"}
	if err := setChallengeTags(context.Background(), db, "abc-001", want, true, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if _, err := publishChallenge(context.Background(), c, db, source, build); err != nil {
		t.Fatal(err)
	}
	if got := storedTags(t, db, "abc-001"); !reflect.DeepEqual(got, want) {
		t.Fatalf("republish lost tags: %v", got)
	}
	var afterHash, afterBundle string
	if err := db.QueryRow("SELECT content_hash,bundle_sha256 FROM challenges WHERE id='abc-001'").Scan(&afterHash, &afterBundle); err != nil || beforeHash != afterHash || beforeBundle != afterBundle {
		t.Fatalf("tags changed frozen content or bundle: %v", err)
	}
	paths, err := releaseFiles(filepath.Join(c.dataDir, "challenges", "abc-001"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		b, err := os.ReadFile(filepath.Join(c.dataDir, "challenges", "abc-001", path))
		if err != nil || bytes.Contains(b, []byte("lang-typescript")) {
			t.Fatalf("tags leaked to frozen file %s: %v", path, err)
		}
	}
}

func TestChallengeTagsMigrationFrom014(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "modelpuddle.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TABLE schema_migrations(version TEXT PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if filepath.Base(name) > "014_run_model_bytes.sql" {
			continue
		}
		body, err := migrations.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(string(body)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("INSERT INTO schema_migrations(version) VALUES(?)", strings.TrimSuffix(filepath.Base(name), ".sql")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("INSERT INTO challenges(id,title,difficulty,description,content_hash,image,featured_model,harness_version,created_at) VALUES('old-001','Title','easy','Desc','unchanged','image','','v1',1)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("SELECT tag FROM challenge_tags"); err == nil {
		t.Fatal("fixture is not at 014")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := openDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	var digest string
	if err := upgraded.QueryRow("SELECT content_hash FROM challenges WHERE id='old-001'").Scan(&digest); err != nil || digest != "unchanged" {
		t.Fatalf("migration lost challenge: %s %v", digest, err)
	}
	if got := storedTags(t, upgraded, "old-001"); len(got) != 0 {
		t.Fatal("migration must leave existing challenges untagged")
	}
	if _, err := upgraded.Exec("INSERT INTO challenge_tags(challenge_id,tag) VALUES('old-001','lang-go')"); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		"INSERT INTO challenge_tags(challenge_id,tag) VALUES('old-001','lang-go')",
		"INSERT INTO challenge_tags(challenge_id,tag) VALUES('missing','lang-go')",
		"INSERT INTO challenge_tags(challenge_id,tag) VALUES('old-001',NULL)",
		"INSERT INTO challenge_tags(challenge_id,tag) VALUES(NULL,'lang-go')",
	} {
		if _, err := upgraded.Exec(query); err == nil {
			t.Fatalf("migration constraint missing: %s", query)
		}
	}
	var count int
	if err := upgraded.QueryRow("SELECT count(*) FROM schema_migrations WHERE version='015_challenge_tags'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("015 not recorded: %d %v", count, err)
	}
}

// Every tag can be linked by its ID and by its short name, so no two tags may share one.
func TestLinkedChallengeTag(t *testing.T) {
	for _, tag := range challengeTagVocabulary {
		_, short, found := strings.Cut(tag.ID, "-")
		if !found || linkedChallengeTag(tag.ID) != tag.ID || linkedChallengeTag(short) != tag.ID {
			t.Errorf("%s: by ID %q, as %q %q", tag.ID, linkedChallengeTag(tag.ID), short, linkedChallengeTag(short))
		}
	}
	for _, name := range []string{"", "banana", "task", "task-", "lang-rewrite"} {
		if got := linkedChallengeTag(name); got != "" {
			t.Errorf("%q names %q", name, got)
		}
	}
}
