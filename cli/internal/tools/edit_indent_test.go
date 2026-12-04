package tools

import (
	"context"
	"strings"
	"testing"
)

// A model that writes old_text with spaces for a file that indents with tabs (Go) gets the
// edit at the one place it matches, and new_text is written with the file's tabs.
func TestEditIgnoresIndentationTabsFile(t *testing.T) {
	file := "func f() int {\n\tif x {\n\t\treturn 1\n\t}\n\n\treturn 0\n}\n"
	r, path := editFixture(t, file)
	res, err := editText(t, r, "    if x {\n        return 1\n    }\n", "    if x {\n        // two now\n\n        return 2\n    }\n")
	if err != nil || !strings.Contains(res.Output, "matched after ignoring indentation; new_text indented with tabs like the file") {
		t.Fatalf("tabs file: %+v, %v", res, err)
	}
	requireFile(t, path, "func f() int {\n\tif x {\n\t\t// two now\n\n\t\treturn 2\n\t}\n\n\treturn 0\n}\n")
}

// 4 spaces per level in old_text and new_text, 2 in the file, and a different base depth:
// the edit keeps the file's 2-space steps and its depth.
func TestEditIgnoresIndentationSpaceWidth(t *testing.T) {
	file := "class A {\n  run() {\n    go();\n  }\n}\n"
	r, path := editFixture(t, file)
	res, err := editText(t, r, "run() {\n    go();\n}", "run() {\n    stop();\n    go();\n}")
	if err != nil || !strings.Contains(res.Output, "new_text indented with 2 spaces per level like the file") {
		t.Fatalf("2 vs 4 spaces: %+v, %v", res, err)
	}
	requireFile(t, path, "class A {\n  run() {\n    stop();\n    go();\n  }\n}\n")
}

// When old_text matches more than one place once indentation is ignored, nothing changes and
// the error says how many places and how the file indents.
func TestEditIndentationAmbiguous(t *testing.T) {
	file := "func a() {\n\tif x {\n\t\ty()\n\t}\n}\n\nfunc b() {\n\tif x {\n\t\ty()\n\t}\n}\n"
	r, path := editFixture(t, file)
	_, err := editText(t, r, "    if x {\n        y()\n    }", "    if x {\n        z()\n    }")
	if err == nil || !strings.Contains(err.Error(), "old_text occurs 0 times exactly and 2 times when indentation is ignored; include more surrounding lines to make it unique. The file indents with tabs") {
		t.Fatalf("ambiguous: %v", err)
	}
	requireFile(t, path, file)
}

// Lines whose relative indentation differs from the file's are not forgiven, and an
// old_text indented with spaces for a tab file is told to copy the tabs. An odd step (one
// space off) is a slip, not a style, and is not forgiven either.
func TestEditIndentationUnevenNotApplied(t *testing.T) {
	file := "func a() {\n\tif x {\n\t\ty()\n\t}\n}\n"
	r, path := editFixture(t, file)
	_, err := editText(t, r, "    if x {\n    y()\n    }", "    if x {\n    z()\n    }")
	if err == nil || !strings.Contains(err.Error(), "old_text occurs 0 times") || !strings.Contains(err.Error(), "The file indents with tabs, but old_text indents with spaces; copy the tabs.") {
		t.Fatalf("uneven: %v", err)
	}
	requireFile(t, path, file)
	// 1 space per level would map onto the file's 2 evenly, but 1 is not a style.
	spaces := "a {\n  b {\n    c;\n  }\n}\n"
	r, path = editFixture(t, spaces)
	if _, err = editText(t, r, " b {\n  c;\n }", " b {\n  d;\n }"); err == nil || strings.Contains(err.Error(), "copy the tabs") {
		t.Fatalf("odd step: %v", err)
	}
	requireFile(t, path, spaces)
}

// A missing argument sent under another name is told which name the tool uses.
func TestMissingArgumentNamesUnknownArguments(t *testing.T) {
	r := fixture(t)
	ctx := context.Background()
	_, e := r.Call(ctx, "edit_file", map[string]any{"file_path": "src/a.ts", "old_text": "beta", "new_text": "x"})
	if e == nil || !strings.HasPrefix(e.Error(), "missing path: edit_file requires path, old_text and new_text.") || !strings.HasSuffix(e.Error(), ` edit_file has no argument named "file_path"; send path instead.`) {
		t.Fatalf("one unknown: %v", e)
	}
	_, e = r.Call(ctx, "edit_file", map[string]any{"path": "src/a.ts", "old": "beta", "old_string": "beta", "new_text": "x"})
	if e == nil || !strings.HasSuffix(e.Error(), ` edit_file has no arguments named "old" or "old_string"; send old_text instead.`) {
		t.Fatalf("two unknown: %v", e)
	}
	requireFile(t, r.Workspace+"/src/a.ts", "alpha\nbeta\nalpha\n")
}
