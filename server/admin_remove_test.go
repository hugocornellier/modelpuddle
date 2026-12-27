package main

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// removeCommands is a fake Docker: image ls answers with the images still listed, rmi drops one.
type removeCommands struct {
	images []string
	calls  [][]string
	docker bool
}

func (r *removeCommands) LookPath(name string) error {
	if name == "docker" && r.docker {
		return nil
	}
	return os.ErrNotExist
}

func (r *removeCommands) Run(_ context.Context, name string, args []string, _ io.Reader, stdout, _ io.Writer) error {
	r.calls = append(r.calls, append([]string{name}, args...))
	switch {
	case name == "docker" && len(args) == 5 && args[0] == "image" && args[1] == "ls":
		for _, image := range r.images {
			if strings.HasPrefix(image, args[4]+":") {
				fmt.Fprintln(stdout, image)
			}
		}
	case name == "docker" && len(args) == 2 && args[0] == "rmi":
		if !slices.Contains(r.images, args[1]) {
			return fmt.Errorf("no such image %s", args[1])
		}
		r.images = slices.DeleteFunc(r.images, func(s string) bool { return s == args[1] })
	default:
		return fmt.Errorf("unexpected command %s %v", name, args)
	}
	return nil
}

type removeFixture struct {
	t   *testing.T
	c   config
	db  *sql.DB
	n   int
	ids map[string][]string // challenge -> run ids
}

