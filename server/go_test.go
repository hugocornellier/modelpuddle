package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestGoChallengeBundle(t *testing.T) {
	dir := pythonFixture(t, "go-001")
	meta, err := readChallenge(dir)
	if err != nil || meta.Kind != "go" || meta.NodeVersion != "" || meta.HarnessVersion != "0.1.3-dev" {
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
	want := []string{"challenge.yaml", "description.md", "repo/go.mod", "repo/src/todos.go", "scripts/run-tests.sh", "tests/public/todos_test.go"}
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
		t.Fatal("Go accepted node_version")
	}
	if err := os.WriteFile(filepath.Join(dir, "challenge.yaml"), body, 0644); err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"scripts/run-tests.sh", "tests/public", "secret/tests/grade"} {
		t.Run(required, func(t *testing.T) {
			fixture := pythonFixture(t, "go-001")
			if err := os.RemoveAll(filepath.Join(fixture, required)); err != nil {
				t.Fatal(err)
			}
			if _, err := readChallenge(fixture); err == nil {
				t.Fatalf("Go accepted missing %s", required)
			}
		})
	}
}

type goBuildCapture struct{ t *testing.T }

func (c goBuildCapture) LookPath(string) error { return nil }
func (c goBuildCapture) Run(_ context.Context, name string, args []string, _ io.Reader, _, _ io.Writer) error {
	c.t.Helper()
	if name != "docker" || len(args) != 4 || !reflect.DeepEqual(args[:3], []string{"build", "-t", "go:test"}) {
		c.t.Fatalf("build fetched base or changed command: %s %v", name, args)
	}
	root := args[3]
	dockerfile, err := os.ReadFile(filepath.Join(root, "Dockerfile"))
	if err != nil || !strings.HasPrefix(string(dockerfile), "FROM modelpuddle-go-base:1\n") || !strings.Contains(string(dockerfile), "USER 10001:10001\nWORKDIR /work/repo") || strings.Contains(string(dockerfile), "apt-get") {
		c.t.Fatalf("Dockerfile: %s: %v", dockerfile, err)
	}
	files, err := releaseFiles(root)
	if err != nil {
		c.t.Fatal(err)
	}
	want := []string{"Dockerfile", "challenge/challenge.yaml", "challenge/description.md", "challenge/repo/go.mod", "challenge/repo/src/todos.go", "challenge/scripts/run-tests.sh", "challenge/tests/public/todos_test.go"}
	if !reflect.DeepEqual(files, want) {
		c.t.Fatalf("image allowlist: %v, want %v", files, want)
	}
	return nil
}

