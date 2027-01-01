package work

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
)

// The visible tests, the harness's own record and the summary request of a compaction.

func TestEditVisibleTests(t *testing.T) {
	for _, c := range []struct {
		command, file string
		want          bool
	}{
		{"cargo test --test options", "tests/options.rs", true},
		{"cargo test --test options", "tests/expected/options.txt", true},
		{"cargo test --test options", "src/sim/options.rs", false},
		{"cargo test --test options", "tests/common/mod.rs", false},
		{"go test ./pkg/a_test.go", "pkg/a_test.go", true},
		{"node check.js", "check.js", true},
		{"npm test", "test/a.js", false},
		{"", "tests/options.rs", false},
	} {
		if got := inCommand(c.command, c.file); got != c.want {
			t.Errorf("%q names %s: %v", c.command, c.file, got)
		}
	}
	r := &jobRun{Job: Job{Check: "npm test"}}
	if !r.visibleTest("test/a.js", "at test/a.js:3") || r.visibleTest("test/b.js", "at test/a.js:3") || r.visibleTest("src/a.js", "at src/a.js:3") {
		t.Error("the test files the output names")
	}
}

// longTest is a test file with n lines and a test every 50 of them.
func longTest(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		if i%50 == 0 {
			fmt.Fprintf(&b, "fn case_number_%d() {\n", i)
		} else {
			fmt.Fprintf(&b, "    check(%d, \"a value that is expected\");\n", i)
		}
	}
	return b.String()
}

func TestEditShortenedTests(t *testing.T) {
	text := longTest(900)
	got := shortened("tests/all.rs", text, "test case_number_200 ... FAILED\ntest case_number_300 ... ok\npanicked at tests/all.rs:640:5:\nat src/all.rs:720\n")
	contains(t, got, "(Shortened: ", " of its 900 lines, the start and what the last test output points to. Read the rest with read_file.)\n1: ",
		"\n40: ", "\n(lines 41 to 197 left out)\n198: ", "\n200: fn case_number_200() {\n", "\n(lines 225 to 624 left out)\n625: ", "\n650: ", "\n(lines 651 to 900 left out)")
	if strings.Contains(got, "\n300: ") || strings.Contains(got, "\n720: ") {
		t.Errorf("a test that passed, or a place in another file:\n%s", got)
	}
	if len(got) > shortBytes+500 {
		t.Errorf("%d bytes", len(got))
	}
	// Too many places: it stays within its size. A long line is cut inside no character.
	var all strings.Builder
	for i := 50; i <= 900; i += 50 {
		fmt.Fprintf(&all, "test case_number_%d ... FAILED\n", i)
	}
	if got = shortened("tests/all.rs", text, all.String()); len(got) > shortBytes+500 || len(got) < shortBytes/2 {
		t.Errorf("%d bytes", len(got))
	}
	got = shortened("tests/all.rs", strings.Repeat("é", 400)+"\nend\n", "")
	if strings.Contains(got, "\uFFFD") || !strings.HasSuffix(got, "é...\n2: end") {
		t.Errorf("a long line: %q", got)
	}
}