func newRemoveFixture(t *testing.T, challenges ...string) *removeFixture {
	t.Helper()
	f := &removeFixture{t: t, c: config{dataDir: t.TempDir()}, ids: map[string][]string{}}
	db, err := openDB(f.c.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	f.db = db
	f.exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('user','sub','private@example.test','Player',1)")
	for _, id := range challenges {
		f.exec("INSERT INTO challenges(id,title,difficulty,description,content_hash,image,featured_model,harness_version,created_at) VALUES(?,?,'easy','Desc','hash',?,'model','v1',1)", id, "Fix "+id, "modelpuddle-challenge-"+id+":0123456789abcdef")
		f.exec("INSERT INTO challenge_tags(challenge_id,tag) VALUES(?,'lang-go')", id)
		f.file("challenges/"+id+"/challenge.yaml", "id: "+id+"\n")
		f.file("import/"+id+"/challenge.yaml", "id: "+id+"\n")
		f.file("bundles/"+id+"-0123456789abcdef.tar.gz", "bundle")
	}
	return f
}

func (f *removeFixture) exec(query string, args ...any) {
	f.t.Helper()
	if _, err := f.db.Exec(query, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *removeFixture) file(rel, content string) {
	f.t.Helper()
	p := filepath.Join(f.c.dataDir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

// runs adds n runs of challenge with status, each with a run directory holding a trace.
func (f *removeFixture) runs(challenge, status string, n int) {
	f.t.Helper()
	for i := 0; i < n; i++ {
		f.n++
		id := fmt.Sprintf("run%021d", f.n)
		f.exec("INSERT INTO runs(id,challenge_id,user_id,status,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at,track,repair_state) VALUES(?,?,'user',?,60,40,100,0,'model','Q4','digest','v1',?,'benchmark','')", id, challenge, status, int64(f.n))
		f.file("runs/"+id+"/trace.jsonl", "{}\n")
		f.ids[challenge] = append(f.ids[challenge], id)
	}
}

func (f *removeFixture) exists(rel string) bool {
	_, err := os.Lstat(filepath.Join(f.c.dataDir, rel))
	return err == nil
}

// snapshot is every row of the tables that hold challenge data, for the challenges in keep,
// plus every row of every other table, as text.
func (f *removeFixture) snapshot(keep ...string) string {
	f.t.Helper()
	var b strings.Builder
	dump := func(query string, args ...any) {
		rows, err := f.db.Query(query, args...)
		if err != nil {
			f.t.Fatal(err)
		}
		defer rows.Close()
		cols, _ := rows.Columns()
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				f.t.Fatal(err)
			}
			fmt.Fprintf(&b, "%q\n", vals)
		}
	}
	for _, id := range keep {
		dump("SELECT * FROM challenges WHERE id=?", id)
		dump("SELECT * FROM runs WHERE challenge_id=? ORDER BY id", id)
		dump("SELECT * FROM challenge_tags WHERE challenge_id=? ORDER BY tag", id)
	}
	dump("SELECT * FROM users ORDER BY id")
	dump("SELECT * FROM challenge_aliases WHERE old_id NOT IN ('gone-001','gone-002') AND new_id NOT IN ('gone-001','gone-002') ORDER BY old_id")
	return b.String()
}

func (f *removeFixture) count(query string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.db.QueryRow(query, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// remove-challenges deletes every row and file of the named challenges, prints the plan, and
// leaves every other challenge's rows and files as they were. A dry run changes nothing and a
// second run deletes nothing.
func TestRemoveChallengesDeletesOnlyTheNamed(t *testing.T) {
	f := newRemoveFixture(t, "gone-001", "gone-002", "keep-001", "gone-0010")
	f.runs("gone-001", "passed", 2)
	f.runs("gone-001", "failed", 3)
	f.runs("gone-002", "failed", 1)
	f.runs("keep-001", "passed", 4)
	f.runs("gone-0010", "failed", 1) // a prefix match must not count
	f.exec("INSERT INTO challenge_aliases(old_id,new_id,renamed_at) VALUES('old-001','gone-001',1),('gone-002','keep-001',2),('older-001','keep-001',3)")
	f.exec("INSERT INTO challenge_tags(challenge_id,tag) VALUES('gone-001','lang-dart')")
	f.file("import/gone-002-runner/x", "runner")
	f.file("bundles/gone-001-fedcba9876543210.tar.gz", "older bundle")
	f.file("bundles/gone-001-notahash.tar.gz", "not a bundle name")
	docker := &removeCommands{docker: true, images: []string{"modelpuddle-challenge-gone-001:0123456789abcdef", "modelpuddle-challenge-gone-001:1111111111111111", "modelpuddle-challenge-gone-002:0123456789abcdef", "modelpuddle-challenge-keep-001:0123456789abcdef", "modelpuddle-challenge-gone-0010:0123456789abcdef"}}
	keep := []string{"keep-001", "gone-0010"}
	before := f.snapshot(keep...)
	all := f.count("SELECT count(*) FROM runs")

	var out strings.Builder
	if err := removeChallenges(context.Background(), f.c, f.db, []string{"gone-001", "gone-002"}, false, &out, docker); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Before: 4 published challenges; runs on the named challenges 6, on every other challenge 5\n",
		"Challenge gone-001 \"Fix gone-001\": published\n  runs: 5 (passed 2, failed 3, rejected 0, queued 0)\n  rows: runs 5, challenge_tags 2, challenge_aliases 1, challenges 1\n  run directories: 5 of 5 runs\n  folders and bundles: 4\n    challenges/gone-001\n    bundles/gone-001-0123456789abcdef.tar.gz\n    bundles/gone-001-fedcba9876543210.tar.gz\n    import/gone-001\n  images: 2\n    modelpuddle-challenge-gone-001:0123456789abcdef\n    modelpuddle-challenge-gone-001:1111111111111111\n",
		"Challenge gone-002 \"Fix gone-002\": published\n  runs: 1 (passed 0, failed 1, rejected 0, queued 0)\n  rows: runs 1, challenge_tags 1, challenge_aliases 1, challenges 1\n  run directories: 1 of 1 runs\n  folders and bundles: 4\n    challenges/gone-002\n    bundles/gone-002-0123456789abcdef.tar.gz\n    import/gone-002\n    import/gone-002-runner\n  images: 1\n",
		"Total: 6 runs, 6 run directories, 2 challenge rows, 3 tags, 2 aliases, 8 other folders and bundles, 3 images\n",
		"Dry run: no changes. Add --yes to delete.\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("dry run output lacks %q:\n%s", want, out.String())
		}
	}
	if f.count("SELECT count(*) FROM runs") != all || f.count("SELECT count(*) FROM challenges") != 4 || !f.exists("runs/"+f.ids["gone-001"][0]) || !f.exists("challenges/gone-001") || len(docker.images) != 5 {
		t.Fatal("the dry run changed something")
	}
	for _, call := range docker.calls {
		if call[1] == "rmi" {
			t.Fatalf("the dry run removed an image: %v", call)
		}
	}

	out.Reset()
	if err := removeChallenges(context.Background(), f.c, f.db, []string{"gone-001", "gone-002"}, true, &out, docker); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Deleted 6 runs, 6 run directories, 2 challenge rows, 3 tags, 2 aliases, 8 other folders and bundles, 3 images.\nAfter: 2 published challenges; runs on the named challenges 0, on every other challenge 5\n") {
		t.Fatalf("output:\n%s", out.String())
	}
	if after := f.snapshot(keep...); after != before {
		t.Fatalf("other challenges changed:\nbefore\n%s\nafter\n%s", before, after)
	}
	for _, id := range []string{"gone-001", "gone-002"} {
		if n := f.count("SELECT (SELECT count(*) FROM runs WHERE challenge_id=?)+(SELECT count(*) FROM challenge_tags WHERE challenge_id=?)+(SELECT count(*) FROM challenge_aliases WHERE old_id=? OR new_id=?)+(SELECT count(*) FROM challenges WHERE id=?)", id, id, id, id, id); n != 0 {
			t.Fatalf("%s has %d rows left", id, n)
		}
		for _, run := range f.ids[id] {
			if f.exists("runs/" + run) {
				t.Fatalf("run directory %s is left", run)
			}
		}
	}
	for _, gone := range []string{"challenges/gone-001", "challenges/gone-002", "import/gone-001", "import/gone-002", "import/gone-002-runner", "bundles/gone-001-0123456789abcdef.tar.gz", "bundles/gone-001-fedcba9876543210.tar.gz", "bundles/gone-002-0123456789abcdef.tar.gz"} {
		if f.exists(gone) {
			t.Fatalf("%s is left", gone)
		}
	}
	for _, kept := range []string{"challenges/keep-001", "import/keep-001", "bundles/keep-001-0123456789abcdef.tar.gz", "challenges/gone-0010", "import/gone-0010", "bundles/gone-0010-0123456789abcdef.tar.gz", "bundles/gone-001-notahash.tar.gz", "runs/" + f.ids["keep-001"][0], "runs/" + f.ids["gone-0010"][0]} {
		if !f.exists(kept) {
			t.Fatalf("%s was removed", kept)
		}
	}
	if !slices.Equal(docker.images, []string{"modelpuddle-challenge-keep-001:0123456789abcdef", "modelpuddle-challenge-gone-0010:0123456789abcdef"}) {
		t.Fatalf("images left: %v", docker.images)
	}
	if n := f.count("SELECT count(*) FROM removed_challenges WHERE id IN ('gone-001','gone-002') AND runs IN (5,1) AND image LIKE 'modelpuddle-challenge-gone-00_:0123456789abcdef'"); n != 2 {
		t.Fatalf("removed_challenges has %d rows", n)
	}
	if n := f.count("SELECT count(*) FROM pragma_foreign_key_check"); n != 0 {
		t.Fatalf("%d foreign key problems", n)
	}

	out.Reset()
	calls := len(docker.calls)
	if err := removeChallenges(context.Background(), f.c, f.db, []string{"gone-001", "gone-002"}, true, &out, docker); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Challenge gone-001 \"Fix gone-001\": already removed ") || !strings.Contains(out.String(), "Deleted 0 runs, 0 run directories, 0 challenge rows, 0 tags, 0 aliases, 0 other folders and bundles, 0 images.\n") {
		t.Fatalf("second run output:\n%s", out.String())
	}
	for _, call := range docker.calls[calls:] {
		if call[1] == "rmi" {
			t.Fatalf("the second run removed an image: %v", call)
		}
	}
	if after := f.snapshot(keep...); after != before {
		t.Fatal("the second run changed other challenges")
	}
}

