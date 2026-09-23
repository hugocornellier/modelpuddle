package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"
)

func bundleContents(t *testing.T, body []byte) map[string]string {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	if gz.Name != "" || !gz.ModTime.IsZero() {
		t.Fatal("gzip header carries filename or time")
	}
	tr := tar.NewReader(gz)
	contents := map[string]string{}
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
		if _, exists := contents[h.Name]; exists {
			t.Fatalf("duplicate bundle entry: %s", h.Name)
		}
		if h.Uid != 0 || h.Gid != 0 || h.ModTime.Unix() != 0 {
			t.Fatalf("un-normalized header for %s: %+v", h.Name, h)
		}
		if h.Typeflag == tar.TypeDir {
			if h.Mode != 0755 {
				t.Fatalf("directory mode %s: %o", h.Name, h.Mode)
			}
			contents[h.Name] = ""
		} else if h.Typeflag == tar.TypeReg {
			wantMode := int64(0644)
			if h.Name == "scripts/run-tests.sh" {
				wantMode = 0755
			}
			if h.Mode != wantMode {
				t.Fatalf("file mode %s: %o", h.Name, h.Mode)
			}
			b, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			contents[h.Name] = string(b)
		} else {
			t.Fatalf("unexpected tar entry type %s: %d", h.Name, h.Typeflag)
		}
	}
	want := append([]string(nil), names...)
	sort.Strings(want)
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("tar entries not sorted: %v", names)
	}
	return contents
}

