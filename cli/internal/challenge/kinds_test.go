package challenge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRegisteredKindsComplete(t *testing.T) {
	seen := map[string]bool{}
	for _, kind := range challengeKinds {
		t.Run(kind.Name, func(t *testing.T) {
			if kind.Name == "" || seen[kind.Name] {
				t.Fatalf("missing or duplicate kind name: %q", kind.Name)
			}
			seen[kind.Name] = true
			if kind.ValidCatalogNodeVersion == nil || kind.ValidReadyNodeVersion == nil || kind.BundleDirs == nil || kind.ReadyRuntime == nil || kind.PrepareRuntime == nil || len(kind.PublicTestCommand) == 0 {
				t.Fatalf("incomplete kind definition: %+v", kind)
			}
			// internal/tools stays untouched. All kinds must implement its existing
			// public-test wrapper and Vitest-compatible JSON report protocol.
			if !reflect.DeepEqual(kind.PublicTestCommand, []string{"scripts/run-tests.sh", "public", "<workspace>"}) {
				t.Fatalf("kind would require a harness change: %v", kind.PublicTestCommand)
			}
			for _, dir := range kind.BundleDirs {
				if !safeBundleRoot(dir) || !safeBundleRoot(dir+"/file") {
					t.Fatalf("bundle directory not allowed: %s", dir)
				}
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

func TestKindCatalogRequestCompatibility(t *testing.T) {
	// Keep the released kinds and their order fixed while allowing a new entry
	// to extend the request without another dispatch or test expectation edit.
	wantURL := "/api/challenges?kinds=webdev,decompile"
	if len(challengeKinds) > 2 {
		wantURL += "," + strings.Join(challengeKindNames()[2:], ",")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.RequestURI() != wantURL {
			t.Errorf("catalog request changed: %s %s", r.Method, r.URL.RequestURI())
		}
		_, _ = w.Write([]byte(`{"challenges":[]}`))
	}))
	defer server.Close()
	if _, offline, err := (Store{Server: server.URL}).List(context.Background()); err != nil || offline {
		t.Fatalf("List: offline %v: %v", offline, err)
	}
}

func TestKindLoadCompatibility(t *testing.T) {
	for _, tc := range []struct{ name, kind, node, wantKind, wantError string }{
		{"default", "", "22.20.0", "webdev", ""},
		{"webdev", "webdev", "22.20.0", "webdev", ""},
		{"decompile", "decompile", "", "decompile", ""},
		// Load never enforced Node pins. Catalog validation is intentionally stricter.
		{"webdev-local-no-pin", "webdev", "", "webdev", ""},
		{"decompile-local-pin", "decompile", "22.20.0", "decompile", ""},
		{"unknown", "future", "22.20.0", "", `unsupported challenge kind "future"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			meta := "id: example-001\ndescription: description.md\nallowed_paths: [src/]\nkind: " + tc.kind + "\nnode_version: " + tc.node + "\n"
			if err := os.WriteFile(filepath.Join(root, "challenge.yaml"), []byte(meta), 0644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "description.md"), []byte("Fix it."), 0644); err != nil {
				t.Fatal(err)
			}
			c, err := Load(root)
			if tc.wantError != "" {
				if err == nil || err.Error() != tc.wantError {
					t.Fatalf("Load: %v, want %s", err, tc.wantError)
				}
			} else if err != nil || c.Meta.Kind != tc.wantKind {
				t.Fatalf("Load: %+v: %v", c.Meta, err)
			}
		})
	}
}

func TestKindCatalogValidation(t *testing.T) {
	for _, tc := range []struct {
		kind, version string
		valid         bool
	}{
		{"", "22.20.0", true}, {"webdev", "22.20.0", true}, {"webdev", "", false},
		{"decompile", "", true}, {"decompile", "22.20.0", false}, {"future", "", false}, {"future", "22.20.0", true},
	} {
		t.Run(tc.kind+"/"+tc.version, func(t *testing.T) {
			r := Remote{ID: "example-001", Title: "T", Difficulty: "easy", Kind: tc.kind, NodeVersion: tc.version, SHA256: strings.Repeat("a", 64), Size: 1, Bundle: "/bundle.tgz"}
			err := validateRemote(r)
			if tc.valid && err != nil || !tc.valid && (err == nil || err.Error() != "invalid challenge catalog entry") {
				t.Fatalf("validateRemote: %v, want valid %v", err, tc.valid)
			}
		})
	}
}

func TestKindDecompileRuntimeSetupAndReuse(t *testing.T) {
	if _, err := compiler(); err != nil {
		t.Skip("no C++ compiler on this machine")
	}
	bundle := tarGzip(t, []tarEntry{
		{name: "challenge.yaml", content: []byte("id: abc-001\nkind: decompile\ndescription: description.md\nallowed_paths: [src/]\n")},
		{name: "description.md", content: []byte("Translate it.")},
		{name: "repo/src/example.cpp", content: []byte("// TODO\n")},
		{name: "runner/image.bin", content: []byte{0, 1}},
		{name: "scripts/run-tests.sh", content: []byte("#!/bin/sh\n"), mode: 0755},
	})
	f := newFakeDownloads(t, bundle, nil, false)
	f.remote.Kind, f.remote.NodeVersion = "decompile", ""
	setups := 0
	f.store.SetupPython = func(ctx context.Context, dir string) error {
		setups++
		if err := os.MkdirAll(filepath.Join(dir, "bin"), 0755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, "bin", "python3"), []byte("#!/bin/sh\nexit 0\n"), 0755)
	}
	f.store.RunNPM = func(context.Context, string, string) ([]byte, error) {
		t.Fatal("decompile must not install Node dependencies")
		return nil, nil
	}
	var progress []string
	c, err := f.store.Ensure(context.Background(), f.remote, func(message string) { progress = append(progress, message) })
	if err != nil {
		t.Fatal(err)
	}
	wantProgress := []string{"Downloading challenge abc-001…", "Unpacking challenge abc-001…", "Setting up the PowerPC emulator…", "Challenge ready."}
	if c.RuntimeBin != filepath.Join(f.store.Home, "runtimes", "python-decompile", "bin") || setups != 1 || !reflect.DeepEqual(progress, wantProgress) {
		t.Fatalf("runtime setup changed: bin %s, setups %d, progress %v", c.RuntimeBin, setups, progress)
	}
	requests := f.requests.Load()
	if again, err := f.store.Ensure(context.Background(), f.remote, func(string) { t.Error("ready challenge repeated setup") }); err != nil || again.RuntimeBin != c.RuntimeBin || setups != 1 || f.requests.Load() != requests {
		t.Fatalf("ready runtime not reused: %+v: %v", again, err)
	}
	if ready := f.store.localReady(); len(ready) != 1 || ready[0].Kind != "decompile" {
		t.Fatalf("offline catalog: %+v", ready)
	}
	if err := os.Remove(filepath.Join(c.RuntimeBin, "python3")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.LoadReady(f.remote); !os.IsNotExist(err) {
		t.Fatalf("missing runtime was not refused: %v", err)
	}
}
