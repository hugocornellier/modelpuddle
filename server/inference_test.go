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
	"unicode/utf8"
)

func timedTrace(t *testing.T, measured bool, total int64, hardware any) []byte {
	t.Helper()
	lines := bytes.Split(bytes.TrimSpace(makeTrace("abc-001", []byte(fixPatch), 100, 1, "model")), []byte("\n"))
	var start, reply, end map[string]any
	for i, dst := range []struct {
		index int
		value *map[string]any
	}{{1, &start}, {3, &reply}, {7, &end}} {
		_ = i
		if err := json.Unmarshal(lines[dst.index], dst.value); err != nil {
			t.Fatal(err)
		}
	}
	start["hardware"] = hardware
	reply["prompt_eval_count"] = int64(80)
	reply["eval_count"] = int64(20)
	reply["latency_ms"] = int64(9000)
	if measured {
		reply["prompt_eval_duration_ms"] = int64(1000)
		reply["eval_duration_ms"] = int64(2500)
	}
	if total >= 0 {
		end["totals"].(map[string]any)["inference_ms"] = total
	}
	for _, item := range []struct {
		index int
		value map[string]any
	}{{1, start}, {3, reply}, {7, end}} {
		lines[item.index], _ = json.Marshal(item.value)
	}
	return append(bytes.Join(lines, []byte("\n")), '\n')
}

func TestInferenceTraceAndDisplay(t *testing.T) {
	measured := timedTrace(t, true, 3500, map[string]any{"chip": "<script>Apple M4</script>", "memory_gb": 48})
	score, err := parseTrace(measured, "abc-001", hash(fixPatch))
	if err != nil {
		t.Fatal(err)
	}
	if !score.Inference.MS.Valid || score.Inference.MS.Int64 != 3500 || score.Inference.Source.String != "measured" || score.Hardware.String != "<script>Apple M4</script>, 48 GB" {
		t.Fatalf("measured score: %+v", score)
	}
	if _, err = parseTrace(timedTrace(t, true, 3501, nil), "abc-001", hash(fixPatch)); err == nil {
		t.Fatal("mismatched total accepted")
	}
	lines := bytes.Split(bytes.TrimSpace(timedTrace(t, true, 7000, nil)), []byte("\n"))
	withSecondReply := append([][]byte{}, lines[:4]...)
	withSecondReply = append(withSecondReply, lines[3])
	withSecondReply = append(withSecondReply, lines[4:]...)
	twoReplies := append(bytes.Join(withSecondReply, []byte("\n")), '\n')
	two, err := parseTrace(twoReplies, "abc-001", hash(fixPatch))
	if err != nil || two.Inference.MS.Int64 != 7000 {
		t.Fatalf("counted reply sum: %v %+v", err, two.Inference)
	}
	wall, err := parseTrace(timedTrace(t, false, -1, nil), "abc-001", hash(fixPatch))
	if err != nil {
		t.Fatal(err)
	}
	if wall.Inference.MS.Int64 != 9000 || wall.Inference.Source.String != "wall" {
		t.Fatalf("wall score: %+v", wall)
	}
	for _, tc := range []struct {
		ms       sql.NullInt64
		source   sql.NullString
		want     string
		estimate bool
	}{{sql.NullInt64{}, sql.NullString{}, "·", false}, {sql.NullInt64{Int64: 12400, Valid: true}, sql.NullString{String: "measured", Valid: true}, "12.4 s", false}, {sql.NullInt64{Int64: 65000, Valid: true}, sql.NullString{String: "measured", Valid: true}, "1 m 05 s", false}, {sql.NullInt64{Int64: 9000, Valid: true}, sql.NullString{String: "wall", Valid: true}, "~9.0 s", true}} {
		got, estimate := formatInference(tc.ms, tc.source)
		if got != tc.want || estimate != tc.estimate {
			t.Fatalf("format: %q %v", got, estimate)
		}
	}
	chip := strings.Repeat("界", 50)
	raw, _ := json.Marshal(map[string]any{"chip": chip, "memory_gb": 48})
	hardware := displayHardware(raw)
	if !hardware.Valid || len(hardware.String) > 100 || !utf8.ValidString(hardware.String) {
		t.Fatalf("hardware cap: %q", hardware.String)
	}
}

func TestInferenceBackfill(t *testing.T) {
	c, db, id := deleteFixture(t)
	trace := timedTrace(t, false, -1, nil)
	dir := filepath.Join(c.dataDir, "runs", id)
	if err := os.WriteFile(filepath.Join(dir, "trace.jsonl"), trace, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "final.patch"), []byte(fixPatch), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := backfillInference(c, db, false, &out); err != nil {
		t.Fatal(err)
	}
	var ms sql.NullInt64
	if err := db.QueryRow("SELECT inference_ms FROM runs WHERE id=?", id).Scan(&ms); err != nil || ms.Valid {
		t.Fatal("dry run changed row", err)
	}
	if !strings.Contains(out.String(), "Dry run") || !strings.Contains(out.String(), "~9.0 s") {
		t.Fatal(out.String())
	}
	out.Reset()
	if err := backfillInference(c, db, true, &out); err != nil {
		t.Fatal(err)
	}
	var source string
	if err := db.QueryRow("SELECT inference_ms,inference_source FROM runs WHERE id=?", id).Scan(&ms, &source); err != nil || ms.Int64 != 9000 || source != "wall" {
		t.Fatalf("backfill: %v %v %q", err, ms, source)
	}
}

