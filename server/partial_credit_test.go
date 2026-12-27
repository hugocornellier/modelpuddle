package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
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

// partialOn sets the partial-credit setting for one test.
func partialOn(t *testing.T, value string) {
	t.Helper()
	if e := setBenchPartialCredit(value); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { benchPartialCredit = false })
}

// hidden sets a graded run's final hidden tests passed of total (nil: NULL).
func (env *benchEnv) hidden(id string, passed, total any) {
	env.t.Helper()
	if _, e := env.db.Exec("UPDATE runs SET hidden_passed=?,hidden_total=? WHERE id=?", passed, total, id); e != nil {
		env.t.Fatal(e)
	}
}

// storeBaselineOf stores a manual baseline for a test.
func (env *benchEnv) storeBaselineOf(id string, passed, total int) {
	env.t.Helper()
	if e := setBaseline(env.db, id, fmt.Sprint(passed), fmt.Sprint(total), true, &bytes.Buffer{}); e != nil {
		env.t.Fatal(e)
	}
}

// The setting is empty or 1; the formula is partialCreditMax times the share of the hidden
// tests beyond the baseline, 0 without a hidden result or baseline, or at or under the
// baseline; its most is under a repaired solve's credit.
func TestPartialCreditFormula(t *testing.T) {
	t.Cleanup(func() { benchPartialCredit = false })
	for _, bad := range []string{"0", "2", "true", "yes", "on", "0.5", " 1", "1 "} {
		if e := setBenchPartialCredit(bad); e == nil || !strings.Contains(e.Error(), "PUDDLE_BENCH_PARTIAL_CREDIT must be empty or 1") {
			t.Fatalf("%q: %v", bad, e)
		}
	}
	if e := setBenchPartialCredit("1"); e != nil || !benchPartialCredit || partialCreditShown() != "0.5" {
		t.Fatalf("on: %v %q", e, partialCreditShown())
	}
	if e := setBenchPartialCredit(""); e != nil || benchPartialCredit || partialCreditShown() != "" {
		t.Fatalf("off: %v %q", e, partialCreditShown())
	}
	n := func(v int64) sql.NullInt64 { return sql.NullInt64{Int64: v, Valid: true} }
	null := sql.NullInt64{}
	for _, c := range []struct {
		h, t, b sql.NullInt64
		want    float64
	}{
		{n(5), n(6), n(2), 0.375},
		{n(4), n(6), n(2), 0.25},
		{n(6), n(6), n(2), 0.5}, // every hidden test, so its public tests failed
		{n(3), n(6), n(0), 0.25},
		{n(2), n(6), n(2), 0},   // no more than the untouched repo
		{n(1), n(6), n(2), 0},   // fewer
		{n(6), n(6), n(6), 0},   // the untouched repo passes them all
		{n(5), n(6), null, 0},   // no baseline (or one for another total or version)
		{null, n(6), n(2), 0},   // no hidden result
		{n(5), null, n(2), 0},   // no hidden total
		{n(9), n(6), n(2), 0.5}, // a count above the total counts as the total
	} {
		if got := partialCredit(c.h, c.t, c.b); math.Abs(got-c.want) > 1e-12 {
			t.Errorf("h %v t %v b %v: %v, want %v", c.h, c.t, c.b, got, c.want)
		}
	}
	if partialCreditMax >= repairCredit {
		t.Fatal("a failed run can count as much as a repaired solve")
	}
	for credit, want := range map[float64]string{0.375: "0.38", 0.5: "0.5", 1.0 / 6: "0.17", 0.25: "0.25", 0.1: "0.1", 0.004: "under 0.01", 0.005: "0.01"} {
		if got := partialCreditText(credit); got != want {
			t.Errorf("%v shows %q, want %q", credit, got, want)
		}
	}
}

