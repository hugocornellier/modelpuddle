package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/agent"
	"modelpuddle.com/puddle/internal/challenge"
	"modelpuddle.com/puddle/internal/harness"
	"modelpuddle.com/puddle/internal/tools"
)

// jobToolsJSON are the edit job's tools. They have the benchmark's names and arguments, so a
// model's level on the board says something about how it does here.
const jobToolsJSON = `[
 {"type":"function","function":{"name":"list_files","description":"List the repository's files, sorted, under an optional relative directory.","parameters":{"type":"object","properties":{"path":{"type":"string","description":"Directory relative to the repository; omit or use \".\" for the whole repository."}}}}},
 {"type":"function","function":{"name":"search","description":"Find plain text in the repository's files, matched exactly (not a regex, no wildcards). Returns matching lines sorted by path and line.","parameters":{"type":"object","properties":{"text":{"type":"string","description":"Exact text to find."},"path":{"type":"string","description":"Directory or file to search in; omit for the whole repository."}},"required":["text"]}}},
 {"type":"function","function":{"name":"read_file","description":"Read numbered lines from a file.","parameters":{"type":"object","properties":{"path":{"type":"string","description":"File relative to the repository."},"start_line":{"type":"integer","description":"First line, 1 based."},"end_line":{"type":"integer","description":"Last line, inclusive."}},"required":["path"]}}},
 {"type":"function","function":{"name":"edit_file","description":"Replace text in a file when it occurs exactly once. To create a new file, give its path, an empty old_text and the whole content as new_text.","parameters":{"type":"object","properties":{"path":{"type":"string","description":"File relative to the repository."},"old_text":{"type":"string","description":"Exact existing text, without the \"N: \" line numbers read_file shows; empty to create a file."},"new_text":{"type":"string","description":"Text to put in its place."}},"required":["path","old_text","new_text"]}}},
 {"type":"function","function":{"name":"delete_file","description":"Delete one file.","parameters":{"type":"object","properties":{"path":{"type":"string","description":"File relative to the repository."}},"required":["path"]}}},
 {"type":"function","function":{"name":"run_tests","description":"Run the tests of this task and show their output.","parameters":{"type":"object","properties":{}}}}
]`

// jobConfig is the harness configuration of an edit job: its own tools, with work mode's
// window and the benchmark's reply and error limits.
func jobConfig() (harness.Config, error) {
	var list api.Tools
	if err := json.Unmarshal([]byte(jobToolsJSON), &list); err != nil {
		return harness.Config{}, err
	}
	return harness.Config{Tools: list, NumCtx: NumCtx, NumPredict: ReplyCap, EnforceContextWindow: true, ToolOutputByteCaps: map[string]int{"edit_file": 2000, "error": 2000}}, nil
}

// editor runs the model's file tools on the copy.
type editor struct {
	w     *workcopy
	bench tools.Runner    // edits an existing file with the benchmark's own matching
	done  map[string]bool // the edits already made, to refuse an exact repeat
}

func newEditor(w *workcopy, cfg harness.Config) *editor {
	c := challenge.Challenge{}
	c.Meta.AllowedPaths = []string{filepath.Base(w.dir)}
	return &editor{w: w, bench: tools.Runner{Challenge: c, Workspace: filepath.Dir(w.dir), Config: cfg}, done: map[string]bool{}}
}

