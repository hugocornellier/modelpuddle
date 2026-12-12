package challenge

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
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
	"time"
)

func fakeRuntimeClient(t *testing.T, files map[string][]byte, requests *int) *http.Client {
	t.Helper()
	return &http.Client{Transport: goTransport(func(r *http.Request) (*http.Response, error) {
		*requests++
		body, ok := files[r.URL.String()]
		if r.Method != "GET" || !ok {
			t.Errorf("unexpected runtime request: %s %s", r.Method, r.URL)
			return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body))), Header: make(http.Header)}, nil
	})}
}

func sum(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func noRuntimeLeftovers(t *testing.T, home string, want int) {
	t.Helper()
	entries, _ := os.ReadDir(filepath.Join(home, "runtimes"))
	if len(entries) != want {
		t.Fatalf("runtimes folder has %d entries, want %d: %v", len(entries), want, entries)
	}
}

func TestRustStdPlatformPins(t *testing.T) {
	for _, tc := range []struct{ os, arch, triple, rustc, cargo, std string }{
		{"darwin", "arm64", "aarch64-apple-darwin", "587b18cf659f0e559485c4cf37eae773bba70b416b6cb9d5a5ce54dcd128fd20", "38746e6966b59952ef65d26ecf0a43739674c0f66e9864b0c326259c9ddbb4b7", "ef8d90d82e0b10592f1408c5626be69db3b2f84d08cd2ad972d86393eb63df99"},
		{"darwin", "amd64", "x86_64-apple-darwin", "22deb5e9172f6760d08f13ecb38e845dd37a4aaaccb4818c22b5a2ea795609d0", "5ac3d039762ac3cddde7a672f5627af8b2208f14a8076c70cc71e0c41dc01f46", "fc1eb9cee40d8bd0a1752330f23ac6e57c250e9cedc6345b52eba0da3a655eac"},
		{"linux", "amd64", "x86_64-unknown-linux-gnu", "11c38d8d8e935a7ad871227d51053eb7f8d0a9e3c998b6f500d7ad35eb4120d9", "965d154ea193f8f446482b627bf636690923ea05acebc95a54ffc9545065ed96", "ceaa1fd4662ec04a1d3008f3d4bfe9f781773ae6e25eedb3419b348a72a9db40"},
		{"linux", "arm64", "aarch64-unknown-linux-gnu", "c7d99abaedc213b0d0f2671d1fab706547e54f88f1682d62d777f2cca80fd751", "f5093f119f1390caea4acbc7d97476e53b88f959964ebfe57718773c7ed693b7", "49d26d5591cb129588397dfb4fd3156206a9f5ab8323bb189533536f0fc88ba0"},
	} {
		pin, err := (Store{OS: tc.os, Arch: tc.arch}).rustStdArchive()
		if err != nil || pin != (rustStdArchive{tc.triple, tc.rustc, tc.cargo, tc.std}) {
			t.Fatalf("%s/%s pin: %+v: %v", tc.os, tc.arch, pin, err)
		}
	}
	for _, kind := range []string{"rust", "ruby"} {
		k, err := lookupChallengeKind(kind)
		if err != nil {
			t.Fatal(err)
		}
		requests := 0
		s := Store{Home: t.TempDir(), OS: "windows", Arch: "amd64", Client: fakeRuntimeClient(t, nil, &requests)}
		if _, err := k.PrepareRuntime(s, context.Background(), Challenge{}, func(string) {}); err == nil || !strings.Contains(err.Error(), "windows/amd64") || requests != 0 {
			t.Fatalf("%s unsupported runtime: %v, requests %d", kind, err, requests)
		}
		if _, err := k.ReadyRuntime(s, Challenge{}); err == nil {
			t.Fatalf("%s ready on an unsupported platform", kind)
		}
	}
	for _, platform := range []string{"darwin/arm64", "darwin/amd64", "linux/amd64", "linux/arm64"} {
		osName, arch, _ := strings.Cut(platform, "/")
		if got, err := (Store{OS: osName, Arch: arch}).rubyStdPlatform(); err != nil || got != osName+"-"+arch {
			t.Fatalf("ruby %s: %s: %v", platform, got, err)
		}
	}
}

type rustFake struct {
	files map[string][]byte
	pin   rustStdArchive
}

// fakeRust builds the three component tarballs in the official layout
// (<component>-<version>-<triple>/<inner>/...), with extra entries per component.
func fakeRust(t *testing.T, s Store, extra map[string][]tarEntry) rustFake {
	t.Helper()
	pin, err := s.rustStdArchive()
	if err != nil {
		t.Fatal(err)
	}
	triple := pin.triple
	tool := func(name string) []byte {
		return []byte("#!/bin/sh\necho '" + name + " " + RustStdVersion + " (20ddd0171 2026-11-25)'\n")
	}
	components := map[string][]tarEntry{
		"rustc": {
			{name: "rustc/bin/rustc", content: tool("rustc"), mode: 0755},
			{name: "rustc/lib/rustlib/" + triple + "/bin/rust-lld", content: []byte("lld"), mode: 0755},
			{name: "rustc/manifest.in", content: []byte("file:bin/rustc\n")},
		},
		"cargo": {
			{name: "cargo/bin/cargo", content: tool("cargo"), mode: 0755},
			{name: "cargo/manifest.in", content: []byte("file:bin/cargo\n")},
		},
		"rust-std": {
			{name: "rust-std-" + triple + "/lib/rustlib/" + triple + "/lib/libstd.rlib", content: []byte("std")},
			{name: "rust-std-" + triple + "/manifest.in", content: []byte("dir:lib/rustlib/" + triple + "\n")},
		},
	}
	f := rustFake{files: map[string][]byte{}, pin: pin}
	for component, entries := range components {
		root := component + "-" + RustStdVersion + "-" + triple
		all := []tarEntry{{name: root + "/install.sh", content: []byte("#!/bin/sh\nexit 1\n"), mode: 0755}}
		for _, entry := range append(entries, extra[component]...) {
			entry.name = root + "/" + entry.name
			all = append(all, entry)
		}
		archive := tarGzip(t, all)
		f.files["https://static.rust-lang.org/dist/"+rustStdDate+"/"+root+".tar.gz"] = archive
		switch component {
		case "rustc":
			f.pin.rustc = sum(archive)
		case "cargo":
			f.pin.cargo = sum(archive)
		default:
			f.pin.std = sum(archive)
		}
	}
	return f
}

func TestRustStdChecksumRefused(t *testing.T) {
	requests := 0
	s := Store{Home: t.TempDir(), OS: "linux", Arch: "amd64"}
	f := fakeRust(t, s, nil)
	s.Client = fakeRuntimeClient(t, f.files, &requests)
	// The compiled pins never match the fake archives.
	pin, _ := s.rustStdArchive()
	_, err := s.installRustStd(context.Background(), pin)
	if err == nil || !strings.Contains(err.Error(), "sha256 did not match") || requests != 1 {
		t.Fatalf("checksum mismatch not refused: %v, requests %d", err, requests)
	}
	noRuntimeLeftovers(t, s.Home, 0)
	if _, err := s.readyRustStdRuntime(Challenge{}); err == nil {
		t.Fatal("refused runtime reported ready")
	}
}

func TestRustStdInstallAndReuse(t *testing.T) {
	requests := 0
	s := Store{Home: t.TempDir(), OS: "linux", Arch: "amd64"}
	f := fakeRust(t, s, nil)
	s.Client = fakeRuntimeClient(t, f.files, &requests)
	bin, err := s.installRustStd(context.Background(), f.pin)
	if err != nil || requests != 3 || bin != filepath.Join(s.Home, "runtimes", "rust-"+RustStdVersion+"-x86_64-unknown-linux-gnu", "bin") {
		t.Fatalf("install: %s: %v (%d)", bin, err, requests)
	}
	root := filepath.Dir(bin)
	for _, rel := range []string{"bin/rustc", "bin/cargo", "lib/rustlib/x86_64-unknown-linux-gnu/bin/rust-lld", "lib/rustlib/x86_64-unknown-linux-gnu/lib/libstd.rlib"} {
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			t.Fatalf("merged toolchain lacks %s: %v", rel, err)
		}
	}
	for _, rel := range []string{"manifest.in", "install.sh"} {
		if _, err := os.Stat(filepath.Join(root, rel)); err == nil {
			t.Fatalf("installer file %s copied into the toolchain", rel)
		}
	}
	for i := 0; i < 2; i++ {
		again, err := s.installRustStd(context.Background(), f.pin)
		ready, readyErr := s.readyRustStdRuntime(Challenge{})
		if err != nil || readyErr != nil || again != bin || ready != bin || requests != 3 {
			t.Fatalf("reuse: %s %s: %v %v (%d)", again, ready, err, readyErr, requests)
		}
	}
	noRuntimeLeftovers(t, s.Home, 1)
}