// partialBoard is qwen3:8b failing abc-001 three times and solving abc-002 three times, and
// gemma4:12b solving abc-001 once, failing it twice, and failing abc-002 three times, with a
// baseline of 2 of 6 on abc-001 and none on abc-002. It returns the runs by name.
func partialBoard(env *benchEnv) map[string]string {
	env.t.Helper()
	runs := map[string]string{}
	for seed := int64(1); seed <= 3; seed++ {
		s := fmt.Sprint(seed)
		runs["q1-"+s] = env.bench(env.alice, on031(benchOpts{patch: []byte(almostPatch), seed: seed, ms: 30000, endFields: quietMachine(true)}))
		runs["q2-"+s] = env.bench(env.alice, on031(benchOpts{challenge: "abc-002", patch: []byte(fixPatch), seed: seed, ms: 30000, endFields: quietMachine(true)}))
		patch := almostPatch
		if seed == 1 {
			patch = fixPatch
		}
		runs["g1-"+s] = env.bench(env.alice, on031(benchOpts{model: "gemma4:12b", patch: []byte(patch), seed: seed, ms: 20000, endFields: quietMachine(true)}))
		runs["g2-"+s] = env.bench(env.alice, on031(benchOpts{model: "gemma4:12b", challenge: "abc-002", patch: []byte(almostPatch), seed: seed, ms: 20000, endFields: quietMachine(true)}))
	}
	env.hidden(runs["q1-1"], 5, 6) // 0.5*3/4 = 0.375
	env.hidden(runs["q1-2"], 2, 6) // the baseline: 0
	env.hidden(runs["q1-3"], 6, 7) // another total: 0
	env.hidden(runs["g1-2"], nil, nil)
	env.hidden(runs["g1-3"], 4, 6) // 0.5*2/4 = 0.25
	return runs
}

