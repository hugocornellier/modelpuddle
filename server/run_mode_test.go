package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunModesEndToEnd(t *testing.T) {
	c := config{env: "dev", baseURL: "http://example.test", dataDir: t.TempDir()}
	db, e := openDB(c.dataDir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if _, e = publishChallenge(context.Background(), c, db, fixtureChallenge(t), func(context.Context, string, string, string) error { return nil }); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"alice", "bob"} {
		uid := hash("dev:" + name)
		if _, e = db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES(?,?,?,?,?)", uid, "dev:"+name, name+"@private.test", strings.ToUpper(name), now()); e != nil {
			t.Fatal(e)
		}
		token := "pud_" + strings.Repeat(name[:1], 43)
		if _, e = db.Exec("INSERT INTO cli_tokens(token_hash,user_id,label,created_at) VALUES(?,?,?,?)", hash(token), uid, "test", now()); e != nil {
			t.Fatal(e)
		}
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}, commands: &denyingRunner{}}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	alice := "pud_" + strings.Repeat("a", 43)
	bob := "pud_" + strings.Repeat("b", 43)
	patch := []byte(fixPatch)
	trace := func(total int, model string) []byte { return makeTrace("abc-001", patch, total, 2, model) }
	var count int
	for _, modes := range [][]string{{"other"}, {"blind", "informed"}, {""}} {
		status, body := postRunWithModes(t, srv.URL, alice, "abc-001", trace(100, "qwen3:4b-instruct"), patch, modes)
		if status != 400 || body["error"].(map[string]any)["code"] != "invalid_request" {
			t.Fatalf("invalid mode %v accepted: %d %v", modes, status, body)
		}
	}
	if e := db.QueryRow("SELECT count(*) FROM runs").Scan(&count); e != nil || count != 0 {
		t.Fatal("invalid submissions created a run", e)
	}
	submit := func(token string, total int, model string, modes []string, completed int64) string {
		t.Helper()
		status, body := postRunWithModes(t, srv.URL, token, "abc-001", trace(total, model), patch, modes)
		if status != 202 {
			t.Fatalf("submit: %d %v", status, body)
		}
		id := body["run_id"].(string)
		wantMode := "informed"
		if len(modes) != 0 {
			wantMode = modes[0]
		}
		if body["mode"] != wantMode {
			t.Fatalf("submit mode: %v", body)
		}
		if _, e := db.Exec("UPDATE runs SET status='passed',completed_at=?,public_passed=3,public_total=3,hidden_passed=6,hidden_total=6 WHERE id=?", completed, id); e != nil {
			t.Fatal(e)
		}
		req, _ := http.NewRequest("GET", srv.URL+"/api/runs/"+id, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		res, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		var poll map[string]any
		if e := json.NewDecoder(res.Body).Decode(&poll); e != nil {
			t.Fatal(e)
		}
		res.Body.Close()
		if poll["mode"] != wantMode {
			t.Fatalf("poll mode: %v", poll)
		}
		return id
	}
	firstBlind := submit(alice, 100, "qwen3:4b-instruct", []string{"blind"}, 1)
	bestBlind := submit(alice, 90, "qwen3:4b-instruct", []string{"blind"}, 2)
	firstInformed := submit(bob, 80, "qwen3:4b-instruct", nil, 3)
	otherModel := submit(bob, 70, "other-model", []string{"informed"}, 4)
	get := func(path string) string {
		t.Helper()
		res, e := http.Get(srv.URL + path)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("GET %s: %d %s", path, res.StatusCode, body)
		}
		return string(body)
	}
	blind := get("/c/abc-001?sort=tokens")
	if !strings.Contains(blind, "/r/"+bestBlind) || strings.Contains(blind, "<a href=\"/r/"+firstInformed+"\">View</a>") || strings.Contains(blind, "<a href=\"/r/"+firstBlind+"\">View</a></td></tr>") || strings.Contains(blind, "First Solve") || !strings.Contains(blind, "?board=informed&amp;sort=tokens") {
		t.Fatal("default Blind board, best per player or tabs wrong, or a First Solve badge is shown")
	}
	informed := get("/c/abc-001?board=informed&sort=tokens")
	if !strings.Contains(informed, "<a href=\"/r/"+otherModel+"\">View</a>") || strings.Contains(informed, "<a href=\"/r/"+firstInformed+"\">View</a>") || strings.Contains(informed, "<a href=\"/r/"+bestBlind+"\">View</a>") || !strings.Contains(informed, "?board=informed&amp;sort=tokens&amp;model=other-model") {
		t.Fatal("Informed board or model tabs wrong")
	}
	if !strings.Contains(get("/c/abc-001?board=informed&sort=tokens&model=other-model"), "<a href=\"/r/"+otherModel+"\">View</a>") {
		t.Fatal("model filter wrong")
	}
	if !strings.Contains(get("/r/"+firstBlind), "Mode: Blind") || !strings.Contains(get("/r/"+firstInformed), "Mode: Informed") || strings.Contains(get("/r/"+firstInformed), "First Solve") {
		t.Fatal("run mode wrong or a First Solve badge is shown")
	}
	if !strings.Contains(get("/"), "<th>Fewest Tokens Blind</th>") || !strings.Contains(get("/"), ">90<small>·</small></td>") || !strings.Contains(blind, "4 of 4 submissions passed") {
		t.Fatal("home score or all-run acceptance wrong")
	}
	var out bytes.Buffer
	if e := setRunMode(db, firstInformed, "blind", false, &out); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(out.String(), "BOB") || !strings.Contains(out.String(), "Dry run") || strings.Contains(out.String(), "@private.test") {
		t.Fatalf("admin dry run output wrong: %s", out.String())
	}
	if !strings.Contains(get("/r/"+firstInformed), "Mode: Informed") {
		t.Fatal("admin dry run changed mode")
	}
	if e := adminCommand(context.Background(), c, db, []string{"admin", "set-run-mode", firstInformed, "blind", "--yes"}); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(get("/c/abc-001?sort=tokens"), "<a href=\"/r/"+firstInformed+"\">View</a>") || strings.Contains(get("/c/abc-001?board=informed&sort=tokens"), "<a href=\"/r/"+firstInformed+"\">View</a>") {
		t.Fatal("relabel did not move run between boards")
	}
	if strings.Contains(get("/r/"+otherModel), "First Solve") || strings.Contains(get("/r/"+firstBlind), "First Solve") {
		t.Fatal("First Solve badge still shown on run pages")
	}
	if _, e := db.Exec("UPDATE runs SET status='grading' WHERE id=?", firstInformed); e != nil {
		t.Fatal(e)
	}
	if e := setRunMode(db, firstInformed, "informed", true, &out); e == nil {
		t.Fatal("grading run relabelled")
	}
	if e := setRunMode(db, "bad", "blind", true, &out); e == nil {
		t.Fatal("invalid run ID accepted")
	}
	if e := setRunMode(db, otherModel, "unknown", true, &out); e == nil {
		t.Fatal("invalid mode accepted")
	}
}

