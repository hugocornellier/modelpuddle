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

type goTransport func(*http.Request) (*http.Response, error)

func (f goTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fakeGoClient(t *testing.T, body []byte, requests *int) *http.Client {
	t.Helper()
	return &http.Client{Transport: goTransport(func(r *http.Request) (*http.Response, error) {
		*requests++
		if r.Method != "GET" || r.URL.Host != "go.dev" || r.URL.Path != "/dl/go"+GoStdVersion+".linux-amd64.tar.gz" {
			t.Errorf("unexpected runtime request: %s %s", r.Method, r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body))), Header: make(http.Header)}, nil
	})}
}

func TestGoStdPlatformPins(t *testing.T) {
	for _, tc := range []struct{ os, arch, platform, sum string }{
		{"darwin", "arm64", "darwin-arm64", "dd3908cf20959d798c1e06ebe5b72213f0505ce01373b40ce3110975a6cd99c2"},
		{"darwin", "amd64", "darwin-amd64", "b6f8e931e4ab497fcde6da8ae4499a58f9d258e55c8a80824a516eae5950a750"},
		{"linux", "arm64", "linux-arm64", "a06e99309dbcbdca1a8ccd2282c3ee146e55930886e26b4f1193269587165f49"},
		{"linux", "amd64", "linux-amd64", "65efbc80fdc1fa2cd2631cad5b481777a68e8725f34e89f50fc6ac714e379b40"},
	} {
		pin, err := (Store{OS: tc.os, Arch: tc.arch}).goStdArchive()
		if err != nil || pin.platform != tc.platform || pin.sha256 != tc.sum {
			t.Fatalf("%s/%s pin: %+v: %v", tc.os, tc.arch, pin, err)
		}
	}
}

func TestGoStdUnsupportedAndChecksum(t *testing.T) {
	kind, err := lookupChallengeKind("go")
	if err != nil {
		t.Fatal(err)
	}
	requests := 0
	s := Store{Home: t.TempDir(), OS: "windows", Arch: "amd64", Client: fakeGoClient(t, []byte("wrong archive"), &requests)}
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

func TestGoStdInstallAndReuse(t *testing.T) {
	archive := tarGzip(t, []tarEntry{
		{name: "go/bin/go", content: []byte("#!/bin/sh\nexit 0\n"), mode: 0755},
	})
	requests := 0
	s := Store{Home: t.TempDir(), OS: "linux", Arch: "amd64", Client: fakeGoClient(t, archive, &requests)}
	pin, _ := s.goStdArchive()
	// The successful fake archive has its own local digest. Production calls
	// always obtain a compiled pin through goStdArchive, never from HTTP.
	pin.sha256 = fmt.Sprintf("%x", sha256.Sum256(archive))
	bin, err := s.installGoStd(context.Background(), pin)
	if err != nil || requests != 1 {
		t.Fatalf("install: %s: %v (%d)", bin, err, requests)
	}
	for i := 0; i < 2; i++ {
		again, err := s.prepareGoStdRuntime(context.Background(), Challenge{}, func(string) {})
		if err != nil || again != bin || requests != 1 {
			t.Fatalf("reuse: %s: %v (%d)", again, err, requests)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(s.Home, "runtimes"))
	if len(entries) != 1 {
		t.Fatalf("staging files left: %v", entries)
	}
}

func TestGoStdBadArchiveAndExecutable(t *testing.T) {
	for _, entry := range []tarEntry{
		{name: "go/bin/go", content: []byte("not executable"), mode: 0644},
		{name: "go/../escape", content: []byte("escape")},
		{name: "go/bin/go", kind: '2', link: "../../escape"},
	} {
		archive := tarGzip(t, []tarEntry{entry})
		requests := 0
		s := Store{Home: t.TempDir(), OS: "linux", Arch: "amd64", Client: fakeGoClient(t, archive, &requests)}
		pin, _ := s.goStdArchive()
		pin.sha256 = fmt.Sprintf("%x", sha256.Sum256(archive))
		if _, err := s.installGoStd(context.Background(), pin); err == nil {
			t.Fatalf("accepted %+v", entry)
		}
		entries, _ := os.ReadDir(filepath.Join(s.Home, "runtimes"))
		if len(entries) != 0 {
			t.Fatalf("failed setup left files: %v", entries)
		}
	}
}

func TestGoKindSetupAndOffline(t *testing.T) {
	bundle := tarGzip(t, []tarEntry{
		{name: "challenge.yaml", content: []byte("id: abc-001\nkind: go\ndescription: description.md\nallowed_paths: [src/]\n")},
		{name: "description.md", content: []byte("Fix it.\n")},
		{name: "repo/go.mod", content: []byte("module example.com/todos\n\ngo 1.27\n")},
		{name: "repo/src/todos.go", content: []byte("package todos\n")},
		{name: "scripts/run-tests.sh", content: []byte("#!/bin/sh\n"), mode: 0755},
	})
	f := newFakeDownloads(t, bundle, nil, false)
	f.remote.Kind, f.remote.NodeVersion = "go", ""
	pin, _ := f.store.goStdArchive()
	bin := filepath.Join(f.store.goStdPath(pin), "bin")
	if err := os.MkdirAll(bin, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	f.store.RunNPM = func(context.Context, string, string) ([]byte, error) {
		t.Fatal("Go must not run npm")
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
	f.store.Client = &http.Client{Transport: goTransport(func(*http.Request) (*http.Response, error) { return nil, errors.New("offline") })}
	ready, err := f.store.Ensure(context.Background(), f.remote, nil)
	if err != nil || ready.RuntimeBin != bin || f.requests.Load() != before {
		t.Fatalf("offline reuse: %+v: %v", ready, err)
	}
	items, offline, err := f.store.List(context.Background())
	if err != nil || !offline || len(items) != 1 || items[0].Kind != "go" {
		t.Fatalf("offline catalog: %+v: %v", items, err)
	}
	if err := os.Remove(filepath.Join(bin, "go")); err != nil {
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
		t.Fatal("missing runtime silently fell back to system Go")
	}
	if _, err := (Store{Home: t.TempDir()}).Ensure(context.Background(), Remote{ID: "go-001", Kind: "go"}, nil); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Fatalf("offline error: %v", err)
	}
}

func TestGoKindMetadata(t *testing.T) {
	for _, id := range []string{"go-001"} {
		c, err := Load(filepath.Join("../../../challenges", id))
		if err != nil || c.Meta.Kind != "go" || c.Meta.NodeVersion != "" {
			t.Fatalf("Load %s: %+v: %v", id, c.Meta, err)
		}
	}
	r := Remote{ID: "go-001", Kind: "go", Title: "T", Difficulty: "easy", Size: 1, SHA256: strings.Repeat("a", 64), Bundle: "/bundle.tgz"}
	if err := validateRemote(r); err != nil {
		t.Fatal(err)
	}
	r.NodeVersion = "1.27.3"
	if err := validateRemote(r); err == nil {
		t.Fatal("Go accepted node_version")
	}
}