// Off, stored baselines change nothing. On, a failed run's Score credit follows the formula
// (no baseline, another total, at the baseline, between, no hidden result), the overall board,
// the challenge's Benchmark board and /bench take it, and solving, times, compute and tokens
// stay as they were. Off again, everything is as before.
func TestPartialCreditScores(t *testing.T) {
	env := newBenchEnv(t)
	floor(t, "0.3.1-dev", "")
	partialBoard(env)
	none, offPages := env.overallOf(t), env.pagesOf()
	env.storeBaselineOf("abc-001", 2, 6)
	before := env.overallOf(t)
	if !reflect.DeepEqual(before, none) || before.Partials != nil {
		t.Fatal("off: a stored baseline changed the overall input")
	}
	samePages(t, "off with baselines", offPages, env.pagesOf())

	partialOn(t, "1")
	in := env.overallOf(t)
	want := map[string]map[string][]float64{"qwen3:8b": {"abc-001": {0.375}}, "gemma4:12b": {"abc-001": {0.25}}}
	if !reflect.DeepEqual(in.Partials, want) {
		t.Fatalf("on: partials %v, want %v", in.Partials, want)
	}
	if !reflect.DeepEqual(in.Counts, before.Counts) || !reflect.DeepEqual(in.SolvedCompute, before.SolvedCompute) || !reflect.DeepEqual(in.QuietMS, before.QuietMS) || !reflect.DeepEqual(in.Hidden, before.Hidden) || !reflect.DeepEqual(in.Boards, before.Boards) {
		t.Fatal("on: partial credit changed solving, times, compute, tokens or hidden tests")
	}
	wantBase := map[string][2]float64{"qwen3:8b": {50, 100 * (0.375/3 + 1) / 2}, "gemma4:12b": {100 * (1.0 / 3) / 2, 100 * (1.25 / 3) / 2}}
	for model, base := range wantBase {
		was, now := rowOf(t, before, model), rowOf(t, in, model)
		if got := was.Score / efficiencyFactor(was.Efficiency); math.Abs(got-base[0]) > 1e-9 {
			t.Errorf("off: %s base %v, want %v", model, got, base[0])
		}
		if got := now.Score / efficiencyFactor(now.Efficiency); math.Abs(got-base[1]) > 1e-9 {
			t.Errorf("on: %s base %v, want %v", model, got, base[1])
		}
		if now.Solved != was.Solved || now.Graded != was.Graded || now.Repaired != was.Repaired || now.RateText != was.RateText || now.SolveRate != was.SolveRate || now.TypicalTime != was.TypicalTime || now.TypicalCompute != was.TypicalCompute || now.Efficiency != was.Efficiency || now.Speed != was.Speed || now.Compute != was.Compute || now.HiddenShare != was.HiddenShare {
			t.Errorf("on: %s row changed beyond its score: %+v\nwas %+v", model, now, was)
		}
	}

	// The challenge's Benchmark board and /bench score a failed run's credit, and the solved
	// counts stay whole runs; a solve still beats the failed runs.
	for _, path := range []string{"/c/abc-001?preset=minimal", "/bench"} {
		offRows, onRows := benchRows(t, offPages[path]), benchRows(t, env.get(path))
		if len(offRows) == 0 || len(onRows) != len(offRows) {
			t.Fatalf("%s: %d rows off, %d on", path, len(offRows), len(onRows))
		}
		for _, model := range []string{"qwen3:8b", "gemma4:12b"} {
			if rateOf(onRows, model) != rateOf(offRows, model) {
				t.Errorf("%s: %s solved %q, was %q", path, model, rateOf(onRows, model), rateOf(offRows, model))
			}
		}
		score := func(rows []parsedRow, model string) float64 {
			for _, r := range rows {
				if r.model == model {
					v, _ := strconv.ParseFloat(r.score, 64)
					return v
				}
			}
			t.Fatalf("%s: no row for %s", path, model)
			return 0
		}
		if path == "/c/abc-001?preset=minimal" {
			// qwen3:8b: 0.375 of 3 runs, 12.5 less up to 10%; gemma4:12b: 1.25 of 3, 41.67 less up to 10%.
			if s := score(onRows, "qwen3:8b"); s < 11.25 || s > 12.5 || score(offRows, "qwen3:8b") != 0 {
				t.Errorf("%s: qwen3:8b scores %v (off %v)", path, s, score(offRows, "qwen3:8b"))
			}
			if s, was := score(onRows, "gemma4:12b"), score(offRows, "gemma4:12b"); s < 37.5 || s > 41.67 || s <= was {
				t.Errorf("%s: gemma4:12b scores %v (off %v)", path, s, was)
			}
			if onRows[0].model != "gemma4:12b" {
				t.Errorf("%s: %s leads, not the model with a solve", path, onRows[0].model)
			}
		} else if score(onRows, "qwen3:8b") <= score(offRows, "qwen3:8b") {
			t.Errorf("%s: qwen3:8b scores %v, off %v", path, score(onRows, "qwen3:8b"), score(offRows, "qwen3:8b"))
		}
	}
	if page := env.get("/model/qwen3:8b"); !strings.Contains(page, `<dt>Solved</dt><dd class="big">3/6</dd>`) {
		t.Error("on: the model page's solved count changed")
	}

	// A baseline on abc-002 gives gemma4:12b's failed runs there credit; a stale one does not.
	env.storeBaselineOf("abc-002", 4, 6) // the runs pass 5 of 6: 0.5*1/2 = 0.25 each
	if got := env.overallOf(t).Partials["gemma4:12b"]["abc-002"]; !reflect.DeepEqual(got, []float64{0.25, 0.25, 0.25}) {
		t.Fatalf("abc-002 partials %v", got)
	}
	env.db.Exec("UPDATE challenge_baselines SET content_hash='old' WHERE challenge_id='abc-002'")
	if got := env.overallOf(t).Partials["gemma4:12b"]["abc-002"]; got != nil {
		t.Fatalf("a baseline from an older version counted: %v", got)
	}
	benchPartialCredit = false
	if after := env.overallOf(t); !reflect.DeepEqual(after, before) {
		t.Fatal("off again: the overall input differs")
	}
	samePages(t, "off again", offPages, env.pagesOf())
}

// A failed run after the repair round counts its final hidden result, not its first try's.
func TestPartialCreditRepairedFailedRun(t *testing.T) {
	env := newRepairEnv(t)
	floor(t, "", "")
	stuck := env.repaired("stuck", 1, rejectPatch) // first try 4 of 6, the repair 2 of 6
	var h, a1 sql.NullInt64
	if e := env.db.QueryRow("SELECT hidden_passed,attempt1_hidden_passed FROM runs WHERE id=?", stuck).Scan(&h, &a1); e != nil || h.Int64 != 2 || a1.Int64 != 4 {
		t.Fatalf("hidden %v, first try %v: %v", h, a1, e)
	}
	env.storeBaselineOf("abc-001", 1, 6)
	partialOn(t, "1")
	in := env.overallOf(t)
	if got := in.Partials["stuck"]["abc-001"]; len(got) != 1 || math.Abs(got[0]-0.1) > 1e-12 { // 0.5*(2-1)/5, not 0.5*(4-1)/5
		t.Fatalf("partials %v, want [0.1]", got)
	}
	if x := rowOf(t, in, "stuck"); x.Solved != 0 || x.Repaired != 0 || math.Abs(x.Score/efficiencyFactor(x.Efficiency)-10) > 1e-9 {
		t.Fatalf("row: solved %d repaired %d score %v", x.Solved, x.Repaired, x.Score)
	}
	// The repair statistics still count it as a failed repair.
	if c := in.Counts["stuck"]["abc-001"]; c != (overallCount{1, 0, 0}) {
		t.Fatalf("counts %+v", c)
	}
}

