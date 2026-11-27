package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
			wantCell := `<dt>Model size</dt><dd class="big">` + formatModelBytes(size) + `</dd><dd>Q4</dd>`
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
