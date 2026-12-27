package challenge

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func fakeFlutterClient(body []byte, requests *int) *http.Client {
	return &http.Client{Transport: goTransport(func(r *http.Request) (*http.Response, error) {
		*requests++
		if r.Method != "GET" || r.URL.Host != "storage.googleapis.com" {
			return nil, fmt.Errorf("unexpected request: %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body)), Header: make(http.Header)}, nil
	})}
}

const fakeFlutterScript = `#!/bin/sh
mkdir -p "$PUB_CACHE" .dart_tool
printf '{"configVersion":2,"packages":[]}\n' > .dart_tool/package_config.json
printf '{}\n' > .dart_tool/package_graph.json
printf '%s\n' "$*" >> "$PUB_CACHE/commands"
`

func writeFakeFlutter(t *testing.T, target string, pin flutterStdArchive) {
	t.Helper()
	for _, name := range []string{"bin/flutter", "bin/dart", "bin/cache/dart-sdk/bin/dart", "bin/cache/artifacts/engine/" + pin.host + "/flutter_tester"} {
		p := filepath.Join(target, name)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(fakeFlutterScript), 0755); err != nil {
			t.Fatal(err)
		}
	}
}

func flutterArchive(t *testing.T, zipped bool, entries []tarEntry) []byte {
	t.Helper()
	var b bytes.Buffer
	if zipped {
		z := zip.NewWriter(&b)
		for _, e := range entries {
			h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
			mode := os.FileMode(e.mode)
			if e.kind == tar.TypeSymlink {
				mode |= os.ModeSymlink
			}
			h.SetMode(mode)
			f, err := z.CreateHeader(h)
			if err != nil {
				t.Fatal(err)
			}
			if e.kind == tar.TypeSymlink {
				_, err = io.WriteString(f, e.link)
			} else {
				_, err = f.Write(e.content)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	tw := tar.NewWriter(&b)
	for _, e := range entries {
		kind := e.kind
		if kind == 0 {
			kind = tar.TypeReg
		}
		if err := tw.WriteHeader(&tar.Header{Name: e.name, Typeflag: kind, Linkname: e.link, Size: int64(len(e.content)), Mode: e.mode}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(e.content); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	// A valid tar may have padding beyond its two end blocks. The xz process
	// must finish and verify its checksum rather than receive a premature SIGPIPE.
	b.Write(make([]byte, 128<<10))
	cmd := exec.Command("xz", "-c")
	cmd.Stdin = &b
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestFlutterPinsAndRefusals(t *testing.T) {
	for _, tc := range []struct{ os, arch, sum string }{
		{"darwin", "arm64", "6545b85938745dc5070e9faf2adf70233c1811009d87fe6d27bfcda5a04b7698"},
		{"darwin", "amd64", "0dc38b4038a0b002a6258696a5b327a58473c175c9e334b9f329ef7d79a4fdcd"},
		{"linux", "amd64", "25ed8c3c29d51a7353f2a944310b478af8214920639524b19c50a19e6c044c5a"},
	} {
		pin, err := (Store{OS: tc.os, Arch: tc.arch}).flutterStdArchive()
		if err != nil || pin.sha256 != tc.sum || !strings.Contains(pin.archive, FlutterStdVersion) {
			t.Fatalf("pin: %+v: %v", pin, err)
		}
	}
	requests := 0
	s := Store{Home: t.TempDir(), OS: "linux", Arch: "arm64", Client: fakeFlutterClient([]byte("bad"), &requests)}
	if _, err := s.prepareFlutterStdRuntime(context.Background(), Challenge{}, func(string) {}); err == nil || !strings.Contains(err.Error(), "linux/arm64") || requests != 0 {
		t.Fatalf("unsupported: %v (%d)", err, requests)
	}
	s.Arch = "amd64"
	if _, err := s.prepareFlutterStdRuntime(context.Background(), Challenge{}, func(string) {}); err == nil || !strings.Contains(err.Error(), "sha256 did not match") || requests != 1 {
		t.Fatalf("checksum: %v (%d)", err, requests)
	}
	files, _ := os.ReadDir(filepath.Join(s.Home, "runtimes"))
	if len(files) != 0 {
		t.Fatalf("failed install left %v", files)
	}
}

func TestFlutterInstallReuseAndExtraction(t *testing.T) {
	for _, zipped := range []bool{true, false} {
		t.Run(fmt.Sprint(zipped), func(t *testing.T) {
			s := Store{Home: t.TempDir(), OS: "linux", Arch: "amd64"}
			pin, _ := s.flutterStdArchive()
			if zipped {
				pin.archive = "fake.zip"
			} else {
				pin.archive = "fake.tar.xz"
			}
			var entries []tarEntry
			for _, n := range []string{"bin/flutter", "bin/dart", "bin/cache/dart-sdk/bin/dart", "bin/cache/artifacts/engine/linux-x64/flutter_tester"} {
				entries = append(entries, tarEntry{name: "flutter/" + n, mode: 0755, content: []byte(fakeFlutterScript)})
			}
			entries = append(entries, tarEntry{name: "flutter/LICENSE", mode: 0644, content: []byte("license")}, tarEntry{name: "flutter/LICENSE.link", kind: tar.TypeSymlink, link: "LICENSE"})
			archive := flutterArchive(t, zipped, entries)
			pin.sha256 = fmt.Sprintf("%x", sha256.Sum256(archive))
			requests := 0
			s.Client = fakeFlutterClient(archive, &requests)
			bin, err := s.installFlutterStd(context.Background(), pin)
			if err != nil {
				t.Fatal(err)
			}
			if link, err := os.Readlink(filepath.Join(s.flutterStdPath(pin), "LICENSE.link")); err != nil || link != "LICENSE" {
				t.Fatalf("safe relative symlink: %s: %v", link, err)
			}
			again, err := s.installFlutterStd(context.Background(), pin)
			if err != nil || bin != again || requests != 1 {
				t.Fatalf("reuse %s %v (%d)", again, err, requests)
			}
			for _, bad := range [][]tarEntry{
				{{name: "flutter/../escape", content: []byte("bad")}},
				{{name: "flutter/bin/flutter", kind: tar.TypeSymlink, link: "../../escape"}},
				{{name: "flutter/a", kind: tar.TypeSymlink, link: "b"}, {name: "flutter/a/file", content: []byte("bad")}},
				{{name: "/absolute", content: []byte("bad")}},
			} {
				root := t.TempDir()
				file := filepath.Join(root, "archive")
				dst := filepath.Join(root, "out")
				os.Mkdir(dst, 0755)
				os.WriteFile(file, flutterArchive(t, zipped, bad), 0644)
				if err := extractFlutterArchive(context.Background(), file, dst, zipped); err == nil {
					t.Fatalf("unsafe archive accepted: %+v", bad)
				}
			}
			// Executability and complete host artifacts are part of readiness.
			os.Chmod(filepath.Join(bin, "flutter"), 0644)
			if _, err := flutterStdBin(s.flutterStdPath(pin), pin); err == nil {
				t.Fatal("non-executable Flutter accepted")
			}
		})
	}
}

func TestFlutterKindSetupAndOffline(t *testing.T) {
	bundle := tarGzip(t, []tarEntry{
		{name: "challenge.yaml", content: []byte("id: abc-001\nkind: flutter\ndescription: description.md\nallowed_paths: [lib/]\n")},
		{name: "description.md", content: []byte("Fix it.\n")},
		{name: "repo/pubspec.yaml", content: []byte("name: fixture\n")},
		{name: "repo/pubspec.lock", content: []byte("locked\n")},
		{name: "scripts/run-tests.sh", content: []byte("#!/bin/sh\n"), mode: 0755},
	})
	f := newFakeDownloads(t, bundle, nil, false)
	f.remote.Kind, f.remote.NodeVersion = "flutter", ""
	pin, _ := f.store.flutterStdArchive()
	target := f.store.flutterStdPath(pin)
	writeFakeFlutter(t, target, pin)
	bin := filepath.Join(target, "bin")
	f.store.RunNPM = func(context.Context, string, string) ([]byte, error) {
		t.Fatal("Flutter must not run npm")
		return nil, nil
	}
	var progress []string
	c, err := f.store.Ensure(context.Background(), f.remote, func(s string) { progress = append(progress, s) })
	if err != nil || c.RuntimeBin != bin || len(progress) != 5 {
		t.Fatalf("setup: %+v: %v (%v)", c, err, progress)
	}
	if _, err := os.Stat(filepath.Join(c.Dir, ".puddle-ready")); err != nil {
		t.Fatal(err)
	}
	commands, err := os.ReadFile(filepath.Join(target, "pub-cache", "commands"))
	if err != nil || string(commands) != "config --no-analytics\n--disable-analytics\npub get --enforce-lockfile\n" {
		t.Fatalf("preparation commands: %s: %v", commands, err)
	}
	before := f.requests.Load()
	f.store.Client = &http.Client{Transport: goTransport(func(*http.Request) (*http.Response, error) { return nil, errors.New("offline") })}
	ready, err := f.store.Ensure(context.Background(), f.remote, nil)
	if err != nil || ready.RuntimeBin != bin || f.requests.Load() != before {
		t.Fatalf("offline reuse: %+v: %v", ready, err)
	}
	again, _ := os.ReadFile(filepath.Join(target, "pub-cache", "commands"))
	if !bytes.Equal(commands, again) {
		t.Fatal("offline reuse ran package preparation")
	}
	lockPath := filepath.Join(c.Dir, "repo", "pubspec.lock")
	if err := os.WriteFile(lockPath, []byte("changed lock\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.LoadReady(f.remote); err == nil {
		t.Fatal("changed lock accepted as ready")
	}
	if err := os.WriteFile(lockPath, []byte("locked\n"), 0644); err != nil {
		t.Fatal(err)
	}
	items, offline, err := f.store.List(context.Background())
	if err != nil || !offline || len(items) != 1 || items[0].Kind != "flutter" {
		t.Fatalf("offline catalog: %+v: %v", items, err)
	}
	if err := os.Remove(filepath.Join(bin, "flutter")); err != nil {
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
		t.Fatal("missing runtime silently fell back to system Flutter")
	}
	if _, err := (Store{Home: t.TempDir()}).Ensure(context.Background(), Remote{ID: "flutter-001", Kind: "flutter"}, nil); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Fatalf("offline error: %v", err)
	}
}

func TestFlutterKindMetadata(t *testing.T) {
	if got := strings.Join(challengeKindNames()[:5], ","); got != "webdev,decompile,python,go,flutter" {
		t.Fatalf("registry order: %s", got)
	}
	for _, id := range []string{"flutter-001", "dart-001"} {
		c, err := Load(filepath.Join("../../../challenges", id))
		if err != nil || c.Meta.Kind != "flutter" || c.Meta.NodeVersion != "" {
			t.Fatalf("Load %s: %+v: %v", id, c.Meta, err)
		}
	}
	r := Remote{ID: "flutter-001", Kind: "flutter", Title: "T", Difficulty: "easy", Size: 1, SHA256: strings.Repeat("a", 64), Bundle: "/bundle.tgz"}
	if err := validateRemote(r); err != nil {
		t.Fatal(err)
	}
	r.NodeVersion = "1.27.3"
	if err := validateRemote(r); err == nil {
		t.Fatal("Flutter accepted node_version")
	}
}