func TestRustStdBadArchives(t *testing.T) {
	for name, extra := range map[string]map[string][]tarEntry{
		"collision":  {"cargo": {{name: "cargo/bin/rustc", content: []byte("other"), mode: 0755}}},
		"escape":     {"rust-std": {{name: "../escape", content: []byte("escape")}}},
		"symlink":    {"cargo": {{name: "cargo/bin/link", kind: '2', link: "../../escape"}}},
		"wrong tool": {"rustc": {{name: "rustc/bin/rustc", content: []byte("#!/bin/sh\necho 'rustc 1.99.0 (x)'\n"), mode: 0755}}},
	} {
		t.Run(name, func(t *testing.T) {
			requests := 0
			s := Store{Home: t.TempDir(), OS: "linux", Arch: "amd64"}
			f := fakeRust(t, s, extra)
			s.Client = fakeRuntimeClient(t, f.files, &requests)
			if bin, err := s.installRustStd(context.Background(), f.pin); err == nil {
				t.Fatalf("accepted: %s", bin)
			}
			noRuntimeLeftovers(t, s.Home, 0)
		})
	}
	t.Run("missing component dir", func(t *testing.T) {
		requests := 0
		s := Store{Home: t.TempDir(), OS: "linux", Arch: "amd64"}
		f := fakeRust(t, s, nil)
		root := "cargo-" + RustStdVersion + "-x86_64-unknown-linux-gnu"
		archive := tarGzip(t, []tarEntry{{name: root + "/other/bin/cargo", content: []byte("x"), mode: 0755}})
		f.files["https://static.rust-lang.org/dist/"+rustStdDate+"/"+root+".tar.gz"] = archive
		f.pin.cargo = sum(archive)
		s.Client = fakeRuntimeClient(t, f.files, &requests)
		if _, err := s.installRustStd(context.Background(), f.pin); err == nil || !strings.Contains(err.Error(), "component directory missing") {
			t.Fatalf("accepted a renamed component: %v", err)
		}
		noRuntimeLeftovers(t, s.Home, 0)
	})
}

