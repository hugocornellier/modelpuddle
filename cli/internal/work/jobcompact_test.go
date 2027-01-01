package work

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
)

// What an edit job keeps across a compaction: the reminder to write, the files the model needs,
// the end of a long reply, and a summary that was cut.

func TestEditNamesInText(t *testing.T) {
	const brief = "Finish `src/sim/cooldown.rs`. The model is cpp/sim/cooldown.hpp and `engine.cpp`.\nSee ./docs/a-b_c.md, (notes.txt): also /home/x/copy/src/lib.rs:12."
	for file, want := range map[string]bool{
		"src/sim/cooldown.rs": true, "cpp/sim/cooldown.hpp": true, "cpp/sim/engine.cpp": true, "docs/a-b_c.md": true,
		"notes.txt": true, "deep/notes.txt": true, "src/lib.rs": true,
		"src/sim/event.rs": false, "src/sim/engine.rs": false, "old_notes.txt": false, "src/rs": false, "other/sim/cooldown.rs": false, "model": true, "x": false,
	} {
		if got := names(brief, file); got != want {
			t.Errorf("names %q: %v, want %v", file, got, want)
		}
	}
	if names("", "a.txt") || names("...", "a.txt") || names("/ ./ .", "a.txt") {
		t.Error("a file named by nothing")
	}
}

func TestEditFilesInOrderOfNeed(t *testing.T) {
	protected, err := newPatterns("--protect", []string{"cpp", "tests"})
	if err != nil {
		t.Fatal(err)
	}
	r := &jobRun{Job: Job{Brief: "Port cpp/model.cpp to src/model.rs.", Files: []string{"src/list.rs"}}, w: &workcopy{protected: protected}}
	r.last = outcome{code: 1, output: "panicked at tests/all.rs:9"}
	read := func(paths ...string) {
		for _, p := range paths {
			r.memory.note("read_file", p, "id "+p, map[string]any{"path": p}, false)
		}
	}
	// The file to write is read first and only once, as in the real job.
	read("src/model.rs", "cpp/model.cpp", "src/twice.rs", "src/list.rs", "tests/all.rs", "src/twice.rs", "src/other.rs", "src/late.rs")
	paths, named := r.order()
	if want := []string{"tests/all.rs", "src/list.rs", "src/model.rs", "cpp/model.cpp", "src/twice.rs", "src/late.rs", "src/other.rs"}; !slices.Equal(paths, want) || named != 3 {
		t.Errorf("order %v with %d named, want %v with 3", paths, named, want)
	}
	// A test file that only the check command names is a visible test too.
	r.last, r.Check = outcome{code: 1, output: "panicked at src/late.rs:9"}, "cargo test --test all"
	paths, named = r.order()
	if want := []string{"tests/all.rs", "src/list.rs", "src/model.rs", "cpp/model.cpp", "src/late.rs", "src/twice.rs", "src/other.rs"}; !slices.Equal(paths, want) || named != 3 {
		t.Errorf("order %v with %d named, want %v with 3", paths, named, want)
	}
	// What it changed comes first, the latest before the others.
	r.memory.note("edit_file", "src/other.rs", "", nil, true)
	r.memory.note("edit_file", "src/new.rs", "", nil, true)
	paths, named = r.order()
	if want := []string{"src/new.rs", "src/other.rs", "tests/all.rs", "src/list.rs", "src/model.rs", "cpp/model.cpp", "src/late.rs", "src/twice.rs"}; !slices.Equal(paths, want) || named != 5 {
		t.Errorf("order %v with %d named, want %v with 5", paths, named, want)
	}
}

func TestEditCutTexts(t *testing.T) {
	lines := strings.Repeat("A finding with a name.\n", 20)
	loop := strings.Repeat("And then I check the same thing in the same file another time. ", 20)
	for name, c := range map[string][2]string{
		"lines":     {lines + "The last li", strings.TrimSpace(lines)},
		"sentences": {strings.Repeat("One more thing. ", 20) + "The la", strings.TrimSpace(strings.Repeat("One more thing. ", 20))},
		"short":     {"Only this.\nAnd th", ""},
		"no end":    {strings.Repeat("x", 900), ""},
		"a loop":    {"Start.\n" + lines + loop, ""},
		"empty":     {"", ""},
	} {
		if name == "sentences" || name == "lines" {
			// Each of these must not look like a loop: give every line its own number.
			c[0], c[1] = number(c[0]), number(c[1])
		}
		if got := usable(c[0]); got != c[1] {
			t.Errorf("%s: %q, want %q", name, got, c[1])
		}
	}
	if got := endOf("first line\nsecond line\nthird", 20); got != "second line\nthird" {
		t.Errorf("end from a full line: %q", got)
	}
	if got := endOf("é"+strings.Repeat("a", 9), 10); got != strings.Repeat("a", 9) {
		t.Errorf("end inside a character: %q", got)
	}
	if got := endOf("short", 10); got != "short" {
		t.Errorf("a short text: %q", got)
	}
}

