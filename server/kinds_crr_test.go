package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The c, rust and ruby smoke fixtures live in testdata/kinds, outside challenges/,
// so they are never published.
func kindFixture(t *testing.T, id string) string {
	t.Helper()
	source := filepath.Join("../testdata/kinds", id)
	files, err := releaseFiles(source)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := copyRelease(source, dir, files); err != nil {
		t.Fatal(err)
	}
	return dir
}

var crrKinds = []struct {
	kind, id string
	bundle   []string
	required []string
}{
	{"c", "c-000",
		[]string{"challenge.yaml", "description.md", "repo/Makefile", "repo/include/stats.h", "repo/src/stats.c", "scripts/run-tests.sh", "tests/public/test_stats.c"},
		[]string{"repo/Makefile", "scripts/run-tests.sh", "tests/public", "secret/tests/grade"}},
	{"rust", "rust-000",
		[]string{"challenge.yaml", "description.md", "repo/Cargo.lock", "repo/Cargo.toml", "repo/src/lib.rs", "scripts/run-tests.sh", "tests/public/max_test.rs"},
		[]string{"repo/Cargo.toml", "repo/Cargo.lock", "scripts/run-tests.sh", "tests/public", "secret/tests/grade"}},
	{"ruby", "ruby-000",
		[]string{"challenge.yaml", "description.md", "repo/src/stats.rb", "scripts/run-tests.sh", "tests/public/test_stats.rb"},
		[]string{"scripts/run-tests.sh", "tests/public", "secret/tests/grade"}},
}