func TestFastestBoardAndRunDisplay(t *testing.T) {
	c, db, first := deleteFixture(t)
	c.baseURL = "http://example.test"
	if _, err := db.Exec("UPDATE runs SET mode='blind',inference_ms=10000,inference_source='measured',hardware='M1',submitted_at=100,completed_at=100 WHERE id=?", first); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE users SET demo=1 WHERE id='user'"); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"bob", "carol", "eve"} {
		if _, err := db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES(?,?,?,?,1)", u, u, u+"@private.test", strings.ToUpper(u)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("UPDATE users SET demo=1 WHERE id='bob'"); err != nil {
		t.Fatal(err)
	}
	add := func(id, user, mode, source, hardware string, ms, tokens, submitted int64) {
		t.Helper()
		if _, err := db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,mode,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at,completed_at,inference_ms,inference_source,hardware) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", id, "abc-001", user, "passed", mode, tokens-20, 20, tokens, 1, "model", "Q4", "digest", "v1", submitted, submitted, ms, source, hardware); err != nil {
			t.Fatal(err)
		}
	}
	bob := strings.Repeat("b", 24)
	carol := strings.Repeat("c", 24)
	bobWorse := strings.Repeat("d", 24)
	wall := strings.Repeat("e", 24)
	eve := strings.Repeat("f", 24)
	add(bob, "bob", "blind", "measured", "M2", 9000, 110, 200)
	add(carol, "carol", "blind", "measured", "M3", 9000, 120, 300)
	add(bobWorse, "bob", "blind", "measured", "M2", 12000, 90, 400)
	add(wall, "carol", "blind", "wall", "M3", 1000, 50, 500)
	add(eve, "eve", "blind", "measured", "M4", 9000, 110, 600)
	asBoardRuns(t, db)
	// The board keeps one row per model: carol and eve run their own models,
	// so first (model "model", slower than bob's run) drops off the board.
	if _, err := db.Exec("UPDATE runs SET model_name=user_id||'-model' WHERE user_id IN ('carol','eve')"); err != nil {
		t.Fatal(err)
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	get := func(path string) string {
		t.Helper()
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("%s: %d %s", path, res.StatusCode, body)
		}
		return string(body)
	}
	page := get("/c/abc-001?sort=time")
	tokenPage := get("/c/abc-001?sort=tokens")
	if strings.Contains(page, "depth-bar-") || strings.Contains(page, "depth-track") || strings.Contains(tokenPage, "depth-bar-") || strings.Contains(tokenPage, "depth-track") {
		t.Fatal("board still renders depth bars")
	}
	css, err := assets.ReadFile("static/style.css")
	if err != nil || strings.Contains(string(css), "depth-bar-") || strings.Contains(string(css), ".depth-track") {
		t.Fatal("depth bar CSS remains", err)
	}
	if strings.Count(page, `<td><a href="/u/BOB">BOB</a>`) != 1 || !strings.Contains(page, "Hardware</th>") || !strings.Contains(infoTip(page, "How this board works"), "Fastest ranks by inference time, which depends on the hardware.") || strings.Contains(page, `class="tag demo"`) || strings.Contains(page, "<th>Date</th>") {
		t.Fatal("fastest board ranking or columns wrong")
	}
	cellStart := strings.Index(tokenPage, `<span class="token-value mono">`)
	if cellStart < 0 {
		t.Fatal("tokens cell missing")
	}
	cellEnd := strings.Index(tokenPage[cellStart:], "</td>")
	if cellEnd < 0 || strings.Count(tokenPage[cellStart:cellStart+cellEnd], `class="token-split mono"`) != 2 || strings.Contains(tokenPage, "<th>Date</th>") {
		t.Fatal("tokens board should show only total, input, and output tokens, with no date column")
	}
	if strings.Index(page, "/r/"+bob) < 0 || strings.Index(page, "/r/"+bob) > strings.Index(page, "/r/"+eve) || strings.Index(page, "/r/"+eve) > strings.Index(page, "/r/"+carol) {
		t.Fatal("fastest tie/order wrong")
	}
	// The record history links the runs that set records; the board above it must not.
	board := withoutRecords(page)
	if strings.Contains(board, "/r/"+wall) || strings.Contains(board, "/r/"+bobWorse) || strings.Contains(board, "/r/"+first) {
		t.Fatal("wall or unranked run included")
	}
	records, err := a.recordHistorySorted("abc-001", "model", "time")
	if err != nil || len(records) != 2 || records[0].TimeText != "10.0 s" || records[1].TimeText != "9.0 s" || records[1].Improvement != "1.0 s" {
		t.Fatalf("fastest record history: %v %+v", err, records)
	}
	if !strings.Contains(page, "?sort=tokens") || !strings.Contains(page, "9.0 s") {
		t.Fatal("sort link or time missing")
	}
	home := get("/")
	if !strings.Contains(home, "<th>Fastest</th>") || !strings.Contains(home, "9.0 s") || strings.Contains(home, `class="tag demo"`) {
		t.Fatal("home fastest/best display")
	}
	trace := timedTrace(t, true, 3500, map[string]any{"chip": "<script>evil</script>", "memory_gb": 48})
	dir := filepath.Join(c.dataDir, "runs", first)
	if err := os.WriteFile(filepath.Join(dir, "trace.jsonl"), trace, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "final.patch"), []byte(fixPatch), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE runs SET inference_ms=3500,hardware='<script>evil</script>, 48 GB' WHERE id=?", first); err != nil {
		t.Fatal(err)
	}
	run := get("/r/" + first)
	if !strings.Contains(run, "3.5 s") || !strings.Contains(run, "inference 3.5 s") || strings.Contains(run, "<script>evil</script>") || !strings.Contains(run, "&lt;script&gt;evil&lt;/script&gt;") {
		t.Fatal("run time or hardware escaping wrong")
	}
	if _, err := db.Exec("UPDATE runs SET inference_ms=9000,inference_source='wall' WHERE id=?", first); err != nil {
		t.Fatal(err)
	}
	run = get("/r/" + first)
	if !strings.Contains(run, "~9.0 s") || !strings.Contains(run, `title="estimated from wall-clock latency; includes model load"`) {
		t.Fatal("wall estimate or tooltip missing")
	}
}