// number replaces each "n" of text's words "name" and "thing" by a different number.
func number(text string) string {
	for _, word := range []string{"name", "thing"} {
		parts := strings.Split(text, word)
		for i := range parts[1:] {
			parts[i] += word + " " + strings.Repeat("i", i+1)
		}
		text = strings.Join(parts, "")
	}
	return text
}

// readUntilFull reads enough to fill the window before request 8, after a wrong change.
func readUntilFull() []step {
	return []step{readNotes("a"), change("41", "40"), use("run_tests"), readNotes("b"), look(), readNotes("c"), readNotes("d")}
}

func TestEditJobKeepsACutSummary(t *testing.T) {
	t.Parallel()
	good := number(strings.Repeat("A finding with a name.\n", 20))
	for name, c := range map[string]struct {
		summary step
		kept    int
	}{
		"kept":       {step{content: good + "The last li", done: "length", tokens: summaryReply}, 1},
		"a loop":     {step{content: good + strings.Repeat("And then I check the same thing in the same file another time. ", 20), done: "length", tokens: summaryReply}, 0},
		"tool calls": {step{content: good + `{"name": "read_file", "arguments": {"path": "notes/a.txt"}}` + "\nand", done: "length", tokens: summaryReply}, 0},
		"no text":    {step{thinking: "hm", done: "length", tokens: summaryReply}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			asked := ""
			e := &scripted{t: t, steps: append(readUntilFull(), change("40", "42"), use("run_tests")), realCounts: true, answer: func(text string) step {
				asked = text
				return c.summary
			}}
			res := runEngine(t, context.Background(), Job{Repo: notesRepo(t), Check: answerCheck}, e)
			wantStatus(t, res, StatusPass)
			if len(e.plains) != 1 || len(res.Compactions) != 1 || res.SummariesCut != 1 || res.SummariesPartlyKept != c.kept {
				t.Fatalf("%d summary requests: %s", len(e.plains), res.Line())
			}
			contains(t, asked, "at most 400 words", "Do not repeat the task")
			after := text(e.requests[7])
			if got := strings.Contains(after, strings.TrimSpace(good)+"\n(The summary was cut here.)"); got != (c.kept == 1) {
				t.Errorf("the cut summary is there: %v", got)
			}
			if strings.Contains(after, "The last li") || strings.Contains(after, "another time") {
				t.Error("its unfinished part is there")
			}
			contains(t, e.last(8), againIntro, "=== src/answer.txt ===\n1: 40\n")
		})
	}
}

func TestEditJobCarriesTheReminder(t *testing.T) {
	t.Parallel()
	// The reminder comes with the result that fills the window: the compaction removes that
	// result before the model ever saw it.
	steps := []step{
		readNotes("a"), readNotes("b"), readNotes("c"), readNotes("d"), // told after these
		look(), look(), // 5 and 6
		change("41", "40"), readNotes("a"), readNotes("b"), readNotes("c"), // 7 to 10
		change("40", "42"), use("run_tests"),
	}
	e := &scripted{t: t, steps: steps, plain: "SUMMARY.", realCounts: true}
	res := runEngine(t, context.Background(), Job{Repo: notesRepo(t), Check: answerCheck, DraftRequests: 4}, e)
	wantStatus(t, res, StatusPass)
	const told = "You have made 4 requests without changing a file. Write a first version now, then run the tests and read the difference. The expected values in the tests are correct."
	if got := e.last(5); !strings.HasPrefix(got, againIntro) || !strings.HasSuffix(got, "\n\n"+told) {
		t.Errorf("after the compaction: %q", got)
	}
	for n := 5; n <= 7; n++ {
		if c := strings.Count(text(e.requests[n-1]), "Write a first version now"); c != 1 {
			t.Errorf("request %d has the reminder %d times", n, c)
		}
	}
	// Then it changed a file and went on reading: now the reminder to test is the one that
	// counts, and the second compaction repeats that.
	if got := e.last(11); !strings.HasPrefix(got, againIntro) || !strings.HasSuffix(got, "\n\n"+staleText) || strings.Contains(got, "You have made") {
		t.Errorf("after the second compaction: %q", got)
	}
	s, _ := trace(t, res)
	if len(s.Compactions) != 2 || !s.Compactions[0].Reminder || !s.Compactions[1].Reminder || res.DraftNudges != 2 || res.DraftCarried != 1 || res.StaleReminders != 1 || res.StaleCarried != 1 {
		t.Errorf("compactions %+v: %s", s.Compactions, res.Line())
	}
}

