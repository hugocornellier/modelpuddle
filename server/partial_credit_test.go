package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// fakeBaselines is a baselineGrader with a fixed result (or error) per challenge, which
// records the challenges it graded.
type fakeBaselines struct {
	results map[string]gradingResult
	errs    map[string]error
	graded  []string
}

func (f *fakeBaselines) grade(_ context.Context, target gradingTarget) (gradingResult, error) {
	id := filepath.Base(target.dir)
	f.graded = append(f.graded, id)
	if e := f.errs[id]; e != nil {
		return gradingResult{}, e
	}
	return f.results[id], nil
}

// dbDigest is every table's rows but challenge_baselines', to show a command changed nothing
// else.
func dbDigest(t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, e := db.Query("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name<>'challenge_baselines' ORDER BY name")
	if e != nil {
		t.Fatal(e)
	}
	var tables []string
	for rows.Next() {
		var name string
		rows.Scan(&name)
		tables = append(tables, name)
	}
	rows.Close()
	var out strings.Builder
	for _, table := range tables {
		r, e := db.Query("SELECT * FROM " + table + " ORDER BY 1")
		if e != nil {
			t.Fatal(e)
		}
		columns, _ := r.Columns()
		for r.Next() {
			values := make([]any, len(columns))
			pointers := make([]any, len(columns))
			for i := range values {
				pointers[i] = &values[i]
			}
			if e = r.Scan(pointers...); e != nil {
				t.Fatal(e)
			}
			fmt.Fprintf(&out, "%s %v\n", table, values)
		}
		r.Close()
	}
	return out.String()
}

// baselineOf is the stored baseline row of a challenge, or "none".
func baselineOf(t *testing.T, db *sql.DB, id string) string {
	t.Helper()
	var passed, total int
	var digest, source, current string
	e := db.QueryRow("SELECT b.hidden_passed,b.hidden_total,b.content_hash,b.source,c.content_hash FROM challenge_baselines b JOIN challenges c ON c.id=b.challenge_id WHERE b.challenge_id=?", id).Scan(&passed, &total, &digest, &source, &current)
	if e == sql.ErrNoRows {
		return "none"
	} else if e != nil {
		t.Fatal(e)
	}
	if digest != current {
		return fmt.Sprintf("%d/%d %s old", passed, total, source)
	}
	return fmt.Sprintf("%d/%d %s", passed, total, source)
}

