package update

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func archive(t *testing.T, raw []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	if _, err := z.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func fixture(t *testing.T, version string, compressed []byte, mutate func(*Manifest)) (Updater, *atomic.Int32, string) {
	t.Helper()
	hash := sha256.Sum256(compressed)
	m := Manifest{Version: version, Builds: map[string]Build{"darwin-arm64": {File: version + "/puddle-darwin-arm64.gz", SHA256: hex.EncodeToString(hash[:]), Size: int64(len(compressed))}}}
	if mutate != nil {
		mutate(&m)
	}
	manifest, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet {
			t.Errorf("method %s", r.Method)
		}
		switch r.URL.Path {
		case "/download/latest.json":
			w.Write(manifest)
		case "/download/" + version + "/puddle-darwin-arm64.gz":
			w.Write(compressed)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	dir := t.TempDir()
	exe := filepath.Join(dir, "puddle")
	if err := os.WriteFile(exe, []byte("old binary"), 0755); err != nil {
		t.Fatal(err)
	}
	return Updater{Version: "1.2.3", Server: server.URL, Executable: exe, OS: "darwin", Arch: "arm64"}, &requests, exe
}

func TestInstallNewerReleaseAndCheckOnly(t *testing.T) {
	u, requests, exe := fixture(t, "1.2.4", archive(t, []byte("new binary")), nil)
	message, err := u.Run(context.Background(), true)
	if err != nil || message != "puddle 1.2.4 is available. Run: puddle update" || requests.Load() != 1 {
		t.Fatalf("check: %q %v requests %d", message, err, requests.Load())
	}
	if b, _ := os.ReadFile(exe); string(b) != "old binary" {
		t.Fatalf("check changed binary: %q", b)
	}
	message, err = u.Run(context.Background(), false)
	if err != nil || message != "Updated puddle 1.2.3 -> 1.2.4." || requests.Load() != 3 {
		t.Fatalf("install: %q %v requests %d", message, err, requests.Load())
	}
	b, err := os.ReadFile(exe)
	if err != nil || string(b) != "new binary" {
		t.Fatalf("installed bytes: %q %v", b, err)
	}
	info, err := os.Stat(exe)
	if err != nil || info.Mode().Perm() != 0755 {
		t.Fatalf("installed mode: %v %v", info, err)
	}
}

func TestSameOrOlderReleaseIsNoOp(t *testing.T) {
	for _, latest := range []string{"1.2.3", "1.2.2"} {
		t.Run(latest, func(t *testing.T) {
			u, requests, exe := fixture(t, latest, archive(t, []byte("new binary")), nil)
			message, err := u.Run(context.Background(), false)
			if err != nil || message != "puddle 1.2.3 is up to date." || requests.Load() != 1 {
				t.Fatalf("no-op: %q %v requests %d", message, err, requests.Load())
			}
			if b, _ := os.ReadFile(exe); string(b) != "old binary" {
				t.Fatalf("no-op changed binary: %q", b)
			}
		})
	}
}

func TestBadDownloadsLeaveBinaryUntouched(t *testing.T) {
	valid := archive(t, []byte("new binary"))
	for _, tc := range []struct {
		name       string
		compressed []byte
		mutate     func(*Manifest)
		want       string
	}{
		{"wrong hash", valid, func(m *Manifest) {
			b := m.Builds["darwin-arm64"]
			b.SHA256 = strings.Repeat("0", 64)
			m.Builds["darwin-arm64"] = b
		}, "checksum"},
		{"wrong size", valid, func(m *Manifest) { b := m.Builds["darwin-arm64"]; b.Size++; m.Builds["darwin-arm64"] = b }, "size"},
		{"truncated gzip", valid[:len(valid)-5], nil, "archive"},
		{"malformed manifest", valid, func(m *Manifest) { m.Builds["darwin-arm64"] = Build{File: "../escape", Size: 1} }, "manifest"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, _, exe := fixture(t, "1.2.4", tc.compressed, tc.mutate)
			_, err := u.Run(context.Background(), false)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %s error, got %v", tc.want, err)
			}
			if b, _ := os.ReadFile(exe); string(b) != "old binary" {
				t.Fatalf("failure changed binary: %q", b)
			}
		})
	}
}

