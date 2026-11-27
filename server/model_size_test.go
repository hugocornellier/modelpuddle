package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func traceWithSize(model, digest, size string) []byte {
	trace := makeTrace("abc-001", []byte(fixPatch), 100, 1, model)
	replacement := `"digest":` + jsonText(digest)
	if size != "" {
		replacement += `,"size_bytes":` + size
	}
	return bytes.Replace(trace, []byte(`"digest":"sha256:fake"`), []byte(replacement), 1)
}

func TestModelSizeSubmissionAndJSON(t *testing.T) {
	c, db, _ := deleteFixture(t)
	token := "pud_" + strings.Repeat("x", 43)
	if _, err := db.Exec("INSERT INTO cli_tokens(token_hash,user_id,label,created_at) VALUES(?,?,?,1)", hash(token), "user", "test"); err != nil {
		t.Fatal(err)
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	for _, tc := range []struct {
		name, model, digest, size string
		want                      int64
	}{
		{"trace overrides table", "qwen3:8b", "fake", "18593967008", 18593967008},
		{"digest before name", "qwen3:8b", "sha256:17052f91a42e97930aa6e28a6c6c06a983e6a58dbb00434885a0cf5313e376f7", "", 13793441244},
		{"name", "qwen3:4b-instruct", "fake", "", 2497293803},
		{"latest alias", "north-mini-code-1.0", "fake", "null", 18593967008},
		{"unknown", "mystery", "fake", "", 0},
		{"null", "mystery", "fake", "null", 0},
		{"zero falls back", "qwen3:8b", "fake", "0", 5225388164},
		{"negative falls back", "qwen3:8b", "fake", "-1", 5225388164},
		{"fraction falls back", "qwen3:8b", "fake", "2.5", 5225388164},
		{"string falls back", "qwen3:8b", "fake", `"123"`, 5225388164},
		{"overflow stays unknown", "mystery", "fake", "9223372036854775808", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trace := traceWithSize(tc.model, tc.digest, tc.size)
			s, err := parseTrace(trace, "abc-001", patchHashHex([]byte(fixPatch)))
			if err != nil {
				t.Fatal(err)
			}
			id, err := storeRun(c, db, "abc-001", "user", "passed", "blind", trace, []byte(fixPatch), s)
			if err != nil {
				t.Fatal(err)
			}
			var size sql.NullInt64
			if err := db.QueryRow("SELECT model_bytes FROM runs WHERE id=?", id).Scan(&size); err != nil || size.Valid != (tc.want > 0) || size.Int64 != tc.want {
				t.Fatalf("stored size: %+v, want %d, err %v", size, tc.want, err)
			}
			req, _ := http.NewRequest("GET", srv.URL+"/api/runs/"+id, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			var body map[string]json.RawMessage
			if err := json.NewDecoder(res.Body).Decode(&body); err != nil || res.StatusCode != 200 {
				t.Fatalf("run JSON: %d %v", res.StatusCode, err)
			}
			wantJSON := "null"
			if tc.want > 0 {
				wantJSON = fmt.Sprint(tc.want)
			}
			if string(body["model_bytes"]) != wantJSON {
				t.Fatalf("model_bytes = %s, want %s", body["model_bytes"], wantJSON)
			}
			page, err := http.Get(srv.URL + "/r/" + id)
			if err != nil {
				t.Fatal(err)
			}
			defer page.Body.Close()
			b, _ := io.ReadAll(page.Body)
			wantSize := formatModelBytes(size)
			if !size.Valid {
				wantSize = "not recorded"
			}
			wantCell := `<dt>Model size</dt><dd class="big">` + wantSize + `</dd><dd>Q4</dd>`
			if page.StatusCode != 200 || !strings.Contains(string(b), wantCell) {
				t.Fatalf("run summary lacks %s: %d %s", wantCell, page.StatusCode, b)
			}
		})
	}
}

func TestModelSizeFormatting(t *testing.T) {
	for n, want := range map[int64]string{2497293803: "2.5 GB", 18593967008: "18.6 GB"} {
		if got := formatModelBytes(sql.NullInt64{Int64: n, Valid: true}); got != want {
			t.Fatalf("%d: %s, want %s", n, got, want)
		}
	}
	if formatModelBytes(sql.NullInt64{}) != "·" {
		t.Fatal("unknown size must show a dot")
	}
}

func TestModelSizeBoardFiltersAndRanks(t *testing.T) {
	c, db, first := deleteFixture(t)
	if _, err := db.Exec("UPDATE runs SET model_name='small',mode='blind',model_bytes=2497293803,inference_ms=9000,inference_source='measured',total_params=9000000000,active_params=9000000000,completed_at=submitted_at WHERE id=?", first); err != nil {
		t.Fatal(err)
	}
	ids := []string{first, strings.Repeat("b", 24), strings.Repeat("c", 24)}
	for i, model := range []string{"large", "unknown"} {
		uid := fmt.Sprintf("user%d", i)
		if _, err := db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES(?,?,?,?,1)", uid, uid, uid+"@invalid.test", model+"Player"); err != nil {
			t.Fatal(err)
		}
		var size any = int64(18593967008)
		if i == 1 {
			size = nil
		}
		at := int64(1700000000000000000) + int64(i+1)*1e9
		if _, err := db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,mode,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at,completed_at,inference_ms,inference_source,total_params,active_params,model_bytes) VALUES(?,?,?,'passed','blind',?,?,?,?,?,'Q4','digest','v1',?,?,?,'measured',?,?,?)", ids[i+1], "abc-001", uid, 60-i*20, 20, 80-i*20, 1, model, at, at, 3000+i*3000, int64(20000000000-i*10000000000), int64(20000000000-i*10000000000), size); err != nil {
			t.Fatal(err)
		}
	}
	// Passing runs on the other board and failed runs never supply tags for this selection.
	for _, tc := range []struct{ id, mode, status, model string }{{strings.Repeat("d", 24), "informed", "passed", "other-board"}, {strings.Repeat("e", 24), "blind", "failed", "failed-model"}} {
		if _, err := db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,mode,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at,model_bytes) VALUES(?,'abc-001','user',?,?,1,1,2,1,?,'Q4','digest','v1',1,1)", tc.id, tc.status, tc.mode, tc.model); err != nil {
			t.Fatal(err)
		}
	}
	asBoardRuns(t, db)
	if _, err := db.Exec("UPDATE runs SET preset_id='guided' WHERE id=?", strings.Repeat("d", 24)); err != nil {
		t.Fatal(err)
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	get := func(query string, frame bool) string {
		t.Helper()
		r := httptest.NewRequest("GET", "/c/abc-001?"+query, nil)
		if frame {
			r.Header.Set("Turbo-Frame", "leaderboard")
		}
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", query, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	section := func(page, start, end string) string {
		t.Helper()
		i := strings.Index(page, start)
		if i < 0 {
			t.Fatalf("missing %s", start)
		}
		page = page[i:]
		j := strings.Index(page, end)
		if j < 0 {
			t.Fatalf("missing %s", end)
		}
		return page[:j]
	}
	rowIDs := func(page string) []string {
		var result []string
		for _, match := range regexp.MustCompile(`href="/r/([^"]+)"`).FindAllStringSubmatch(section(page, "<tbody>", "</tbody>"), -1) {
			result = append(result, match[1])
		}
		return result
	}
	orders := map[string][]string{"time": {ids[1], ids[2], ids[0]}, "compute": {ids[2], ids[0], ids[1]}, "tokens": {ids[2], ids[1], ids[0]}}
	for order, expected := range orders {
		for _, size := range []string{"", "4", "8", "16", "24", "32", "banana", "0", "04"} {
			t.Run(order+"/"+size, func(t *testing.T) {
				page := get("sort="+order+"&size="+size, false)
				var want []string
				limit := map[string]int64{"4": 4, "8": 8, "16": 16, "24": 24, "32": 32}[size]
				for _, id := range expected {
					if limit == 0 || id == ids[0] || (limit >= 24 && id == ids[1]) {
						want = append(want, id)
					}
				}
				if got := rowIDs(page); !reflect.DeepEqual(got, want) {
					t.Fatalf("rank order %v, want %v", got, want)
				}
				if !strings.Contains(page, "<th>Quant</th><th>Size</th>") || !strings.Contains(page, `<td class="quant mono">Q4</td><td class="mono">2.5 GB</td>`) {
					t.Fatal("size column missing")
				}
				if limit == 0 && (!strings.Contains(page, `<td class="quant mono">Q4</td><td class="mono">not recorded</td>`) || !strings.Contains(page, `<td class="quant mono">Q4</td><td class="mono">18.6 GB</td>`)) {
					t.Fatal("unknown or large size display missing")
				}
				tags := section(page, `aria-label="Models"`, "</nav>")
				for i, model := range []string{"small", "large", "unknown"} {
					included := limit == 0 || i == 0 || (limit >= 24 && i == 1)
					if strings.Contains(tags, ">"+model+"</a>") != included {
						t.Fatalf("wrong model tags: %s", tags)
					}
				}
				if strings.Contains(tags, "other-board") || strings.Contains(tags, "failed-model") {
					t.Fatal("tags include another board or failed run")
				}
				history := section(page, `<div class="record-history">`, "</section>")
				// Small is the first record in every ranking. Large improves time and tokens;
				// unknown improves compute and tokens. Size filtering precedes record selection.
				wantLarge := (limit == 0 || limit >= 24) && order != "compute"
				wantUnknown := limit == 0 && order != "time"
				if !strings.Contains(history, "Player Name") || strings.Contains(history, "largePlayer") != wantLarge || strings.Contains(history, "unknownPlayer") != wantUnknown {
					t.Fatalf("wrong record history: %s", history)
				}
				if limit != 0 {
					if !strings.Contains(page, fmt.Sprintf("Models up to %d GB, the model files as Ollama stores them. The context cache is not included.", limit)) {
						t.Fatal("size explanation missing")
					}
				} else if strings.Contains(page, "Models up to") {
					t.Fatal("Any size has a size explanation")
				}
			})
		}
	}
	// Every tab preserves the other selections. A size tab replaces only size;
	// All models intentionally clears model, and each ranking tab replaces its field.
	page := get("sort=compute&size=24&model=large", true)
	for _, label := range []string{"Ranking", "Model size", "Models"} {
		nav := section(page, `aria-label="`+label+`"`, "</nav>")
		for _, match := range regexp.MustCompile(`href="([^"]+)"[^>]*>(.*?)</a>`).FindAllStringSubmatch(nav, -1) {
			u, err := url.Parse(html.UnescapeString(match[1]))
			if err != nil {
				t.Fatal(err)
			}
			q := u.Query()
			if label != "Model size" && q.Get("size") != "24" {
				t.Fatalf("size lost in %s", u)
			}
			if label == "Model size" {
				wantSize, ok := map[string]string{"Any size": "", "≤ 4 GB": "4", "≤ 8 GB": "8", "≤ 16 GB": "16", "≤ 24 GB": "24", "≤ 32 GB": "32"}[html.UnescapeString(match[2])]
				if !ok || q.Get("size") != wantSize {
					t.Fatalf("wrong size tab: %s", match[0])
				}
			}
			if q.Has("board") || label != "Ranking" && q.Get("sort") != "compute" || label != "Models" && q.Get("model") != "large" {
				t.Fatalf("selection lost in %s", u)
			}
		}
	}
	if !(strings.Index(page, `aria-label="Ranking"`) < strings.Index(page, `aria-label="Model size"`) && strings.Index(page, `aria-label="Model size"`) < strings.Index(page, `aria-label="Models"`)) {
		t.Fatal("size tabs must sit between ranking and model tabs")
	}
	for _, order := range []string{"time", "compute", "tokens"} {
		empty := get("sort="+order+"&size=4&model=large", false)
		span := "7"
		if order == "time" {
			span = "8"
		}
		if !strings.Contains(empty, `colspan="`+span+`">No passing runs`) {
			t.Fatal("empty board column span wrong")
		}
	}
	// Filtering must happen before per-model best selection, so a model's eligible
	// smaller attempt is still shown when its overall best uses a larger file.
	if _, err := db.Exec("UPDATE runs SET model_name='small' WHERE id=?", ids[1]); err != nil {
		t.Fatal(err)
	}
	if got := rowIDs(get("sort=time&size=4", false)); !reflect.DeepEqual(got, []string{first}) {
		t.Fatalf("eligible attempt lost: %v", got)
	}
	for _, tc := range []struct {
		bytes int64
		want  []string
	}{{4000000000, []string{first}}, {4000000001, nil}} {
		if _, err := db.Exec("UPDATE runs SET model_bytes=? WHERE id=?", tc.bytes, first); err != nil {
			t.Fatal(err)
		}
		if got := rowIDs(get("sort=time&size=4", false)); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("decimal, inclusive limit at %d: %v, want %v", tc.bytes, got, tc.want)
		}
	}
}

