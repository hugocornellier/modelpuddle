package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func fakeInstallRelease(t *testing.T, platform, fault string) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var compressed bytes.Buffer
	zipper := gzip.NewWriter(&compressed)
	if _, err := zipper.Write([]byte("#!/bin/sh\nprintf 'puddle 1.2.3\\n'\n")); err != nil {
		t.Fatal(err)
	}
	if err := zipper.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(compressed.Bytes())
	sha := hex.EncodeToString(sum[:])
	size := compressed.Len()
	if fault == "sha" {
		sha = strings.Repeat("0", 64)
	}
	if fault == "size" {
		size++
	}
	manifest := fmt.Sprintf("1.2.3 1.2.3/puddle-%s.gz %s %d\n", platform, sha, size)
	requests := &atomic.Int64{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet || r.URL.RawQuery != "" {
			t.Errorf("fake release provider received %s %s", r.Method, r.URL.String())
			http.Error(w, "bad request", 400)
			return
		}
		switch r.URL.Path {
		case "/download/latest-" + platform + ".txt":
			w.Write([]byte(manifest))
		case "/download/1.2.3/puddle-" + platform + ".gz":
			w.Write(compressed.Bytes())
		default:
			t.Errorf("fake release provider received unexpected path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	return srv, requests
}

func runInstallFixture(t *testing.T, shell, osName, arch, shellName, fault string) (string, string, *atomic.Int64) {
	t.Helper()
	platformArch := arch
	if arch == "x86_64" {
		platformArch = "amd64"
	} else if arch == "aarch64" {
		platformArch = "arm64"
	}
	srv, requests := fakeInstallRelease(t, strings.ToLower(osName)+"-"+platformArch, fault)
	t.Cleanup(srv.Close)
	root := t.TempDir()
	home := filepath.Join(root, "home")
	bin := filepath.Join(root, "fakebin")
	if err := os.MkdirAll(home, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	uname := fmt.Sprintf("#!/bin/sh\ncase \"$1\" in\n  -s) printf '%%s\\n' '%s' ;;\n  -m) printf '%%s\\n' '%s' ;;\n  *) exit 1 ;;\nesac\n", osName, arch)
	if err := os.WriteFile(filepath.Join(bin, "uname"), []byte(uname), 0755); err != nil {
		t.Fatal(err)
	}
	script, err := assets.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	scriptPath := filepath.Join(root, "install.sh")
	if err := os.WriteFile(scriptPath, script, 0644); err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "HOME="+home, "PATH="+bin+":"+os.Getenv("PATH"), "SHELL="+shellName, "PUDDLE_BASE_URL="+srv.URL)
	run := func() (string, error) {
		cmd := exec.Command(shell, scriptPath)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	output, err := run()
	installed := filepath.Join(home, ".local", "bin", "puddle")
	canonicalHome, evalErr := filepath.EvalSymlinks(home)
	if evalErr != nil {
		t.Fatal(evalErr)
	}
	canonicalInstalled := filepath.Join(canonicalHome, ".local", "bin", "puddle")
	if fault != "" || osName == "Plan9" || arch == "mips" {
		if err == nil {
			t.Fatalf("installer accepted %s: %s", fault, output)
		}
		if _, statErr := os.Stat(installed); !os.IsNotExist(statErr) {
			t.Fatal("failed install wrote a binary")
		}
		return home, output, requests
	}
	if err != nil || !strings.Contains(output, "puddle 1.2.3 installed to "+canonicalInstalled+".") || !strings.Contains(output, "Run: puddle") {
		t.Fatalf("installer failed: %v: %s", err, output)
	}
	check := exec.Command(installed, "--version")
	version, err := check.CombinedOutput()
	if err != nil || string(version) != "puddle 1.2.3\n" {
		t.Fatalf("installed binary did not run: %v %q", err, version)
	}
	if err := os.WriteFile(installed, []byte("#!/bin/sh\necho old\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if second, err := run(); err != nil || !strings.Contains(second, "puddle 1.2.3 installed") {
		t.Fatalf("second install failed: %v: %s", err, second)
	}
	check = exec.Command(installed, "--version")
	version, err = check.CombinedOutput()
	if err != nil || string(version) != "puddle 1.2.3\n" {
		t.Fatal("existing binary was not replaced")
	}
	return home, output, requests
}

func TestInstallerInAvailableShells(t *testing.T) {
	for _, tc := range []struct{ shell, osName, arch, userShell string }{
		{"sh", "Linux", "x86_64", "/bin/zsh"},
		{"bash", "Darwin", "arm64", "/bin/bash"},
		{"dash", "Darwin", "arm64", "/bin/fish"},
	} {
		t.Run(tc.shell, func(t *testing.T) {
			if _, err := exec.LookPath(tc.shell); err != nil {
				t.Skipf("%s is not installed", tc.shell)
			}
			home, _, requests := runInstallFixture(t, tc.shell, tc.osName, tc.arch, tc.userShell, "")
			if requests.Load() != 4 {
				t.Fatalf("fake release provider received %d requests, want two per install", requests.Load())
			}
			profiles := []string{".zshrc"}
			if tc.userShell == "/bin/bash" {
				profiles = []string{".bashrc", ".bash_profile"}
			} else if tc.userShell == "/bin/fish" {
				profiles = []string{".profile"}
			}
			for _, profile := range profiles {
				content, err := os.ReadFile(filepath.Join(home, profile))
				canonicalHome, evalErr := filepath.EvalSymlinks(home)
				if evalErr != nil {
					t.Fatal(evalErr)
				}
				if err != nil || strings.Count(string(content), "# modelpuddle CLI PATH") != 1 || !strings.Contains(string(content), `export PATH="`+filepath.Join(canonicalHome, ".local", "bin")+`:$PATH"`) {
					t.Fatalf("PATH was not added once to %s: %v %q", profile, err, content)
				}
			}
		})
	}
}

func TestInstallerRejectsBadReleaseAndOS(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh is not installed")
	}
	for _, fault := range []string{"sha", "size"} {
		t.Run(fault, func(t *testing.T) {
			_, output, requests := runInstallFixture(t, "sh", "Darwin", "arm64", "/bin/zsh", fault)
			if requests.Load() != 2 || !strings.Contains(output, "does not match the manifest") {
				t.Fatalf("bad %s was not rejected after download: %q", fault, output)
			}
		})
	}
	_, output, requests := runInstallFixture(t, "sh", "Plan9", "arm64", "/bin/zsh", "")
	if requests.Load() != 0 || !strings.Contains(output, "operating system is not supported") {
		t.Fatalf("unsupported OS was not rejected before fetch: %q", output)
	}
	_, output, requests = runInstallFixture(t, "sh", "Darwin", "mips", "/bin/zsh", "")
	if requests.Load() != 0 || !strings.Contains(output, "processor is not supported") {
		t.Fatalf("unsupported arch was not rejected before fetch: %q", output)
	}
}

func TestInstallerTruncatedPrefixesDoNothing(t *testing.T) {
	script, err := assets.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(script, []byte("\n"))
	if len(lines[len(lines)-1]) == 0 {
		lines = lines[:len(lines)-1]
	}
	if len(lines) < 2 || strings.TrimSpace(string(lines[len(lines)-1])) != `main "$@"` {
		t.Fatal("installer must call main only on its last line")
	}
	srv, requests := fakeInstallRelease(t, "darwin-arm64", "")
	defer srv.Close()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	fakeBin := filepath.Join(root, "fakebin")
	if err := os.MkdirAll(home, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(fakeBin, 0700); err != nil {
		t.Fatal(err)
	}
	uname := []byte("#!/bin/sh\ncase \"$1\" in -s) echo Darwin ;; -m) echo arm64 ;; esac\n")
	if err := os.WriteFile(filepath.Join(fakeBin, "uname"), uname, 0755); err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "HOME="+home, "PATH="+fakeBin+":"+os.Getenv("PATH"), "SHELL=/bin/zsh", "PUDDLE_BASE_URL="+srv.URL)
	for n := 1; n < len(lines); n++ {
		cmd := exec.Command("sh")
		cmd.Env = env
		cmd.Stdin = bytes.NewReader(bytes.Join(lines[:n], nil))
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		_ = cmd.Run() // Incomplete function definitions may be syntax errors.
		if stdout.Len() != 0 {
			t.Fatalf("prefix ending at line %d printed stdout: %q", n, stdout.String())
		}
		entries, err := os.ReadDir(home)
		if err != nil || len(entries) != 0 {
			t.Fatalf("prefix ending at line %d changed HOME: %v, %v", n, err, entries)
		}
		if requests.Load() != 0 {
			t.Fatalf("prefix ending at line %d contacted the release server", n)
		}
	}
}
