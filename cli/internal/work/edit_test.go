package work

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ollama/ollama/api"
)

// editTool runs edit_file with a fixed answer and returns the result and every approval asked.
func editTool(t *testing.T, s *Session, args map[string]any, answer Decision) (string, []Approval) {
	t.Helper()
	var asked []Approval
	got := executeToolWithApproval(context.Background(), "", "", s, "edit_file", args, func(a Approval) Decision {
		asked = append(asked, a)
		return answer
	})
	return got, asked
}

// realTempDir is a test directory with its symlinks resolved (macOS's /var is one), as
// edit_file names files in its results.
func realTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeTestFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestWorkEditReplacesOneExactPiece(t *testing.T) {
	dir := realTempDir(t)
	path := filepath.Join(dir, "main.go")
	writeTestFile(t, path, "package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n", 0640)
	got, asked := editTool(t, &Session{Directory: dir}, map[string]any{"path": "main.go", "old_text": "\tprintln(\"hi\")\n", "new_text": "\tprintln(\"hello\")\n\tprintln(\"bye\")\n"}, Allowed)
	if want := "edited " + path + " at line 4: 1 line removed, 2 lines added"; got != want {
		t.Fatalf("result %q, want %q", got, want)
	}
	if len(asked) != 1 || asked[0].Action != "editing "+path || !asked[0].Diff || asked[0].Always != "" {
		t.Fatalf("approval: %+v", asked)
	}
	if after := readTestFile(t, path); after != "package main\n\nfunc main() {\n\tprintln(\"hello\")\n\tprintln(\"bye\")\n}\n" {
		t.Fatalf("file after the edit: %q", after)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0640 {
		t.Fatalf("file permissions changed to %v", info.Mode().Perm())
	}
	// A deletion (empty new_text) through a symlink changes the file it points to.
	link := filepath.Join(dir, "link.go")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	got, _ = editTool(t, &Session{Directory: dir}, map[string]any{"path": link, "old_text": "\tprintln(\"bye\")\n", "new_text": ""}, Allowed)
	if want := "edited " + path + " at line 5: 1 line removed, 0 lines added"; got != want {
		t.Fatalf("deletion result %q, want %q", got, want)
	}
	if after := readTestFile(t, path); after != "package main\n\nfunc main() {\n\tprintln(\"hello\")\n}\n" {
		t.Fatalf("file after the deletion: %q", after)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the symlink was replaced: %v, %v", info, err)
	}
}

func TestWorkEditRefusesTextNotFound(t *testing.T) {
	dir := realTempDir(t)
	path := filepath.Join(dir, "notes.txt")
	writeTestFile(t, path, "alpha\n    beta\ngamma\n", 0600)
	s := &Session{Directory: dir}
	got, asked := editTool(t, s, map[string]any{"path": "notes.txt", "old_text": "delta", "new_text": "epsilon"}, Allowed)
	if want := "error: old_text was not found in " + path + "; it must match the file exactly, including spaces and indentation. Read the file again and copy the text"; got != want {
		t.Fatalf("result %q, want %q", got, want)
	}
	// When the first line is there, the result says where.
	got, _ = editTool(t, s, map[string]any{"path": "notes.txt", "old_text": "alpha\n  beta\n", "new_text": "x"}, Allowed)
	if !strings.HasSuffix(got, "(its first line matches line 1, so a later line or the indentation differs)") {
		t.Fatalf("result %q does not point at line 1", got)
	}
	if len(asked) != 0 || readTestFile(t, path) != "alpha\n    beta\ngamma\n" {
		t.Fatalf("a failed edit asked %+v or changed the file", asked)
	}
}

func TestWorkEditRefusesRepeatedText(t *testing.T) {
	dir := realTempDir(t)
	path := filepath.Join(dir, "list.txt")
	writeTestFile(t, path, "item\nitem\nitem\n", 0600)
	got, asked := editTool(t, &Session{Directory: dir}, map[string]any{"path": "list.txt", "old_text": "item\n", "new_text": "thing\n"}, Allowed)
	if want := "error: old_text occurs 3 times in " + path + "; include more surrounding lines so it matches exactly once"; got != want {
		t.Fatalf("result %q, want %q", got, want)
	}
	if len(asked) != 0 || readTestFile(t, path) != "item\nitem\nitem\n" {
		t.Fatalf("a failed edit asked %+v or changed the file", asked)
	}
}

func TestWorkEditRefusesMissingFileAndDirectory(t *testing.T) {
	dir := realTempDir(t)
	s := &Session{Directory: dir}
	got, asked := editTool(t, s, map[string]any{"path": "new.txt", "old_text": "a", "new_text": "b"}, Allowed)
	if want := "error: " + filepath.Join(dir, "new.txt") + " does not exist; use write_file to create a new file"; got != want {
		t.Fatalf("result %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "new.txt")); !os.IsNotExist(err) {
		t.Fatalf("edit_file created a file: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	got, _ = editTool(t, s, map[string]any{"path": "sub", "old_text": "a", "new_text": "b"}, Allowed)
	if want := "error: " + filepath.Join(dir, "sub") + " is a directory, not a file"; got != want {
		t.Fatalf("result %q, want %q", got, want)
	}
	if len(asked) != 0 {
		t.Fatalf("a failed edit asked %+v", asked)
	}
}

func TestWorkEditRefusesBadArguments(t *testing.T) {
	dir := realTempDir(t)
	path := filepath.Join(dir, "a.txt")
	writeTestFile(t, path, "same\n", 0600)
	s := &Session{Directory: dir}
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"path": "a.txt", "old_text": "", "new_text": "x"}, "error: old_text is empty; give the exact text to replace, or use write_file to create or rewrite a whole file"},
		{map[string]any{"path": "a.txt", "new_text": "x"}, "error: old_text must be a string: the exact text to replace"},
		{map[string]any{"path": "a.txt", "old_text": "same"}, "error: new_text must be a string (use \"\" to delete old_text)"},
		{map[string]any{"path": "a.txt", "old_text": "same", "new_text": "same"}, "error: old_text and new_text are the same; nothing to change"},
		{map[string]any{"old_text": "same", "new_text": "x"}, "error: path must be a nonempty string"},
	} {
		if got, asked := editTool(t, s, c.args, Allowed); got != c.want || len(asked) != 0 {
			t.Errorf("%v: result %q (asked %d times), want %q", c.args, got, len(asked), c.want)
		}
	}
	if readTestFile(t, path) != "same\n" {
		t.Fatal("a refused edit changed the file")
	}
}

func TestWorkEditDeclinedLeavesFileUnchanged(t *testing.T) {
	dir := realTempDir(t)
	path := filepath.Join(dir, "config.ini")
	writeTestFile(t, path, "[server]\nport = 80\n", 0600)
	got, asked := editTool(t, &Session{Directory: dir}, map[string]any{"path": "config.ini", "old_text": "port = 80", "new_text": "port = 8080"}, Declined)
	if got != "declined by user" || len(asked) != 1 {
		t.Fatalf("result %q, %d approvals", got, len(asked))
	}
	if after := readTestFile(t, path); after != "[server]\nport = 80\n" {
		t.Fatalf("a declined edit changed the file: %q", after)
	}
	// The plain line prompt declines on Enter, like write_file.
	var output strings.Builder
	got = executeTool(context.Background(), &Session{Directory: dir}, "edit_file", map[string]any{"path": "config.ini", "old_text": "port = 80", "new_text": "port = 8080"}, bufio.NewReader(strings.NewReader("\n")), &output)
	if got != "declined by user" || !strings.Contains(output.String(), "+ port = 8080") || !strings.Contains(output.String(), "Approve editing "+path+"? [y/N]") {
		t.Fatalf("plain prompt: %q, %q", got, output.String())
	}
	if readTestFile(t, path) != "[server]\nport = 80\n" {
		t.Fatal("a declined edit changed the file")
	}
}

func TestWorkEditPreviewShowsTheChange(t *testing.T) {
	dir := realTempDir(t)
	var lines []string
	for i := 1; i <= 30; i++ {
		lines = append(lines, fmt.Sprintf("line %d", i))
	}
	writeTestFile(t, filepath.Join(dir, "long.txt"), strings.Join(lines, "\n")+"\n", 0600)
	// old_text carries context lines and part of line 16; the preview shows whole lines, only
	// the changed ones marked, with the unchanged lines given in old_text around them.
	_, asked := editTool(t, &Session{Directory: dir}, map[string]any{"path": "long.txt", "old_text": "line 12\nline 13\nline 14\nline 15\nline 1", "new_text": "line 12\nline 13\nline 14\nLINE FIFTEEN\nline 1"}, Declined)
	want := "Proposed edit to " + filepath.Join(dir, "long.txt") + " at line 15 (1 line removed, 1 line added):\n" +
		"  line 12\n  line 13\n  line 14\n- line 15\n+ LINE FIFTEEN\n  line 16"
	if len(asked) != 1 || asked[0].Preview != want {
		t.Fatalf("preview:\n%s\nwant:\n%s", asked[0].Preview, want)
	}
	// Up to 40 changed lines a side are shown in full; more are cut short.
	_, asked = editTool(t, &Session{Directory: dir}, map[string]any{"path": "long.txt", "old_text": strings.Join(lines, "\n"), "new_text": "short"}, Declined)
	preview := asked[0].Preview
	if !strings.HasPrefix(preview, "Proposed edit to "+filepath.Join(dir, "long.txt")+" at line 1 (30 lines removed, 1 line added):\n- line 1\n") || !strings.HasSuffix(preview, "\n- line 30\n+ short") {
		t.Fatalf("30-line preview:\n%s", preview)
	}
	var big []string
	for i := 1; i <= 100; i++ {
		big = append(big, fmt.Sprintf("row %d", i))
	}
	writeTestFile(t, filepath.Join(dir, "big.txt"), strings.Join(big, "\n")+"\n", 0600)
	_, asked = editTool(t, &Session{Directory: dir}, map[string]any{"path": "big.txt", "old_text": strings.Join(big, "\n"), "new_text": "short"}, Declined)
	preview = asked[0].Preview
	if !strings.Contains(preview, "\n- row 40\n- … and 60 lines more\n+ short") || strings.Contains(preview, "row 41") {
		t.Fatalf("big preview:\n%s", preview)
	}
	// A very long line is cut too.
	writeTestFile(t, filepath.Join(dir, "wide.txt"), strings.Repeat("x", 500)+"\n", 0600)
	_, asked = editTool(t, &Session{Directory: dir}, map[string]any{"path": "wide.txt", "old_text": "xx\n", "new_text": "y\n"}, Declined)
	if want := "\n- " + strings.Repeat("x", previewWidth-1) + "…\n+ " + strings.Repeat("x", previewWidth-1) + "…"; !strings.HasSuffix(asked[0].Preview, want) {
		t.Fatalf("wide preview:\n%s", asked[0].Preview)
	}
}

func TestWorkEditMatchesWindowsLineEndings(t *testing.T) {
	dir := realTempDir(t)
	path := filepath.Join(dir, "win.txt")
	writeTestFile(t, path, "one\r\ntwo\r\nthree\r\n", 0600)
	got, asked := editTool(t, &Session{Directory: dir}, map[string]any{"path": "win.txt", "old_text": "one\ntwo\n", "new_text": "one\n2\n"}, Allowed)
	if want := "edited " + path + " at line 2: 1 line removed, 1 line added"; got != want {
		t.Fatalf("result %q, want %q", got, want)
	}
	if !strings.Contains(asked[0].Preview, "\n  one\n- two\n+ 2") {
		t.Fatalf("preview:\n%q", asked[0].Preview)
	}
	if after := readTestFile(t, path); after != "one\r\n2\r\nthree\r\n" {
		t.Fatalf("file after the edit: %q", after)
	}
}

func TestWorkEditRefusesFileChangedDuringApproval(t *testing.T) {
	dir := realTempDir(t)
	path := filepath.Join(dir, "a.txt")
	writeTestFile(t, path, "before\n", 0600)
	got := executeToolWithApproval(context.Background(), "", "", &Session{Directory: dir}, "edit_file", map[string]any{"path": "a.txt", "old_text": "before", "new_text": "after"}, func(Approval) Decision {
		writeTestFile(t, path, "before\nchanged by the user\n", 0600)
		return Allowed
	})
	if want := "error: " + path + " changed while waiting for approval; read it again and retry the edit"; got != want {
		t.Fatalf("result %q, want %q", got, want)
	}
	if after := readTestFile(t, path); after != "before\nchanged by the user\n" {
		t.Fatalf("the user's change was overwritten: %q", after)
	}
}

func TestWorkToolsOfferEditAndWrite(t *testing.T) {
	cfg, err := config()
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]api.Tool{}
	for _, tool := range cfg.Tools {
		found[tool.Function.Name] = tool
	}
	edit, ok := found["edit_file"]
	if !ok {
		t.Fatal("edit_file is not offered")
	}
	if strings.Join(edit.Function.Parameters.Required, ",") != "path,old_text,new_text" || !strings.Contains(edit.Function.Description, "replacing one exact piece of text") {
		t.Fatalf("edit_file: %+v", edit.Function)
	}
	if write := found["write_file"]; !strings.Contains(write.Function.Description, "new file") || !strings.Contains(write.Function.Description, "use edit_file") {
		t.Fatalf("write_file description: %q", write.Function.Description)
	}
}

