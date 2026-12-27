package challenge

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type pythonTransport func(*http.Request) (*http.Response, error)

func (f pythonTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fakePythonClient(t *testing.T, body []byte, requests *int) *http.Client {
	t.Helper()
	return &http.Client{Transport: pythonTransport(func(r *http.Request) (*http.Response, error) {
		*requests++
		if r.Method != "GET" || r.URL.Host != "github.com" || !strings.HasSuffix(r.URL.EscapedPath(), "-install_only.tar.gz") || !strings.Contains(r.URL.Path, PythonStdVersion) {
			t.Errorf("unexpected runtime request: %s %s", r.Method, r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body))), Header: make(http.Header)}, nil
	})}
}

func TestPythonStdPlatformPins(t *testing.T) {
	for _, tc := range []struct{ os, arch, platform, sum string }{
		{"darwin", "arm64", "aarch64-apple-darwin", "6ceba34fe78802853a30bde6f303a0a54f71f6ab07a673da34e90c0aa06c786e"},
		{"darwin", "amd64", "x86_64-apple-darwin", "9b8589eefb153cbe7cb652993d0ecc94aeb2fa13c1a2e8bc240f5f74f23bb21b"},
		{"linux", "arm64", "aarch64-unknown-linux-gnu", "d32487b853d6f5709019a471770be5e5d3e6bd2ac507e5629e2d6825565d3e71"},
		{"linux", "amd64", "x86_64-unknown-linux-gnu", "1ab2b6594d1c3d76cbebea09d6bc3e6ba68d8eb3b6322080375c4cc3dd188f34"},
	} {
		pin, err := (Store{OS: tc.os, Arch: tc.arch}).pythonStdArchive()
		if err != nil || pin.platform != tc.platform || pin.sha256 != tc.sum {
			t.Fatalf("%s/%s pin: %+v: %v", tc.os, tc.arch, pin, err)
		}
	}
}

func TestPythonStdUnsupportedAndChecksum(t *testing.T) {
	kind, err := lookupChallengeKind("python")
	if err != nil {
		t.Fatal(err)
	}
	requests := 0
	s := Store{Home: t.TempDir(), OS: "windows", Arch: "amd64", Client: fakePythonClient(t, []byte("wrong archive"), &requests)}
	_, err = kind.PrepareRuntime(s, context.Background(), Challenge{}, func(string) {})
	if err == nil || !strings.Contains(err.Error(), "windows/amd64") || requests != 0 {
		t.Fatalf("unsupported runtime: %v, requests %d", err, requests)
	}
	s.OS = "linux"
	_, err = kind.PrepareRuntime(s, context.Background(), Challenge{}, func(string) {})
	if err == nil || !strings.Contains(err.Error(), "sha256 did not match") || requests != 1 {
		t.Fatalf("checksum mismatch not refused: %v, requests %d", err, requests)
	}
	entries, _ := os.ReadDir(filepath.Join(s.Home, "runtimes"))
	if len(entries) != 0 {
		t.Fatalf("failed setup left files: %v", entries)
	}
}