// The bootstrap draws each failed run's own credit: the same input gives the same interval,
// the interval holds the score, a draw's mean is about the credit rate, and without partial
// credits the draws are as before.
func TestPartialCreditBootstrap(t *testing.T) {
	x := overallCount{6, 2, 1}
	partials := []float64{0.1, 0.375}
	rng, twin := rand.New(rand.NewPCG(1, 2)), rand.New(rand.NewPCG(1, 2))
	if a, b := resampledCredit(rng, x, nil), resampledRate(twin, x); a != b || rng.Uint64() != twin.Uint64() {
		t.Fatal("without partial credits the draws differ")
	}
	if got, want := creditRate(x, partials), (1+0.75+0.475)/6; math.Abs(got-want) > 1e-12 {
		t.Fatalf("credit rate %v, want %v", got, want)
	}
	sum := 0.0
	const draws = 20000
	for range draws {
		// A draw is the mean of 6 runs' credits, each 1, 0.75, 0.1, 0.375 or 0: a multiple
		// of 0.005/6 within 0 to 1.
		r := resampledCredit(rng, x, partials)
		if steps := r * 6 / 0.005; r < 0 || r > 1 || math.Abs(steps-math.Round(steps)) > 1e-6 {
			t.Fatalf("draw %v is not a mean of 6 credits", r)
		}
		sum += r
	}
	if mean := sum / draws; math.Abs(mean-creditRate(x, partials)) > 0.01 {
		t.Fatalf("mean draw %v, want about %v", mean, creditRate(x, partials))
	}
	// All failed and none with credit: nothing to draw, as before.
	if got := resampledCredit(rng, overallCount{3, 0, 0}, nil); got != 0 {
		t.Fatalf("no credit: %v", got)
	}
	if got := resampledCredit(rng, overallCount{3, 0, 0}, []float64{0.5, 0.5, 0.5}); got != 0.5 {
		t.Fatalf("three equal credits: %v", got)
	}

	// On a board: deterministic, the score inside the interval, and the cache tells partial
	// credits apart.
	env := newBenchEnv(t)
	floor(t, "0.3.1-dev", "")
	partialBoard(env)
	env.storeBaselineOf("abc-001", 2, 6)
	partialOn(t, "1")
	in := env.overallOf(t)
	factors := map[string]float64{}
	ranked := map[string]bool{}
	for _, row := range overallScores(in) {
		factors[row.Model], ranked[row.Model] = efficiencyFactor(row.Efficiency), row.Provisional == ""
		if row.Low > row.Score+1e-9 || row.High < row.Score-1e-9 {
			t.Errorf("%s: score %v outside %v to %v", row.Model, row.Score, row.Low, row.High)
		}
	}
	first := bootstrapCredits(in.Challenges, in.Counts, ranked, factors, in.Extra, in.Partials)
	second := bootstrapCredits(in.Challenges, in.Counts, ranked, factors, in.Extra, in.Partials)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("two bootstraps differ: %v %v", first, second)
	}
	plain := bootstrapCredits(in.Challenges, in.Counts, ranked, factors, in.Extra, nil)
	if !reflect.DeepEqual(plain, bootstrapScores(in.Challenges, in.Counts, ranked, factors, in.Extra)) {
		t.Fatal("without partial credits the bootstrap differs from bootstrapScores")
	}
	if first["qwen3:8b"] == plain["qwen3:8b"] {
		t.Fatalf("the partial credits did not move qwen3:8b's interval: %v", first["qwen3:8b"])
	}
	if cached := cachedBootstrapCredits(in.Challenges, in.Counts, ranked, factors, in.Extra, in.Partials); !reflect.DeepEqual(cached, first) {
		t.Fatal("the cache returned another input's bootstrap")
	}
	if cached := cachedBootstrapScores(in.Challenges, in.Counts, ranked, factors, in.Extra); !reflect.DeepEqual(cached, plain) {
		t.Fatal("the cache returned the partial-credit bootstrap without partial credits")
	}
}