func TestRunPresentationFormatting(t *testing.T) {
	c, db, id := deleteFixture(t)
	if _, e := db.Exec("UPDATE runs SET mode='blind',tokens_in=8433,tokens_out=1203,tokens_total=9636,human_turns=1,completed_at=1 WHERE id=?", id); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(c.dataDir, "runs", id, "final.patch"), []byte(fixPatch), 0600); e != nil {
		t.Fatal(e)
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	get := func(path string) string {
		t.Helper()
		res, e := http.Get(srv.URL + path)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("GET %s: %d %s", path, res.StatusCode, body)
		}
		return string(body)
	}
	page := get("/r/" + id)
	if !strings.Contains(page, "Mode: Blind") || !strings.Contains(page, "9,636 tokens") || !strings.Contains(page, "8,433 tokens in · 1,203 tokens out") || !strings.Contains(page, "<dt>Prompts</dt><dd class=\"big\">1</dd>") || strings.Contains(page, "Human turns") {
		t.Fatalf("run formatting wrong: %s", page)
	}
	board := get("/c/abc-001?sort=tokens")
	if !strings.Contains(board, "<th>Prompts</th>") || !strings.Contains(board, "9,636</span><span class=\"token-split mono\">8,433 tokens in</span><span class=\"token-split mono\">1,203 tokens out</span>") || strings.Contains(board, "(8,433/1,203)") {
		t.Fatalf("board token formatting wrong: %s", board)
	}
	if !strings.Contains(board, `<td class="model-name"><span class="model-dot c0" aria-hidden="true"></span><span>model</span></td>`) || !strings.Contains(board, `<td class="quant mono">Q4</td>`) {
		t.Fatal("model cell or quant column wrong")
	}
	if !strings.Contains(get("/"), "<th>Fewest Tokens Blind</th>") || !strings.Contains(get("/"), ">9,636<small>·</small></td>") {
		t.Fatal("home token formatting wrong")
	}
}

