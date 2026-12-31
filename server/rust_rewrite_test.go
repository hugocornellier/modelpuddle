package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	testGPL    = "                    GNU GENERAL PUBLIC LICENSE\n                       Version 3, 29 June 2007\n\n the license text\n"
	testNotice = "# Notice\n\nPorted from Example <Sim>.\n"
)

// rustFixture is a small rust challenge folder; own adds a LICENSE and a NOTICE.md to it.
func rustFixture(t *testing.T, id string, own bool) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"challenge.yaml":              "id: " + id + "\nkind: rust\ntitle: Title of " + id + "\ndifficulty: easy\ndescription: description.md\nallowed_paths: [src/]\nharness_version: 0.1.3-dev\n",
		"description.md":              "Write it in Rust. See rust-rewrite-001 and rust-001.",
		"repo/Cargo.toml":             "[package]\n",
		"repo/Cargo.lock":             "version = 4\n",
		"repo/src/a.js":               "bug\n",
		"scripts/run-tests.sh":        "#!/bin/sh\n",
		"tests/public/public_test.rs": "public",
		"secret/tests/grade/grade.rs": "hidden",
	}
	if own {
		files["LICENSE"], files["NOTICE.md"] = testGPL, testNotice
	}
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// rustRewriteApp has rust-001 and rust-rewrite-001 published, the second under its own license.
func rustRewriteApp(t *testing.T) *app {
	t.Helper()
	c := config{dataDir: t.TempDir()}
	db, err := openDB(c.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for id, own := range map[string]bool{"rust-001": false, "rust-rewrite-001": true} {
		build := func(_ context.Context, _, image, _ string) error {
			if !strings.HasPrefix(image, "modelpuddle-challenge-"+id+":") {
				t.Errorf("%s: image %s", id, image)
			}
			return nil
		}
		if _, err := publishChallenge(context.Background(), c, db, rustFixture(t, id, own), build); err != nil {
			t.Fatal(id, err)
		}
	}
	return &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
}

func getPage(a *app, path, frame string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", path, nil)
	if frame != "" {
		r.Header.Set("Turbo-Frame", frame)
	}
	a.routes().ServeHTTP(w, r)
	return w
}

// rust-rewrite-001 has a dash inside its type. It must stay apart from rust-001 wherever an ID
// is read, and its category must show and filter as Rust Rewrite.
func TestRustRewriteCategory(t *testing.T) {
	a := rustRewriteApp(t)
	ctx := context.Background()
	for id, tags := range map[string][]string{"rust-001": {"lang-rust", "task-bugfix"}, "rust-rewrite-001": {"task-rust-rewrite", "lang-rust"}} {
		if err := setChallengeTags(ctx, a.db, id, tags, true, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
	}
	var list struct {
		Challenges []struct {
			ID, Bundle string
			Tags       []string
		}
	}
	if err := json.Unmarshal(getPage(a, "/api/challenges?kinds=rust", "").Body.Bytes(), &list); err != nil || len(list.Challenges) != 2 {
		t.Fatalf("catalog: %v %+v", err, list)
	}
	if one := list.Challenges[1]; one.ID != "rust-rewrite-001" || !reflect.DeepEqual(one.Tags, []string{"lang-rust", "task-rust-rewrite"}) {
		t.Fatalf("catalog entry: %+v", one)
	}
	for _, one := range list.Challenges {
		if w := getPage(a, one.Bundle, ""); w.Code != 200 || !strings.Contains(bundleContents(t, w.Body.Bytes())["challenge.yaml"], "id: "+one.ID+"\n") {
			t.Fatalf("%s: download %d", one.Bundle, w.Code)
		}
	}
	for query, shown := range map[string]map[string]bool{
		"task-rust-rewrite": {"rust-rewrite-001": true},
		"task-bugfix":       {"rust-001": true},
		"lang-rust":         {"rust-001": true, "rust-rewrite-001": true},
	} {
		page := getPage(a, "/challenges?category="+query, "").Body.String()
		if !strings.Contains(page, `value="task-rust-rewrite"`) || !strings.Contains(page, "Rust Rewrite") {
			t.Fatal("no Rust Rewrite category in the filter")
		}
		body := tagSection(t, page, `<table class="challenge-table">`, "</tbody>")
		for _, id := range []string{"rust-001", "rust-rewrite-001"} {
			row := body[:strings.Index(body, `href="/c/`+id+`"`)]
			row = row[strings.LastIndex(row, "<tr "):]
			if hidden := strings.Contains(row, ` class="filtered-out">`); hidden == shown[id] {
				t.Fatalf("category %s: %s hidden %v", query, id, hidden)
			}
		}
	}
	if short, full := getPage(a, "/challenges?tag=rust-rewrite", ""), getPage(a, "/challenges?category=task-rust-rewrite", ""); short.Code != 200 || tagSection(t, short.Body.String(), `<table class="challenge-table">`, "</tbody>") != tagSection(t, full.Body.String(), `<table class="challenge-table">`, "</tbody>") {
		t.Fatalf("/challenges?tag=rust-rewrite (%d) does not show the Rust Rewrite category", short.Code)
	}
	page := getPage(a, "/c/rust-rewrite-001", "").Body.String()
	if !strings.Contains(page, `<a class="tag" href="/?tag=task-rust-rewrite">Rust Rewrite</a>`) || !strings.Contains(page, `<span class="cid">rust-rewrite-001</span>`) {
		t.Fatal("challenge page lacks its category or ID")
	}
	if got := inlineCID.FindAllString("rust-rewrite-001, rust-001", -1); !reflect.DeepEqual(got, []string{"rust-rewrite-001", "rust-001"}) {
		t.Fatalf("IDs in text: %v", got)
	}
	if got, err := challengeList("TEST", "rust-rewrite-001,rust-005,rust-001"); err != nil || !reflect.DeepEqual(got, []string{"rust-001", "rust-005", "rust-rewrite-001"}) {
		t.Fatalf("challenge list: %v %v", got, err)
	}
	if files, err := challengeFiles(a.c.dataDir, "rust-001"); err != nil || len(files) == 0 || strings.Contains(strings.Join(files, " "), "rewrite") {
		t.Fatalf("files of rust-001: %v %v", files, err)
	}
}