// The effort picks' cache key takes the setting and the baselines only when on.
func TestPartialCreditEffortFingerprint(t *testing.T) {
	env := newBenchEnv(t)
	a := &app{c: env.c, db: env.db}
	key := func() string {
		t.Helper()
		k, _, e := a.effortFingerprint()
		if e != nil {
			t.Fatal(e)
		}
		return k
	}
	off := key()
	env.storeBaselineOf("abc-001", 2, 6)
	if key() != off {
		t.Fatal("off: a baseline changed the key")
	}
	partialOn(t, "1")
	on := key()
	if on == off || !strings.HasPrefix(on, off+"|partial|0.5|abc-001:2:6:") {
		t.Fatalf("on: %q (off %q)", on, off)
	}
	env.storeBaselineOf("abc-001", 3, 6)
	if key() == on {
		t.Fatal("on: a new baseline kept the key")
	}
	benchPartialCredit = false
	if key() != off {
		t.Fatal("off again: the key differs")
	}
}

// On, the run page of a counted failed run with partial credit says what it counts in the
// Score instead of "not ranked: the run did not pass", and changes nothing else; a failed run
// without credit and a solved run keep their pages. GET /api/runs/<id> gives a failed run its
// credit. Off, both are as before.
func TestPartialCreditRunPageAndAPI(t *testing.T) {
	env := newBenchEnv(t)
	floor(t, "0.3.1-dev", "")
	runs := partialBoard(env)
	env.storeBaselineOf("abc-001", 2, 6)
	const notPassed = `<dd><span class="muted">not ranked: the run did not pass</span></dd>`
	pages := []string{"q1-1", "q1-2", "q1-3", "g1-1", "g1-2", "g1-3", "g2-1"}
	off := map[string]string{}
	for _, name := range pages {
		off[name] = env.get("/r/" + runs[name])
	}
	credits := func() map[string]any {
		got := map[string]any{}
		for _, name := range pages {
			_, v := env.runAPI(env.alice, runs[name])
			got[name] = v["credit"]
		}
		return got
	}
	if got, want := credits(), map[string]any{"q1-1": 0.0, "q1-2": 0.0, "q1-3": 0.0, "g1-1": 1.0, "g1-2": 0.0, "g1-3": 0.0, "g2-1": 0.0}; !reflect.DeepEqual(got, want) {
		t.Fatalf("off: credits %v, want %v", got, want)
	}
	if !strings.Contains(off["q1-1"], notPassed) {
		t.Fatal("off: the failed run's page lacks its rank line")
	}

	partialOn(t, "1")
	lines := map[string]string{"q1-1": "not solved; counts 0.38 in the Score (partial credit)", "g1-3": "not solved; counts 0.25 in the Score (partial credit)"}
	for _, name := range pages {
		page := env.get("/r/" + runs[name])
		want := off[name]
		if line, ok := lines[name]; ok {
			want = strings.Replace(want, notPassed, `<dd><span class="muted">`+line+`</span></dd>`, 1)
			if want == off[name] {
				t.Fatalf("%s: no rank line to replace", name)
			}
		}
		if page != want {
			t.Errorf("on: %s's page differs beyond its rank line", name)
		}
		if strings.Contains(page, "\u2014") {
			t.Errorf("on: %s's page has an em dash", name)
		}
	}
	if got, want := credits(), map[string]any{"q1-1": 0.375, "q1-2": 0.0, "q1-3": 0.0, "g1-1": 1.0, "g1-2": 0.0, "g1-3": 0.25, "g2-1": 0.0}; !reflect.DeepEqual(got, want) {
		t.Fatalf("on: credits %v, want %v", got, want)
	}

	benchPartialCredit = false
	for _, name := range pages {
		if env.get("/r/"+runs[name]) != off[name] {
			t.Errorf("off again: %s's page differs", name)
		}
	}
}

