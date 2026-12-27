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

func TestDownloadRoutesAndAboutInstallCommand(t *testing.T) {
	c, db, _ := deleteFixture(t)
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	get := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	if before := get("/download/latest.json"); before.Code != 404 || !strings.Contains(before.Body.String(), "No release is available") || !strings.HasPrefix(before.Header().Get("Content-Type"), "text/plain") {
		t.Fatal("unpublished release did not return a plain 404")
	}
	if about := get("/about"); about.Code != 200 || !strings.Contains(about.Body.String(), "curl -fsSL \\\n  https://modelpuddle.com/install.sh | sh\n<span class=\"ps\">$ </span>puddle login\n<span class=\"ps\">$ </span>puddle bench --preset minimal \\\n  --challenges all --submit</pre>") || strings.Contains(about.Body.String(), "puddle submit --last --blind</pre>") {
		t.Fatal("/about install instructions missing or out of order")
	}
	if challenge := get("/c/abc-001"); challenge.Code != 200 || strings.Contains(pageWithoutStyle(challenge.Body.String()), "Patch scope") {
		t.Fatal("challenge still displays Patch scope")
	}
	installer := get("/install.sh")
	wantInstaller, err := assets.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	if installer.Code != 200 || installer.Header().Get("Content-Type") != "text/plain; charset=utf-8" || installer.Header().Get("Cache-Control") != "no-cache" || installer.Header().Get("X-Content-Type-Options") != "nosniff" || !bytes.Equal(installer.Body.Bytes(), wantInstaller) {
		t.Fatal("installer route does not serve embedded bytes and headers")
	}
	root := filepath.Join(c.dataDir, "releases")
	if err := os.MkdirAll(filepath.Join(root, "1.2.3"), 0750); err != nil {
		t.Fatal(err)
	}
	files := []struct{ path, kind, cache string }{
		{"latest.json", "application/json", "no-cache"},
		{"latest-darwin-arm64.txt", "text/plain", "no-cache"},
		{"latest-darwin-amd64.txt", "text/plain", "no-cache"},
		{"latest-linux-arm64.txt", "text/plain", "no-cache"},
		{"latest-linux-amd64.txt", "text/plain", "no-cache"},
		{"1.2.3/puddle-darwin-arm64.gz", "application/gzip", "public, max-age=31536000, immutable"},
		{"1.2.3/puddle-darwin-amd64.gz", "application/gzip", "public, max-age=31536000, immutable"},
		{"1.2.3/puddle-linux-arm64.gz", "application/gzip", "public, max-age=31536000, immutable"},
		{"1.2.3/puddle-linux-amd64.gz", "application/gzip", "public, max-age=31536000, immutable"},
	}
	for _, file := range files {
		content := []byte("release " + file.path)
		if err := os.WriteFile(filepath.Join(root, file.path), content, 0640); err != nil {
			t.Fatal(err)
		}
		res := get("/download/" + file.path)
		if res.Code != 200 || res.Header().Get("Content-Type") != file.kind || res.Header().Get("Cache-Control") != file.cache || res.Header().Get("X-Content-Type-Options") != "nosniff" || !bytes.Equal(res.Body.Bytes(), content) {
			t.Fatalf("download %s: HTTP %d, type %q", file.path, res.Code, res.Header().Get("Content-Type"))
		}
	}
	for _, path := range []string{
		"/download", "/download/", "/download/latest-windows-amd64.txt", "/download/latest-linux-riscv64.txt",
		"/download/1.2/puddle-linux-amd64.gz", "/download/1.2.3/puddle-windows-amd64.gz", "/download/1.2.3/puddle-linux-riscv64.gz",
		"/download/../latest.json", "/download/%2e%2e/latest.json", "/download/1.2.3%2fpuddle-linux-amd64.gz", "/download/1.2.3/puddle-linux%2famd64.gz",
	} {
		if res := get(path); res.Code != 404 {
			t.Fatalf("invalid download %s returned %d", path, res.Code)
		}
	}
	if err := os.Remove(filepath.Join(root, "latest-linux-arm64.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "latest.json"), filepath.Join(root, "latest-linux-arm64.txt")); err != nil {
		t.Fatal(err)
	}
	if res := get("/download/latest-linux-arm64.txt"); res.Code != 404 {
		t.Fatal("symlinked manifest was served")
	}
	if err := os.Symlink(filepath.Join(root, "1.2.3"), filepath.Join(root, "1.2.4")); err != nil {
		t.Fatal(err)
	}
	if res := get("/download/1.2.4/puddle-linux-amd64.gz"); res.Code != 404 {
		t.Fatal("symlinked release directory was followed")
	}
	realRoot := root + "-real"
	if err := os.Rename(root, realRoot); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realRoot, root); err != nil {
		t.Fatal(err)
	}
	if res := get("/download/latest.json"); res.Code != 404 {
		t.Fatal("symlinked releases directory was followed")
	}
}