// Migration 033 adds challenge_baselines to a database at 032 and keeps its rows; a baseline
// is checked (0 <= passed <= total, total > 0, a known source) and goes with its challenge.
func TestChallengeBaselinesMigration(t *testing.T) {
	dir := t.TempDir()
	raw, e := sql.Open("sqlite", filepath.Join(dir, "modelpuddle.sqlite"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = raw.Exec("CREATE TABLE schema_migrations (version TEXT PRIMARY KEY)"); e != nil {
		t.Fatal(e)
	}
	files, _ := fs.Glob(migrations, "migrations/*.sql")
	for _, name := range files {
		version := strings.TrimSuffix(filepath.Base(name), ".sql")
		if version >= "033" {
			continue
		}
		body, _ := migrations.ReadFile(name)
		if _, e = raw.Exec(string(body)); e != nil {
			t.Fatalf("%s: %v", version, e)
		}
		raw.Exec("INSERT INTO schema_migrations(version) VALUES(?)", version)
	}
	if _, e = raw.Exec("INSERT INTO challenges(id,title,difficulty,description,content_hash,image,featured_model,harness_version,created_at) VALUES('abc-001','T','easy','D','h','i','m','0.1.0-dev',1)"); e != nil {
		t.Fatal(e)
	}
	raw.Close()
	db, e := openDB(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	var version string
	if e = db.QueryRow("SELECT version FROM schema_migrations WHERE version LIKE '033%'").Scan(&version); e != nil || version != "033_challenge_baselines" {
		t.Fatalf("033: %q %v", version, e)
	}
	var title string
	if e = db.QueryRow("SELECT title FROM challenges WHERE id='abc-001'").Scan(&title); e != nil || title != "T" {
		t.Fatalf("challenge kept: %q %v", title, e)
	}
	insert := "INSERT INTO challenge_baselines(challenge_id,hidden_passed,hidden_total,content_hash,source,measured_at) VALUES(?,?,?,?,?,1)"
	for _, bad := range [][]any{{"abc-001", -1, 6, "h", "measured"}, {"abc-001", 7, 6, "h", "measured"}, {"abc-001", 0, 0, "h", "measured"}, {"abc-001", 2, 6, "h", "guessed"}, {"zzz-001", 2, 6, "h", "measured"}} {
		if _, e = db.Exec(insert, bad...); e == nil {
			t.Fatalf("%v stored", bad)
		}
	}
	if _, e = db.Exec(insert, "abc-001", 2, 6, "h", "manual"); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(insert, "abc-001", 3, 6, "h", "manual"); e == nil {
		t.Fatal("two baselines for one challenge")
	}
	if baselineOf(t, db, "abc-001") != "2/6 manual" {
		t.Fatalf("stored: %s", baselineOf(t, db, "abc-001"))
	}
	if _, e = db.Exec("DELETE FROM challenges WHERE id='abc-001'"); e != nil {
		t.Fatal(e)
	}
	var n int
	if db.QueryRow("SELECT count(*) FROM challenge_baselines").Scan(&n); n != 0 {
		t.Fatalf("%d baselines left after the challenge went", n)
	}
	// Opening again applies nothing twice.
	db.Close()
	if db, e = openDB(dir); e != nil {
		t.Fatal(e)
	}
	db.Close()
}

// admin measure-baselines grades each untouched repo with the checked target, prints one line
// per challenge, stores nothing without --yes, stores and re-stores with it, and changes no
// other table.
func TestMeasureBaselinesStoresAndRestores(t *testing.T) {
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{patch: []byte(almostPatch), model: "m", seed: 1})
	before := dbDigest(t, env.db)
	f := &fakeBaselines{results: map[string]gradingResult{"abc-001": {1, 3, 2, 6, 0}, "abc-002": {0, 3, 4, 6, 1}}}
	run := func(ids []string, apply bool) (string, error) {
		t.Helper()
		var out bytes.Buffer
		e := measureBaselines(context.Background(), env.c, env.db, ids, apply, &out, f.grade)
		return out.String(), e
	}

	out, e := run(nil, false)
	want := "abc-001: untouched repo passes 2 of 6 hidden tests (public 1 of 3); dry run, --yes stores it\n" +
		"abc-002: untouched repo passes 4 of 6 hidden tests (public 0 of 3); 1 test file loaded no tests; dry run, --yes stores it\n"
	if e != nil || out != want {
		t.Fatalf("dry run: %v\n%s", e, out)
	}
	if baselineOf(t, env.db, "abc-001") != "none" || baselineOf(t, env.db, "abc-002") != "none" {
		t.Fatal("a dry run stored a baseline")
	}
	if out, e = run(nil, true); e != nil || out != strings.ReplaceAll(want, "dry run, --yes stores it", "stored") {
		t.Fatalf("--yes: %v\n%s", e, out)
	}
	if baselineOf(t, env.db, "abc-001") != "2/6 measured" || baselineOf(t, env.db, "abc-002") != "4/6 measured" {
		t.Fatalf("stored %s, %s", baselineOf(t, env.db, "abc-001"), baselineOf(t, env.db, "abc-002"))
	}

	// A rerun measures again and replaces the row; the same result says nothing more.
	f.results["abc-001"] = gradingResult{1, 3, 3, 6, 0}
	if out, e = run(nil, true); e != nil || !strings.HasPrefix(out, "abc-001: untouched repo passes 3 of 6 hidden tests (public 1 of 3); was 2 of 6; stored\nabc-002: untouched repo passes 4 of 6 hidden tests (public 0 of 3); 1 test file loaded no tests; stored\n") {
		t.Fatalf("rerun: %v\n%s", e, out)
	}
	if baselineOf(t, env.db, "abc-001") != "3/6 measured" {
		t.Fatalf("re-stored %s", baselineOf(t, env.db, "abc-001"))
	}

	// One named challenge; a baseline from an older version is replaced and says so; runs
	// graded against another total are counted.
	env.db.Exec("UPDATE challenge_baselines SET content_hash='old' WHERE challenge_id='abc-001'")
	env.db.Exec("UPDATE runs SET hidden_total=7")
	f.graded = nil
	if out, e = run([]string{"abc-001"}, true); e != nil || out != "abc-001: untouched repo passes 3 of 6 hidden tests (public 1 of 3); was 3 of 6 on an older version; 1 graded run has another hidden total (7), so it gets no partial credit; stored\n" || strings.Join(f.graded, ",") != "abc-001" {
		t.Fatalf("one challenge: %v %v\n%s", e, f.graded, out)
	}
	env.db.Exec("UPDATE runs SET hidden_total=6")
	if baselineOf(t, env.db, "abc-001") != "3/6 measured" {
		t.Fatalf("after an older version: %s", baselineOf(t, env.db, "abc-001"))
	}

	// A challenge that cannot be measured keeps its baseline, the others are still stored,
	// and the command fails.
	f.errs = map[string]error{"abc-001": errors.New("docker is not running")}
	f.results["abc-002"] = gradingResult{0, 3, 5, 6, 0}
	if out, e = run(nil, true); e == nil || e.Error() != "1 of 2 challenges not measured" || !strings.HasPrefix(out, "abc-001: not measured: docker is not running\nabc-002: untouched repo passes 5 of 6") {
		t.Fatalf("a grade error: %v\n%s", e, out)
	}
	if baselineOf(t, env.db, "abc-001") != "3/6 measured" || baselineOf(t, env.db, "abc-002") != "5/6 measured" {
		t.Fatalf("after a grade error: %s, %s", baselineOf(t, env.db, "abc-001"), baselineOf(t, env.db, "abc-002"))
	}
	f.errs = nil
	f.results["abc-002"] = gradingResult{0, 0, 0, 0, 2}
	if out, e = run([]string{"abc-002"}, true); e == nil || out != "abc-002: not measured: the hidden tests reported no tests\n" || baselineOf(t, env.db, "abc-002") != "5/6 measured" {
		t.Fatalf("no tests: %v\n%s", e, out)
	}
	// The grader's own checks come first: a tampered challenge is not graded.
	env.db.Exec("UPDATE challenges SET image='other' WHERE id='abc-002'")
	f.graded = nil
	if out, e = run([]string{"abc-002"}, true); e == nil || !strings.HasPrefix(out, "abc-002: not measured: image_tampered: ") || len(f.graded) != 0 {
		t.Fatalf("tampered: %v %v\n%s", e, f.graded, out)
	}
	env.db.Exec("UPDATE challenges SET image='modelpuddle-challenge-abc-002:'||substr(content_hash,1,16) WHERE id='abc-002'")
	if out, e = run([]string{"zzz-009"}, true); e == nil || !strings.HasPrefix(out, "zzz-009: not measured: invalid_job: ") {
		t.Fatalf("unknown challenge: %v\n%s", e, out)
	}
	if _, e = run([]string{"../x"}, true); e == nil {
		t.Fatal("a bad id was accepted")
	}
	if after := dbDigest(t, env.db); after != before {
		t.Fatalf("another table changed:\n%s\nwas\n%s", after, before)
	}
}

// admin set-baseline checks its numbers and the challenge, stores a manual baseline only with
// --yes, replaces one; admin baselines lists each challenge's and whether it counts.
func TestSetBaselineAndList(t *testing.T) {
	env := newBenchEnv(t)
	before := dbDigest(t, env.db)
	set := func(id, passed, total string, apply bool) (string, error) {
		t.Helper()
		var out bytes.Buffer
		e := setBaseline(env.db, id, passed, total, apply, &out)
		return out.String(), e
	}
	list := func() string {
		t.Helper()
		var out bytes.Buffer
		if e := listBaselines(env.db, &out); e != nil {
			t.Fatal(e)
		}
		return regexp.MustCompile(`\d{4}-\d{2}-\d{2}`).ReplaceAllString(out.String(), "DATE")
	}
	for _, bad := range [][2]string{{"-1", "6"}, {"7", "6"}, {"0", "0"}, {"x", "6"}, {"2", ""}, {"2.5", "6"}} {
		if _, e := set("abc-001", bad[0], bad[1], true); e == nil || !strings.Contains(e.Error(), "the baseline must be 0 <= passed <= total and total > 0") {
			t.Fatalf("%v: %v", bad, e)
		}
	}
	if _, e := set("zzz-001", "2", "6", true); e == nil || e.Error() != "challenge zzz-001 is not published" {
		t.Fatalf("unknown challenge: %v", e)
	}
	if _, e := set("../x", "2", "6", true); e == nil {
		t.Fatal("a bad id was accepted")
	}
	if list() != "abc-001: no baseline\nabc-002: no baseline\n" {
		t.Fatalf("empty list:\n%s", list())
	}
	if out, e := set("abc-001", "2", "6", false); e != nil || out != "abc-001: baseline 2 of 6 hidden tests, set by hand; dry run, --yes stores it\n" || baselineOf(t, env.db, "abc-001") != "none" {
		t.Fatalf("dry run: %v %q", e, out)
	}
	if out, e := set("abc-001", "2", "6", true); e != nil || out != "abc-001: baseline 2 of 6 hidden tests, set by hand; stored\n" || baselineOf(t, env.db, "abc-001") != "2/6 manual" {
		t.Fatalf("set: %v %q", e, out)
	}
	if out, e := set("abc-001", "0", "6", true); e != nil || out != "abc-001: baseline 0 of 6 hidden tests, set by hand; was 2 of 6; stored\n" || baselineOf(t, env.db, "abc-001") != "0/6 manual" {
		t.Fatalf("reset: %v %q", e, out)
	}
	if list() != "abc-001: 0 of 6 hidden tests (manual DATE); counts\nabc-002: no baseline\n" {
		t.Fatalf("list:\n%s", list())
	}
	env.db.Exec("UPDATE challenge_baselines SET content_hash='old'")
	if list() != "abc-001: 0 of 6 hidden tests (manual DATE); does not count: measured on an older version\nabc-002: no baseline\n" {
		t.Fatalf("list after a new version:\n%s", list())
	}
	// Through the admin command, with its usage checks.
	for _, args := range [][]string{{"admin", "set-baseline", "abc-001", "2"}, {"admin", "set-baseline", "abc-001", "2", "6", "--no"}, {"admin", "baselines", "abc-001"}} {
		if e := adminCommand(context.Background(), env.c, env.db, args); e == nil || !strings.HasPrefix(e.Error(), "usage: ") {
			t.Fatalf("%v: %v", args, e)
		}
	}
	if e := adminCommand(context.Background(), env.c, env.db, []string{"admin", "set-baseline", "abc-002", "1", "6", "--yes"}); e != nil || baselineOf(t, env.db, "abc-002") != "1/6 manual" {
		t.Fatalf("admin set-baseline: %v %s", e, baselineOf(t, env.db, "abc-002"))
	}
	if after := dbDigest(t, env.db); after != before {
		t.Fatalf("another table changed:\n%s\nwas\n%s", after, before)
	}
}