func TestWorkTurnRunsEditFileAndResumes(t *testing.T) {
	dir := realTempDir(t)
	path := filepath.Join(dir, "todo.md")
	writeTestFile(t, path, "- buy milk\n- call home\n", 0600)
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/x-ndjson")
		if requests == 1 {
			fmt.Fprintln(w, `{"model":"test:latest","message":{"role":"assistant","tool_calls":[{"function":{"name":"edit_file","arguments":{"path":"todo.md","old_text":"- buy milk","new_text":"- buy oat milk"}}}]},"done":true}`)
			return
		}
		var body struct {
			Messages []api.Message `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		last := body.Messages[len(body.Messages)-1]
		if last.Role != "tool" || last.ToolName != "edit_file" || last.Content != "edited "+path+" at line 1: 1 line removed, 1 line added" {
			t.Errorf("tool result sent back: %+v", last)
		}
		fmt.Fprintln(w, `{"model":"test:latest","message":{"role":"assistant","content":"Changed it."},"done":true}`)
	}))
	defer server.Close()
	home := t.TempDir()
	s, err := NewSession(home, dir, "test:latest")
	if err != nil {
		t.Fatal(err)
	}
	var tools []string
	err = Turn(context.Background(), home, server.URL, s, "make it oat milk", Hooks{
		OnTool:  func(name, result string) { tools = append(tools, name+": "+result) },
		Approve: func(Approval) Decision { return Allowed },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 1 || tools[0] != "edit_file: edited "+path+" at line 1: 1 line removed, 1 line added" {
		t.Fatalf("tool hooks: %q", tools)
	}
	if after := readTestFile(t, path); after != "- buy oat milk\n- call home\n" {
		t.Fatalf("file after the turn: %q", after)
	}
	loaded, err := Load(home, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	transcript := loaded.Transcript()
	if len(transcript) != 5 || transcript[2].ToolCalls[0].Function.Name != "edit_file" || transcript[3].ToolName != "edit_file" {
		t.Fatalf("saved session: %+v", transcript)
	}
}