func TestCRustRubyChallengeBundles(t *testing.T) {
	for _, tc := range crrKinds {
		t.Run(tc.kind, func(t *testing.T) {
			dir := kindFixture(t, tc.id)
			meta, err := readChallenge(dir)
			if err != nil || meta.Kind != tc.kind || meta.NodeVersion != "" || meta.HarnessVersion != "0.1.3-dev" {
				t.Fatalf("metadata: %+v: %v", meta, err)
			}
			one, digest, err := buildChallengeBundle(dir, meta)
			if err != nil {
				t.Fatal(err)
			}
			two, again, err := buildChallengeBundle(dir, meta)
			if err != nil || digest != again || !bytes.Equal(one, two) {
				t.Fatalf("nondeterministic bundle: %v", err)
			}
			var files []string
			for _, name := range bundleNames(t, one) {
				if !strings.HasSuffix(name, "/") {
					files = append(files, name)
				}
				if strings.HasPrefix(name, "secret/") {
					t.Fatalf("bundle leaks %s", name)
				}
			}
			if !reflect.DeepEqual(files, tc.bundle) {
				t.Fatalf("public allowlist: %v, want %v", files, tc.bundle)
			}
			body, err := os.ReadFile(filepath.Join(dir, "challenge.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "challenge.yaml"), append(body, []byte("node_version: 22.20.0\n")...), 0644); err != nil {
				t.Fatal(err)
			}
			if _, err := readChallenge(dir); err == nil {
				t.Fatalf("%s accepted node_version", tc.kind)
			}
			for _, required := range tc.required {
				fixture := kindFixture(t, tc.id)
				if err := os.RemoveAll(filepath.Join(fixture, required)); err != nil {
					t.Fatal(err)
				}
				if _, err := readChallenge(fixture); err == nil {
					t.Fatalf("%s accepted missing %s", tc.kind, required)
				}
			}
		})
	}
}

type crrBuildCapture struct {
	t          *testing.T
	kind, tag  string
	wantFiles  []string
	calledWith *[]string
}

func (c crrBuildCapture) LookPath(string) error { return nil }
func (c crrBuildCapture) Run(_ context.Context, name string, args []string, _ io.Reader, _, _ io.Writer) error {
	c.t.Helper()
	*c.calledWith = append([]string{name}, args...)
	if name != "docker" || len(args) != 4 || !reflect.DeepEqual(args[:3], []string{"build", "-t", c.tag}) {
		c.t.Fatalf("build fetched base or changed command: %s %v", name, args)
	}
	root := args[3]
	dockerfile, err := os.ReadFile(filepath.Join(root, "Dockerfile"))
	if err != nil || !strings.HasPrefix(string(dockerfile), "FROM modelpuddle-"+c.kind+"-base:1\n") || !strings.Contains(string(dockerfile), "USER 10001:10001\nWORKDIR /work/repo") || strings.Contains(string(dockerfile), "apt-get") || strings.Contains(string(dockerfile), "RUN curl") {
		c.t.Fatalf("Dockerfile: %s: %v", dockerfile, err)
	}
	files, err := releaseFiles(root)
	if err != nil {
		c.t.Fatal(err)
	}
	if !reflect.DeepEqual(files, c.wantFiles) {
		c.t.Fatalf("image allowlist: %v, want %v", files, c.wantFiles)
	}
	return nil
}

func TestCRustRubyGradingBuild(t *testing.T) {
	var names []string
	for _, kind := range challengeKinds {
		names = append(names, kind.Name)
	}
	if !reflect.DeepEqual(names, []string{"webdev", "decompile", "python", "go", "flutter", "c", "rust", "ruby"}) {
		t.Fatalf("registry order: %v", names)
	}
	scripts := map[string]string{"c": cGradingScript, "rust": rustGradingScript, "ruby": rubyGradingScript}
	bases := map[string][]string{
		"c": {
			"FROM debian:bookworm-20261123-slim@sha256:311f7a192fd9a92b165a86b32fa3aae9005b11849bfb1db2d4fd784559ee464f\n",
			"gcc=4:12.2.0-3 gcc-12=12.2.0-14+deb12u1", "make=4.3-4.1", "binutils=2.40-2", "patch=2.7.6-7 ",
			"libc6-dev=2.36-9+deb12u14 libc-dev-bin=2.36-9+deb12u14", "snapshot.debian.org/archive/debian/20261123T000000Z", "ENV TZ=UTC LC_ALL=C\n",
		},
		"rust": {
			"FROM debian:bookworm-20261123-slim@sha256:311f7a192fd9a92b165a86b32fa3aae9005b11849bfb1db2d4fd784559ee464f AS fetch\n",
			"base=https://static.rust-lang.org/dist/2026-11-27;", "$c-1.100.1-x86_64-unknown-linux-gnu.tar.gz",
			"'11c38d8d8e935a7ad871227d51053eb7f8d0a9e3c998b6f500d7ad35eb4120d9  rustc.tar.gz'",
			"'965d154ea193f8f446482b627bf636690923ea05acebc95a54ffc9545065ed96  cargo.tar.gz'",
			"'ceaa1fd4662ec04a1d3008f3d4bfe9f781773ae6e25eedb3419b348a72a9db40  rust-std.tar.gz' | sha256sum -c -",
			`bash "$c/install.sh" --prefix=/usr/local/rust --disable-ldconfig`,
			"\nFROM debian:bookworm-20261123-slim@sha256:311f7a192fd9a92b165a86b32fa3aae9005b11849bfb1db2d4fd784559ee464f\n",
			"COPY --from=fetch /usr/local/rust /usr/local/rust", "CARGO_NET_OFFLINE=true", "libc6-dev=2.36-9+deb12u14 libc-dev-bin=2.36-9+deb12u14", "grep -q '^rustc 1\\.100\\.1 ('",
		},
		"ruby": {
			"FROM ruby:4.0.9-slim-bookworm@sha256:137ba78df0816cde1a7a0e595cdb9bc91d3bfdd9259917c5edafdcc833c52f5f\n",
			"patch=2.7.6-7 ", "snapshot.debian.org/archive/debian-security/20261104T212339Z", `RUBY_VERSION == "4.0.9"`, `gem "minitest", "= 6.0.0"`, "ENV TZ=UTC LC_ALL=C.UTF-8\n",
		},
	}
	for _, tc := range crrKinds {
		t.Run(tc.kind, func(t *testing.T) {
			kind, err := lookupChallengeKind(tc.kind)
			if err != nil {
				t.Fatal(err)
			}
			if kind.GradingScript != scripts[tc.kind] || kind.PullBase || len(kind.BundleDirs) != 0 || kind.BaseImage != "modelpuddle-"+tc.kind+"-base:1" || !reflect.DeepEqual(kind.RequiredPaths, tc.required) {
				t.Fatalf("wrong %s entry: %+v", tc.kind, kind)
			}
			base, err := gradingDockerfiles.ReadFile("deploy/" + tc.kind + "-base.Dockerfile")
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range bases[tc.kind] {
				if !strings.Contains(string(base), want) {
					t.Fatalf("base lacks %q", want)
				}
			}
			for _, line := range strings.Split(string(base), "\n") {
				if strings.HasPrefix(line, "FROM ") && !strings.Contains(line, "@sha256:") {
					t.Fatalf("unpinned base: %s", line)
				}
			}
			for _, want := range []string{"patch -p1 --fuzz=0 --batch", "exit 42", `cp -R "$input/public/."`, `cp -R "$input/grade/."`, "sed -n '1,200p'", "cut -b 1-500", `bash scripts/run-tests.sh public /work/repo`, `bash scripts/run-tests.sh grade /work/repo`, `printf '{"public":'`, `printf ',"hidden":'`} {
				if !strings.Contains(kind.GradingScript, want) {
					t.Fatalf("grading script lacks %q", want)
				}
			}
			var called []string
			want := []string{"Dockerfile"}
			for _, file := range tc.bundle {
				want = append(want, "challenge/"+file)
			}
			if err := dockerBuild(context.Background(), kindFixture(t, tc.id), tc.kind+":test", "", crrBuildCapture{t, tc.kind, tc.kind + ":test", want, &called}); err != nil || len(called) == 0 {
				t.Fatalf("build: %v %v", called, err)
			}
			if err := kind.CheckInvalidFix(gradingResult{2, 2, 2, 3, 0}); err != nil {
				t.Fatal(err)
			}
			if err := kind.CheckInvalidFix(gradingResult{2, 2, 3, 3, 0}); err == nil {
				t.Fatal("invalid fix passed both suites")
			}
		})
	}
	wrappers := map[string][]string{
		"c":    {"TEST_TICKS 1000", "budget = 4500", `"U" || type == "w" || type == "v"`, "not run: the suite used up its 45 s time budget"},
		"rust": {"CARGO_NET_OFFLINE=true", "rustc 1.100.1 (", "cargo 1.100.1 (", "--offline --locked --test '*' --no-run", "--test-threads=1", "rm -rf"},
		"ruby": {"unset RUBYOPT", `RUBY_VERSION == "4.0.9"`, `gem "minitest", "6.0.0"`, "MT_NO_PLUGINS=1", "pgroup: true", "exit!"},
	}
	for _, tc := range crrKinds {
		wrapper, err := os.ReadFile(filepath.Join("../testdata/kinds", tc.id, "scripts/run-tests.sh"))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range wrappers[tc.kind] {
			if !strings.Contains(string(wrapper), want) {
				t.Fatalf("%s wrapper lacks %q", tc.kind, want)
			}
		}
	}
}

func TestReleasedCatalogExcludesCRustRuby(t *testing.T) {
	db, err := openDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, row := range []struct{ id, kind, version string }{
		{"abc-001", "webdev", "22.20.0"}, {"decompile-001", "decompile", ""}, {"c-001", "c", ""}, {"ruby-001", "ruby", ""}, {"rust-001", "rust", ""},
	} {
		_, err := db.Exec("INSERT INTO challenges(id,title,difficulty,description,content_hash,image,featured_model,harness_version,created_at,node_version,bundle_sha256,bundle_size,kind) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)", row.id, "Example", "easy", "Fix it.", "hash", "image", "", "0.1.3-dev", 1, row.version, strings.Repeat("a", 64), 10, row.kind)
		if err != nil {
			t.Fatal(err)
		}
	}
	a := &app{db: db}
	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"", []string{"abc-001"}},
		{"?kinds=webdev,decompile", []string{"abc-001", "decompile-001"}},
		{"?kinds=webdev,decompile,python,go,flutter", []string{"abc-001", "decompile-001"}},
		{"?kinds=c,rust,ruby", []string{"c-001", "ruby-001", "rust-001"}},
		{"?kinds=webdev,decompile,python,go,flutter,c,rust,ruby", []string{"abc-001", "c-001", "decompile-001", "ruby-001", "rust-001"}},
		{"?kinds=all", []string{"abc-001", "c-001", "decompile-001", "ruby-001", "rust-001"}},
	} {
		w := httptest.NewRecorder()
		a.listChallenges(w, httptest.NewRequest(http.MethodGet, "/api/challenges"+tc.query, nil))
		var payload struct{ Challenges []struct{ ID string } }
		if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, c := range payload.Challenges {
			got = append(got, c.ID)
		}
		if w.Code != 200 || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("catalog %s: %d %s", tc.query, w.Code, w.Body)
		}
	}
}