func TestMalformedManifestAndSymlinkedExecutable(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/download/latest.json" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.Write([]byte("{invalid json"))
	}))
	defer server.Close()
	exe := filepath.Join(t.TempDir(), "puddle")
	if err := os.WriteFile(exe, []byte("old binary"), 0755); err != nil {
		t.Fatal(err)
	}
	u := Updater{Version: "1.2.3", Server: server.URL, Executable: exe, OS: "darwin", Arch: "arm64"}
	if _, err := u.Run(context.Background(), false); err == nil || !strings.Contains(err.Error(), "manifest") || requests.Load() != 1 {
		t.Fatalf("malformed JSON: %v requests %d", err, requests.Load())
	}
	if b, _ := os.ReadFile(exe); string(b) != "old binary" {
		t.Fatalf("malformed manifest changed binary: %q", b)
	}
	u, _, exe = fixture(t, "1.2.4", archive(t, []byte("new binary")), nil)
	link := filepath.Join(t.TempDir(), "puddle")
	if err := os.Symlink(exe, link); err != nil {
		t.Fatal(err)
	}
	u.Executable = link
	if _, err := u.Run(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(link); err != nil || string(b) != "new binary" {
		t.Fatalf("symlink target: %q %v", b, err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("executable symlink was replaced: %v %v", info, err)
	}
}

func TestDevUnsupportedAndUnwritable(t *testing.T) {
	u, requests, exe := fixture(t, "1.2.4", archive(t, []byte("new binary")), nil)
	u.Version = "dev"
	if _, err := u.Run(context.Background(), false); err == nil || !strings.Contains(err.Error(), InstallCommand) || requests.Load() != 0 {
		t.Fatalf("dev build: %v requests %d", err, requests.Load())
	}
	u.Version = "1.2.3"
	u.OS = "windows"
	if _, err := u.Run(context.Background(), false); err == nil || !strings.Contains(err.Error(), "not supported") || requests.Load() != 0 {
		t.Fatalf("unsupported platform: %v requests %d", err, requests.Load())
	}
	u.OS = "darwin"
	dir := filepath.Dir(exe)
	if err := os.Chmod(dir, 0555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0755)
	if _, err := u.Run(context.Background(), false); err == nil || !strings.Contains(err.Error(), "re-run the install command") {
		t.Fatalf("unwritable directory: %v", err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "old binary" {
		t.Fatalf("unwritable directory changed binary: %q", b)
	}
}

func TestNoticeAtMostOncePerDay(t *testing.T) {
	u, requests, _ := fixture(t, "1.2.4", archive(t, []byte("new binary")), nil)
	home := t.TempDir()
	now := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	u.Now = func() time.Time { return now }
	want := "puddle 1.2.4 is available. Run: puddle update"
	if got := u.Notice(context.Background(), home); got != want || requests.Load() != 1 {
		t.Fatalf("first notice: %q requests %d", got, requests.Load())
	}
	if got := u.Notice(context.Background(), home); got != "" || requests.Load() != 1 {
		t.Fatalf("repeated notice: %q requests %d", got, requests.Load())
	}
	now = now.Add(24 * time.Hour)
	if got := u.Notice(context.Background(), home); got != want || requests.Load() != 2 {
		t.Fatalf("next-day notice: %q requests %d", got, requests.Load())
	}
	u.Version = "dev"
	if got := u.Notice(context.Background(), t.TempDir()); got != "" || requests.Load() != 2 {
		t.Fatalf("dev notice: %q requests %d", got, requests.Load())
	}
}

func TestNoticeTimeoutIsSilent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	u := Updater{Version: "1.2.3", Server: server.URL}
	start := time.Now()
	if got := u.Notice(context.Background(), t.TempDir()); got != "" || time.Since(start) > 2*time.Second {
		t.Fatalf("notice did not time out silently: %q after %s", got, time.Since(start))
	}
}
