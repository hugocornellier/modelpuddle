package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func decompileFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"challenge.yaml":                 "id: decompile-001\nkind: decompile\ntitle: Decompile a ledger\ndifficulty: easy\ndescription: description.md\nallowed_paths: [src/]\npublic_tests: tests/public\ngrade_tests: secret/tests/grade\nharness_version: 0.1.3-dev\ncontext_window: 65536\n",
		"description.md":                 "Decompile it.",
		"README.md":                      "maintainer notes",
		"repo/include/ledger.h":          "struct Ledger {};\n",
		"repo/src/ledger.cpp":            "// TODO: translate ledger_init\n",
		"repo/reference/listing.asm":     "; code\n",
		"runner/puddle_report.py":        "print('report')\n",
		"runner/image.bin":               "\x00\x01\x02\x03",
		"runner/image.json":              `{"base": 268435456}`,
		"runner/config.json":             `{"test_module": "test_ledger", "stub_source": "src/ledger.cpp", "public": {"seed": 1, "random_cases": 2}}`,
		"scripts/run-tests.sh":           "#!/bin/sh\necho test\n",
		"scripts/verify.sh":              "#!/bin/sh\n",
		"tests/public/test_ledger.py":    "TESTS = []\n",
		"secret/tests/grade/config.json": `{"seed": 2, "random_cases": 3}`,
		"secret/source/ledger.c":         "int x;\n",
	}
	for name, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func bundleNames(t *testing.T, bundle []byte) []string {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(bundle))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	var names []string
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, h.Name)
	}
	return names
}

func TestDecompileChallengePublishesWithoutNode(t *testing.T) {
	dir := decompileFixture(t)
	m, err := readChallenge(dir)
	if err != nil || m.Kind != "decompile" || m.NodeVersion != "" || m.ContextWindow != 65536 {
		t.Fatalf("readChallenge: %+v %v", m, err)
	}
	bundle, _, err := buildChallengeBundle(dir, m)
	if err != nil {
		t.Fatal(err)
	}
	names := strings.Join(bundleNames(t, bundle), "\n")
	for _, want := range []string{"runner/image.bin", "runner/puddle_report.py", "runner/config.json", "tests/public/test_ledger.py", "scripts/run-tests.sh", "repo/src/ledger.cpp"} {
		if !strings.Contains(names, want) {
			t.Fatalf("bundle lacks %s:\n%s", want, names)
		}
	}
	for _, bad := range []string{"secret", "README.md", "verify.sh"} {
		if strings.Contains(names, bad) {
			t.Fatalf("bundle leaks %s:\n%s", bad, names)
		}
	}
	if err := os.Remove(filepath.Join(dir, "runner", "image.bin")); err != nil {
		t.Fatal(err)
	}
	if _, err := readChallenge(dir); err == nil || !strings.Contains(err.Error(), "runner/image.bin") {
		t.Fatalf("missing image must be refused: %v", err)
	}
	// A Node challenge still needs its package files and a Node pin.
	if _, err := readChallenge(fixtureChallenge(t)); err != nil {
		t.Fatal(err)
	}
}

func TestChallengeListingHidesOtherKindsFromOldClients(t *testing.T) {
	c, db, _ := deleteFixture(t)
	sha := strings.Repeat("a", 64)
	if _, err := db.Exec("UPDATE challenges SET node_version='22.20.0',bundle_sha256=?,bundle_size=10 WHERE id='abc-001'", sha); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO challenges(id,title,difficulty,description,content_hash,image,featured_model,harness_version,created_at,node_version,bundle_sha256,bundle_size,context_window,kind) VALUES('decompile-001','Ledger','easy','Desc','hash2','image','','0.1.3-dev',2,'',?,12,65536,'decompile')", strings.Repeat("b", 64)); err != nil {
		t.Fatal(err)
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	ids := func(query string) string {
		t.Helper()
		res, err := http.Get(srv.URL + "/api/challenges" + query)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var listing struct {
			Challenges []challengeListing `json:"challenges"`
		}
		if err := json.NewDecoder(res.Body).Decode(&listing); err != nil || res.StatusCode != 200 {
			t.Fatalf("%s: %d %v", query, res.StatusCode, err)
		}
		var out []string
		for _, ch := range listing.Challenges {
			out = append(out, ch.ID+":"+ch.Kind+":"+ch.NodeVersion)
		}
		return strings.Join(out, " ")
	}
	if got := ids(""); got != "abc-001:webdev:22.20.0" {
		t.Fatalf("default listing: %q", got)
	}
	if got := ids("?kinds=webdev,decompile"); got != "abc-001:webdev:22.20.0 decompile-001:decompile:" {
		t.Fatalf("both kinds: %q", got)
	}
	if got := ids("?kinds=all"); got != "abc-001:webdev:22.20.0 decompile-001:decompile:" {
		t.Fatalf("all kinds: %q", got)
	}
	if got := ids("?kinds=decompile"); got != "decompile-001:decompile:" {
		t.Fatalf("decompile only: %q", got)
	}
}

type recordingCommands struct{ calls [][]string }

func (r *recordingCommands) LookPath(string) error { return nil }
func (r *recordingCommands) Run(_ context.Context, name string, args []string, _ io.Reader, _, _ io.Writer) error {
	r.calls = append(r.calls, append([]string{name}, args...))
	return nil
}

