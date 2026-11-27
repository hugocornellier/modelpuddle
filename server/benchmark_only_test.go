package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Links from the old Freestyle boards land on the Benchmark board, keeping its own parameters.
func TestFreestyleLinksRedirect(t *testing.T) {
	env := newBenchEnv(t)
	a := &app{c: env.c, db: env.db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	for query, want := range map[string]string{
		"track=freestyle":                          "/c/abc-001",
		"track=benchmark&preset=guided":            "/c/abc-001?preset=guided",
		"board=informed&sort=tokens":               "/c/abc-001",
		"board=blind&sort=compute&size=24&model=x": "/c/abc-001",
		"sort=time&preset=minimal":                 "/c/abc-001?preset=minimal",
		"size=4":                                   "/c/abc-001",
		"model=qwen3%3A4b-instruct":                "/c/abc-001",
	} {
		r := httptest.NewRequest("GET", "/c/abc-001?"+query, nil)
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, r)
		if w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != want {
			t.Fatalf("%s: %d %q, want 301 %q", query, w.Code, w.Header().Get("Location"), want)
		}
	}
	for _, query := range []string{"", "?preset=guided"} {
		r := httptest.NewRequest("GET", "/c/abc-001"+query, nil)
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, r)
		if w.Code != 200 || strings.Contains(w.Body.String(), "track=freestyle") || strings.Contains(w.Body.String(), "Freestyle") {
			t.Fatalf("/c/abc-001%s: %d or a Freestyle link", query, w.Code)
		}
	}
}

// A freestyle upload is refused with a message the CLI prints, and nothing is stored.
func TestFreestyleUploadRefused(t *testing.T) {
	env := newBenchEnv(t)
	patch := []byte(fixPatch)
	for _, fields := range [][]string{nil, {"mode", "blind"}, {"mode", "informed"}} {
		status, body := env.post(env.alice, "abc-001", makeTrace("abc-001", patch, 100, 1, "qwen3:4b-instruct"), patch, fields...)
		e, _ := body["error"].(map[string]any)
		if status != http.StatusGone || e["code"] != "freestyle_closed" || !strings.Contains(e["message"].(string), "puddle bench --preset minimal") {
			t.Fatalf("%v: %d %v", fields, status, body)
		}
	}
	var runs int
	if e := env.db.QueryRow("SELECT count(*) FROM runs").Scan(&runs); e != nil || runs != 0 {
		t.Fatalf("refused uploads stored %d runs: %v", runs, e)
	}
	if entries, _ := os.ReadDir(filepath.Join(env.c.dataDir, "runs")); len(entries) != 0 {
		t.Fatalf("refused uploads left %d run directories", len(entries))
	}
	// A bench upload is still accepted.
	if id := env.bench(env.alice, benchOpts{patch: patch}); id == "" {
		t.Fatal("bench upload refused")
	}
}