func TestPythonStdInstallAndReuse(t *testing.T) {
	archive := tarGzip(t, []tarEntry{
		{name: "python/bin/python3.12", content: []byte("#!/bin/sh\nexit 0\n"), mode: 0755},
		{name: "python/bin/python3", kind: '2', link: "python3.12"},
	})
	requests := 0
	s := Store{Home: t.TempDir(), OS: "linux", Arch: "amd64", Client: fakePythonClient(t, archive, &requests)}
	pin, _ := s.pythonStdArchive()
	// The successful fake archive has its own local digest. Production calls
	// always obtain a compiled pin through pythonStdArchive, never from HTTP.
	pin.sha256 = fmt.Sprintf("%x", sha256.Sum256(archive))
	bin, err := s.installPythonStd(context.Background(), pin)
	if err != nil || requests != 1 {
		t.Fatalf("install: %s: %v (%d)", bin, err, requests)
	}
	for i := 0; i < 2; i++ {
		again, err := s.preparePythonStdRuntime(context.Background(), Challenge{}, func(string) {})
		if err != nil || again != bin || requests != 1 {
			t.Fatalf("reuse: %s: %v (%d)", again, err, requests)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(s.Home, "runtimes"))
	if len(entries) != 1 {
		t.Fatalf("staging files left: %v", entries)
	}
}

func TestPythonStdBadArchiveAndExecutable(t *testing.T) {
	for _, entry := range []tarEntry{
		{name: "python/bin/python3", content: []byte("not executable"), mode: 0644},
		{name: "python/../escape", content: []byte("escape")},
		{name: "python/bin/python3", kind: '2', link: "../../escape"},
	} {
		archive := tarGzip(t, []tarEntry{entry})
		requests := 0
		s := Store{Home: t.TempDir(), OS: "linux", Arch: "amd64", Client: fakePythonClient(t, archive, &requests)}
		pin, _ := s.pythonStdArchive()
		pin.sha256 = fmt.Sprintf("%x", sha256.Sum256(archive))
		if _, err := s.installPythonStd(context.Background(), pin); err == nil {
			t.Fatalf("accepted %+v", entry)
		}
		entries, _ := os.ReadDir(filepath.Join(s.Home, "runtimes"))
		if len(entries) != 0 {
			t.Fatalf("failed setup left files: %v", entries)
		}
	}
}

func TestPythonKindSetupAndOffline(t *testing.T) {
	bundle := tarGzip(t, []tarEntry{
		{name: "challenge.yaml", content: []byte("id: abc-001\nkind: python\ndescription: description.md\nallowed_paths: [src/]\n")},
		{name: "description.md", content: []byte("Fix it.\n")},
		{name: "repo/src/files.py", content: []byte("pass\n")},
		{name: "scripts/run-tests.sh", content: []byte("#!/bin/sh\n"), mode: 0755},
	})
	f := newFakeDownloads(t, bundle, nil, false)
	f.remote.Kind, f.remote.NodeVersion = "python", ""
	pin, _ := f.store.pythonStdArchive()
	bin := filepath.Join(f.store.pythonStdPath(pin), "bin")
	if err := os.MkdirAll(bin, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "python3"), []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	f.store.RunNPM = func(context.Context, string, string) ([]byte, error) {
		t.Fatal("Python must not run npm")
		return nil, nil
	}
	var progress []string
	c, err := f.store.Ensure(context.Background(), f.remote, func(s string) { progress = append(progress, s) })
	if err != nil || c.RuntimeBin != bin || len(progress) != 4 {
		t.Fatalf("setup: %+v: %v (%v)", c, err, progress)
	}
	if _, err := os.Stat(filepath.Join(c.Dir, ".puddle-ready")); err != nil {
		t.Fatal(err)
	}
	before := f.requests.Load()
	f.store.Client = &http.Client{Transport: pythonTransport(func(*http.Request) (*http.Response, error) { return nil, errors.New("offline") })}
	ready, err := f.store.Ensure(context.Background(), f.remote, nil)
	if err != nil || ready.RuntimeBin != bin || f.requests.Load() != before {
		t.Fatalf("offline reuse: %+v: %v", ready, err)
	}
	items, offline, err := f.store.List(context.Background())
	if err != nil || !offline || len(items) != 1 || items[0].Kind != "python" {
		t.Fatalf("offline catalog: %+v: %v", items, err)
	}
	if err := os.Remove(filepath.Join(bin, "python3")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.LoadReady(f.remote); err == nil {
		t.Fatal("missing runtime accepted as ready")
	}
	items, offline, err = f.store.List(context.Background())
	if err != nil || !offline || len(items) != 0 {
		t.Fatalf("incomplete offline catalog: %+v: %v", items, err)
	}
	if _, err := f.store.Ensure(context.Background(), f.remote, nil); err == nil {
		t.Fatal("missing runtime silently fell back to system Python")
	}
	if _, err := (Store{Home: t.TempDir()}).Ensure(context.Background(), Remote{ID: "python-001", Kind: "python"}, nil); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Fatalf("offline error: %v", err)
	}
}

func TestPythonKindMetadata(t *testing.T) {
	for _, id := range []string{"python-001", "sql-001"} {
		c, err := Load(filepath.Join("../../../challenges", id))
		if err != nil || c.Meta.Kind != "python" || c.Meta.NodeVersion != "" {
			t.Fatalf("Load %s: %+v: %v", id, c.Meta, err)
		}
	}
	r := Remote{ID: "python-001", Kind: "python", Title: "T", Difficulty: "easy", Size: 1, SHA256: strings.Repeat("a", 64), Bundle: "/bundle.tgz"}
	if err := validateRemote(r); err != nil {
		t.Fatal(err)
	}
	r.NodeVersion = "3.12.12"
	if err := validateRemote(r); err == nil {
		t.Fatal("Python accepted node_version")
	}
}
