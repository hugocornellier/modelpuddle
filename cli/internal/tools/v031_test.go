package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
)

// aliasFixture is fixture with the 0.3.1-dev workspace alias.
func aliasFixture(t *testing.T) Runner {
	t.Helper()
	r := fixture(t)
	r.Config.WorkspaceAlias = "/workspace"
	return r
}

// "/workspace" and "/workspace/x" name the workspace root and x, for every tool that takes
// a path, and nothing else does: other absolute paths, ".." anywhere, symlinks and
// "/workspaceX" stay refused, as they are without the alias.
func TestWorkspaceAliasMapsToRoot(t *testing.T) {
	r := aliasFixture(t)
	os.Remove(filepath.Join(r.Workspace, "escape"))
	ctx := context.Background()
	for _, p := range []string{"/workspace", "/workspace/", "/workspace/.", "/workspace/./"} {
		list, e := r.Call(ctx, "list_files", map[string]any{"path": p})
		if e != nil || list.Output != "outside.ts\nsrc/a.ts" {
			t.Fatalf("list %q: %q %v", p, list.Output, e)
		}
		hits, e := r.Call(ctx, "search", map[string]any{"path": p, "text": "beta"})
		if e != nil || hits.Output != "src/a.ts:2: beta" {
			t.Fatalf("search %q: %q %v", p, hits.Output, e)
		}
		if _, e := r.Call(ctx, "read_file", map[string]any{"path": p}); e == nil || !strings.Contains(e.Error(), "path is the workspace root, not a file") || ErrorKind(e) != KindBadPath {
			t.Fatalf("read %q: %v", p, e)
		}
	}
	for _, p := range []string{"/workspace/src/a.ts", "/workspace/./src/a.ts", "/workspace/src/./a.ts"} {
		res, e := r.Call(ctx, "read_file", map[string]any{"path": p})
		if e != nil || !strings.Contains(res.Output, "beta") {
			t.Fatalf("read %q: %q %v", p, res.Output, e)
		}
	}
	list, e := r.Call(ctx, "list_files", map[string]any{"path": "/workspace/src"})
	if e != nil || list.Output != "src/a.ts" {
		t.Fatalf("list /workspace/src: %q %v", list.Output, e)
	}
	res, e := r.Call(ctx, "edit_file", map[string]any{"path": "/workspace/src/a.ts", "old_text": "beta", "new_text": "fixed"})
	if e != nil || !res.Edited {
		t.Fatalf("edit /workspace/src/a.ts: %+v %v", res, e)
	}
	requireFile(t, filepath.Join(r.Workspace, "src", "a.ts"), "alpha\nfixed\nalpha\n")
	if _, e := r.Call(ctx, "edit_file", map[string]any{"path": "/workspace/outside.ts", "old_text": "alpha", "new_text": "x"}); e == nil || ErrorKind(e) != KindNotAllowed {
		t.Fatalf("edit outside allowed paths through the alias: %v", e)
	}
	requireFile(t, filepath.Join(r.Workspace, "outside.ts"), "alpha\n")
}

func TestWorkspaceAliasNoEscape(t *testing.T) {
	r := aliasFixture(t)
	ctx := context.Background()
	if e := os.Symlink(filepath.Join(r.Workspace, "outside.ts"), filepath.Join(r.Workspace, "src", "leak.ts")); e != nil {
		t.Fatal(e)
	}
	parent := filepath.Dir(r.Workspace)
	sibling := filepath.Join(parent, "workspaceX")
	os.Mkdir(sibling, 0755)
	os.WriteFile(filepath.Join(sibling, "secret.ts"), []byte("secret\n"), 0644)
	for _, p := range []string{
		"/workspace/../outside.ts", "/workspace/..", "/workspace/../", "/workspace/src/../../x", "/workspace/src/../a.ts",
		"/workspaceX", "/workspaceX/secret.ts", "/workspace../x", "/workspace.", "//workspace/src/a.ts", "/Workspace/src/a.ts",
		"/etc/passwd", "/", "/tmp/workspace/src/a.ts", "workspace/src/a.ts",
		"/workspace/escape/file", "/workspace/src/leak.ts", "/workspace/escape",
		"/workspace/workspace/src/a.ts",
		// Only one alias prefix is taken off: what is left must be a relative path.
		"/workspace//src/a.ts", "/workspace//etc/passwd",
	} {
		for _, tool := range []string{"read_file", "list_files", "search", "edit_file"} {
			args := map[string]any{"path": p, "text": "alpha", "old_text": "alpha", "new_text": "pwned"}
			res, e := r.Call(ctx, tool, args)
			if e == nil {
				t.Errorf("%s %q accepted: %q", tool, p, res.Output)
				continue
			}
			if strings.Contains(res.Output, "secret") {
				t.Errorf("%s %q leaked %q", tool, p, res.Output)
			}
		}
	}
	requireFile(t, filepath.Join(r.Workspace, "outside.ts"), "alpha\n")
	requireFile(t, filepath.Join(r.Workspace, "src", "a.ts"), "alpha\nbeta\nalpha\n")
	requireFile(t, filepath.Join(sibling, "secret.ts"), "secret\n")
}