func fakeRubySource(t *testing.T) []byte {
	return tarGzip(t, []tarEntry{
		{name: "ruby-" + RubyStdVersion + "/configure", content: []byte("#!/bin/sh\nexit 1\n"), mode: 0755},
		{name: "ruby-" + RubyStdVersion + "/version.h", content: []byte("#define RUBY_VERSION \"4.0.9\"\n")},
	})
}

// fakeBuildRuby installs a stand-in ruby that prints output for any -e program.
func fakeBuildRuby(t *testing.T, output string, minitest bool, calls *int) func(context.Context, string, string) error {
	return func(_ context.Context, source, prefix string) error {
		*calls++
		if _, err := os.Stat(filepath.Join(source, "configure")); err != nil {
			t.Errorf("build did not receive the unpacked source: %v", err)
		}
		if err := os.MkdirAll(filepath.Join(prefix, "bin"), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(prefix, "bin", "ruby"), []byte("#!/bin/sh\nprintf '"+output+"'\n"), 0755); err != nil {
			return err
		}
		if !minitest {
			return nil
		}
		spec := filepath.Join(prefix, "lib", "ruby", "gems", "4.0.0", "specifications")
		if err := os.MkdirAll(spec, 0755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(spec, "minitest-"+RubyMinitestVersion+".gemspec"), []byte("spec"), 0644)
	}
}

func TestRubyStdInstallAndReuse(t *testing.T) {
	source := fakeRubySource(t)
	requests, calls := 0, 0
	s := Store{Home: t.TempDir(), OS: "linux", Arch: "amd64", Client: fakeRuntimeClient(t, map[string][]byte{rubyStdURL: source}, &requests)}
	s.BuildRuby = fakeBuildRuby(t, RubyStdVersion, true, &calls)
	target := s.rubyStdPath("linux-amd64")
	bin, err := s.installRubyStd(context.Background(), target, sum(source))
	if err != nil || bin != filepath.Join(target, "bin") || requests != 1 || calls != 1 {
		t.Fatalf("install: %s: %v (%d requests, %d builds)", bin, err, requests, calls)
	}
	for i := 0; i < 2; i++ {
		again, err := s.prepareRubyStdRuntime(context.Background(), Challenge{}, func(string) { t.Error("reuse reported setup progress") })
		ready, readyErr := s.readyRubyStdRuntime(Challenge{})
		if err != nil || readyErr != nil || again != bin || ready != bin || requests != 1 || calls != 1 {
			t.Fatalf("reuse: %s %s: %v %v", again, ready, err, readyErr)
		}
	}
	noRuntimeLeftovers(t, s.Home, 1)
}