func TestInferenceMigrationExistingRun(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "modelpuddle.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TABLE schema_migrations(version TEXT PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"001_auth.sql", "002_runs.sql", "003_grader.sql", "004_run_mode.sql", "005_demo_users.sql"} {
		body, readErr := migrations.ReadFile("migrations/" + name)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if _, err = db.Exec(string(body)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err = db.Exec("INSERT INTO schema_migrations(version) VALUES(?)", strings.TrimSuffix(name, ".sql")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('u','sub','u@invalid','User',1)"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO challenges(id,title,difficulty,description,content_hash,image,featured_model,harness_version,created_at) VALUES('abc-001','Title','easy','Desc','hash','image','model','v1',1)"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)", strings.Repeat("a", 24), "abc-001", "u", "passed", 1, 1, 2, 1, "model", "Q4", "digest", "v1", 1); err != nil {
		t.Fatal(err)
	}
	db.Close()
	migrated, err := openDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer migrated.Close()
	var ms sql.NullInt64
	var source, hardware sql.NullString
	if err := migrated.QueryRow("SELECT inference_ms,inference_source,hardware FROM runs").Scan(&ms, &source, &hardware); err != nil || ms.Valid || source.Valid || hardware.Valid {
		t.Fatalf("migrated row: %v %v %v %v", err, ms, source, hardware)
	}
}

func TestInferenceSubmissionAPI(t *testing.T) {
	c := config{env: "dev", baseURL: "http://example.test", dataDir: t.TempDir()}
	db, err := openDB(c.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = publishChallenge(context.Background(), c, db, fixtureChallenge(t), func(context.Context, string, string, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('user','sub','private@example.test','Player',1)"); err != nil {
		t.Fatal(err)
	}
	token := "pud_" + strings.Repeat("x", 43)
	if _, err = db.Exec("INSERT INTO cli_tokens(token_hash,user_id,label,created_at) VALUES(?,?,?,1)", hash(token), "user", "test"); err != nil {
		t.Fatal(err)
	}
	app := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}, commands: &denyingRunner{}}
	srv := httptest.NewServer(app.routes())
	defer srv.Close()
	id, err := submitValidated(c, db, "user", "abc-001", "blind", timedTrace(t, true, 3500, map[string]any{"chip": "M4", "memory_gb": 48}), []byte(fixPatch))
	if err != nil {
		t.Fatalf("submission: %v", err)
	}
	var ms int64
	var source, hardware string
	if err := db.QueryRow("SELECT inference_ms,inference_source,hardware FROM runs WHERE id=?", id).Scan(&ms, &source, &hardware); err != nil || ms != 3500 || source != "measured" || hardware != "M4, 48 GB" {
		t.Fatalf("stored inference: %v %d %s %s", err, ms, source, hardware)
	}
	req, _ := http.NewRequest("GET", srv.URL+"/api/runs/"+id, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var poll map[string]any
	if err = json.NewDecoder(res.Body).Decode(&poll); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 || poll["inference_ms"] != float64(3500) || poll["inference_source"] != "measured" {
		t.Fatalf("poll: %d %v", res.StatusCode, poll)
	}
}