// /api/rounds names the setting as partial_credit (the most a failed run counts) only when
// on, with the rounds off and on; off, the reply is as before.
func TestPartialCreditRoundsField(t *testing.T) {
	env := newBenchEnv(t)
	maxSeed(t, "3")
	check := func(what string) {
		t.Helper()
		off := env.get("/api/rounds")
		if strings.Contains(off, "partial_credit") || !strings.Contains(off, `"max_seed":3,"time_all_seeds":false}`) && !strings.Contains(off, `"max_seed":3,"min_models":1`) {
			t.Fatalf("%s off: %s", what, off)
		}
		partialOn(t, "1")
		var v map[string]any
		on := env.get("/api/rounds")
		if e := json.Unmarshal([]byte(on), &v); e != nil || v["partial_credit"] != 0.5 || v["max_seed"] != 3.0 {
			t.Fatalf("%s on: %v %s", what, e, on)
		}
		delete(v, "partial_credit")
		var was map[string]any
		json.Unmarshal([]byte(off), &was)
		if !reflect.DeepEqual(v, was) {
			t.Fatalf("%s on: more than partial_credit changed:\n%s\nwas\n%s", what, on, off)
		}
		benchPartialCredit = false
		if again := env.get("/api/rounds"); again != off {
			t.Fatalf("%s off again: %s", what, again)
		}
	}
	check("rounds off")
	v2Rounds(t, "abc-001", "", "")
	check("rounds on")
}

// On, the scoring texts (the score tooltips, the About page, the board's help and the
// profile's score summary) say an unsolved run counts up to 0.5 by the hidden tests it passes
// beyond the untouched code; off, they are as before.
func TestPartialCreditTexts(t *testing.T) {
	env := newBenchEnv(t)
	floor(t, "0.3.1-dev", "")
	partialBoard(env)
	paths := []string{"/about", "/", "/leaderboard", "/bench", "/c/abc-001?preset=minimal", "/model/qwen3:8b"}
	off := map[string]string{}
	for _, path := range paths {
		off[path] = env.get(path)
	}
	const words = "by the share of hidden tests it passes beyond those the untouched code passes"
	for path, page := range off {
		if strings.Contains(page, "untouched code") {
			t.Fatalf("off: %s mentions partial credit", path)
		}
	}
	summary := overallRow{Graded: 6, ScoreText: "50.00", IntervalText: "40.00 to 60.00"}
	offSummary := summary.ScoreSummary()

	partialOn(t, "1")
	about := env.get("/about")
	for _, want := range []string{
		`A task solved on the first try counts 1, solved after the one <a href="#repair">repair</a> counts 0.75, and not solved up to 0.5, ` + words + ` (the run still counts as not solved everywhere else).`,
		"In the Score, a task solved on the first try counts 1, solved after the one repair counts 0.75, and still failing counts up to 0.5, " + words + ".",
		"the share of its runs solved (a solve after the repair counts 0.75; an unsolved run up to 0.5, " + words + ")",
	} {
		if !strings.Contains(about, want) {
			t.Errorf("on: /about lacks %q", want)
		}
	}
	meaning := "a solve after the repair round counts 0.75; an unsolved run up to 0.5, " + words + ")"
	for _, path := range []string{"/", "/leaderboard"} {
		page := env.get(path)
		if !strings.Contains(page, "solved after the one repair counts 0.75. A task not solved counts up to 0.5, "+words+". It is still a failed run everywhere else.</p>") {
			t.Errorf("on: %s's scoring help lacks the partial credit", path)
		}
		if !strings.Contains(page, meaning) {
			t.Errorf("on: %s's score tooltip lacks the partial credit", path)
		}
	}
	if !strings.Contains(env.get("/bench"), `<th title="solve rate (per-challenge average, each challenge weighs the same; `+meaning) {
		t.Error("on: /bench's score tooltip lacks the partial credit")
	}
	if !strings.Contains(env.get("/c/abc-001?preset=minimal"), "solve rate on this challenge ("+meaning) {
		t.Error("on: the challenge board's score tooltip lacks the partial credit")
	}
	if got := summary.ScoreSummary(); got != offSummary+" An unsolved run counts up to 0.5, "+words+"." {
		t.Errorf("on: score summary %q", got)
	}
	for _, path := range paths {
		if strings.Contains(env.get(path), "\u2014") {
			t.Errorf("on: %s has an em dash", path)
		}
	}

	benchPartialCredit = false
	for _, path := range paths {
		if env.get(path) != off[path] {
			t.Errorf("off again: %s differs", path)
		}
	}
	if summary.ScoreSummary() != offSummary || withPartialCredit(scoreMeaning) != scoreMeaning {
		t.Error("off again: the texts differ")
	}
}
