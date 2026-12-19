package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// These digests are captured from the implementation before the kind refactor.
func TestKindBundleCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name    string
		fixture func(*testing.T) string
		digest  string
	}{
		{"webdev", fixtureChallenge, "52dc17c1b7e19fae528cd272cef880466aa0aa537e6d2af6a8f1c33b0b07b5a5"},
		{"decompile", decompileFixture, "e8090be804eed70207b1386c202ca213f4dc0fb1fc2d59df0ab2b6f87525395d"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := tc.fixture(t)
			meta, err := readChallenge(root)
			if err != nil {
				t.Fatal(err)
			}
			one, digest, err := buildChallengeBundle(root, meta)
			if err != nil {
				t.Fatal(err)
			}
			if digest != tc.digest {
				t.Fatalf("bundle bytes changed: SHA256 %s, want %s", digest, tc.digest)
			}
			two, again, err := buildChallengeBundle(root, meta)
			if err != nil || !bytes.Equal(one, two) || digest != again {
				t.Fatalf("bundle is not deterministic: %v", err)
			}
		})
	}
}

func TestRegisteredKindsComplete(t *testing.T) {
	seen := map[string]bool{}
	for _, kind := range challengeKinds {
		t.Run(kind.Name, func(t *testing.T) {
			if kind.Name == "" || seen[kind.Name] {
				t.Fatalf("missing or duplicate kind name: %q", kind.Name)
			}
			seen[kind.Name] = true
			if kind.ValidNodeVersion == nil || len(kind.RequiredPaths) == 0 || kind.BundleDirs == nil || kind.ImageSource == "" || kind.ImageTarget == "" || len(kind.ImagePaths) == 0 || kind.BaseImage == "" || kind.Dockerfile == "" || kind.GradingScript == "" || kind.CheckInvalidFix == nil {
				t.Fatalf("incomplete kind definition: %+v", kind)
			}
			body, err := kind.dockerfile("22.20.0")
			if err != nil || !strings.HasPrefix(body, "FROM ") || strings.Contains(body, "{base_image}") || strings.Contains(body, "{node_version}") {
				t.Fatalf("unusable Dockerfile: %q: %v", body, err)
			}
			got, err := lookupChallengeKind(kind.Name)
			if err != nil || got.Name != kind.Name {
				t.Fatalf("kind not registered: %+v: %v", got, err)
			}
		})
	}
	if len(seen) == 0 {
		t.Fatal("no registered kinds")
	}
}

// The programs are separate Go modules, and the CLI registry is internal.
// Read its literal names rather than importing or copying its implementation.
func TestServerAndCLIRegisterSameKinds(t *testing.T) {
	source, err := parser.ParseFile(token.NewFileSet(), "../cli/internal/challenge/kinds.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var cliNames []string
	ast.Inspect(source, func(node ast.Node) bool {
		assignment, ok := node.(*ast.AssignStmt)
		if !ok || len(assignment.Lhs) != 1 || len(assignment.Rhs) != 1 {
			return true
		}
		name, ok := assignment.Lhs[0].(*ast.Ident)
		if !ok || name.Name != "challengeKinds" {
			return true
		}
		list, ok := assignment.Rhs[0].(*ast.CompositeLit)
		if !ok {
			t.Fatal("CLI challengeKinds must be a literal registry")
		}
		for _, item := range list.Elts {
			entry, ok := item.(*ast.CompositeLit)
			if !ok {
				t.Fatal("CLI kind must be a literal entry")
			}
			for _, field := range entry.Elts {
				pair, ok := field.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := pair.Key.(*ast.Ident)
				if !ok || key.Name != "Name" {
					continue
				}
				literal, ok := pair.Value.(*ast.BasicLit)
				if !ok {
					t.Fatal("CLI kind Name must be a string literal")
				}
				name, err := strconv.Unquote(literal.Value)
				if err != nil {
					t.Fatal(err)
				}
				cliNames = append(cliNames, name)
			}
		}
		return false
	})
	var serverNames []string
	for _, kind := range challengeKinds {
		serverNames = append(serverNames, kind.Name)
	}
	sort.Strings(serverNames)
	sort.Strings(cliNames)
	if len(serverNames) == 0 || !reflect.DeepEqual(serverNames, cliNames) {
		t.Fatalf("server kinds %v differ from CLI kinds %v", serverNames, cliNames)
	}
}

func TestKindGradingScriptCompatibility(t *testing.T) {
	for _, tc := range []struct{ name, digest string }{
		{"webdev", "bad15b5c06414b36471ed80737c3148b79f30870b05808ea46c56a1ab00c562c"},
		{"decompile", "1e65029d72d6449341a7cb74c35d9aa5afda62aa642bbba7b0697fd236e7a52e"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind, err := lookupChallengeKind(tc.name)
			if err != nil {
				t.Fatal(err)
			}
			if got := fmt.Sprintf("%x", sha256.Sum256([]byte(kind.GradingScript))); got != tc.digest {
				t.Fatalf("grading script changed: %s", got)
			}
		})
	}
}

