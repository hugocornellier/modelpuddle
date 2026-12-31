package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"strconv"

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
 {"type":"function","function":{"name":"edit_file","description":"Replace text in an existing file when it occurs exactly once.","parameters":{"type":"object","properties":{"path":{"type":"string","description":"File relative to the repository."},"old_text":{"type":"string","description":"Exact existing text, without the \"N: \" line numbers read_file shows."},"new_text":{"type":"string","description":"Text to put in its place."}},"required":["path","old_text","new_text"]}}},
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
	// A required argument that is missing or not text gets the benchmark's message.
	for _, key := range map[string][]string{"search": {"text"}, "read_file": {"path"}, "edit_file": {"path"}}[name] {
		if _, ok := args[key].(string); !ok {
			_, err := e.bench.Call(ctx, name, args)
			return "", false, err
		}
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
	default:
		err = tools.Kinded(tools.KindUnknownTool, fmt.Errorf("unknown tool %q", name))
	}
	return out, false, err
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

// edit is the edit_file tool.
func (e *editor) edit(ctx context.Context, args map[string]any) (string, bool, error) {
	rel, err := e.w.rel(args["path"].(string))
	if err != nil {
		return "", false, err
	}
	files, err := e.w.files(ctx)
	if err != nil {
		return "", false, err
	}
	if err := e.w.file(files, rel); err != nil {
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