// scrap-freestyle: the dry run changes nothing; the real run deletes every freestyle run with
// its files and the demo import copies, and only the demo players it can classify for certain.
func TestScrapFreestyle(t *testing.T) {
	env := newBenchEnv(t)
	c, db := env.c, env.db
	patch := []byte(fixPatch)
	var out bytes.Buffer
	importDir := filepath.Join(c.dataDir, "import")
	writeRun := func(dir string, trace []byte, extra ...string) {
		t.Helper()
		if e := os.MkdirAll(filepath.Join(importDir, dir), 0770); e != nil {
			t.Fatal(e)
		}
		files := map[string][]byte{"trace.jsonl": trace, "final.patch": patch}
		for _, name := range extra {
			files[name] = []byte("x")
		}
		for name, b := range files {
			if e := os.WriteFile(filepath.Join(importDir, dir, name), b, 0600); e != nil {
				t.Fatal(e)
			}
		}
	}
	demo := func(name string) string {
		t.Helper()
		if e := demoUserCreate(db, name, &out); e != nil {
			t.Fatal(e)
		}
		var id string
		if e := db.QueryRow("SELECT id FROM users WHERE name=?", name).Scan(&id); e != nil {
			t.Fatal(e)
		}
		return id
	}
	grade := func() {
		t.Helper()
		for {
			done, e := env.g.processNext(t.Context())
			if e != nil {
				t.Fatal(e)
			}
			if !done {
				return
			}
		}
	}
	// Two demo players made by import-demo-runs.sh, each with its import copy.
	for i, name := range []string{"HikePearl133", "MossFern42"} {
		demo(name)
		dir := "demo-" + strings.Repeat(string(rune('p'+i)), 24)
		writeRun(dir, makeTrace("abc-001", patch, 100+i, 1, "demo-model"))
		if e := demoSubmit(c, db, name, "blind", filepath.Join(importDir, dir), &out); e != nil {
			t.Fatal(e)
		}
	}
	grade()
	demo("EmptyGemma1") // the rejected cap_hit uploads left empty demo players
	demo("EmptyGemma2")
	benchDemo := demo("BenchDemo") // a demo player with a benchmark run: kept
	tokenDemo := demo("TokenDemo") // a demo player with a CLI token: kept
	if _, e := db.Exec("INSERT INTO cli_tokens(token_hash,user_id,label,created_at) VALUES('h',?,'t',1)", tokenDemo); e != nil {
		t.Fatal(e)
	}
	// A demo-marked account without demo-user create's fingerprint: kept.
	if _, e := db.Exec("INSERT INTO users(id,google_sub,email,name,created_at,demo) VALUES('odd','demo:short','odd@demo.invalid','OddDemo',1,1)"); e != nil {
		t.Fatal(e)
	}
	// Real players, including the owner, with freestyle runs and a benchmark run.
	if _, e := db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES(?,?,?,?,1)", hash("google:hugo"), "google:hugo", "owner@example.test", "Hugo"); e != nil {
		t.Fatal(e)
	}
	ownerFree, e := submitValidated(c, db, hash("google:hugo"), "abc-001", "informed", makeTrace("abc-001", patch, 300, 1, "owner-model"), patch)
	if e != nil {
		t.Fatal(e)
	}
	aliceFree := env.freestyle("alice", patch, 400, "alice-model")
	aliceBench := env.bench(env.alice, benchOpts{patch: patch})
	if _, e := db.Exec("UPDATE runs SET user_id=? WHERE id=?", benchDemo, env.bench(env.bob, benchOpts{patch: patch})); e != nil {
		t.Fatal(e)
	}
	grade()
	// An import copy matching no run, one with an extra file, and a challenge source.
	writeRun("demo-stray", makeTrace("abc-001", patch, 999, 1, "stray"))
	var aliceTrace []byte
	if aliceTrace, e = os.ReadFile(filepath.Join(c.dataDir, "runs", aliceFree, "trace.jsonl")); e != nil {
		t.Fatal(e)
	}
	writeRun("demo-extra", aliceTrace, "notes.txt")
	writeRun("abc-001-source", nil)
	if e := os.Remove(filepath.Join(importDir, "abc-001-source", "trace.jsonl")); e != nil {
		t.Fatal(e)
	}

	snapshot := func() string {
		t.Helper()
		var s strings.Builder
		rows, e := db.Query("SELECT id,user_id,track FROM runs ORDER BY id")
		if e != nil {
			t.Fatal(e)
		}
		for rows.Next() {
			var id, user, track string
			rows.Scan(&id, &user, &track)
			s.WriteString(id + " " + user + " " + track + "\n")
		}
		rows.Close()
		rows, e = db.Query("SELECT name FROM users ORDER BY name")
		if e != nil {
			t.Fatal(e)
		}
		for rows.Next() {
			var name string
			rows.Scan(&name)
			s.WriteString(name + "\n")
		}
		rows.Close()
		for _, dir := range []string{"runs", "import"} {
			entries, _ := os.ReadDir(filepath.Join(c.dataDir, dir))
			for _, entry := range entries {
				s.WriteString(dir + "/" + entry.Name() + "\n")
			}
		}
		return s.String()
	}
	before := snapshot()
	out.Reset()
	if e := scrapFreestyle(c, db, false, &out); e != nil {
		t.Fatal(e)
	}
	dry := out.String()
	for _, want := range []string{
		"Before: runs freestyle 4, benchmark 2; run directories 6; users 10 (real 3, demo 7)",
		"Freestyle runs to delete: 4\n  abc-001: 4\n",
		"Run directories to remove: 4",
		"Import directories to remove (a copy of a deleted run): 2",
		"kept import/demo-extra: holds files other than trace.jsonl and final.patch",
		"kept import/demo-stray: matches no deleted run",
		"Demo players to delete: 4",
		"  EmptyGemma1 (", "  EmptyGemma2 (", "  HikePearl133 (", "  MossFern42 (",
		"Demo players kept: 3",
		"BenchDemo (" + benchDemo + "): has 1 benchmark runs",
		"OddDemo (odd): marked demo but not made by admin demo-user create",
		"TokenDemo (" + tokenDemo + "): has a session, CLI authorization code or CLI token",
		"Dry run: no changes.",
	} {
		if !strings.Contains(dry, want) {
			t.Fatalf("dry run lacks %q:\n%s", want, dry)
		}
	}
	if strings.Contains(dry, "abc-001-source") || strings.Contains(dry, "@") {
		t.Fatalf("dry run lists a challenge source or an email:\n%s", dry)
	}
	if snapshot() != before {
		t.Fatal("dry run changed something")
	}

	out.Reset()
	if e := adminCommand(t.Context(), c, db, []string{"admin", "scrap-freestyle", "--yes", "extra"}); e == nil {
		t.Fatal("bad arguments accepted")
	}
	if e := scrapFreestyle(c, db, true, &out); e != nil {
		t.Fatal(e)
	}
	real := out.String()
	if !strings.Contains(real, "Deleted 4 freestyle runs, 4 run directories, 2 import directories and 4 demo players.") ||
		!strings.Contains(real, "After: runs freestyle 0, benchmark 2; run directories 2; users 6 (real 3, demo 3)") {
		t.Fatalf("real run output:\n%s", real)
	}
	var free int
	if e := db.QueryRow("SELECT count(*) FROM runs WHERE track='freestyle'").Scan(&free); e != nil || free != 0 {
		t.Fatalf("freestyle runs left: %d %v", free, e)
	}
	for _, name := range []string{"Hugo", "Alice", "Bob", "BenchDemo", "TokenDemo", "OddDemo"} {
		var n int
		if db.QueryRow("SELECT count(*) FROM users WHERE name=?", name).Scan(&n); n != 1 {
			t.Fatalf("%s deleted", name)
		}
	}
	for _, id := range []string{ownerFree, aliceFree} {
		if _, e := os.Stat(filepath.Join(c.dataDir, "runs", id)); !os.IsNotExist(e) {
			t.Fatalf("run directory %s left: %v", id, e)
		}
	}
	if _, e := os.Stat(filepath.Join(c.dataDir, "runs", aliceBench, "trace.jsonl")); e != nil {
		t.Fatalf("bench run files removed: %v", e)
	}
	entries, _ := os.ReadDir(importDir)
	var left []string
	for _, entry := range entries {
		left = append(left, entry.Name())
	}
	if strings.Join(left, ",") != "abc-001-source,demo-extra,demo-stray" {
		t.Fatalf("import directories left: %v", left)
	}
	if page := env.get("/r/" + aliceBench); !strings.Contains(page, "Alice") {
		t.Fatal("bench run page broken after the delete")
	}
	if page := env.get("/u/Alice"); !strings.Contains(page, "Benchmark runs") {
		t.Fatal("kept player's profile broken after the delete")
	}
	// A second run finds nothing left to delete.
	out.Reset()
	if e := scrapFreestyle(c, db, true, &out); e != nil || !strings.Contains(out.String(), "Deleted 0 freestyle runs, 0 run directories, 0 import directories and 0 demo players.") {
		t.Fatalf("second run: %v\n%s", e, out.String())
	}
}

// scrap-freestyle refuses while a freestyle run is being graded, and changes nothing.
func TestScrapFreestyleRefusesWhileGrading(t *testing.T) {
	env := newBenchEnv(t)
	id := env.freestyle("alice", []byte(fixPatch), 100, "model")
	if _, e := env.db.Exec("UPDATE runs SET status='grading' WHERE id=?", id); e != nil {
		t.Fatal(e)
	}
	var out bytes.Buffer
	if e := scrapFreestyle(env.c, env.db, true, &out); e == nil || !strings.Contains(e.Error(), "is grading") {
		t.Fatalf("grading run not refused: %v", e)
	}
	var n int
	if env.db.QueryRow("SELECT count(*) FROM runs WHERE id=?", id).Scan(&n); n != 1 {
		t.Fatal("run deleted")
	}
	if _, e := os.Stat(filepath.Join(env.c.dataDir, "runs", id)); e != nil {
		t.Fatalf("run directory removed: %v", e)
	}
}