// Without the alias (every harness before 0.3.1-dev), "/workspace" paths are refused as
// before, with the same error.
func TestWorkspaceAliasOffByDefault(t *testing.T) {
	r := fixture(t)
	for _, v := range []string{"0.3.0-dev", "0.2.5-dev", "0.1.2-dev"} {
		c, e := harness.Load(v)
		if e != nil || c.WorkspaceAlias != "" {
			t.Fatalf("%s: alias %q %v", v, c.WorkspaceAlias, e)
		}
	}
	for _, p := range []string{"/workspace", "/workspace/src/a.ts"} {
		_, e := r.Call(context.Background(), "read_file", map[string]any{"path": p})
		if e == nil || e.Error() != "invalid relative path" {
			t.Fatalf("%q: %v", p, e)
		}
	}
}

// Every failed call gets its kind where the error is made, and the text the model sees is
// unchanged by it.
func TestErrorKinds(t *testing.T) {
	r := fixture(t)
	ctx := context.Background()
	os.Mkdir(filepath.Join(r.Workspace, "src", "sub"), 0755)
	os.WriteFile(filepath.Join(r.Workspace, "src", "b.ts"), []byte("  one\n  two\n"), 0644)
	for _, tc := range []struct {
		tool, kind, arg string
		args            map[string]any
	}{
		{"read_file", KindMissingArg, "path", map[string]any{}},
		{"edit_file", KindMissingArg, "new_text", map[string]any{"path": "src/a.ts", "old_text": "beta"}},
		{"read_file", KindBadArg, "", map[string]any{"path": 3}},
		{"read_file", KindBadArg, "", map[string]any{"path": "src/a.ts", "start_line": "x"}},
		{"read_file", KindBadArg, "", map[string]any{"path": "src/a.ts", "start_line": 3, "end_line": 1}},
		{"search", KindBadArg, "", map[string]any{"text": ""}},
		{"edit_file", KindBadArg, "", map[string]any{"path": "src/a.ts", "old_text": "", "new_text": "x"}},
		{"read_file", KindBadPath, "", map[string]any{"path": "/etc/passwd"}},
		{"read_file", KindBadPath, "", map[string]any{"path": "../a"}},
		{"read_file", KindBadPath, "", map[string]any{"path": "escape/file"}},
		{"read_file", KindBadPath, "", map[string]any{"path": "."}},
		{"read_file", KindBadPath, "", map[string]any{"path": "src"}},
		{"edit_file", KindBadPath, "", map[string]any{"path": "src/sub", "old_text": "a", "new_text": "b"}},
		{"list_files", KindBadPath, "", map[string]any{}},
		{"read_file", KindNotFound, "", map[string]any{"path": "src/missing.ts"}},
		{"list_files", KindNotFound, "", map[string]any{"path": "test"}},
		{"search", KindNotFound, "", map[string]any{"path": "test", "text": "x"}},
		{"edit_file", KindNotAllowed, "", map[string]any{"path": "outside.ts", "old_text": "alpha", "new_text": "x"}},
		{"edit_file", KindNoMatch, "", map[string]any{"path": "src/a.ts", "old_text": "gamma", "new_text": "x"}},
		{"edit_file", KindMultiMatch, "", map[string]any{"path": "src/a.ts", "old_text": "alpha", "new_text": "x"}},
		{"edit_file", KindMultiMatch, "", map[string]any{"path": "src/a.ts", "old_text": "1: alpha", "new_text": "x"}},
		{"nope", KindUnknownTool, "", map[string]any{}},
	} {
		_, e := r.Call(ctx, tc.tool, tc.args)
		if e == nil || ErrorKind(e) != tc.kind || MissingArgName(e) != tc.arg {
			t.Errorf("%s %v: %v: kind %q arg %q, want %q %q", tc.tool, tc.args, e, ErrorKind(e), MissingArgName(e), tc.kind, tc.arg)
		}
	}
	if ErrorKind(nil) != "" || ErrorKind(os.ErrClosed) != KindOther || Kinded(KindBadArg, nil) != nil {
		t.Fatal("ErrorKind defaults")
	}
}

func TestRunTestsErrorKinds(t *testing.T) {
	cfg, err := harness.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Caps.CommandTimeoutSeconds = 1
	for _, tc := range []struct{ script, kind string }{
		{"#!/bin/sh\necho 'SyntaxError' >&2\nexit 1\n", KindTestError},
		{"#!/bin/sh\necho 'Dependencies are missing' >&2\nexit 2\n", KindEnv},
		{"#!/bin/sh\nprintf '{\"numTotalTests\":0,\"testResults\":[]}' > \"$VITEST_JSON_OUTPUT\"\n", KindTestError},
		{"#!/bin/sh\nprintf 'not json' > \"$VITEST_JSON_OUTPUT\"\n", KindTestError},
		{"#!/bin/sh\nexec sleep 5\n", KindTimeout},
	} {
		dir := filepath.Join(t.TempDir(), "challenge")
		if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "scripts", "run-tests.sh"), []byte(tc.script), 0755); err != nil {
			t.Fatal(err)
		}
		r := Runner{Challenge: challenge.Challenge{Dir: dir}, Workspace: t.TempDir(), RunDir: t.TempDir(), Config: cfg}
		_, err := r.Call(context.Background(), "run_tests", nil)
		if err == nil || ErrorKind(err) != tc.kind {
			t.Errorf("%q: %v: kind %q, want %q", tc.script, err, ErrorKind(err), tc.kind)
		}
	}
}