type imageBuildCapture struct {
	t    *testing.T
	kind string
}

func (c imageBuildCapture) LookPath(string) error { return nil }
func (c imageBuildCapture) Run(_ context.Context, name string, args []string, _ io.Reader, _, _ io.Writer) error {
	c.t.Helper()
	wantArgs := []string{"build", "-t", "fixture:local"}
	wantDockerfile := "FROM node:22.20.0-slim\nRUN apt-get update && apt-get install -y --no-install-recommends patch && rm -rf /var/lib/apt/lists/*\nWORKDIR /work/repo\nCOPY repo/package.json repo/package-lock.json ./\nRUN npm ci && chown -R 10001:10001 /work\nCOPY --chown=10001:10001 repo/ ./\nUSER 10001:10001\n"
	wantFiles := []string{"Dockerfile", "repo/package-lock.json", "repo/package.json", "repo/src/a.js"}
	if c.kind == "decompile" {
		wantDockerfile = "FROM modelpuddle-decompile-base:1\nCOPY --chown=10001:10001 challenge/ /work/\nRUN chmod 755 /work/scripts/run-tests.sh && chown -R 10001:10001 /work\nUSER 10001:10001\nWORKDIR /work/repo\n"
		wantFiles = []string{"Dockerfile", "challenge/challenge.yaml", "challenge/description.md", "challenge/repo/include/ledger.h", "challenge/repo/reference/listing.asm", "challenge/repo/src/ledger.cpp", "challenge/runner/config.json", "challenge/runner/image.bin", "challenge/runner/image.json", "challenge/runner/puddle_report.py", "challenge/scripts/run-tests.sh", "challenge/tests/public/test_ledger.py"}
	}
	if name != "docker" || len(args) != len(wantArgs)+1 || !reflect.DeepEqual(args[:len(args)-1], wantArgs) {
		c.t.Fatalf("build command changed: %s %v", name, args)
	}
	root := args[len(args)-1]
	body, err := os.ReadFile(filepath.Join(root, "Dockerfile"))
	if err != nil || string(body) != wantDockerfile {
		c.t.Fatalf("Dockerfile changed: %q: %v", body, err)
	}
	files, err := releaseFiles(root)
	if err != nil || !reflect.DeepEqual(files, wantFiles) {
		c.t.Fatalf("build context changed: %v: %v", files, err)
	}
	return nil
}

func TestKindImageBuildCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name    string
		fixture func(*testing.T) string
	}{
		{"webdev", fixtureChallenge}, {"decompile", decompileFixture},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := dockerBuild(context.Background(), tc.fixture(t), "fixture:local", "22.20.0", imageBuildCapture{t, tc.name}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestKindCatalogJSONCompatibility(t *testing.T) {
	db, err := openDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, row := range []struct {
		id, kind, version string
		window            int
	}{
		{"webdev-001", "webdev", "22.20.0", 0}, {"decompile-001", "decompile", "", 65536},
	} {
		_, err := db.Exec("INSERT INTO challenges(id,title,difficulty,description,content_hash,image,featured_model,harness_version,created_at,node_version,bundle_sha256,bundle_size,context_window,kind) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)", row.id, "Example", "easy", "Fix it.", "hash", "image", "", "unchanged", 1, row.version, strings.Repeat("a", 64), 10, row.window, row.kind)
		if err != nil {
			t.Fatal(err)
		}
	}
	a := &app{db: db}
	// The tags array (P4-02) is the only addition; released 0.3.6 CLIs ignore unknown keys.
	// webdev-001 sets no context_window, so it lists the newest bench harness's base window
	// (65,536 from bench harness 0.3.5-dev; the CLI takes the window from challenge.yaml).
	webdev := `{"tags":[],"id":"webdev-001","title":"Example","difficulty":"easy","node_version":"22.20.0","bundle":"/download/challenges/webdev-001-aaaaaaaaaaaaaaaa.tar.gz","sha256":"` + strings.Repeat("a", 64) + `","size":10,"context_window":65536,"kind":"webdev"}`
	decompile := `{"tags":[],"id":"decompile-001","title":"Example","difficulty":"easy","node_version":"","bundle":"/download/challenges/decompile-001-aaaaaaaaaaaaaaaa.tar.gz","sha256":"` + strings.Repeat("a", 64) + `","size":10,"context_window":65536,"kind":"decompile"}`
	for _, tc := range []struct{ query, entries string }{
		{"", webdev}, {"?kinds=webdev,decompile", decompile + "," + webdev},
		{"?kinds=decompile", decompile}, {"?kinds=all", decompile + "," + webdev}, {"?kinds=future", ""},
	} {
		t.Run(tc.query, func(t *testing.T) {
			w := httptest.NewRecorder()
			a.listChallenges(w, httptest.NewRequest(http.MethodGet, "/api/challenges"+tc.query, nil))
			want := "{\"challenges\":[" + tc.entries + "]}\n"
			if w.Code != 200 || w.Body.String() != want {
				t.Fatalf("catalog bytes changed: %d %s, want %s", w.Code, w.Body.String(), want)
			}
		})
	}
}
