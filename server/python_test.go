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

func pythonFixture(t *testing.T, id string) string {
	t.Helper()
	source := filepath.Join("../challenges", id)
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

func TestPythonChallengeBundles(t *testing.T) {
	for _, id := range []string{"python-001", "python-002", "sql-001"} {
		t.Run(id, func(t *testing.T) {
			dir := pythonFixture(t, id)
			meta, err := readChallenge(dir)
			if err != nil || meta.Kind != "python" || meta.NodeVersion != "" || meta.HarnessVersion != "0.1.3-dev" {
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
				if strings.HasSuffix(name, "/") {
					continue
				}
				files = append(files, name)
			}
			want := []string{"challenge.yaml", "description.md", "repo/src/files.py", "scripts/run-tests.sh", "tests/public/test_files.py"}
			if id == "sql-001" {
				want = []string{"challenge.yaml", "description.md", "repo/schema.sql", "repo/seed.sql", "repo/src/report.sql", "scripts/run-tests.sh", "tests/public/test_report.py"}
			}
			if id == "python-002" {
				want = []string{"challenge.yaml", "description.md", "repo/README.md", "repo/src/larder/__init__.py", "repo/src/larder/__main__.py", "repo/src/larder/catalog.py", "repo/src/larder/checkout.py", "repo/src/larder/cli.py", "repo/src/larder/data/catalog.csv", "repo/src/larder/data/rates.txt", "repo/src/larder/discounts.py", "repo/src/larder/invoice.py", "repo/src/larder/money.py", "repo/src/larder/orders.py", "repo/src/larder/packing.py", "repo/src/larder/rates.py", "repo/src/larder/shipping.py", "repo/src/larder/tax.py", "repo/src/larder/tiers.py", "repo/src/larder/units.py", "repo/src/larder/zones.py", "scripts/run-tests.sh", "tests/public/test_shipping.py"}
			}
			if !reflect.DeepEqual(files, want) {
				t.Fatalf("public allowlist differs: %v, want %v", files, want)
			}
			body, err := os.ReadFile(filepath.Join(dir, "challenge.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "challenge.yaml"), append(body, []byte("node_version: 3.12.12\n")...), 0644); err != nil {
				t.Fatal(err)
			}
			if _, err := readChallenge(dir); err == nil {
				t.Fatal("Python accepted node_version")
			}
			if err := os.WriteFile(filepath.Join(dir, "challenge.yaml"), body, 0644); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(dir, "scripts/run-tests.sh")); err != nil {
				t.Fatal(err)
			}
			if _, err := readChallenge(dir); err == nil {
				t.Fatal("Python accepted missing wrapper")
			}
		})
	}
}

type pythonBuildCapture struct {
	t  *testing.T
	id string
}

func (c pythonBuildCapture) LookPath(string) error { return nil }
func (c pythonBuildCapture) Run(_ context.Context, name string, args []string, _ io.Reader, _, _ io.Writer) error {
	c.t.Helper()
	if name != "docker" || len(args) != 4 || !reflect.DeepEqual(args[:3], []string{"build", "-t", "python:test"}) {
		c.t.Fatalf("build fetched base or changed command: %s %v", name, args)
	}
	root := args[3]
	dockerfile, err := os.ReadFile(filepath.Join(root, "Dockerfile"))
	if err != nil || !strings.HasPrefix(string(dockerfile), "FROM modelpuddle-python-base:1\n") || !strings.Contains(string(dockerfile), "USER 10001:10001\nWORKDIR /work/repo") || strings.Contains(string(dockerfile), "apt-get") {
		c.t.Fatalf("Dockerfile: %s: %v", dockerfile, err)
	}
	files, err := releaseFiles(root)
	if err != nil {
		c.t.Fatal(err)
	}
	for _, file := range files {
		if strings.Contains(file, "secret/") || strings.Contains(file, "verify.sh") || strings.HasSuffix(file, ".patch") {
			c.t.Fatalf("private image input: %s", file)
		}
	}
	for _, file := range []string{"challenge/scripts/run-tests.sh", "challenge/tests/public/test_files.py", "challenge/repo/src/files.py"} {
		if c.id == "sql-001" {
			file = strings.ReplaceAll(strings.ReplaceAll(file, "test_files.py", "test_report.py"), "files.py", "report.sql")
		}
		if c.id == "python-002" {
			file = strings.ReplaceAll(strings.ReplaceAll(file, "test_files.py", "test_shipping.py"), "src/files.py", "src/larder/shipping.py")
		}
		if _, err := os.Stat(filepath.Join(root, file)); err != nil {
			c.t.Fatal(err)
		}
	}
	return nil
}

func TestPythonGradingBuild(t *testing.T) {
	kind, err := lookupChallengeKind("python")
	if err != nil {
		t.Fatal(err)
	}
	if kind.GradingScript != pythonGradingScript || kind.PullBase || len(kind.BundleDirs) != 0 {
		t.Fatalf("wrong Python registry entry: %+v", kind)
	}
	base, err := gradingDockerfiles.ReadFile("deploy/python-base.Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(base), "FROM python:3.12.12-slim@sha256:42f1689d6d6b906c7e829f9d9ec38491550344ac9adc01e464ff9a08df1ffb48\n") {
		t.Fatal("Python base is not pinned")
	}
	for _, want := range []string{"patch -p1 --fuzz=0 --batch", "exit 42", "PYTHONDONTWRITEBYTECODE=1 TZ=UTC LC_ALL=C.UTF-8 PYTHONHASHSEED=0", `cp -R "$input/public/."`, `cp -R "$input/grade/."`, "sed -n '1,200p'"} {
		if !strings.Contains(kind.GradingScript, want) {
			t.Fatalf("grading script lacks %q", want)
		}
	}
	for _, id := range []string{"python-001", "python-002", "sql-001"} {
		if err := dockerBuild(context.Background(), pythonFixture(t, id), "python:test", "", pythonBuildCapture{t, id}); err != nil {
			t.Fatal(err)
		}
	}
	if err := kind.CheckInvalidFix(gradingResult{3, 3, 5, 7, 0}); err != nil {
		t.Fatal(err)
	}
	if err := kind.CheckInvalidFix(gradingResult{3, 3, 7, 7, 0}); err == nil {
		t.Fatal("invalid self-test accepted a fully passing fix")
	}
}

func TestReleased036CatalogExcludesPython(t *testing.T) {
	db, err := openDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, row := range []struct{ id, kind, version string }{
		{"abc-001", "webdev", "22.20.0"}, {"decompile-001", "decompile", ""}, {"python-001", "python", ""}, {"sql-001", "python", ""},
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
		{"?kinds=python", []string{"python-001", "sql-001"}},
		{"?kinds=webdev,decompile,python", []string{"abc-001", "decompile-001", "python-001", "sql-001"}},
		{"?kinds=all", []string{"abc-001", "decompile-001", "python-001", "sql-001"}},
	} {
		w := httptest.NewRecorder()
		a.listChallenges(w, httptest.NewRequest(http.MethodGet, "/api/challenges"+tc.query, nil))
		var payload struct {
			Challenges []struct {
				ID string `json:"id"`
			} `json:"challenges"`
		}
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

func TestPythonReporterCountsFailures(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("Python is unavailable for reporter unit test")
	}
	wrapper, err := os.ReadFile("../challenges/python-001/scripts/run-tests.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"python-002", "sql-001", "sql-002"} {
		other, err := os.ReadFile("../challenges/" + id + "/scripts/run-tests.sh")
		if err != nil || !bytes.Equal(wrapper, other) {
			t.Fatalf("python-001 and %s reporters differ: %v", id, err)
		}
	}
	_, code, ok := strings.Cut(string(wrapper), "<<'PY'\n")
	if !ok {
		t.Fatal("embedded reporter missing")
	}
	code = strings.TrimSuffix(code, "PY\n")
	// Unit-test the stdlib reporter on the host interpreter, without downloading
	// a runtime during go test. Both verify.sh scripts separately test the real
	// version guard and full shell wrapper on the pinned standalone interpreter.
	driver := "import sys; sys.version_info=(3,12,12); code=sys.argv.pop(1); exec(compile(code,'reporter','exec'))"
	for _, tc := range []struct {
		name, test    string
		passed, total int
		message       string // the first failure message starts with this, when set
	}{
		{"pass", "def test_ok(self): pass", 1, 1, ""},
		// An assertEqual diff ends in a "?   ^" marker line: the message is the exception
		// text, which says what differed, not the traceback's last line.
		{"assert-diff", "def test_diff(self): self.assertEqual([('Ana', 0, None)], [('Ana', 0, 0)])", 0, 1, "AssertionError: Lists differ: [('Ana', 0, None)] != [('Ana', 0, 0)]"},
		{"tuple-diff", "def test_diff(self): self.assertEqual((1, 13950), (1, 4650))", 0, 1, "AssertionError: Tuples differ: (1, 13950) != (1, 4650)"},
		{"error-message", "def test_error(self): raise KeyError('missing')", 0, 1, "KeyError: 'missing'"},
		{"long-message", "def test_long(self): self.fail('x' * 5000)", 0, 1, "AssertionError: xxx"},
		{"failure", "def test_bad(self): self.fail('bad')", 0, 1, ""},
		{"error", "def test_error(self): raise RuntimeError('bad')", 0, 1, ""},
		{"skip", "@unittest.skip('skip')\n    def test_skip(self): pass", 0, 1, ""},
		{"expected-failure", "@unittest.expectedFailure\n    def test_expected(self): self.fail('expected')", 0, 1, ""},
		{"unexpected-success", "@unittest.expectedFailure\n    def test_expected(self): pass", 0, 1, ""},
		{"subtest", "def test_sub(self):\n        with self.subTest(case=1): self.fail('bad')", 0, 1, "AssertionError: bad"},
		{"zero", "pass", 0, 1, ""},
		// A module that does not import fails as unittest's _FailedTest, whose ImportError
		// holds the whole import traceback: the message is its first line and the error.
		{"load-error", "def test_bad(self): pass\nthis is invalid syntax", 0, 1, "ImportError: Failed to import test module: test_example: SyntaxError: "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for _, dir := range []string{"tests/public", "repo/src"} {
				if err := os.MkdirAll(filepath.Join(root, dir), 0755); err != nil {
					t.Fatal(err)
				}
			}
			test := "import unittest\nclass Example(unittest.TestCase):\n    " + tc.test + "\n"
			if err := os.WriteFile(filepath.Join(root, "tests/public/test_example.py"), []byte(test), 0644); err != nil {
				t.Fatal(err)
			}
			report := filepath.Join(root, "report.json")
			cmd := exec.Command(python, "-I", "-B", "-c", driver, code, root, "public", filepath.Join(root, "repo"), report)
			out, runErr := cmd.CombinedOutput()
			if tc.passed == tc.total && runErr != nil || tc.passed != tc.total && runErr == nil {
				t.Fatalf("exit: %v: %s", runErr, out)
			}
			raw, err := os.ReadFile(report)
			if err != nil {
				t.Fatalf("missing report: %v: %s", err, out)
			}
			passed, total, err := countTests(raw)
			if err != nil || passed != tc.passed || total != tc.total {
				t.Fatalf("counts %d/%d: %v: %s", passed, total, err, raw)
			}
			var parsedReport struct {
				TestResults []struct {
					AssertionResults []struct {
						Status          string
						FailureMessages []string
					}
				}
			}
			if err := json.Unmarshal(raw, &parsedReport); err != nil {
				t.Fatal(err)
			}
			for _, suite := range parsedReport.TestResults {
				for _, row := range suite.AssertionResults {
					if row.Status == "failed" && len(row.FailureMessages) == 0 {
						t.Fatalf("failed test has no model-facing diagnostic: %s", raw)
					}
					if tc.message != "" && row.Status == "failed" && !strings.HasPrefix(row.FailureMessages[0], tc.message) {
						t.Fatalf("failure message %q, want it to start %q", row.FailureMessages[0], tc.message)
					}
					for _, message := range row.FailureMessages {
						if len(message) > 2000 || strings.Contains(message, "Traceback") {
							t.Fatalf("failure message of %d bytes, or with a traceback: %q", len(message), message)
						}
					}
				}
			}
		})
	}
	for _, id := range []string{"python-001", "python-002", "sql-001"} {
		body, err := os.ReadFile(filepath.Join("../challenges", id, "scripts/run-tests.sh"))
		if err != nil || !strings.Contains(string(body), "exec python3 -I -B -") {
			t.Fatalf("%s wrapper: %v", id, err)
		}
	}
}