func TestRubyStdRefusals(t *testing.T) {
	source := fakeRubySource(t)
	for name, tc := range map[string]struct {
		sha, output string
		minitest    bool
		build       error
		want        string
		builds      int
	}{
		"checksum":    {sha: rubyStdSHA256, output: RubyStdVersion, minitest: true, want: "sha256 did not match"},
		"build fails": {output: RubyStdVersion, minitest: true, build: errors.New("make failed"), want: "make failed", builds: 1},
		"no minitest": {output: RubyStdVersion, want: "minitest " + RubyMinitestVersion, builds: 1},
		"wrong ruby":  {output: "3.4.1", minitest: true, want: "does not work", builds: 1},
	} {
		t.Run(name, func(t *testing.T) {
			requests, calls := 0, 0
			s := Store{Home: t.TempDir(), OS: "darwin", Arch: "arm64", Client: fakeRuntimeClient(t, map[string][]byte{rubyStdURL: source}, &requests)}
			build := fakeBuildRuby(t, tc.output, tc.minitest, &calls)
			s.BuildRuby = func(ctx context.Context, src, prefix string) error {
				if err := build(ctx, src, prefix); err != nil || tc.build == nil {
					return err
				}
				return tc.build
			}
			sha := tc.sha
			if sha == "" {
				sha = sum(source)
			}
			_, err := s.installRubyStd(context.Background(), s.rubyStdPath("darwin-arm64"), sha)
			if err == nil || !strings.Contains(err.Error(), tc.want) || calls != tc.builds || requests != 1 {
				t.Fatalf("got %v (%d builds, %d requests), want %q", err, calls, requests, tc.want)
			}
			noRuntimeLeftovers(t, s.Home, 0)
			if _, err := s.readyRubyStdRuntime(Challenge{}); err == nil {
				t.Fatal("refused runtime reported ready")
			}
		})
	}
}

func writeTool(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCToolchainVersionChecks(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	for name, tc := range map[string]struct{ body, want string }{
		"old clang":   {`echo "Apple clang version 13.1.6 (clang-1316.0.21.2)"`, "clang 14 or newer"},
		"old gcc":     {`case "$1" in --version) echo "gcc (GCC) 9.4.0";; -dumpversion) echo 9;; esac`, "gcc 10 or newer"},
		"unknown":     {`case "$1" in --version) echo "tcc version 0.9.27";; *) exit 1;; esac`, "cannot tell"},
		"broken":      {`exit 1`, "does not run"},
		"cannot link": {`case "$1" in --version) echo "clang version 18.1.3";; *) echo "ld: cannot find -lc" >&2; exit 1;; esac`, "cannot build a test program"},
	} {
		if err := checkCCompiler(ctx, writeTool(t, dir, "cc-"+strings.ReplaceAll(name, " ", "-"), tc.body)); err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "xcode-select --install") {
			t.Fatalf("%s: %v, want %q", name, err, tc.want)
		}
	}
	for name, tc := range map[string]struct{ body, want string }{
		"bsd make": {`echo "usage: make [-BeikNnqrSstWwX]"; exit 2`, "need GNU Make"},
		"old make": {`echo "GNU Make 3.80"`, "3.81 or newer"},
	} {
		if err := checkMake(ctx, writeTool(t, dir, "make-"+strings.ReplaceAll(name, " ", "-"), tc.body)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: %v, want %q", name, err, tc.want)
		}
	}
	for _, version := range []string{"GNU Make 3.81", "GNU Make 4.3", "GNU Make 4.4.1"} {
		if err := checkMake(ctx, writeTool(t, dir, "make-ok", `echo "`+version+`"`)); err != nil {
			t.Fatalf("%s refused: %v", version, err)
		}
	}
	for _, target := range []string{"/usr/bin/cc", "/opt/it's here/cc"} {
		if got, ok := cShimTarget(cShim(target)); !ok || got != target {
			t.Fatalf("shim round trip %q: %q %v", target, got, ok)
		}
	}
}

