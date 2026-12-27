package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadChallengeContextWindow(t *testing.T) {
	write := func(extra string) string {
		dir := t.TempDir()
		meta := "id: ppc-001\ntitle: T\ndifficulty: easy\ndescription: description.md\nnode_version: 22.20.0\nallowed_paths: [src/]\nharness_version: 0.1.2-dev\n" + extra
		if err := os.WriteFile(filepath.Join(dir, "challenge.yaml"), []byte(meta), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "description.md"), []byte("Do it."), 0644); err != nil {
			t.Fatal(err)
		}
		for _, d := range []string{"repo", "tests/public", "secret/tests/grade"} {
			if err := os.MkdirAll(filepath.Join(dir, d), 0755); err != nil {
				t.Fatal(err)
			}
		}
		for _, f := range []string{"repo/package.json", "repo/package-lock.json"} {
			if err := os.WriteFile(filepath.Join(dir, f), []byte("{}"), 0644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	m, err := readChallenge(write("context_window: 65536\n"))
	if err != nil || m.ContextWindow != 65536 {
		t.Fatalf("context_window: %d, %v", m.ContextWindow, err)
	}
	if m, err = readChallenge(write("")); err != nil || m.ContextWindow != 0 {
		t.Fatalf("absent context_window: %d, %v", m.ContextWindow, err)
	}
	for _, bad := range []string{"context_window: -1\n", "context_window: 64K\n", "context_window: 2097152\n"} {
		if _, err := readChallenge(write(bad)); err == nil || !strings.Contains(err.Error(), "context_window") {
			t.Fatalf("%q: want a context_window error, got %v", bad, err)
		}
	}
}

func TestChallengeContextWindowShown(t *testing.T) {
	c, db, _ := deleteFixture(t)
	if _, err := db.Exec("INSERT INTO challenges(id,title,difficulty,description,content_hash,image,featured_model,harness_version,created_at,node_version,bundle_sha256,bundle_size,context_window) VALUES('ppc-001','Wide','easy','Desc','hash2','image','','0.1.2-dev',2,'22.20.0',?,10,65536)", strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	// ppc-002 sets the old base window itself, so it keeps 16K on a 64K harness.
	if _, err := db.Exec("INSERT INTO challenges(id,title,difficulty,description,content_hash,image,featured_model,harness_version,created_at,node_version,bundle_sha256,bundle_size,context_window) VALUES('ppc-002','Narrow','easy','Desc','hash3','image','','0.1.2-dev',3,'22.20.0',?,10,16384)", strings.Repeat("c", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE challenges SET node_version='22.20.0',bundle_sha256=?,bundle_size=10 WHERE id='abc-001'", strings.Repeat("b", 64)); err != nil {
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
			t.Fatalf("%s: %d", path, res.StatusCode)
		}
		return string(body)
	}
	// abc-001 sets no context_window: it runs with the newest bench harness's base window
	// (65,536 tokens from 0.3.5-dev), not the 16,384 of the harnesses before it.
	if harnessBases[newestBenchHarness()].NumCtx != 65536 {
		t.Fatalf("newest bench harness %q, base window %d", newestBenchHarness(), harnessBases[newestBenchHarness()].NumCtx)
	}
	for id, want := range map[string]string{"ppc-001": "64K tokens", "ppc-002": "16K tokens", "abc-001": "64K tokens"} {
		if page := get("/c/" + id); !strings.Contains(page, "<dt>Context window</dt><dd>"+want+"</dd>") {
			t.Fatalf("%s: context window fact %q missing", id, want)
		}
	}
	var listing struct {
		Challenges []challengeListing `json:"challenges"`
	}
	if err := json.Unmarshal([]byte(get("/api/challenges")), &listing); err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, ch := range listing.Challenges {
		got[ch.ID] = ch.ContextWindow
	}
	if got["ppc-001"] != 65536 || got["ppc-002"] != 16384 || got["abc-001"] != 65536 {
		t.Fatalf("listing context windows: %v", got)
	}
}

func thinkTrace(patch []byte, think bool) []byte {
	start := `{"event":"run.start","challenge_id":"abc-001","harness_version":"0.1.2-dev","model_identity":{"name":"qwen3.8:27b","quantization_level":"Q4_K_M"}`
	if think {
		start += `,"think":true`
	}
	return []byte(`{"event":"schema","version":1}` + "\n" + start + "}\n" +
		`{"event":"llm.response","prompt_eval_count":1000,"eval_count":200,"thinking_tokens_est":120}` + "\n" +
		`{"event":"llm.response","prompt_eval_count":1200,"eval_count":34,"thinking_tokens_est":20}` + "\n" +
		`{"event":"run.end","reason":"done","totals":{"prompt_tokens":2200,"completion_tokens":234,"total_tokens":2434,"human_turns":1},"final_patch_sha256":"` + hash(string(patch)) + `"}` + "\n")
}

func TestThinkingRecordedAndShown(t *testing.T) {
	patch := []byte("--- a/src/x.ts\n+++ b/src/x.ts\n@@ -1 +1 @@\n-a\n+b\n")
	s, err := parseTrace(thinkTrace(patch, true), "abc-001", hash(string(patch)))
	if err != nil || !s.Think {
		t.Fatalf("think trace: %+v %v", s, err)
	}
	if s, err = parseTrace(thinkTrace(patch, false), "abc-001", hash(string(patch))); err != nil || s.Think {
		t.Fatalf("plain trace: %+v %v", s, err)
	}
	c, db, id := deleteFixture(t)
	if _, err := db.Exec("UPDATE runs SET think=1 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	asBoardRuns(t, db)
	dir := filepath.Join(c.dataDir, "runs", id)
	if err := os.WriteFile(filepath.Join(dir, "trace.jsonl"), thinkTrace(patch, true), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "final.patch"), patch, 0600); err != nil {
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
			t.Fatalf("%s: %d", path, res.StatusCode)
		}
		return string(body)
	}
	if board := get("/c/abc-001?sort=tokens"); !strings.Contains(board, `<span class="tag thinking">thinking</span>`) {
		t.Fatal("board row is not tagged thinking")
	}
	page := get("/r/" + id)
	for _, want := range []string{"Thinking: used", ">thinking ~120</span>", ">thinking ~20</span>", "~140 thinking</span>"} {
		if !strings.Contains(page, want) {
			t.Fatalf("run page lacks %q", want)
		}
	}
}