// remove-challenges refuses bad input and a grading run, and changes nothing then.
func TestRemoveChallengesRefuses(t *testing.T) {
	f := newRemoveFixture(t, "gone-001", "keep-001")
	f.runs("gone-001", "passed", 1)
	f.runs("gone-001", "grading", 1)
	docker := &removeCommands{docker: true}
	before := f.snapshot("gone-001", "keep-001")
	for _, c := range []struct {
		ids  []string
		want string
	}{
		{nil, "name at least one challenge id"},
		{[]string{"Gone-001"}, `"Gone-001" is not a challenge id`},
		{[]string{"../runs"}, `"../runs" is not a challenge id`},
		{[]string{"keep-001", "keep-001"}, "keep-001 is listed twice"},
		{[]string{"keep-001", "typo-001"}, "typo-001 is not a published challenge and was never removed"},
		{[]string{"gone-001"}, "of gone-001 is grading"},
	} {
		var out strings.Builder
		err := removeChallenges(context.Background(), f.c, f.db, c.ids, true, &out, docker)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%v: got %v, want %q", c.ids, err, c.want)
		}
	}
	if f.snapshot("gone-001", "keep-001") != before || !f.exists("runs/"+f.ids["gone-001"][0]) || !f.exists("challenges/gone-001") {
		t.Fatal("a refused removal changed something")
	}
}

