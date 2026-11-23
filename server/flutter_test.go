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

func TestFlutterChallengeBundle(t *testing.T) {
	for _, id := range []string{"flutter-001", "dart-001"} {
		t.Run(id, func(t *testing.T) {
			source := "main.dart"
			if id == "dart-001" {
				source = "format_duration.dart"
			}
			dir := pythonFixture(t, id)
			meta, err := readChallenge(dir)
			if err != nil || meta.Kind != "flutter" || meta.NodeVersion != "" || meta.HarnessVersion != "0.1.3-dev" {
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
			}
			want := []string{"challenge.yaml", "description.md", "repo/.gitignore", "repo/lib/" + source, "repo/pubspec.lock", "repo/pubspec.yaml", "scripts/run-tests.sh", "tests/public/challenge_test.dart"}
			if !reflect.DeepEqual(files, want) {
				t.Fatalf("public allowlist: %v, want %v", files, want)
			}
			body, err := os.ReadFile(filepath.Join(dir, "challenge.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "challenge.yaml"), append(body, []byte("node_version: 1.27.3\n")...), 0644); err != nil {
				t.Fatal(err)
			}
			if _, err := readChallenge(dir); err == nil {
				t.Fatal("Flutter accepted node_version")
			}
			if err := os.WriteFile(filepath.Join(dir, "challenge.yaml"), body, 0644); err != nil {
				t.Fatal(err)
			}
			for _, required := range []string{"repo/pubspec.yaml", "repo/pubspec.lock", "scripts/run-tests.sh", "tests/public", "secret/tests/grade"} {
				t.Run(required, func(t *testing.T) {
					fixture := pythonFixture(t, id)
					if err := os.RemoveAll(filepath.Join(fixture, required)); err != nil {
						t.Fatal(err)
					}
					if _, err := readChallenge(fixture); err == nil {
						t.Fatalf("Flutter accepted missing %s", required)
					}
				})
			}
		})
	}
}

type flutterBuildCapture struct{ t *testing.T }

func (c flutterBuildCapture) LookPath(string) error { return nil }
func (c flutterBuildCapture) Run(_ context.Context, name string, args []string, _ io.Reader, _, _ io.Writer) error {
	c.t.Helper()
	if name != "docker" || len(args) != 4 || !reflect.DeepEqual(args[:3], []string{"build", "-t", "flutter:test"}) {
		c.t.Fatalf("build fetched base or changed command: %s %v", name, args)
	}
	root := args[3]
	dockerfile, err := os.ReadFile(filepath.Join(root, "Dockerfile"))
	if err != nil || !strings.HasPrefix(string(dockerfile), "FROM modelpuddle-flutter-base:1\n") || !strings.Contains(string(dockerfile), "USER 10001:10001\nWORKDIR /work/repo") || strings.Contains(string(dockerfile), "apt-get") {
		c.t.Fatalf("Dockerfile: %s: %v", dockerfile, err)
	}
	files, err := releaseFiles(root)
	if err != nil {
		c.t.Fatal(err)
	}
	want := []string{"Dockerfile", "challenge/challenge.yaml", "challenge/description.md", "challenge/repo/.gitignore", "challenge/repo/lib/main.dart", "challenge/repo/pubspec.lock", "challenge/repo/pubspec.yaml", "challenge/scripts/run-tests.sh", "challenge/tests/public/challenge_test.dart"}
	if !reflect.DeepEqual(files, want) {
		c.t.Fatalf("image allowlist: %v, want %v", files, want)
	}
	return nil
}

func TestFlutterGradingBuild(t *testing.T) {
	kind, err := lookupChallengeKind("flutter")
	if err != nil {
		t.Fatal(err)
	}
	if kind.GradingScript != flutterGradingScript || kind.PullBase || len(kind.BundleDirs) != 0 {
		t.Fatalf("wrong Flutter entry: %+v", kind)
	}
	var names []string
	for _, kind := range challengeKinds {
		names = append(names, kind.Name)
	}
	if !reflect.DeepEqual(names, []string{"webdev", "decompile", "python", "go", "flutter"}) {
		t.Fatalf("registry order: %v", names)
	}
	base, err := gradingDockerfiles.ReadFile("deploy/flutter-base.Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"FROM debian:bookworm-slim@sha256:c67e92c8099ba22853ab4cfda7cfb494d253d6012ca82dee98ba8976772af018",
		"--checksum=sha256:25ed8c3c29d51a7353f2a944310b478af8214920639524b19c50a19e6c044c5a",
		"flutter_linux_3.47.9-stable.tar.xz", "flutter precache --universal --no-linux --no-android --no-ios --no-web",
		"flutter pub get --enforce-lockfile", "dart /prepare.dart",
		"flutter test --no-pub --machine", "chmod -R a+rwX", "FLUTTER_STORAGE_BASE_URL=http://127.0.0.1:9",
	} {
		if !strings.Contains(string(base), want) {
			t.Fatalf("base lacks %q", want)
		}
	}
	for _, want := range []string{"patch -p1 --fuzz=0 --batch", "exit 42", `cp -R "$input/public/."`, `cp -R "$input/grade/."`, "sed -n '1,200p'", "cut -b 1-500", `bash scripts/run-tests.sh public /work/repo`, `bash scripts/run-tests.sh grade /work/repo`, `printf '{"public":'`, `printf ',"hidden":'`} {
		if !strings.Contains(kind.GradingScript, want) {
			t.Fatalf("grading script lacks %q", want)
		}
	}
	wrapper, err := os.ReadFile("../challenges/flutter-001/scripts/run-tests.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"CI=true", "TZ=UTC", "LC_ALL=C.UTF-8", "FLUTTER_SUPPRESS_ANALYTICS=true", "PUB_HOSTED_URL=http://127.0.0.1:9", "FLUTTER_STORAGE_BASE_URL=http://127.0.0.1:9", "frameworkVersion'] != '3.47.9'", "-name '*_test.dart'", "-name flutter_test_config.dart", `rm -rf "$temp/repo/test"`, `cp -R "$suite/."`, "candidate['pubspec'] == spec && candidate['lock'] == lock", "'--no-pub', '--machine'", "Duration(seconds: 120)", "event['skipped'] != true"} {
		if !strings.Contains(string(wrapper), want) {
			t.Fatalf("wrapper lacks %q", want)
		}
	}
	if err := dockerBuild(context.Background(), pythonFixture(t, "flutter-001"), "flutter:test", "", flutterBuildCapture{t}); err != nil {
		t.Fatal(err)
	}
	if err := kind.CheckInvalidFix(gradingResult{2, 2, 4, 6}); err != nil {
		t.Fatal(err)
	}
	if err := kind.CheckInvalidFix(gradingResult{2, 2, 6, 6}); err == nil {
		t.Fatal("invalid fix passed both suites")
	}
}

func TestReleased036CatalogExcludesFlutter(t *testing.T) {
	db, err := openDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, row := range []struct{ id, kind, version string }{
		{"abc-001", "webdev", "22.20.0"}, {"decompile-001", "decompile", ""}, {"python-001", "python", ""}, {"go-001", "go", ""}, {"flutter-001", "flutter", ""}, {"dart-001", "flutter", ""},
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
		{"?kinds=webdev,decompile,python", []string{"abc-001", "decompile-001", "python-001"}},
		{"?kinds=flutter", []string{"dart-001", "flutter-001"}},
		{"?kinds=webdev,decompile,python,go", []string{"abc-001", "decompile-001", "go-001", "python-001"}},
		{"?kinds=all", []string{"abc-001", "dart-001", "decompile-001", "flutter-001", "go-001", "python-001"}},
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

func TestFlutterEditableRoot(t *testing.T) {
	dir := pythonFixture(t, "flutter-001")
	p := filepath.Join(dir, "challenge.yaml")
	body, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"[src/]", "[lib/, pubspec.lock]", "[lib/, pubspec.yaml]"} {
		if err := os.WriteFile(p, bytes.Replace(body, []byte("[lib/]"), []byte(bad), 1), 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := readChallenge(dir); err == nil {
			t.Fatalf("accepted editable paths %s", bad)
		}
	}
}

func TestFlutterPatchBoundaries(t *testing.T) {
	repo := t.TempDir()
	patch := []byte("--- a/lib/main.dart\n+++ b/lib/main.dart\n@@ -1 +1 @@\n-old\n+new\n")
	if err := validatePatchForKind(patch, repo, "flutter"); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"webdev", "decompile", "python", "go"} {
		if err := validatePatchForKind(patch, repo, kind); err == nil {
			t.Fatalf("%s accepted lib patch", kind)
		}
	}
	for _, name := range []string{"src/main.dart", "pubspec.yaml", "pubspec.lock", "test/zz_test.dart", "lib/../pubspec.lock", "lib/a/../../escape"} {
		bad := bytes.ReplaceAll(patch, []byte("lib/main.dart"), []byte(name))
		if err := validatePatchForKind(bad, repo, "flutter"); err == nil {
			t.Fatalf("accepted %s", name)
		}
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(repo, "lib")); err != nil {
		t.Fatal(err)
	}
	if err := validatePatchForKind(patch, repo, "flutter"); err == nil {
		t.Fatal("accepted lib symlink")
	}
}

func TestFlutterSubmitAndGradeLibPatch(t *testing.T) {
	ctx := context.Background()
	c := config{env: "dev", baseURL: "http://example.test", dataDir: t.TempDir()}
	db, err := openDB(c.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = publishChallenge(ctx, c, db, pythonFixture(t, "flutter-001"), func(context.Context, string, string, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	uid := hash("flutter-player")
	if _, err = db.Exec("INSERT INTO users(id,google_sub,email,name,created_at) VALUES(?,?,?,?,?)", uid, "fixture-flutter", "fixture@example.test", "Fixture", now()); err != nil {
		t.Fatal(err)
	}
	patch, err := os.ReadFile("../challenges/flutter-001/secret/solution.patch")
	if err != nil {
		t.Fatal(err)
	}
	id, err := submitValidated(c, db, uid, "flutter-001", "blind", makeTrace("flutter-001", patch, 50, 1, "fixture"), patch)
	if err != nil {
		t.Fatalf("lib submission: %v", err)
	}
	called := false
	g := &grader{c: c, db: db, grade: func(_ context.Context, dir, image string, got []byte) (gradingResult, error) {
		called = true
		if !bytes.Equal(got, patch) {
			t.Fatal("patch changed")
		}
		return gradingResult{2, 2, 6, 6}, nil
	}}
	job, found, err := g.claimNext()
	if err != nil || !found || job.id != id {
		t.Fatalf("claim: %+v %v %v", job, found, err)
	}
	if _, err = g.gradeClaim(ctx, job); err != nil || !called {
		t.Fatalf("lib grading: %v (called %v)", err, called)
	}
	bad := bytes.ReplaceAll(patch, []byte("lib/main.dart"), []byte("pubspec.lock"))
	if _, err = submitValidated(c, db, uid, "flutter-001", "blind", makeTrace("flutter-001", bad, 50, 1, "fixture"), bad); err == nil {
		t.Fatal("submitted lockfile patch accepted")
	}
}