// think is a long reply that decides something and then only looks.
func think(decision string) step {
	s := look()
	s.thinking = strings.Repeat("Let me think about the answer some more.\n", 230) + decision
	s.tokens = len(s.thinking)
	return s
}

func TestEditJobCarriesTheEndOfALongReply(t *testing.T) {
	t.Parallel()
	const decision = "So the answer is 42, in src/answer.txt. Now let me write it."
	all := func(e *scripted, n int) string {
		var b strings.Builder
		for _, m := range e.requests[n-1] {
			b.WriteString(m.Thinking + m.Content)
		}
		return b.String()
	}

	// The compaction waits for the request after the long reply. Here that is the change.
	e := &scripted{t: t, steps: []step{readNotes("a"), readNotes("b"), readNotes("c"), think(decision), fix(), use("run_tests")}, plain: "SUMMARY.", realCounts: true}
	res := runEngine(t, context.Background(), Job{Repo: notesRepo(t), Check: answerCheck}, e)
	wantStatus(t, res, StatusPass)
	if res.CompactionsHeld != 1 || strings.Contains(all(e, 5), againIntro) || !strings.Contains(all(e, 5), decision) {
		t.Errorf("the compaction did not wait: %s", res.Line())
	}

	// Here the model goes on reading: the end of the reply is carried until there is a first
	// version, which a change of one line is once the tests have run on it.
	e = &scripted{t: t, steps: []step{
		readNotes("a"), readNotes("b"), readNotes("c"), think(decision), readNotes("d"), // 1 to 5
		readNotes("a"), readNotes("b"), readNotes("c"), // 6 to 8
		change("41", "40"), use("run_tests"), readNotes("a"), readNotes("b"), readNotes("c"), // 9 to 13
		change("40", "42"), use("run_tests"),
	}, plain: "SUMMARY.", realCounts: true}
	res = runEngine(t, context.Background(), Job{Repo: notesRepo(t), Check: answerCheck}, e)
	wantStatus(t, res, StatusPass)
	s, _ := trace(t, res)
	if len(s.Compactions) != 3 || res.CompactionsHeld != 1 || res.ConclusionsCarried != 2 {
		t.Fatalf("compactions %+v: %s", s.Compactions, res.Line())
	}
	for _, n := range []int{6, 9} {
		contains(t, e.last(n), againIntro, "Your last long reply was removed too. It ended with:\n\n", decision+"\n\nGo on from there.")
		if c := strings.Count(all(e, n), decision); c != 1 {
			t.Errorf("request %d has the decision %d times", n, c)
		}
		if c := strings.Count(all(e, n), "Let me think about"); c == 0 || c > longReplyEnd/40 {
			t.Errorf("request %d has %d lines of the reply", n, c)
		}
	}
	if got := e.last(14); !strings.HasPrefix(got, againIntro) || strings.Contains(got, decision) {
		t.Errorf("after the change: %q", got)
	}
	log, _ := os.ReadFile(res.Log)
	contains(t, string(log), "waits: the last long reply led to no change yet")
}

func TestEditJobFirstReplyLimit(t *testing.T) {
	t.Parallel()
	steps := []step{{thinking: "hm", done: "length", tokens: 500}, change("41", "40"), use("run_tests"), change("40", "42"), use("run_tests")}
	job := Job{Repo: answerRepo(t), Check: answerCheck, FirstReplyTokens: 500}
	res, e := runSteps(t, job, steps...)
	wantStatus(t, res, StatusPass)
	// The change of one line is a first version from the run of the tests on.
	if len(e.limits) != 5 || slices.Max(e.limits[:3]) != 500 || slices.Min(e.limits[3:]) < ReplyCap || res.FirstReplyStops != 1 {
		t.Errorf("limits %v: %s", e.limits, res.Line())
	}
	contains(t, e.last(2), "500", "You have not changed a file yet: write a first version now")
	// It is off by default, and then a cut reply is answered as before.
	job.FirstReplyTokens = 0
	res, e = runSteps(t, job, steps...)
	wantStatus(t, res, StatusPass)
	if slices.Min(e.limits) < ReplyCap || res.FirstReplyStops != 0 || strings.Contains(e.last(2), "first version") {
		t.Errorf("limits %v: %s", e.limits, res.Line())
	}
	contains(t, e.last(2), "so it was cut off")
}
