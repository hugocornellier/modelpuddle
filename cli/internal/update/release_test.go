package update

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func copyReleaseSource(t *testing.T) string {
	t.Helper()
	source, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	for _, name := range []string{"go.mod", "go.sum", "cmd", "internal", "scripts"} {
		cmd := exec.Command("cp", "-R", filepath.Join(source, name), filepath.Join(dest, name))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("copy %s: %v: %s", name, err, out)
		}
	}
	return dest
}

func runRelease(t *testing.T, dir, version string, wantSuccess bool) string {
	t.Helper()
	cmd := exec.Command("bash", "scripts/release.sh", version)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if (err == nil) != wantSuccess {
		t.Fatalf("release %s success=%v: %v: %s", version, wantSuccess, err, out)
	}
	return string(out)
}

func TestReleaseArtifactsAreCompleteAndReproducible(t *testing.T) {
	first := copyReleaseSource(t)
	if out := runRelease(t, first, "1.2", false); !strings.Contains(out, "MAJOR.MINOR.PATCH") {
		t.Fatalf("bad version: %q", out)
	}
	runRelease(t, first, "1.2.3", true)
	if out := runRelease(t, first, "1.2.3", false); !strings.Contains(out, "already exists") {
		t.Fatalf("existing release: %q", out)
	}
	second := copyReleaseSource(t)
	runRelease(t, second, "1.2.3", true)
	manifestPath := filepath.Join(first, "dist", "1.2.3", "latest.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil || manifest.Version != "1.2.3" || len(manifest.Builds) != 4 {
		t.Fatalf("manifest: %+v, %v", manifest, err)
	}
	for _, platform := range []string{"darwin-arm64", "darwin-amd64", "linux-amd64", "linux-arm64"} {
		build, ok := manifest.Builds[platform]
		if !ok || build.File != "1.2.3/puddle-"+platform+".gz" {
			t.Fatalf("missing %s: %+v", platform, build)
		}
		firstArchive, err := os.ReadFile(filepath.Join(first, "dist", build.File))
		if err != nil {
			t.Fatal(err)
		}
		secondArchive, err := os.ReadFile(filepath.Join(second, "dist", build.File))
		if err != nil {
			t.Fatal(err)
		}
		if string(firstArchive) != string(secondArchive) {
			t.Fatalf("%s archive is not reproducible", platform)
		}
		hash := sha256.Sum256(firstArchive)
		if build.SHA256 != hex.EncodeToString(hash[:]) || build.Size != int64(len(firstArchive)) {
			t.Fatalf("%s hash or size mismatch", platform)
		}
		line, err := os.ReadFile(filepath.Join(first, "dist", "1.2.3", "latest-"+platform+".txt"))
		if err != nil || string(line) != fmt.Sprintf("1.2.3 %s %s %d\n", build.File, build.SHA256, build.Size) {
			t.Fatalf("%s installer line: %q %v", platform, line, err)
		}
	}
	otherManifest, err := os.ReadFile(filepath.Join(second, "dist", "1.2.3", "latest.json"))
	if err != nil || string(otherManifest) != string(data) {
		t.Fatalf("manifest is not reproducible: %v", err)
	}
	native := runtime.GOOS + "-" + runtime.GOARCH
	if build, ok := manifest.Builds[native]; ok {
		packed, err := os.ReadFile(filepath.Join(first, "dist", build.File))
		if err != nil {
			t.Fatal(err)
		}
		zr, err := gzip.NewReader(bytes.NewReader(packed))
		if err != nil {
			t.Fatal(err)
		}
		binary := filepath.Join(t.TempDir(), "puddle")
		out, err := os.OpenFile(binary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0755)
		if err != nil {
			t.Fatal(err)
		}
		_, copyErr := io.Copy(out, zr)
		closeErr := out.Close()
		zr.Close()
		if copyErr != nil || closeErr != nil {
			t.Fatalf("unpack native release: %v %v", copyErr, closeErr)
		}
		cmd := exec.Command(binary, "--version")
		versionOut, err := cmd.CombinedOutput()
		if err != nil || string(versionOut) != "puddle 1.2.3 (harness 0.1.2-dev, bench harness 0.3.8-dev)\n" {
			t.Fatalf("release version: %q %v", versionOut, err)
		}
	}
}