func TestRenameChallengeMovesEverything(t *testing.T) {
	c := config{dataDir: t.TempDir()}
	db, err := openDB(c.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	source := fixtureChallenge(t)
	m, err := publishChallenge(context.Background(), c, db, source, func(context.Context, string, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO challenge_tags(challenge_id,tag) VALUES(?,'lang-typescript')", m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES('user','sub','private@example.test','Player',1)"); err != nil {
		t.Fatal(err)
	}
	runID := strings.Repeat("b", 24)
	if _, err = db.Exec("INSERT INTO runs(id,challenge_id,user_id,status,tokens_in,tokens_out,tokens_total,human_turns,model_name,model_quant,model_digest,harness_version,submitted_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)", runID, m.ID, "user", "passed", 60, 40, 100, 1, "model", "Q4", "digest", "v1", int64(1700000000000000000)); err != nil {
		t.Fatal(err)
	}
	files, err := releaseFiles(source)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Join(c.dataDir, "import"), 0770); err != nil {
		t.Fatal(err)
	}
	if err = copyRelease(source, filepath.Join(c.dataDir, "import", m.ID), files); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	cmds := &recordingCommands{}
	if err = renameChallenge(context.Background(), c, db, m.ID, "webdev-001", false, &out, cmds); err != nil {
		t.Fatal(err)
	}
	var count int
	if db.QueryRow("SELECT count(*) FROM challenges WHERE id=?", m.ID).Scan(&count); count != 1 || len(cmds.calls) != 0 || !strings.Contains(out.String(), "dry run") {
		t.Fatalf("dry run changed something: %d %v %s", count, cmds.calls, out.String())
	}
	out.Reset()
	if err = renameChallenge(context.Background(), c, db, m.ID, "webdev-001", true, &out, cmds); err != nil {
		t.Fatalf("rename: %v\n%s", err, out.String())
	}
	newDir := filepath.Join(c.dataDir, "challenges", "webdev-001")
	newFiles, err := releaseFiles(newDir)
	if err != nil {
		t.Fatal(err)
	}
	newHash, err := challengeHash(newDir, newFiles)
	if err != nil {
		t.Fatal(err)
	}
	var id, hash, image, bundleSHA string
	if err = db.QueryRow("SELECT id,content_hash,image,bundle_sha256 FROM challenges").Scan(&id, &hash, &image, &bundleSHA); err != nil {
		t.Fatal(err)
	}
	if id != "webdev-001" || hash != newHash || image != "modelpuddle-challenge-webdev-001:"+newHash[:16] {
		t.Fatalf("challenge row: %s %s %s", id, hash, image)
	}
	var runChallenge, alias string
	db.QueryRow("SELECT challenge_id FROM runs WHERE id=?", runID).Scan(&runChallenge)
	db.QueryRow("SELECT new_id FROM challenge_aliases WHERE old_id=?", m.ID).Scan(&alias)
	if runChallenge != "webdev-001" || alias != "webdev-001" {
		t.Fatalf("run %q alias %q", runChallenge, alias)
	}
	var tagChallenge string
	if err := db.QueryRow("SELECT challenge_id FROM challenge_tags WHERE tag='lang-typescript'").Scan(&tagChallenge); err != nil || tagChallenge != "webdev-001" {
		t.Fatalf("tags not moved: %q %v", tagChallenge, err)
	}
	if len(cmds.calls) != 1 || strings.Join(cmds.calls[0], " ") != "docker tag modelpuddle-challenge-abc-001:"+m.ID[:0]+strings.TrimPrefix(image, "modelpuddle-challenge-webdev-001") {
		// The old image name is the published one; only check the shape.
		if len(cmds.calls) != 1 || cmds.calls[0][0] != "docker" || cmds.calls[0][1] != "tag" || cmds.calls[0][3] != image {
			t.Fatalf("docker calls: %v", cmds.calls)
		}
	}
	if _, err = os.Stat(filepath.Join(c.dataDir, "challenges", m.ID)); !os.IsNotExist(err) {
		t.Fatal("old challenge directory still exists")
	}
	yaml, _ := os.ReadFile(filepath.Join(newDir, "challenge.yaml"))
	importYAML, _ := os.ReadFile(filepath.Join(c.dataDir, "import", "webdev-001", "challenge.yaml"))
	if !strings.Contains(string(yaml), "\nid: webdev-001\n") && !strings.HasPrefix(string(yaml), "id: webdev-001\n") || !strings.Contains(string(importYAML), "id: webdev-001") {
		t.Fatalf("challenge.yaml ids not rewritten: %q / %q", yaml, importYAML)
	}
	bundles, _ := filepath.Glob(filepath.Join(c.dataDir, "bundles", "*.tar.gz"))
	if len(bundles) != 1 || !strings.Contains(bundles[0], "webdev-001-"+bundleSHA[:16]) {
		t.Fatalf("bundles: %v", bundles)
	}
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Get(srv.URL + "/c/" + m.ID + "?preset=guided")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 301 || res.Header.Get("Location") != "/c/webdev-001?preset=guided" {
		t.Fatalf("alias redirect: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	res, err = http.Get(srv.URL + "/c/webdev-001?preset=guided")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(body), "puddle bench --preset minimal --challenge webdev-001 --submit") {
		t.Fatalf("renamed challenge page: %d", res.StatusCode)
	}
}