func TestGoGradingBuild(t *testing.T) {
	kind, err := lookupChallengeKind("go")
	if err != nil {
		t.Fatal(err)
	}
	if kind.GradingScript != goGradingScript || kind.PullBase || len(kind.BundleDirs) != 0 {
		t.Fatalf("wrong Go entry: %+v", kind)
	}
	var names []string
	for _, kind := range challengeKinds {
		names = append(names, kind.Name)
	}
	if !reflect.DeepEqual(names[:4], []string{"webdev", "decompile", "python", "go"}) {
		t.Fatalf("registry order: %v", names)
	}
	base, err := gradingDockerfiles.ReadFile("deploy/go-base.Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"FROM golang:1.27.3-bookworm@sha256:025eefc1e8dbe63201734a72aaa0a55d7a077f2d8410432f8ae2f3e939f32871\n",
		"if ! command -v patch", "patch_2.7.6-7_amd64.deb", "8c6d49b771530dbe26d7bd060582dc7d2b4eeb603a20789debc1ef4bbbc4ef67",
		"GOCACHE=/usr/local/go/pkg/puddle-cache go build std", "go test -exec /bin/true -count=1 -timeout=30s",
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
	wrapper, err := os.ReadFile("../challenges/go-001/scripts/run-tests.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"GOTOOLCHAIN=local", "GOFLAGS=", "GOPROXY=off", "GOSUMDB=off", "GO111MODULE=on", "CGO_ENABLED=0", "TZ=UTC", "LC_ALL=C.UTF-8", `GOCACHE="$temp/cache"`, `GOPATH="$temp/gopath"`, "go version go1.27.3 ", "-name '*_test.go' -exec rm -f", `cp "$file" "$temp/repo/src/"`, "go test -json -count=1 -timeout=10s ./src"} {
		if !strings.Contains(string(wrapper), want) {
			t.Fatalf("wrapper lacks %q", want)
		}
	}
	if strings.Contains(string(wrapper), "-race") {
		t.Fatal("wrapper enabled race instrumentation")
	}
	if err := dockerBuild(context.Background(), pythonFixture(t, "go-001"), "go:test", "", goBuildCapture{t}); err != nil {
		t.Fatal(err)
	}
	if err := kind.CheckInvalidFix(gradingResult{2, 2, 6, 8, 0}); err != nil {
		t.Fatal(err)
	}
	if err := kind.CheckInvalidFix(gradingResult{2, 2, 8, 8, 0}); err == nil {
		t.Fatal("invalid fix passed both suites")
	}
}

func TestReleased036CatalogExcludesGo(t *testing.T) {
	db, err := openDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, row := range []struct{ id, kind, version string }{
		{"abc-001", "webdev", "22.20.0"}, {"decompile-001", "decompile", ""}, {"python-001", "python", ""}, {"go-001", "go", ""},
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
		{"?kinds=go", []string{"go-001"}},
		{"?kinds=webdev,decompile,python,go", []string{"abc-001", "decompile-001", "go-001", "python-001"}},
		{"?kinds=all", []string{"abc-001", "decompile-001", "go-001", "python-001"}},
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

func TestGoReporterCountsFailures(t *testing.T) {
	// Exercise only the converter on the host Go compiler. No runtime download
	// takes place during go test. verify.sh exercises the full pinned wrapper.
	body, err := os.ReadFile("../challenges/go-001/scripts/run-tests.sh")
	if err != nil {
		t.Fatal(err)
	}
	_, code, ok := strings.Cut(string(body), "<<'GO'\n")
	if !ok {
		t.Fatal("embedded reporter missing")
	}
	code, _, ok = strings.Cut(code, "\nGO\n")
	if !ok {
		t.Fatal("embedded reporter end missing")
	}
	root := t.TempDir()
	source, bin := filepath.Join(root, "report.go"), filepath.Join(root, "report")
	if err := os.WriteFile(source, []byte(code), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-o", bin, source)
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOPROXY=off", "GOSUMDB=off", "GOFLAGS=", "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build reporter: %v: %s", err, out)
	}
	for _, tc := range []struct {
		name, events, exit string
		passed, total      int
	}{
		{"pass", "run,pass", "0", 1, 1},
		{"failure", "run,fail", "1", 0, 1},
		{"skip", "run,skip", "0", 0, 1},
		{"incomplete", "run", "1", 0, 1},
		{"zero", "", "0", 0, 1},
		{"build-failure", "", "1", 0, 1},
		{"package-fails-after-pass", "run,pass", "1", 1, 2},
		{"invalid-json", "invalid", "0", 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var events strings.Builder
			if tc.name == "build-failure" {
				events.WriteString("{\"Action\":\"build-output\",\"ImportPath\":\"todos\",\"Output\":\"undefined: nope\\n\"}\n")
			}
			if tc.events == "invalid" {
				events.WriteString("not json\n")
			} else if tc.events != "" {
				for _, action := range strings.Split(tc.events, ",") {
					data, _ := json.Marshal(map[string]string{"Action": action, "Package": "todos", "Test": "TestExample"})
					events.Write(data)
					events.WriteByte('\n')
				}
			}
			eventPath, diag, report := filepath.Join(root, "events"), filepath.Join(root, "diagnostics"), filepath.Join(root, "report.json")
			if err := os.WriteFile(eventPath, []byte(events.String()), 0644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(diag, []byte("example build diagnostic"), 0644); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(bin, "public", eventPath, diag, tc.exit, report)
			out, runErr := cmd.CombinedOutput()
			if tc.passed == tc.total && runErr != nil || tc.passed != tc.total && runErr == nil {
				t.Fatalf("exit: %v: %s", runErr, out)
			}
			raw, err := os.ReadFile(report)
			if err != nil {
				t.Fatalf("report: %v: %s", err, out)
			}
			passed, total, err := countTests(raw)
			if err != nil || passed != tc.passed || total != tc.total {
				t.Fatalf("counts %d/%d: %v: %s", passed, total, err, raw)
			}
			var parsed struct {
				NumTotalTests, NumPassedTests, NumFailedTests, NumPendingTests int
				Success                                                        bool
				TestResults                                                    []struct {
					Name             string
					AssertionResults []struct {
						Status          string
						FailureMessages []string
					}
				}
			}
			if err := json.Unmarshal(raw, &parsed); err != nil {
				t.Fatal(err)
			}
			if parsed.NumTotalTests != total || parsed.NumPassedTests != passed || parsed.NumFailedTests != total-passed || parsed.NumPendingTests != 0 || parsed.Success != (passed == total) {
				t.Fatalf("summary: %s", raw)
			}
			for _, suite := range parsed.TestResults {
				if suite.Name != "public" {
					t.Fatalf("suite: %s", raw)
				}
				for _, row := range suite.AssertionResults {
					if row.Status == "failed" && len(row.FailureMessages) == 0 {
						t.Fatalf("missing diagnostic: %s", raw)
					}
					if tc.name == "build-failure" && !strings.Contains(strings.Join(row.FailureMessages, "\n"), "undefined: nope") {
						t.Fatalf("build diagnostic lost: %s", raw)
					}
				}
			}
		})
	}
}