func TestSetRunModeMissingRun(t *testing.T) {
	c, db, existingID := deleteFixture(t)
	missingID := strings.Repeat("z", 24)
	for _, args := range [][]string{{"admin", "set-run-mode", missingID, "blind"}, {"admin", "set-run-mode", missingID, "blind", "--yes"}} {
		e := adminCommand(context.Background(), c, db, args)
		if e == nil || e.Error() != "run not found: "+missingID {
			t.Fatalf("missing run error: %v", e)
		}
	}
	var mode string
	if e := db.QueryRow("SELECT mode FROM runs WHERE id=?", existingID).Scan(&mode); e != nil || mode != "informed" {
		t.Fatalf("missing-run command changed existing row: %q %v", mode, e)
	}
}

func TestRunModeMigrationPreservesOldRows(t *testing.T) {
	dir := t.TempDir()
	legacy, e := sql.Open("sqlite", filepath.Join(dir, "modelpuddle.sqlite"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = legacy.Exec("CREATE TABLE schema_migrations (version TEXT PRIMARY KEY)"); e != nil {
		t.Fatal(e)
	}
	for _, version := range []string{"001_auth", "002_runs", "003_grader"} {
		body, e := migrations.ReadFile("migrations/" + version + ".sql")
		if e != nil {
			t.Fatal(e)
		}
		if _, e = legacy.Exec(string(body)); e != nil {
			t.Fatal(e)
		}
		if _, e = legacy.Exec("INSERT INTO schema_migrations(version) VALUES(?)", version); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = legacy.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('u','sub','private@example.test','Player',1)"); e != nil {
		t.Fatal(e)
	}
	if _, e = legacy.Exec("INSERT INTO challenges(id,title,difficulty,description,content_hash,image,featured_model,harness_version,created_at) VALUES('abc-001','Title','easy','Desc','hash','image','model','v1',1)"); e != nil {
		t.Fatal(e)
	}
	id := strings.Repeat("a", 24)
	if _, e = legacy.Exec("INSERT INTO runs(id,challenge_id,user_id,status,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)", id, "abc-001", "u", "passed", 1, 1, 2, 1, "model", "Q4", "digest", "v1", 1); e != nil {
		t.Fatal(e)
	}
	if e = legacy.Close(); e != nil {
		t.Fatal(e)
	}
	db, e := openDB(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	var mode string
	if e = db.QueryRow("SELECT mode FROM runs WHERE id=?", id).Scan(&mode); e != nil || mode != "informed" {
		t.Fatalf("legacy run mode: %q %v", mode, e)
	}
	if _, e = db.Exec("UPDATE runs SET mode='unknown' WHERE id=?", id); e == nil {
		t.Fatal("database accepted unknown mode")
	}
	if _, e = os.Stat(filepath.Join(dir, "modelpuddle.sqlite")); e != nil {
		t.Fatal(e)
	}
}