func TestCToolchainSystemSetup(t *testing.T) {
	for _, tool := range cTools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("no system %s: %v", tool, err)
		}
	}
	k, err := lookupChallengeKind("c")
	if err != nil {
		t.Fatal(err)
	}
	s := Store{Home: t.TempDir()}
	if _, err := k.ReadyRuntime(s, Challenge{}); err == nil {
		t.Fatal("C toolchain ready before setup")
	}
	bin, err := k.PrepareRuntime(s, context.Background(), Challenge{}, func(string) {})
	if err != nil || bin != filepath.Join(s.Home, "runtimes", "c-toolchain", "bin") {
		t.Fatalf("setup: %s: %v", bin, err)
	}
	if ready, err := k.ReadyRuntime(s, Challenge{}); err != nil || ready != bin {
		t.Fatalf("ready: %s: %v", ready, err)
	}
	if out, err := exec.Command(filepath.Join(bin, "make"), "--version").CombinedOutput(); err != nil || !strings.HasPrefix(string(out), "GNU Make") {
		t.Fatalf("make shim: %s: %v", out, err)
	}
	// A shim whose tool disappeared is not ready, and setup rewrites it.
	if err := os.WriteFile(filepath.Join(bin, "ar"), cShim(filepath.Join(t.TempDir(), "gone")), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := k.ReadyRuntime(s, Challenge{}); err == nil {
		t.Fatal("dangling shim accepted")
	}
	if again, err := k.PrepareRuntime(s, context.Background(), Challenge{}, func(string) {}); err != nil || again != bin {
		t.Fatalf("repair: %s: %v", again, err)
	}
	noRuntimeLeftovers(t, s.Home, 1)
	t.Setenv("PATH", t.TempDir())
	if _, err := (Store{Home: t.TempDir()}).ensureCToolchain(context.Background()); err == nil || !strings.Contains(err.Error(), "C challenges need cc") {
		t.Fatalf("missing tools: %v", err)
	}
}

// installFakeRuntime makes the kind's runtime look installed without a download or build.
func installFakeRuntime(t *testing.T, s Store, kind string) (bin, tool string) {
	t.Helper()
	switch kind {
	case "c":
		bin = filepath.Join(s.cToolchainPath(), "bin")
		target := writeTool(t, t.TempDir(), "tool", "exit 0")
		if err := os.MkdirAll(bin, 0755); err != nil {
			t.Fatal(err)
		}
		for _, name := range cTools {
			if err := os.WriteFile(filepath.Join(bin, name), cShim(target), 0755); err != nil {
				t.Fatal(err)
			}
		}
		return bin, "cc"
	case "rust":
		pin, _ := s.rustStdArchive()
		bin = filepath.Join(s.rustStdPath(pin), "bin")
		if err := os.MkdirAll(bin, 0755); err != nil {
			t.Fatal(err)
		}
		writeTool(t, bin, "rustc", "exit 0")
		writeTool(t, bin, "cargo", "exit 0")
		return bin, "cargo"
	default:
		root := s.rubyStdPath("darwin-arm64")
		bin = filepath.Join(root, "bin")
		spec := filepath.Join(root, "lib", "ruby", "gems", "4.0.0", "specifications")
		if err := os.MkdirAll(bin, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(spec, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(spec, "minitest-"+RubyMinitestVersion+".gemspec"), []byte("spec"), 0644); err != nil {
			t.Fatal(err)
		}
		writeTool(t, bin, "ruby", "exit 0")
		return bin, "ruby"
	}
}

func TestCRustRubyKindSetupAndOffline(t *testing.T) {
	for _, tc := range []struct{ kind, file string }{
		{"c", "repo/Makefile"},
		{"rust", "repo/Cargo.toml"},
		{"ruby", "repo/src/stats.rb"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			bundle := tarGzip(t, []tarEntry{
				{name: "challenge.yaml", content: []byte("id: abc-001\nkind: " + tc.kind + "\ndescription: description.md\nallowed_paths: [src/]\n")},
				{name: "description.md", content: []byte("Fix it.\n")},
				{name: tc.file, content: []byte("x\n")},
				{name: "scripts/run-tests.sh", content: []byte("#!/bin/sh\n"), mode: 0755},
			})
			f := newFakeDownloads(t, bundle, nil, false)
			f.remote.Kind, f.remote.NodeVersion = tc.kind, ""
			f.store.RunNPM = func(context.Context, string, string) ([]byte, error) {
				t.Fatal("must not run npm")
				return nil, nil
			}
			f.store.BuildRuby = func(context.Context, string, string) error {
				t.Fatal("must not build Ruby when it is installed")
				return nil
			}
			if tc.kind == "c" {
				// Setup checks the machine's real tools; the offline half below does not.
				for _, tool := range cTools {
					if _, err := exec.LookPath(tool); err != nil {
						t.Skipf("no system %s", tool)
					}
				}
			}
			bin, tool := installFakeRuntime(t, f.store, tc.kind)
			c, err := f.store.Ensure(context.Background(), f.remote, nil)
			if err != nil || c.RuntimeBin != bin {
				t.Fatalf("setup: %+v: %v", c, err)
			}
			before := f.requests.Load()
			f.store.Client = &http.Client{Transport: goTransport(func(*http.Request) (*http.Response, error) { return nil, errors.New("offline") })}
			ready, err := f.store.Ensure(context.Background(), f.remote, nil)
			if err != nil || ready.RuntimeBin != bin || f.requests.Load() != before {
				t.Fatalf("offline reuse: %+v: %v", ready, err)
			}
			items, offline, err := f.store.List(context.Background())
			if err != nil || !offline || len(items) != 1 || items[0].Kind != tc.kind {
				t.Fatalf("offline catalog: %+v: %v", items, err)
			}
			if err := os.Remove(filepath.Join(bin, tool)); err != nil {
				t.Fatal(err)
			}
			if _, err := f.store.LoadReady(f.remote); err == nil {
				t.Fatal("missing runtime accepted as ready")
			}
			items, offline, err = f.store.List(context.Background())
			if err != nil || !offline || len(items) != 0 {
				t.Fatalf("incomplete offline catalog: %+v: %v", items, err)
			}
		})
	}
}