// call runs one file tool and says whether it changed a file.
func (e *editor) call(ctx context.Context, name string, args map[string]any) (out string, changed bool, err error) {
	if err := e.required(name, args); err != nil {
		return "", false, err
	}
	dir := "."
	if v, ok := args["path"]; ok && v != nil {
		if dir, ok = v.(string); !ok {
			return "", false, tools.Kinded(tools.KindBadArg, errors.New("path must be a string"))
		}
	}
	switch name {
	case "list_files":
		out, err = e.w.list(ctx, dir)
	case "search":
		out, err = e.w.search(ctx, args["text"].(string), dir)
	case "read_file":
		start, end := 1, int(^uint(0)>>1)
		if start, err = lineArg(args, "start_line", start); err == nil {
			end, err = lineArg(args, "end_line", end)
		}
		if err == nil {
			out, err = e.w.readLines(ctx, dir, start, end)
		}
	case "edit_file":
		return e.edit(ctx, args)
	case "delete_file":
		return e.delete(ctx, dir)
	default:
		err = tools.Kinded(tools.KindUnknownTool, fmt.Errorf("unknown tool %q", name))
	}
	return out, false, err
}

// required checks that the call has every argument the tool needs, as text. The text for a
// missing one says what it is, like the benchmark's.
func (e *editor) required(name string, args map[string]any) error {
	for _, tool := range e.bench.Config.Tools {
		if tool.Function.Name != name {
			continue
		}
		needs := tool.Function.Parameters.Required
		for _, key := range needs {
			switch args[key].(type) {
			case string:
			case nil:
				text := fmt.Sprintf("missing %s: %s requires %s.", key, name, strings.Join(needs, ", "))
				if p, ok := tool.Function.Parameters.Properties.Get(key); ok {
					text += fmt.Sprintf(" %s: %s", key, p.Description)
				}
				return &tools.KindError{Kind: tools.KindMissingArg, Arg: key, Err: errors.New(text)}
			default:
				return tools.Kinded(tools.KindBadArg, fmt.Errorf("%s must be a string", key))
			}
		}
	}
	return nil
}

// lineArg reads a line number, which models send as a number or as text.
func lineArg(args map[string]any, key string, def int) (int, error) {
	v, ok := args[key]
	if !ok || v == nil {
		return def, nil
	}
	f, err := strconv.ParseFloat(fmt.Sprint(v), 64)
	if err != nil || f != float64(int(f)) {
		return 0, tools.Kinded(tools.KindBadArg, fmt.Errorf("%s must be an integer", key))
	}
	return int(f), nil
}

// errProtectedFile is what the model reads when it tries to change a protected file.
var errProtectedFile = tools.Kinded(tools.KindNotAllowed, errors.New("This file is protected: it holds the tests your change must pass. Change the code, not the tests."))

// edit is the edit_file tool.
func (e *editor) edit(ctx context.Context, args map[string]any) (string, bool, error) {
	rel, err := e.w.rel(args["path"].(string))
	if err != nil {
		return "", false, err
	}
	if e.w.protected.match(rel) {
		return "", false, errProtectedFile
	}
	files, err := e.w.files(ctx)
	if err != nil {
		return "", false, err
	}
	_, listed := slices.BinarySearch(files, rel)
	if args["old_text"] == "" {
		if listed {
			if b, err := e.w.read(rel, 1); err != nil || len(b) > 0 {
				return "", false, tools.Kinded(tools.KindBadArg, errors.New("the file exists already and old_text is empty. Give the exact text to replace"))
			}
		} else if err := e.newPlace(ctx, files, rel); err != nil {
			return "", false, err
		}
		text := args["new_text"].(string)
		if err := e.write(rel, text, listed); err != nil {
			return "", false, err
		}
		e.w.touched[rel] = true
		return fmt.Sprintf("created %s (%s)", rel, plural(lineCount(text), "line")), true, nil
	}
	if err := e.w.file(files, rel); err != nil {
		if tools.ErrorKind(err) == tools.KindNotFound {
			err = tools.Kinded(tools.KindNotFound, errors.New("file not found. To create it, use an empty old_text"))
		}
		return "", false, err
	}
	key := agent.RepeatStreakKey(rel, args, "")
	if e.done[key] {
		return "", false, tools.Kinded(tools.KindRepeatedEdit, errors.New("this exact edit was already made earlier in this run and the file has changed since. Read the file again and make a different edit"))
	}
	inside := maps.Clone(args)
	inside["path"] = filepath.Base(e.w.dir) + "/" + rel
	res, err := e.bench.Call(ctx, "edit_file", inside)
	if err != nil {
		return "", false, err
	}
	e.done[key] = true
	e.w.touched[rel] = true
	return res.Output, true, nil
}