// Without Docker the rows and files go and the images stay, and the output says so.
func TestRemoveChallengesWithoutDocker(t *testing.T) {
	f := newRemoveFixture(t, "gone-001")
	f.runs("gone-001", "failed", 2)
	docker := &removeCommands{}
	var out strings.Builder
	if err := removeChallenges(context.Background(), f.c, f.db, []string{"gone-001"}, true, &out, docker); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "  images: not looked up (no Docker here)\n") || !strings.Contains(out.String(), "Docker is not available here: grading images are left in place.") || len(docker.calls) != 0 {
		t.Fatalf("output:\n%s\ncalls %v", out.String(), docker.calls)
	}
	if f.count("SELECT count(*) FROM runs")+f.count("SELECT count(*) FROM challenges") != 0 || f.exists("challenges/gone-001") {
		t.Fatal("the rows or files are left")
	}
}

// A removed challenge cannot be published or renamed to again.
func TestRemovedChallengeIsNotPublishedAgain(t *testing.T) {
	c := config{dataDir: t.TempDir()}
	db, err := openDB(c.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	build := func(context.Context, string, string, string) error { return nil }
	source := fixtureChallenge(t) // abc-001
	if _, err = publishChallenge(context.Background(), c, db, source, build); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err = removeChallenges(context.Background(), c, db, []string{"abc-001"}, true, &out, &removeCommands{}); err != nil {
		t.Fatal(err)
	}
	if _, err = publishChallenge(context.Background(), c, db, source, build); err == nil || !strings.Contains(err.Error(), "abc-001 was removed on ") {
		t.Fatalf("publishing a removed id: %v", err)
	}
	if _, err = db.Exec("INSERT INTO challenges(id,title,difficulty,description,content_hash,image,featured_model,harness_version,created_at) VALUES('xyz-001','T','easy','D','h','i','m','v1',1)"); err != nil {
		t.Fatal(err)
	}
	if err = renameChallenge(context.Background(), c, db, "xyz-001", "abc-001", false, &out, &removeCommands{}); err == nil || !strings.Contains(err.Error(), "abc-001 was removed on ") {
		t.Fatalf("renaming to a removed id: %v", err)
	}
}

// A removed challenge left in PUDDLE_V2_CHALLENGES would hold v2 back as an unpublished one
// does (no model complete, home falls back to the qualifying round). The server drops it at
// start, so the v2 board stays up and ranks on the challenges that are left.
func TestRemovedChallengeLeavesTheV2Lists(t *testing.T) {
	env := newRoundsEnv(t, "q-001", "n-001", "n-002", "x-001", "x-002")
	v2Rounds(t, "q-001", "q-001,n-001,n-002", "5")
	if err := setV2Extra("x-001,x-002"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { setV2Extra("") })
	env.each("alpha", 3, 3, "q-001", "n-001")
	env.each("beta", 2, 3, "q-001", "n-001", "n-002")
	env.each("alpha", 3, 3, "x-002")
	sameLines(t, "before", boardLines(t, env.get("/")), "1 beta") // alpha has no n-002 runs
	var out strings.Builder
	c := config{dataDir: env.dir}
	if err := removeChallenges(context.Background(), c, env.db, []string{"n-002", "x-001"}, true, &out, &removeCommands{}); err != nil {
		t.Fatal(err)
	}
	if err := applyRemovedChallenges(env.db); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(v2Config.Qualifying, []string{"q-001"}) || !slices.Equal(v2Config.Challenges, []string{"n-001", "q-001"}) || !slices.Equal(v2Config.Extra, []string{"x-002"}) {
		t.Fatalf("v2 lists: %+v", v2Config)
	}
	sameLines(t, "after", boardLines(t, env.get("/")), "1 alpha", "2 beta")
	for _, path := range []string{"/c/n-002", "/c/x-001", "/r/" + fmt.Sprintf("%024d", 13)} { // runs 13 to 15 are beta on n-002
		if status, _ := env.fetch(path); status != 404 {
			t.Fatalf("%s after the removal: %d", path, status)
		}
	}
	kept := fmt.Sprintf("%024d", 1)
	if err := os.MkdirAll(filepath.Join(env.dir, "runs", kept), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"trace.jsonl", "final.patch"} {
		if err := os.WriteFile(filepath.Join(env.dir, "runs", kept, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if status, _ := env.fetch("/r/" + kept); status != 200 {
		t.Fatalf("a kept run's page: %d", status)
	}
}