func TestCRustRubyKindMetadata(t *testing.T) {
	for _, kind := range []string{"c", "rust", "ruby"} {
		id := kind + "-000"
		c, err := Load(filepath.Join("../../../testdata/kinds", id))
		if err != nil || c.Meta.Kind != kind || c.Meta.NodeVersion != "" {
			t.Fatalf("Load %s: %+v: %v", id, c.Meta, err)
		}
		r := Remote{ID: kind + "-001", Kind: kind, Title: "T", Difficulty: "easy", Size: 1, SHA256: strings.Repeat("a", 64), Bundle: "/bundle.tgz"}
		if err := validateRemote(r); err != nil {
			t.Fatal(err)
		}
		r.NodeVersion = "22.20.0"
		if err := validateRemote(r); err == nil {
			t.Fatalf("%s accepted node_version", kind)
		}
	}
}

func TestRubyStdSourceKeepsArchiveTimes(t *testing.T) {
	// make must see the release's generated files (id.h) as newer than their inputs.
	old, newer := time.Date(2026, 10, 20, 1, 2, 3, 0, time.UTC), time.Date(2026, 10, 23, 4, 5, 6, 0, time.UTC)
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, entry := range []struct {
		name string
		kind byte
		when time.Time
	}{
		{"ruby-4.0.9/", tar.TypeDir, old},
		{"ruby-4.0.9/defs/id.def", tar.TypeReg, old},
		{"ruby-4.0.9/id.h", tar.TypeReg, newer},
	} {
		hdr := &tar.Header{Name: entry.name, Typeflag: entry.kind, Mode: 0644, ModTime: entry.when}
		if entry.kind == tar.TypeDir {
			hdr.Mode = 0755
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	archive, dest := filepath.Join(dir, "ruby.tar.gz"), filepath.Join(dir, "source")
	if err := os.WriteFile(archive, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dest, 0755); err != nil {
		t.Fatal(err)
	}
	if err := extractArchive(archive, dest, 1<<20, "ruby-4.0.9", false); err != nil {
		t.Fatal(err)
	}
	if err := restoreSourceTimes(archive, dest, "ruby-4.0.9"); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]time.Time{"defs/id.def": old, "id.h": newer} {
		info, err := os.Stat(filepath.Join(dest, rel))
		if err != nil || !info.ModTime().Equal(want) {
			t.Fatalf("%s: %v %v, want %v", rel, info.ModTime(), err, want)
		}
	}
}