func lineCount(text string) int {
	n := strings.Count(text, "\n")
	if text != "" && !strings.HasSuffix(text, "\n") {
		n++
	}
	return n
}

// newPlace says whether the model may create a file at rel. Everything there or on the way
// there must be a plain folder of this repository, under its exact name: a disk that ignores
// case would otherwise let another spelling reach a file the model may not touch.
func (e *editor) newPlace(ctx context.Context, files []string, rel string) error {
	bad := func(text string) error { return tools.Kinded(tools.KindBadPath, errors.New(text)) }
	switch {
	case rel == "." || len(under(files, rel)) > 0:
		return bad("path is a directory")
	case inGit(rel) || strings.ContainsFunc(rel, func(c rune) bool { return c < ' ' || c == 0x7f }):
		return bad("a file cannot be created at this path")
	case e.w.hidden.match(rel):
		return bad("this path is reserved. Use another name")
	}
	dir := e.w.dir
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		full := filepath.Join(dir, part)
		info, err := os.Lstat(full)
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return err
		}
		if i == len(parts)-1 {
			return bad("something that is not one of the repository's own files is at this path. Use another name")
		}
		if !info.IsDir() {
			return bad(strings.Join(parts[:i+1], "/") + " is not a folder of the repository")
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(entries, func(d os.DirEntry) bool { return d.Name() == part }) {
			return bad("the folder " + strings.Join(parts[:i+1], "/") + " exists with another spelling. Use list_files to see it")
		}
		if _, err := os.Lstat(filepath.Join(full, ".git")); err == nil {
			return bad(strings.Join(parts[:i+1], "/") + " is a repository of its own")
		}
		dir = full
	}
	// check-ignore ends with an error when no path is ignored.
	if out, _ := git(ctx, e.w.dir, e.w.env, strings.NewReader(rel+"\x00"), "check-ignore", "-z", "--stdin"); len(out) > 0 {
		return bad("git ignores this path, so the file would not be part of the change. Use another name")
	}
	return ctx.Err()
}

// write creates a file, or fills an empty one.
func (e *editor) write(rel, text string, exists bool) error {
	root, err := os.OpenRoot(e.w.dir)
	if err != nil {
		return err
	}
	defer root.Close()
	name, flag := filepath.FromSlash(rel), os.O_WRONLY|os.O_CREATE|os.O_EXCL
	if exists {
		flag = os.O_WRONLY | os.O_TRUNC
	} else if dir := path.Dir(rel); dir != "." {
		if err := root.MkdirAll(filepath.FromSlash(dir), 0755); err != nil {
			return err
		}
	}
	f, err := root.OpenFile(name, flag, 0644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}

// delete is the delete_file tool.
func (e *editor) delete(ctx context.Context, name string) (string, bool, error) {
	rel, err := e.w.rel(name)
	if err != nil {
		return "", false, err
	}
	if e.w.protected.match(rel) {
		return "", false, errProtectedFile
	}
	files, err := e.w.files(ctx)
	if err != nil {
		return "", false, err
	}
	if err := e.w.file(files, rel); err != nil {
		if rel == "." || len(under(files, rel)) > 0 {
			err = tools.Kinded(tools.KindBadPath, errors.New("path is a directory; delete its files one by one"))
		}
		return "", false, err
	}
	root, err := os.OpenRoot(e.w.dir)
	if err != nil {
		return "", false, err
	}
	defer root.Close()
	if err := root.Remove(filepath.FromSlash(rel)); err != nil {
		return "", false, err
	}
	e.w.touched[rel] = true
	return "deleted " + rel, true, nil
}
