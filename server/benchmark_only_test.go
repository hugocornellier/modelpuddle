package main

import (
	"bytes"
	"database/sql"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Links from the old Freestyle and Blind/Informed boards render the challenge's board: the
// old track and board parameters are ignored, and the page shows no track or board tabs.
func TestOldBoardLinksRenderBoard(t *testing.T) {
	env := newBenchEnv(t)
	run := env.bench(env.alice, benchOpts{model: "qwen3:4b-instruct", patch: []byte(fixPatch)})
	for _, query := range []string{"", "?track=freestyle", "?track=benchmark", "?board=blind", "?board=informed&sort=tokens", "?track=freestyle&board=blind&sort=compute&size=24", "?sort=time", "?size=4", "?sort=tokens&model=qwen3%3A4b-instruct", "?board=nonsense&track=nonsense"} {
		for _, frame := range []bool{false, true} {
			r, _ := http.NewRequest("GET", env.srv.URL+"/c/abc-001"+query, nil)
			if frame {
				r.Header.Set("Turbo-Frame", "leaderboard")
			}
			res, e := http.DefaultClient.Do(r)
			if e != nil {
				t.Fatal(e)
			}
			b, _ := io.ReadAll(res.Body)
			res.Body.Close()
			body := string(b)
			if res.StatusCode != 200 || !strings.Contains(body, `aria-label="Leaderboard"`) || !strings.Contains(body, `aria-label="Ranking"`) {
				t.Fatalf("/c/abc-001%s (frame %v): %d, not the normal board", query, frame, res.StatusCode)
			}
			for _, gone := range []string{"Freestyle", "track=freestyle", "?board=", "&amp;board=", `aria-label="Boards"`, `aria-label="Track"`, "archived"} {
				if strings.Contains(body, gone) {
					t.Fatalf("/c/abc-001%s (frame %v) still shows %q", query, frame, gone)
				}
			}
			if query == "?sort=tokens&model=qwen3%3A4b-instruct" && !strings.Contains(body, "/r/"+run) {
				t.Fatalf("model filter lost the run")
			}
		}
	}
	// ?preset= opens the challenge's Benchmark board for that preset, as /bench links it.
	if rows := benchRows(t, env.get("/c/abc-001?preset=minimal")); len(rows) != 1 || rows[0].model != "qwen3:4b-instruct" {
		t.Fatalf("preset board rows: %+v", rows)
	}
}

// The board ranks one row per model, its best passing run in the sort, and shows that run's
// player. It counts benchmark runs with the current minimal prompt only, and so does the home
// row, whose acceptance is passed of graded runs.
func TestBoardRanksOneRowPerModel(t *testing.T) {
	env := newBenchEnv(t)
	aliceWorse := env.bench(env.alice, benchOpts{model: "model-a", patch: []byte(fixPatch), tokens: 900})
	aliceBest := env.bench(env.alice, benchOpts{model: "model-a", patch: []byte(fixPatch), tokens: 700})
	env.bench(env.alice, benchOpts{model: "model-a", patch: []byte(almostPatch), tokens: 500})
	bobA := env.bench(env.bob, benchOpts{model: "model-a", patch: []byte(fixPatch), tokens: 800})
	bobB := env.bench(env.bob, benchOpts{model: "model-b", patch: []byte(fixPatch), tokens: 1200})
	// None of these count: another preset, an older minimal prompt, a freestyle run.
	env.bench(env.alice, benchOpts{model: "guided-model", preset: "guided", text: guidedPrompt, patch: []byte(fixPatch), tokens: 100})
	old := env.bench(env.alice, benchOpts{model: "old-prompt-model", patch: []byte(fixPatch), tokens: 100})
	if _, e := env.db.Exec("UPDATE runs SET preset_sha256=? WHERE id=?", strings.Repeat("0", 64), old); e != nil {
		t.Fatal(e)
	}
	env.freestyle("alice", []byte(fixPatch), 100, "freestyle-model")
	env.g.processNext(t.Context())
	for _, path := range []string{"/c/abc-001?sort=tokens", "/c/abc-001?sort=tokens&track=freestyle"} {
		board := env.get(path)
		table := board[strings.Index(board, `aria-label="Leaderboard"`):]
		table = table[:strings.Index(table, "</table>")]
		if strings.Count(table, "<tr><td>") != 2 || !strings.Contains(table, "/r/"+aliceBest) || !strings.Contains(table, "/r/"+bobB) || strings.Index(table, "/r/"+aliceBest) > strings.Index(table, "/r/"+bobB) {
			t.Fatalf("%s: want one row per model, model-a's best run first: %s", path, table)
		}
		for _, id := range []string{aliceWorse, bobA} {
			if strings.Contains(table, "/r/"+id) {
				t.Fatalf("%s: model-a has a second row", path)
			}
		}
		if !strings.Contains(table, ">Alice<") || !strings.Contains(table, ">Bob<") {
			t.Fatalf("%s: rows lack their players: %s", path, table)
		}
		for _, gone := range []string{"guided-model", "old-prompt-model", "freestyle-model"} {
			if strings.Contains(board, gone) {
				t.Fatalf("%s shows %s", path, gone)
			}
		}
		if !strings.Contains(board, "4 of 5 benchmark runs solved (80.0%)") {
			t.Fatalf("%s: acceptance must be passed of graded board runs", path)
		}
	}
	// The board has no model filter: an old ?model= link still lists every model.
	if model := env.get("/c/abc-001?sort=tokens&model=model-a"); !strings.Contains(model, "/r/"+aliceBest) || !strings.Contains(model, "/r/"+bobB) {
		t.Fatal("an old ?model= link must load the whole board")
	}
	if run := env.get("/r/" + aliceBest); !strings.Contains(run, "#1</a> fewest tokens") {
		t.Fatal("the best run has no board rank")
	}
	if run := env.get("/r/" + bobB); !strings.Contains(run, "#2</a> fewest tokens") {
		t.Fatal("model-b's run must rank second")
	}
	if run := env.get("/r/" + bobA); strings.Contains(run, "#1</a> fewest tokens") || strings.Contains(run, "#2</a> fewest tokens") || !strings.Contains(run, "fewest tokens: not ranked, another run of this model is its best") {
		t.Fatal("a model's second run must not rank")
	}
	home := env.get("/")
	row := home[strings.Index(home, `href="/c/abc-001"`):]
	row = row[:strings.Index(row, "</tr>")]
	if !strings.Contains(row, "80.0%<small>4 of 5 passed</small>") || !strings.Contains(row, `<td class="mono">700<small>`) {
		t.Fatalf("home row: %s", row)
	}
	for _, header := range []string{"<th>Acceptance</th>", "<th>Fastest</th>", "<th>Least compute</th>", "<th>Fewest tokens</th>"} {
		if !strings.Contains(home, header) {
			t.Fatalf("home lacks %s", header)
		}
	}
}

// Fastest ranks measured inference time from quiet machines only; a faster run from a busy
// machine still ranks on the other sorts, and a model with no quiet run is shown unranked.
func TestFastestCountsQuietRunsOnly(t *testing.T) {
	env := newBenchEnv(t)
	busy := env.bench(env.alice, benchOpts{model: "model-a", patch: []byte(fixPatch), ms: 1000, endFields: quietMachine(false)})
	quiet := env.bench(env.alice, benchOpts{model: "model-a", patch: []byte(fixPatch), ms: 3000, endFields: quietMachine(true)})
	onlyBusy := env.bench(env.alice, benchOpts{model: "model-b", patch: []byte(fixPatch), ms: 500})
	board := env.get("/c/abc-001?sort=time")
	table := board[strings.Index(board, `aria-label="Leaderboard"`):]
	table = table[:strings.Index(table, "</table>")]
	if strings.Count(table, "<tr><td>") != 1 || !strings.Contains(table, "/r/"+quiet) || strings.Contains(table, "/r/"+busy) || !strings.Contains(table, `<tr class="unranked-head"><td colspan="6"><span class="unranked-note">Not ranked: no quiet run.`) || !strings.Contains(table, `<tr class="unranked"><td><span class="muted rank-label" title="not ranked: no passing run on a quiet machine">not ranked</span></td>`) || strings.Index(table, "/r/"+onlyBusy) < strings.Index(table, "/r/"+quiet) {
		t.Fatalf("fastest board must rank quiet runs only, then show model-b unranked: %s", table)
	}
	if !strings.Contains(board, "are ranked.") {
		t.Fatal("fastest note does not say quiet runs only")
	}
	tokens := env.get("/c/abc-001?sort=tokens")
	if !strings.Contains(tokens, "/r/"+onlyBusy) {
		t.Fatal("a busy machine's run must still rank by tokens")
	}
	if run := env.get("/r/" + busy); !strings.Contains(run, "<dd><span class=\"muted\">fastest: not ranked, the machine was busy</span></dd>") {
		t.Fatal("a busy machine's run has a Fastest rank")
	}
	if run := env.get("/r/" + quiet); !strings.Contains(run, `<dd><a class="mono" href="/c/abc-001?sort=time">#1</a> fastest</dd>`) {
		t.Fatal("the quiet run is not #1 fastest")
	}
	home := env.get("/")
	row := home[strings.Index(home, `href="/c/abc-001"`):]
	row = row[:strings.Index(row, "</tr>")]
	if !strings.Contains(row, `<td class="mono">3.0 s</td>`) {
		t.Fatalf("home Fastest must be the quiet run: %s", row)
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
	if page := env.get("/u/Alice"); !strings.Contains(page, "<span>Runs</span>") || !strings.Contains(page, "/r/"+aliceBench) {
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

// asBoardRuns makes every freestyle fixture run a board run: a benchmark run with the current
// minimal prompt on a quiet machine. Board tests that build their rows with raw inserts or
// submitValidated use it; uploads go through env.bench.
func asBoardRuns(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, e := db.Exec("UPDATE runs SET track='benchmark',preset_id='minimal',preset_sha256=?,machine_quiet=1 WHERE track='freestyle'", currentPresetSHA("minimal")); e != nil {
		t.Fatal(e)
	}
}