func TestEditJobGivesTheTestsBack(t *testing.T) {
	t.Parallel()
	long := longTest(600) // more than one read_file gives
	files := map[string]string{"src/answer.txt": "41\n", "tests/big.rs": long, "tests/small.rs": "fn small_case() {}\n", "check.sh": `echo "test case_number_400 ... FAILED"; echo "see tests/small.rs:1"; test "$(cat src/answer.txt)" = 42`}
	for _, name := range []string{"a", "b"} {
		files["notes/"+name+".txt"] = notes("fact-" + name)
	}
	read := func(p string) step { return use("read_file", "path", p) }
	e := &scripted{t: t, steps: []step{
		read("tests/big.rs"), read("tests/small.rs"), readNotes("a"), readNotes("b"), readNotes("a"), // 1 to 5
		change("41", "42"), use("run_tests"),
	}, plain: "Nothing changed yet.", realCounts: true}
	res := runEngine(t, context.Background(), Job{Repo: newRepo(t, files), Check: "sh check.sh --test big", Brief: "Read notes/a.txt and make the answer 42."}, e)
	wantStatus(t, res, StatusPass)
	s, _ := trace(t, res)
	if len(s.Compactions) != 1 || len(s.Compactions[0].Given) < 2 || strings.Join(s.Compactions[0].Given[:2], " ") != "tests/small.rs tests/big.rs" && strings.Join(s.Compactions[0].Given[:2], " ") != "tests/big.rs tests/small.rs" {
		t.Fatalf("compactions: %+v", s.Compactions)
	}
	if strings.Join(s.Compactions[0].Shortened, " ") != "tests/big.rs" || res.TestsShortened != 1 {
		t.Errorf("shortened: %+v, %s", s.Compactions[0], res.Line())
	}
	again := e.last(6)
	contains(t, again, "=== tests/small.rs ===\n1: fn small_case() {}", "=== tests/big.rs ===\n(Shortened: ", " of its 600 lines", "\n400: fn case_number_400() {\n", "You have not changed any file yet.\nThe tests (sh check.sh --test big) ran 1 time, the first time before you started. The last run failed (exit code 1).")
	log, _ := os.ReadFile(res.Log)
	contains(t, string(log), "; shortened: tests/big.rs")
}

func TestEditJobRecordOutranksTheSummary(t *testing.T) {
	t.Parallel()
	create := use("edit_file", "path", "src/new.txt", "old_text", "", "new_text", "one\ntwo\nthree\n")
	e := &scripted{t: t, steps: []step{
		readNotes("a"), change("41", "40"), use("run_tests"), readNotes("b"), create, use("delete_file", "path", "notes/long.txt"), readNotes("c"), readNotes("d"),
		change("40", "42"), use("run_tests"),
	}, plain: "Nothing changed yet. The tests never ran.", realCounts: true}
	res := runEngine(t, context.Background(), Job{Repo: notesRepo(t), Check: answerCheck}, e)
	wantStatus(t, res, StatusPass)
	if len(res.Compactions) != 1 {
		t.Fatalf("compactions: %s", res.Line())
	}
	after := text(e.requests[8])
	record := "This is the harness's own record. It is exact: where your summary or memory says something else, the record is right.\nFiles you changed so far: notes/long.txt (deleted), src/new.txt (3 lines now, 3 new or changed), src/answer.txt (1 line now, 1 new or changed)\nThe tests (" + answerCheck + ") ran 2 times, the first time before you started. The last run failed (exit code 1), and you changed files after it."
	contains(t, after, record)
	if said := strings.Index(after, "Nothing changed yet."); said < 0 || said > strings.Index(after, record) {
		t.Errorf("the summary is at %d, the record at %d", said, strings.Index(after, record))
	}
}

func TestEditJobWithoutSummaries(t *testing.T) {
	t.Parallel()
	e := &scripted{t: t, steps: append(readUntilFull(), change("40", "42"), use("run_tests")), plain: "SUMMARY.", realCounts: true}
	res := runEngine(t, context.Background(), Job{Repo: notesRepo(t), Check: answerCheck, NoSummary: true}, e)
	wantStatus(t, res, StatusPass)
	s, _ := trace(t, res)
	if len(e.plains) != 0 || len(s.Compactions) != 1 || s.Compactions[0].Step == "summarize" || res.SummarySeconds != 0 {
		t.Errorf("%d summaries: %+v, %s", len(e.plains), s.Compactions, res.Line())
	}
	contains(t, e.last(8), againIntro, "This is the harness's own record.", "=== src/answer.txt ===\n1: 40\n")
	log, _ := os.ReadFile(res.Log)
	contains(t, string(log), "no summary (turned off)")
}
