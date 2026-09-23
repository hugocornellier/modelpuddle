package challenge

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"modelpuddle.com/puddle/internal/harness"
)

type tarEntry struct {
	name, link string
	content    []byte
	kind       byte
	mode       int64
}

func tarGzip(t *testing.T, entries []tarEntry) []byte {
	t.Helper()
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	tw := tar.NewWriter(z)
	for _, entry := range entries {
		kind := entry.kind
		if kind == 0 {
			kind = tar.TypeReg
		}
		mode := entry.mode
		if mode == 0 {
			mode = 0644
		}
		h := &tar.Header{Name: entry.name, Typeflag: kind, Mode: mode, Linkname: entry.link}
		if kind == tar.TypeReg {
			h.Size = int64(len(entry.content))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if kind == tar.TypeReg {
			if _, err := tw.Write(entry.content); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func testBundle(t *testing.T) []byte {
	t.Helper()
	return tarGzip(t, []tarEntry{
		{name: "./", kind: tar.TypeDir},
		{name: "challenge.yaml", content: []byte("id: abc-001\ntitle: Example\ndifficulty: easy\ndescription: description.md\nnode_version: 22.20.0\npublic_tests: tests/public\nallowed_paths: [src/]\nharness_version: TBD\n")},
		{name: "description.md", content: []byte("Fix the hook.\n")},
		{name: "repo/package.json", content: []byte(`{"name":"example","version":"1.0.0"}`)},
		{name: "repo/package-lock.json", content: []byte(`{"name":"example","lockfileVersion":3}`)},
		{name: "repo/src/useProfile.ts", content: []byte("export const value = 1;\n")},
		{name: "tests/public/basic.test.ts", content: []byte("test('example', () => {})\n")},
		{name: "scripts/run-tests.sh", content: []byte("#!/bin/sh\n"), mode: 0755},
	})
}

func testNode(t *testing.T) []byte {
	t.Helper()
	root := "node-v22.20.0-darwin-arm64/"
	return tarGzip(t, []tarEntry{
		{name: root, kind: tar.TypeDir},
		{name: root + "bin/node", content: []byte("#!/bin/sh\necho v22.20.0\n"), mode: 0755},
		{name: root + "lib/npm-cli.js", content: []byte("#!/bin/sh\nexit 0\n"), mode: 0755},
		{name: root + "bin/npm", kind: tar.TypeSymlink, link: "../lib/npm-cli.js"},
	})
}

type fakeDownloads struct {
	server   *httptest.Server
	store    Store
	remote   Remote
	requests atomic.Int32
}

func newFakeDownloads(t *testing.T, bundle, node []byte, wrongNodeHash bool) *fakeDownloads {
	t.Helper()
	bundleHash := sha256.Sum256(bundle)
	nodeHash := sha256.Sum256(node)
	if wrongNodeHash {
		nodeHash = sha256.Sum256([]byte("wrong"))
	}
	f := &fakeDownloads{remote: Remote{ID: "abc-001", Title: "Example", Difficulty: "easy", NodeVersion: "22.20.0", Bundle: "/bundle.tgz", SHA256: hex.EncodeToString(bundleHash[:]), Size: int64(len(bundle))}}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.requests.Add(1)
		if r.Method != http.MethodGet {
			t.Errorf("unexpected method %s", r.Method)
		}
		switch r.URL.Path {
		case "/api/challenges":
			json.NewEncoder(w).Encode(map[string]any{"challenges": []Remote{f.remote}})
		case "/bundle.tgz":
			w.Write(bundle)
		case "/node/v22.20.0/SHASUMS256.txt":
			fmt.Fprintf(w, "%s  node-v22.20.0-darwin-arm64.tar.gz\n", hex.EncodeToString(nodeHash[:]))
		case "/node/v22.20.0/node-v22.20.0-darwin-arm64.tar.gz":
			w.Write(node)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.server.Close)
	f.store = Store{Home: t.TempDir(), Server: f.server.URL, NodeBase: f.server.URL + "/node", OS: "darwin", Arch: "arm64"}
	f.store.RunNPM = func(ctx context.Context, bin, repo string) ([]byte, error) {
		if !strings.HasPrefix(bin, filepath.Join(f.store.Home, "runtimes")) {
			t.Errorf("npm did not receive pinned runtime: %s", bin)
		}
		return nil, os.MkdirAll(filepath.Join(repo, "node_modules"), 0755)
	}
	return f
}

func TestCatalogSetupAndOfflineReuse(t *testing.T) {
	f := newFakeDownloads(t, testBundle(t), testNode(t), false)
	items, offline, err := f.store.List(context.Background())
	if err != nil || offline || len(items) != 1 || items[0].ID != "abc-001" {
		t.Fatalf("server catalog: %+v offline=%v err=%v", items, offline, err)
	}
	var progress []string
	c, err := f.store.Ensure(context.Background(), items[0], func(s string) { progress = append(progress, s) })
	if err != nil || c.RuntimeBin == "" || c.Description != "Fix the hook.\n" || len(progress) < 4 {
		t.Fatalf("setup: %+v progress=%v err=%v", c, progress, err)
	}
	if _, err := os.Stat(filepath.Join(c.Dir, ".puddle-ready")); err != nil {
		t.Fatal(err)
	}
	run, ws, err := c.CreateRun(f.store.Home)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(run)
	tree, err := Tree(ws)
	if err != nil || strings.Contains(tree, "node_modules") || !strings.Contains(tree, "src/useProfile.ts") {
		t.Fatalf("workspace tree: %q %v", tree, err)
	}
	if info, err := os.Lstat(filepath.Join(ws, "node_modules")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("workspace dependencies: %v %v", info, err)
	}
	before := f.requests.Load()
	offlineStore := f.store
	offlineStore.Server = "http://127.0.0.1:1"
	offlineStore.NodeBase = "http://127.0.0.1:1/node"
	c, err = offlineStore.Ensure(context.Background(), items[0], nil)
	if err != nil || c.RuntimeBin == "" || f.requests.Load() != before {
		t.Fatalf("ready copy used network: %+v %v requests %d->%d", c, err, before, f.requests.Load())
	}
	items, offline, err = offlineStore.List(context.Background())
	if err != nil || !offline || len(items) != 1 || items[0].LocalDir == "" {
		t.Fatalf("offline catalog: %+v offline=%v err=%v", items, offline, err)
	}
	empty := Store{Home: t.TempDir(), Server: "http://127.0.0.1:1"}
	items, offline, err = empty.List(context.Background())
	if err != nil || !offline || len(items) != 0 {
		t.Fatalf("empty offline catalog: %+v offline=%v err=%v", items, offline, err)
	}
}

func TestBundleChecksAndUnsafeEntriesLeaveNoChallenge(t *testing.T) {
	for _, tc := range []struct {
		name   string
		bundle func(*testing.T) []byte
		mutate func(*Remote)
	}{
		{"wrong size", testBundle, func(r *Remote) { r.Size++ }},
		{"wrong sha256", testBundle, func(r *Remote) { r.SHA256 = strings.Repeat("0", 64) }},
		{"absolute path", func(t *testing.T) []byte { return tarGzip(t, []tarEntry{{name: "/escape", content: []byte("x")}}) }, nil},
		{"traversal", func(t *testing.T) []byte { return tarGzip(t, []tarEntry{{name: "../escape", content: []byte("x")}}) }, nil},
		{"symlink", func(t *testing.T) []byte {
			return tarGzip(t, []tarEntry{{name: "repo/link", kind: tar.TypeSymlink, link: "../../escape"}})
		}, nil},
		{"device", func(t *testing.T) []byte { return tarGzip(t, []tarEntry{{name: "repo/device", kind: tar.TypeChar}}) }, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeDownloads(t, tc.bundle(t), testNode(t), false)
			if tc.mutate != nil {
				tc.mutate(&f.remote)
			}
			_, err := f.store.Ensure(context.Background(), f.remote, nil)
			if err == nil {
				t.Fatal("unsafe bundle accepted")
			}
			entries, readErr := os.ReadDir(filepath.Join(f.store.Home, "challenges"))
			if readErr != nil || len(entries) != 0 {
				t.Fatalf("failed bundle left files: %v %v", entries, readErr)
			}
		})
	}
}

func TestNodeChecksumAndNPMFailure(t *testing.T) {
	f := newFakeDownloads(t, testBundle(t), testNode(t), true)
	_, err := f.store.Ensure(context.Background(), f.remote, nil)
	if err == nil || !strings.Contains(err.Error(), "SHASUMS256 mismatch") {
		t.Fatalf("Node checksum: %v", err)
	}
	if entries, err := os.ReadDir(filepath.Join(f.store.Home, "runtimes")); err != nil || len(entries) != 0 {
		t.Fatalf("failed Node install left files: %v %v", entries, err)
	}
	f = newFakeDownloads(t, testBundle(t), testNode(t), false)
	f.store.RunNPM = func(ctx context.Context, bin, repo string) ([]byte, error) {
		os.MkdirAll(filepath.Join(repo, "node_modules"), 0755)
		return []byte("one\ntwo\nnpm failed\n"), errors.New("exit 1")
	}
	_, err = f.store.Ensure(context.Background(), f.remote, nil)
	if err == nil || !strings.Contains(err.Error(), "npm failed") {
		t.Fatalf("npm failure: %v", err)
	}
	path := f.store.challengePath(f.remote)
	if _, err := os.Stat(filepath.Join(path, "repo", "node_modules")); !os.IsNotExist(err) {
		t.Fatalf("partial node_modules remained: %v", err)
	}
	if _, err := os.Stat(filepath.Join(path, ".puddle-ready")); !os.IsNotExist(err) {
		t.Fatalf("ready marker written after npm failure: %v", err)
	}
}

func TestNodeArchiveRejectsEscapingLink(t *testing.T) {
	node := tarGzip(t, []tarEntry{
		{name: "node-v22.20.0-darwin-arm64/", kind: tar.TypeDir},
		{name: "node-v22.20.0-darwin-arm64/bin/node", content: []byte("x"), mode: 0755},
		{name: "node-v22.20.0-darwin-arm64/bin/npm", kind: tar.TypeSymlink, link: "../../../../escape"},
	})
	f := newFakeDownloads(t, testBundle(t), node, false)
	_, err := f.store.Ensure(context.Background(), f.remote, nil)
	if err == nil || !strings.Contains(err.Error(), "unsafe archive symlink") {
		t.Fatalf("escaping Node link: %v", err)
	}
}

func TestArchiveExtractionCap(t *testing.T) {
	bundle := tarGzip(t, []tarEntry{{name: "repo/large", content: bytes.Repeat([]byte("x"), 1025)}})
	path := filepath.Join(t.TempDir(), "bundle.tgz")
	if err := os.WriteFile(path, bundle, 0600); err != nil {
		t.Fatal(err)
	}
	if err := extractArchive(path, t.TempDir(), 1024, "", false); err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatalf("extraction cap: %v", err)
	}
}

func TestDownloadedChallengeKeepsModelVisibleFiles(t *testing.T) {
	original, err := Load("../../../challenges/abc-001")
	if err != nil {
		t.Fatal(err)
	}
	entries := []tarEntry{}
	for _, top := range []string{"challenge.yaml", "description.md", "repo", "tests/public", "scripts"} {
		base := filepath.Join(original.Dir, top)
		err := filepath.WalkDir(base, func(name string, item os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(original.Dir, name)
			if err != nil {
				return err
			}
			if rel == filepath.Join("repo", "node_modules") {
				if item.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if item.IsDir() {
				return nil
			}
			if item.Type()&os.ModeSymlink != 0 {
				return errors.New("unexpected source symlink")
			}
			b, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			info, err := item.Info()
			if err != nil {
				return err
			}
			entries = append(entries, tarEntry{name: filepath.ToSlash(rel), content: b, mode: int64(info.Mode().Perm())})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	f := newFakeDownloads(t, tarGzip(t, entries), testNode(t), false)
	downloaded, err := f.store.Ensure(context.Background(), f.remote, nil)
	if err != nil || downloaded.Description != original.Description {
		t.Fatalf("downloaded description differs: %v", err)
	}
	_, originalWS, err := original.CreateRun(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, downloadedWS, err := downloaded.CreateRun(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	originalTree, err := Tree(originalWS)
	if err != nil {
		t.Fatal(err)
	}
	downloadedTree, err := Tree(downloadedWS)
	if err != nil || downloadedTree != originalTree {
		t.Fatalf("model-visible tree differs:\noriginal %q\ndownloaded %q\nerror %v", originalTree, downloadedTree, err)
	}
	cfg, err := harness.LoadDefault()
	if err != nil || cfg.Version != "0.1.2-dev" {
		t.Fatalf("harness version: %q %v", cfg.Version, err)
	}
	renderPrompt := func(c Challenge, tree string) string {
		return strings.ReplaceAll(strings.ReplaceAll(cfg.SystemPromptTemplate, "{{description}}", c.Description), "{{file_tree}}", tree)
	}
	if renderPrompt(original, originalTree) != renderPrompt(downloaded, downloadedTree) {
		t.Fatal("downloaded challenge changed the rendered system prompt")
	}
}

func TestNPMDisablesInstallScriptsAndUsesPinnedPATH(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0755); err != nil {
		t.Fatal(err)
	}
	argsFile, pathFile := filepath.Join(t.TempDir(), "args"), filepath.Join(t.TempDir(), "path")
	t.Setenv("NPM_ARGS_CAPTURE", argsFile)
	t.Setenv("NPM_PATH_CAPTURE", pathFile)
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" > \"$NPM_ARGS_CAPTURE\"\nprintf '%s\\n' \"$PATH\" > \"$NPM_PATH_CAPTURE\"\n"
	if err := os.WriteFile(filepath.Join(bin, "npm"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	s := Store{}
	if out, err := s.npm(context.Background(), bin, t.TempDir()); err != nil || len(out) != 0 {
		t.Fatalf("fake npm: %q %v", out, err)
	}
	args, err := os.ReadFile(argsFile)
	if err != nil || string(args) != "ci --ignore-scripts --no-audit --no-fund\n" {
		t.Fatalf("npm args: %q %v", args, err)
	}
	path, err := os.ReadFile(pathFile)
	if err != nil || !strings.HasPrefix(string(path), bin+string(os.PathListSeparator)) {
		t.Fatalf("npm PATH: %q %v", path, err)
	}
}