func TestBackfillModelSize(t *testing.T) {
	c, db, first := deleteFixture(t)
	if err := os.Remove(filepath.Join(c.dataDir, "runs", first, "trace.jsonl")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE runs SET model_name='qwen3:8b',model_digest='' WHERE id=?", first); err != nil {
		t.Fatal(err)
	}
	// Insert through storage, then clear sizes to represent pre-migration runs.
	var ids []string
	for _, tc := range []struct{ model, digest, size string }{
		{"fresh-model", "fake", "18593967008"},
		{"renamed", "sha256:17052f91a42e97930aa6e28a6c6c06a983e6a58dbb00434885a0cf5313e376f7", "0"},
		{"mystery", "fake", "null"},
		{"qwen3:4b-instruct", "fake", "-1"},
		{"qwen3:8b", "fake", "1"},
	} {
		trace := traceWithSize(tc.model, tc.digest, tc.size)
		s, err := parseTrace(trace, "abc-001", patchHashHex([]byte(fixPatch)))
		if err != nil {
			t.Fatal(err)
		}
		id, err := storeRun(c, db, "abc-001", "user", "passed", "blind", trace, []byte(fixPatch), s)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if _, err := db.Exec("UPDATE runs SET model_bytes=NULL WHERE id<>?", ids[4]); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := backfillModelSize(c, db, false, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"18593967008 bytes, 18.6 GB (trace)", "13793441244 bytes, 13.8 GB (digest)", "2497293803 bytes, 2.5 GB (name)", "mystery unknown, skipped", "Dry run: 4 runs would be updated, 1 unknown."} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("preview lacks %q: %s", want, out.String())
		}
	}
	if err := adminCommand(context.Background(), c, db, []string{"admin", "backfill-model-size"}); err != nil {
		t.Fatal(err)
	}
	var filled int
	if err := db.QueryRow("SELECT count(*) FROM runs WHERE model_bytes IS NOT NULL").Scan(&filled); err != nil || filled != 1 {
		t.Fatalf("dry run wrote rows: %d %v", filled, err)
	}
	if err := adminCommand(context.Background(), c, db, []string{"admin", "backfill-model-size", "--yes"}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]int64{first: 5225388164, ids[0]: 18593967008, ids[1]: 13793441244, ids[2]: 0, ids[3]: 2497293803, ids[4]: 1} {
		var got sql.NullInt64
		if err := db.QueryRow("SELECT model_bytes FROM runs WHERE id=?", id).Scan(&got); err != nil || got.Valid != (want > 0) || got.Int64 != want {
			t.Fatalf("%s: %+v, want %d, %v", id, got, want, err)
		}
	}
	out.Reset()
	if err := backfillModelSize(c, db, true, &out); err != nil || !strings.Contains(out.String(), "Backfilled 0 runs, 1 unknown.") {
		t.Fatalf("repeat backfill: %s %v", out.String(), err)
	}
	for _, args := range [][]string{{"admin", "backfill-model-size", "--no"}, {"admin", "backfill-model-size", "--yes", "extra"}} {
		if err := adminCommand(context.Background(), c, db, args); err == nil {
			t.Fatal("bad flags accepted")
		}
	}
}

func TestModelSizeMigrationFrom013(t *testing.T) {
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
		if filepath.Base(name) > "013_run_compute.sql" {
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
	if _, err := db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('u','s','u@invalid','Player',1)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO challenges(id,title,difficulty,description,content_hash,image,featured_model,harness_version,created_at) VALUES('abc-001','Title','easy','Desc','hash','image','model','v1',1)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at,total_params,active_params) VALUES('old','abc-001','u','passed',60,40,100,1,'model','Q4','digest','v1',1,1000,1000)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("SELECT model_bytes FROM runs"); err == nil {
		t.Fatal("test fixture is not at 013")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := openDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	var size sql.NullInt64
	var tokens, compute int64
	if err := upgraded.QueryRow("SELECT model_bytes,tokens_total,compute_flops FROM runs WHERE id='old'").Scan(&size, &tokens, &compute); err != nil || size.Valid || tokens != 100 || compute != 200000 {
		t.Fatalf("migration lost existing data: %+v %d %d %v", size, tokens, compute, err)
	}
	var count int
	if err := upgraded.QueryRow("SELECT count(*) FROM schema_migrations WHERE version='014_run_model_bytes'").Scan(&count); err != nil || count != 1 {
		t.Fatal("014 not recorded", err)
	}
}