func TestChallengeBundleDeterminismAndExclusions(t *testing.T) {
	dir := fixtureChallenge(t)
	for name, body := range map[string]string{
		"README.md": "maintainer solution", "NOTES.md": "private notes", "solution.md": "answer", "scripts/run-tests.sh": "run", "scripts/verify.sh": "private verifier", "repo/node_modules/a.js": "dependency", "repo/dist/out.js": "built", "repo/.git/config": "git metadata",
	} {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	meta, err := readChallenge(dir)
	if err != nil {
		t.Fatal(err)
	}
	one, digest, err := buildChallengeBundle(dir, meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(dir, "repo/src/a.js"), time.Now().Add(-24*time.Hour), time.Now()); err != nil {
		t.Fatal(err)
	}
	two, second, err := buildChallengeBundle(dir, meta)
	if err != nil || digest != second || !bytes.Equal(one, two) {
		t.Fatal("bundle build is not byte deterministic", err)
	}
	sum := sha256.Sum256(one)
	if digest != hex.EncodeToString(sum[:]) {
		t.Fatal("bundle digest mismatch")
	}
	contents := bundleContents(t, one)
	for _, name := range []string{"challenge.yaml", "description.md", "repo/", "repo/package.json", "tests/", "tests/public/", "scripts/", "scripts/run-tests.sh"} {
		if _, ok := contents[name]; !ok {
			t.Fatalf("missing bundle entry %s", name)
		}
	}
	for name, body := range contents {
		if strings.Contains(name, "secret") || strings.Contains(name, "node_modules") || strings.Contains(name, ".git") || strings.Contains(name, "dist/") || name == "README.md" || name == "NOTES.md" || name == "solution.md" || name == "scripts/verify.sh" || body == "hidden" || body == "dependency" || body == "private verifier" {
			t.Fatalf("private or generated content in bundle: %s", name)
		}
	}
	if _, err := os.Stat("../challenges/abc-001/challenge.yaml"); err == nil {
		real, err := readChallenge("../challenges/abc-001")
		if err != nil {
			t.Fatal(err)
		}
		b, _, err := buildChallengeBundle("../challenges/abc-001", real)
		if err != nil {
			t.Fatal(err)
		}
		entries := bundleContents(t, b)
		want := []string{
			"challenge.yaml", "description.md", "repo/", "repo/index.html", "repo/package-lock.json", "repo/package.json", "repo/src/", "repo/src/App.tsx", "repo/src/SettingsPage.tsx", "repo/src/api.ts", "repo/src/main.tsx", "repo/src/useProfile.ts", "repo/tsconfig.json", "repo/vite.config.ts", "scripts/", "scripts/run-tests.sh", "tests/", "tests/public/", "tests/public/loading-profile.test.tsx", "tests/public/one-request.test.tsx", "tests/public/right-user.test.tsx",
		}
		for _, name := range want {
			if _, ok := entries[name]; !ok {
				t.Fatalf("abc-001 bundle missing %s", name)
			}
		}
		if len(entries) != len(want) {
			t.Fatalf("abc-001 bundle contains unexpected entries: %v", entries)
		}
		for name, content := range entries {
			if strings.HasPrefix(name, "secret/") || strings.Contains(name, "same-user-rerender.test.tsx") || strings.Contains(name, "changed-user.test.tsx") || strings.Contains(content, "grade-switch-from") || strings.Contains(content, "same-user-rerender.test.tsx") || name == "README.md" || name == "scripts/verify.sh" {
				t.Fatal("abc-001 secret test appeared in bundle")
			}
		}
	}
}

func TestABC001RunnerModeFromPublishedCopy(t *testing.T) {
	source := "../challenges/abc-001"
	if _, err := os.Stat(filepath.Join(source, "challenge.yaml")); os.IsNotExist(err) {
		t.Skip("abc-001 source is not available")
	} else if err != nil {
		t.Fatal(err)
	}
	meta, err := readChallenge(source)
	if err != nil {
		t.Fatal(err)
	}
	fromSource, digest, err := buildChallengeBundle(source, meta)
	if err != nil {
		t.Fatal(err)
	}
	bundleContents(t, fromSource) // Checks the runner's 0755 mode and every other file's 0644 mode.
	c := config{dataDir: t.TempDir()}
	db, err := openDB(c.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := publishChallenge(context.Background(), c, db, source, func(context.Context, string, string, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	published := filepath.Join(c.dataDir, "challenges", "abc-001")
	if err := filepath.WalkDir(published, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type().IsRegular() {
			return os.Chmod(path, 0640)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(published, "scripts/run-tests.sh"))
	if err != nil || info.Mode().Perm() != 0640 {
		t.Fatalf("published runner was not 0640: %v", err)
	}
	publishedMeta, err := readChallenge(published)
	if err != nil {
		t.Fatal(err)
	}
	fromPublished, publishedDigest, err := buildChallengeBundle(published, publishedMeta)
	if err != nil || digest != publishedDigest || !bytes.Equal(fromSource, fromPublished) {
		t.Fatalf("published copy produced a different bundle: %v", err)
	}
	bundleContents(t, fromPublished)
}

func TestChallengeBundleRequiresRunTestsScript(t *testing.T) {
	dir := fixtureChallenge(t)
	meta, err := readChallenge(dir)
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "scripts/run-tests.sh")
	if err := os.Remove(script); err != nil {
		t.Fatal(err)
	}
	if _, _, err := buildChallengeBundle(dir, meta); err == nil {
		t.Fatal("missing run-tests.sh accepted")
	}
	if err := os.Symlink(filepath.Join(dir, "repo/src/a.js"), script); err != nil {
		t.Fatal(err)
	}
	if _, _, err := buildChallengeBundle(dir, meta); err == nil {
		t.Fatal("symlinked run-tests.sh accepted")
	}
	if err := os.Remove(script); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(script, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := buildChallengeBundle(dir, meta); err == nil {
		t.Fatal("nonregular run-tests.sh accepted")
	}
}

func TestChallengeBundleRejectsUnsafeSources(t *testing.T) {
	dir := fixtureChallenge(t)
	meta, err := readChallenge(dir)
	if err != nil {
		t.Fatal(err)
	}
	meta.GradeTests = []string{"tests/public"}
	if _, _, err := buildChallengeBundle(dir, meta); err == nil {
		t.Fatal("included grade_tests path accepted")
	}
	configFile := filepath.Join(dir, "challenge.yaml")
	configBody, err := os.ReadFile(configFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configFile, append(configBody, []byte("grade_tests: tests/public\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	parsed, err := readChallenge(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := buildChallengeBundle(dir, parsed); err == nil {
		t.Fatal("grade_tests from challenge.yaml entered bundle")
	}
	c := config{dataDir: t.TempDir()}
	db, err := openDB(c.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := publishChallenge(context.Background(), c, db, dir, func(context.Context, string, string, string) error {
		t.Fatal("unsafe challenge reached image build")
		return nil
	}); err == nil {
		t.Fatal("publish accepted an included grade_tests path")
	}
	if entries, err := os.ReadDir(filepath.Join(c.dataDir, "bundles")); err == nil && len(entries) != 0 {
		t.Fatal("failed publish left a public bundle")
	}
	meta.GradeTests = []string{"secret/tests/grade"}
	if err := os.Symlink(filepath.Join(dir, "repo/src/a.js"), filepath.Join(dir, "scripts-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "repo/src/a.js"), filepath.Join(dir, "scripts/link")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := buildChallengeBundle(dir, meta); err == nil {
		t.Fatal("symlink in selected tree accepted")
	}
	if err := os.Remove(filepath.Join(dir, "scripts/link")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "scripts/pipe"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := buildChallengeBundle(dir, meta); err == nil {
		t.Fatal("device-like special file in selected tree accepted")
	}
	if err := os.Remove(filepath.Join(dir, "scripts/pipe")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "repo/secret"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "repo/secret/grade.txt"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := buildChallengeBundle(dir, meta); err == nil {
		t.Fatal("nested secret directory accepted")
	}
}

func TestChallengeBundleAPIAndPublish(t *testing.T) {
	c := config{dataDir: t.TempDir()}
	db, err := openDB(c.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	get := func(url string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
		return w
	}
	if res := get("/api/challenges"); res.Code != 200 || res.Body.String() != "{\"challenges\":[]}\n" {
		t.Fatalf("empty challenge list: %d %q", res.Code, res.Body.String())
	}
	if res := get("/download/challenges/abc-001-0123456789abcdef.tar.gz"); res.Code != 404 {
		t.Fatal("unpublished bundle served")
	}
	source := fixtureChallenge(t)
	if _, err := publishChallenge(context.Background(), c, db, source, func(context.Context, string, string, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	// Publishing writes the archive and its metadata together.
	var digest, version string
	var size int64
	if err := db.QueryRow("SELECT node_version,bundle_sha256,bundle_size FROM challenges WHERE id='abc-001'").Scan(&version, &digest, &size); err != nil || version != "22.20.0" || size <= 0 {
		t.Fatalf("publish did not store bundle metadata: %v", err)
	}
	name := "abc-001-" + digest[:16] + ".tar.gz"
	stored, err := os.ReadFile(filepath.Join(c.dataDir, "bundles", name))
	if err != nil || int64(len(stored)) != size {
		t.Fatalf("publish did not write bundle: %v", err)
	}
	res := get("/download/challenges/" + name)
	if res.Code != 200 || res.Header().Get("Content-Type") != "application/gzip" || res.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" || res.Header().Get("X-Content-Type-Options") != "nosniff" || !bytes.Equal(res.Body.Bytes(), stored) {
		t.Fatalf("bundle download invalid: %d %v", res.Code, res.Header())
	}
	if _, ok := bundleContents(t, res.Body.Bytes())["scripts/run-tests.sh"]; !ok {
		t.Fatal("served archive has no test runner")
	}
	list := get("/api/challenges")
	if list.Code != 200 || list.Header().Get("Cache-Control") != "no-cache" || list.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("list headers: %d %v", list.Code, list.Header())
	}
	var result struct {
		Challenges []challengeListing `json:"challenges"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &result); err != nil || len(result.Challenges) != 1 || result.Challenges[0].ID != "abc-001" || result.Challenges[0].Bundle != "/download/challenges/"+name || result.Challenges[0].SHA256 != digest || result.Challenges[0].Size != size || result.Challenges[0].Title == "" || result.Challenges[0].Difficulty != "easy" || result.Challenges[0].NodeVersion != "22.20.0" {
		t.Fatalf("list contract: %v %+v", err, result)
	}
	for _, bad := range []string{"/download/challenges/abc-001-123.tar.gz", "/download/challenges/abc-001-" + strings.Repeat("f", 16) + ".tar.gz", "/download/challenges/../" + name, "/download/challenges/%2e%2e/" + name, "/download/challenges/abc-001%2f" + digest[:16] + ".tar.gz", "/download/challenges/ABC-001-" + digest[:16] + ".tar.gz"} {
		if res := get(bad); res.Code != 404 {
			t.Fatalf("unsafe bundle URL %s: %d", bad, res.Code)
		}
	}
	if err := os.Remove(filepath.Join(c.dataDir, "bundles", name)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(c.dataDir, "challenges/abc-001/challenge.yaml"), filepath.Join(c.dataDir, "bundles", name)); err != nil {
		t.Fatal(err)
	}
	if res := get("/download/challenges/" + name); res.Code != 404 {
		t.Fatal("symlinked bundle served")
	}
}

func TestChallengeListOrderingAndBundleBackfill(t *testing.T) {
	c := config{dataDir: t.TempDir()}
	db, err := openDB(c.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, id := range []string{"zeta-002", "alpha-001"} {
		source := fixtureChallenge(t)
		file := filepath.Join(source, "challenge.yaml")
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.Replace(body, []byte("id: abc-001"), []byte("id: "+id), 1)
		if err := os.WriteFile(file, body, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := publishChallenge(context.Background(), c, db, source, func(context.Context, string, string, string) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	// A directory without a published database row is not listed.
	if err := os.MkdirAll(filepath.Join(c.dataDir, "challenges", "unpublished-003"), 0700); err != nil {
		t.Fatal(err)
	}
	a := &app{c: c, db: db}
	getList := func() ([]challengeListing, int) {
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/challenges", nil))
		var result struct {
			Challenges []challengeListing `json:"challenges"`
		}
		json.Unmarshal(w.Body.Bytes(), &result)
		return result.Challenges, w.Code
	}
	if list, status := getList(); status != 200 || len(list) != 2 || list[0].ID != "alpha-001" || list[1].ID != "zeta-002" {
		t.Fatalf("list not sorted/published only: %d %+v", status, list)
	}
	if _, err := db.Exec("UPDATE challenges SET node_version=NULL,bundle_sha256=NULL,bundle_size=NULL"); err != nil {
		t.Fatal(err)
	}
	if _, status := getList(); status != 503 {
		t.Fatalf("missing backfill returned %d, want 503", status)
	}
	missing := httptest.NewRecorder()
	a.routes().ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/api/challenges", nil))
	if missing.Header().Get("Cache-Control") != "no-cache" {
		t.Fatal("unavailable challenge list did not use no-cache")
	}
	for _, item := range []string{"alpha-001", "zeta-002"} {
		matches, err := filepath.Glob(filepath.Join(c.dataDir, "bundles", item+"-*.tar.gz"))
		if err != nil || len(matches) != 1 {
			t.Fatalf("bundle files %s: %v %v", item, matches, err)
		}
		if err := os.Remove(matches[0]); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := buildPublishedBundles(context.Background(), c, db, false, &out); err != nil {
		t.Fatal(err)
	}
	if _, status := getList(); status != 503 {
		t.Fatal("dry run changed metadata")
	}
	if entries, _ := os.ReadDir(filepath.Join(c.dataDir, "bundles")); len(entries) != 0 {
		t.Fatal("dry run wrote bundles")
	}
	if !strings.Contains(out.String(), "alpha-001 would build bundle") || !strings.Contains(out.String(), "zeta-002 would build bundle") {
		t.Fatal("dry run omitted challenge")
	}
	out.Reset()
	if err := buildPublishedBundles(context.Background(), c, db, true, &out); err != nil {
		t.Fatal(err)
	}
	if list, status := getList(); status != 200 || len(list) != 2 || list[0].ID != "alpha-001" {
		t.Fatalf("applied backfill: %d %+v", status, list)
	}
}
