package work

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ollama/ollama/api"
)

// The help an edit job gives a model that is stuck or runs out of room: compaction, the two
// reminders, and the record of a reply that the time limit stopped.

// notes is a file of about 13 KB, a fifth of the window at one token a byte, that holds fact.
func notes(fact string) string {
	return fact + "\n" + strings.Repeat(strings.Repeat("filler ", 11)+".\n", 160)
}

// notesRepo has the answer, four long notes and a file too long for one read.
func notesRepo(t *testing.T) string {
	files := map[string]string{"src/answer.txt": "41\n"}
	for _, name := range []string{"a", "b", "c", "d"} {
		files["notes/"+name+".txt"] = notes("fact-" + name)
	}
	var long strings.Builder
	for i := 1; i <= 2000; i++ {
		fmt.Fprintf(&long, "row %d of the long table\n", i)
	}
	files["notes/long.txt"] = long.String()
	return newRepo(t, files)
}

func readNotes(name string) step { return use("read_file", "path", "notes/"+name+".txt") }

// numbered is text as read_file gives it.
func numbered(text string) string {
	var b strings.Builder
	for i, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		fmt.Fprintf(&b, "%d: %s\n", i+1, line)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// trace is the conversation a job left next to its log.
func trace(t *testing.T, res Result) (s Session, stopped *stoppedMessage) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(filepath.Dir(res.Log), "conversation.json"))
	if err != nil {
		t.Fatal(err)
	}
	var extra struct {
		Stopped *stoppedMessage `json:"stopped_reply"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &extra); err != nil {
		t.Fatal(err)
	}
	return s, extra.Stopped
}

func text(messages []api.Message) string {
	var b strings.Builder
	for _, m := range messages {
		b.WriteString(m.Content + "\n")
	}
	return b.String()
}

func TestEditJobCompactsFromRealContent(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	var onDisk map[string]string
	wrongThenRead := []step{
		readNotes("a"), change("41", "40"), use("run_tests"), readNotes("b"),
		use("read_file", "path", "notes/long.txt", "start_line", 1500, "end_line", 1502),
		readNotes("c"), readNotes("d"),
	}
	next := change("40", "42")
	next.do = func() {
		onDisk = map[string]string{}
		for _, name := range []string{"src/answer.txt", "notes/d.txt"} {
			if found, _ := filepath.Glob(filepath.Join(home, "work", "edit", "*", "copy", "*", name)); len(found) == 1 {
				b, _ := os.ReadFile(found[0])
				onDisk[name] = string(b)
			}
		}
	}
	e := &scripted{t: t, steps: append(wrongThenRead, next, use("run_tests")), plain: "SUMMARY: fact-a and fact-b matter.", realCounts: true}
	res := runEngine(t, context.Background(), Job{Home: home, Repo: notesRepo(t), Check: answerCheck}, e)
	wantStatus(t, res, StatusPass)
	if len(e.plains) != 1 || e.count() != 9 {
		t.Fatalf("%d summary requests and %d others, want 1 and 9", len(e.plains), e.count())
	}
	// The summary was asked for while everything was still there.
	asked := text(e.plains[0])
	contains(t, asked, numbered(notes("fact-a")), numbered(notes("fact-b")), "answer is 40", "1501: row 1501 of the long table", "will be replaced by your summary")
	// It starts as the request before it did, with the tools, so the engine reads only what is new.
	if e.offered[0] == 0 {
		t.Error("the summary request has no tools")
	}
	for i, m := range e.plains[0][:len(e.plains[0])-1] {
		if was := e.requests[6][i]; m.Role != was.Role || m.Content != was.Content || m.Thinking != was.Thinking || len(m.ToolCalls) != len(was.ToolCalls) {
			t.Errorf("message %d of the summary request is not that of the request before: %.200q, was %.200q", i, m.Content, was.Content)
		}
	}
	if strings.Contains(asked, "output dropped") {
		t.Error("the summary request holds stubs")
	}
	// Then the model goes on from the summary and from what is on the disk now.
	after := e.requests[7]
	if len(after) < 4 || after[2].Content != "The older part of this conversation was replaced by the summary you wrote of it:\n\nSUMMARY: fact-a and fact-b matter." {
		t.Errorf("no summary after the first message: %.300q", text(after[2:3]))
	}
	if onDisk["src/answer.txt"] != "40\n" || onDisk["notes/d.txt"] != notes("fact-d") {
		t.Fatalf("on the disk: %.200q", onDisk)
	}
	again := e.last(8)
	contains(t, again, againIntro, "The task again:\nMake the answer 42.", "Files you changed so far: src/answer.txt (1 line now, 1 new or changed)\nThe tests ("+answerCheck+") ran 2 times, the first time before you started. The last run failed (exit code 1), on the files as they are now.\n",
		"=== src/answer.txt ===\n"+numbered(onDisk["src/answer.txt"])+"\n",
		"=== notes/d.txt ===\n"+numbered(onDisk["notes/d.txt"])+"\n",
		"=== notes/long.txt ===\n1500: row 1500 of the long table\n",
		"Not included, to save context (read them again if you need them): notes/c.txt, notes/b.txt, notes/a.txt\n",
		"Output of your last run_tests call:\nThe tests failed (exit code 1). Output:\nanswer is 40")
	// The same contents are not there twice, and the files not given again made room.
	if n := strings.Count(text(after), "fact-d"); n != 1 {
		t.Errorf("notes/d.txt is there %d times", n)
	}
	if strings.Contains(text(after), "fact-c") || len(text(after)) > restartCeiling*NumCtx/100 {
		t.Errorf("the model goes on with %d bytes", len(text(after)))
	}
	s, _ := trace(t, res)
	if len(s.Compactions) != 1 || s.Compactions[0].Step != "summarize" || s.Compactions[0].TokensAfter >= s.Compactions[0].TokensBefore {
		t.Errorf("compactions: %+v", s.Compactions)
	}
	contains(t, text(s.History), numbered(notes("fact-a")), "SUMMARY: fact-a", againIntro)
}

func TestEditJobUsesNoInventedSummary(t *testing.T) {
	t.Parallel()
	steps := []step{
		readNotes("a"), change("41", "40"), use("run_tests"), readNotes("b"), readNotes("c"), readNotes("d"),
		// The first compaction came before this one.
		readNotes("a"), readNotes("b"), readNotes("c"),
		// And the second one before this.
		change("40", "42"), use("run_tests"),
	}
	invented := "I will read it.\n{\"name\": \"read_file\", \"arguments\": {\"path\": \"notes/a.txt\"}}\nIt holds fact-z."
	e := &scripted{t: t, steps: steps, plain: invented, realCounts: true}
	res := runEngine(t, context.Background(), Job{Repo: notesRepo(t), Check: answerCheck}, e)
	wantStatus(t, res, StatusPass)
	if strings.Contains(e.all(), "fact-z") {
		t.Error("the model was given the invented summary")
	}
	contains(t, e.last(7), againIntro, "=== src/answer.txt ===\n1: 40\n", "=== notes/d.txt ===\n1: fact-d\n", "answer is 40")
	// By the second one most results are stubs: no summary is asked for.
	if len(e.plains) != 1 {
		t.Errorf("%d summary requests, want 1", len(e.plains))
	}
	log, _ := os.ReadFile(res.Log)
	contains(t, string(log), "no summary (it holds tool calls)", "no summary (most tool results are gone already)")
	if n := strings.Count(text(e.requests[9]), againIntro); n != 1 {
		t.Errorf("%d messages from compactions, want only the latest", n)
	}
	contains(t, e.last(10), "=== src/answer.txt ===\n1: 40\n", "=== notes/c.txt ===\n1: fact-c\n")
	s, _ := trace(t, res)
	if len(s.Compactions) != 2 || s.Compactions[0].Step != "elide_all" {
		t.Errorf("compactions: %+v", s.Compactions)
	}
}

func repeat(s step, n int) []step {
	var steps []step
	for range n {
		steps = append(steps, s)
	}
	return steps
}

// look is a step that changes nothing and is never refused.
func look() step { return use("list_files") }

func TestEditJobAsksForADraft(t *testing.T) {
	t.Parallel()
	const first = "You have made 30 requests without changing a file. Write a first version now, then run the tests and read the difference. The expected values in the tests are correct."
	res, e := runSteps(t, Job{Repo: answerRepo(t), Check: answerCheck}, append(repeat(look(), 40), fix(), use("run_tests"))...)
	wantStatus(t, res, StatusPass)
	if strings.Contains(e.last(30), "Write a first version") {
		t.Errorf("too early: %q", e.last(30))
	}
	if !strings.HasSuffix(e.last(31), "\n\n"+first) {
		t.Errorf("after 30 requests: %q", e.last(31))
	}
	if n := strings.Count(text(e.requests[40]), "Write a first version"); n != 1 || res.DraftNudges != 1 || res.StaleReminders != 0 {
		t.Errorf("told %d times: %s", n, res.Line())
	}

	// A change, even a wrong one, starts the count again.
	steps := append(repeat(look(), 20), change("41", "40"), use("run_tests"))
	steps = append(append(steps, repeat(look(), 20)...), change("40", "42"), use("run_tests"))
	res, e = runSteps(t, Job{Repo: answerRepo(t), Check: answerCheck}, steps...)
	wantStatus(t, res, StatusPass)
	if res.DraftNudges != 0 || strings.Contains(e.all(), "You have made") {
		t.Errorf("nudged although it edits: %s", res.Line())
	}

	// It is told again after each further stretch.
	res, e = runSteps(t, Job{Repo: answerRepo(t), Check: answerCheck, DraftRequests: 10}, append(repeat(look(), 35), fix(), use("run_tests"))...)
	wantStatus(t, res, StatusPass)
	for n := 2; n <= 37; n++ {
		if got, want := strings.Contains(e.last(n), "Write a first version"), n == 11 || n == 21 || n == 31; got != want {
			t.Errorf("before request %d: told %v, want %v", n, got, want)
		}
	}
	contains(t, e.last(31), "You have made 30 requests without changing a file.")
	if res.DraftNudges != 3 || res.DraftCarried != 0 {
		t.Errorf("nudges: %s", res.Line())
	}

	// Tokens count as well, and each dry stretch has its own nudges.
	long := look()
	long.tokens = 16000
	res, e = runSteps(t, Job{Repo: answerRepo(t), Check: answerCheck},
		long, long, long, long, change("41", "40"), use("run_tests"), long, long, change("40", "42"), use("run_tests"))
	wantStatus(t, res, StatusPass)
	if res.DraftNudges != 3 || strings.Contains(e.last(2), "You have made") || strings.Contains(e.last(4), "You have made") {
		t.Errorf("nudges by tokens: %s", res.Line())
	}
	contains(t, e.last(3), "You have made 2 requests without changing a file.")
	contains(t, e.last(5), "You have made 4 requests without changing a file.")
	contains(t, e.last(9), "You have made 3 requests since your last change to a file. Make the next change now")

	// Both limits are settings.
	res, e = runSteps(t, Job{Repo: answerRepo(t), Check: answerCheck, DraftRequests: 2, DraftTokens: -1}, long, long, fix(), use("run_tests"))
	wantStatus(t, res, StatusPass)
	contains(t, e.last(3), "You have made 2 requests")
	res, _ = runSteps(t, Job{Repo: answerRepo(t), Check: answerCheck, DraftRequests: -1, DraftTokens: -1}, append(repeat(long, 32), fix(), use("run_tests"))...)
	wantStatus(t, res, StatusPass)
	if res.DraftNudges != 0 {
		t.Errorf("nudged although it is off: %s", res.Line())
	}
}

func TestEditJobRemindsOfAStaleCheck(t *testing.T) {
	t.Parallel()
	const stale = "You changed files after the last run of the tests, so its result is out of date. Run the tests now with run_tests."
	res, e := runSteps(t, Job{Repo: answerRepo(t), Check: answerCheck},
		change("41", "40"), look(), look(), look(), look(), look(), look(), look(), // 1 to 8
		use("run_tests"), change("40", "39"), look(), look(), look(), // 9 to 13
		change("39", "42"), use("run_tests"))
	wantStatus(t, res, StatusPass)
	for n := 2; n <= 15; n++ {
		if got, want := strings.Contains(e.last(n), stale), n == 5 || n == 14; got != want {
			t.Errorf("before request %d: reminded %v, want %v", n, got, want)
		}
	}
	if res.StaleReminders != 2 || res.DraftNudges != 0 || e.count() != 15 {
		t.Errorf("%d requests: %s", e.count(), res.Line())
	}
	contains(t, res.Line(), `"draft_nudges":0,"stale_reminders":2,"first_version_at":9,"stopped_reply":null,"largest_reply":10,"long_replies":0,`)

	// Edits in a row, then the tests: nothing to say.
	res, e = runSteps(t, Job{Repo: answerRepo(t), Check: answerCheck},
		change("41", "40"), look(), change("40", "39"), look(), change("39", "42"), look(), look(), use("run_tests"))
	wantStatus(t, res, StatusPass)
	if res.StaleReminders != 0 || strings.Contains(e.all(), stale) {
		t.Errorf("reminded although it tests: %s", res.Line())
	}
	res, _ = runSteps(t, Job{Repo: answerRepo(t), Check: answerCheck, StaleRequests: -1}, append(append([]step{fix()}, repeat(look(), 10)...), use("run_tests"))...)
	wantStatus(t, res, StatusPass)
	if res.StaleReminders != 0 {
		t.Errorf("reminded although it is off: %s", res.Line())
	}
}

func TestEditJobCountsTheStoppedReply(t *testing.T) {
	t.Parallel()
	res, _ := runSteps(t, Job{Repo: answerRepo(t), Check: answerCheck, Limit: 10 * time.Second},
		change("41", "43"), step{parts: []string{"One ", "two ", "three"}, hang: true})
	wantStatus(t, res, StatusLimit)
	if res.StoppedReply == nil || res.StoppedReply.Tokens != 3 || res.StoppedReply.Seconds < 1 || res.StoppedReply.Seconds > 10 {
		t.Errorf("stopped reply: %s", res.Line())
	}
	if res.LocalTokens != 110 {
		t.Errorf("the estimate is in local_tokens: %s", res.Line())
	}
	contains(t, res.Line(), `"stopped_reply":{"tokens":3,"seconds":`)
	s, stopped := trace(t, res)
	if stopped == nil || stopped.Tokens != 3 || stopped.Summary || stopped.Message.Thinking != "One two three" {
		t.Errorf("the trace has %+v", stopped)
	}
	if len(s.Messages) != 4 {
		t.Errorf("%d messages in the trace, want 4", len(s.Messages))
	}
	log, _ := os.ReadFile(res.Log)
	contains(t, string(log), "reply 2: stopped after ", "about 3 tokens so far")

	// So is a summary that the limit stopped, and the conversation is as it was.
	e := &scripted{t: t, steps: []step{readNotes("a"), readNotes("b"), readNotes("c"), readNotes("d")}, plainHangs: true, realCounts: true}
	res = runEngine(t, context.Background(), Job{Repo: notesRepo(t), Check: answerCheck, Limit: 10 * time.Second}, e)
	wantStatus(t, res, StatusLimit)
	s, stopped = trace(t, res)
	if res.StoppedReply == nil || stopped == nil || !stopped.Summary || len(e.plains) != 1 {
		t.Errorf("stopped summary: %+v, %s", stopped, res.Line())
	}
	if all := text(s.Messages); len(s.Compactions) != 0 || strings.Contains(all, "output dropped") || !strings.Contains(all, "fact-d") {
		t.Errorf("the conversation changed: %+v", s.Compactions)
	}
}
