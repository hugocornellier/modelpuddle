package work

import (
	"fmt"
	"strings"
	"testing"
)

// What counts as a first version, and the prompt that asks for one early.

func TestEditCodeLines(t *testing.T) {
	for name, c := range map[string]struct {
		file, text string
		want       int
	}{
		"rust": {"src/a.rs", "//! Options.\n// more\n#![allow(dead_code)]\nuse std::{\n    fmt,\n    io,\n};\nmod b;\npub use c::D;\nextern crate e;\n\n/* a\n   b */\n/// Doc.\n#[derive(Debug)]\npub struct A {\n    x: u32, // the x\n}\n", 4},
		"c":    {"a.cpp", "#include <a>\n#include \"b.h\"\n#pragma once\n#define X 1\nusing namespace std;\n/* one */ int f() {\n  return *p; /* two */\n}\n", 4},
		"go":   {"a.go", "// Package a.\npackage a\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nimport \"io\"\n\nfunc f() {\n\tfmt.Println(1)\n}\n", 2},
		"py":   {"a.py", "#!/usr/bin/env python3\n\"\"\"Doc\nof it.\"\"\"\nimport os\nfrom a import (\n    b,\n    c,\n)\n\n# note\ndef f():\n    x = \"\"\"\n# a line of text\n\"\"\"\n    return x\n", 4},
		"js":   {"a.js", "'use strict';\nimport a from 'a';\nimport {\n  b,\n} from 'b';\nconst c = require('c');\nexport { d } from 'd';\nconst e = await import('e');\nimported = 1;\n", 3},
		"sql":  {"a.sql", "-- note\nselect 1;\n", 1},
		"text": {"a.txt", "# not a comment here\n\nimport this\n", 2},
		"none": {"a.rs", "", 0},
	} {
		if got := codeLines(c.file, c.text); len(got) != c.want {
			t.Errorf("%s: %d lines, want %d: %q", name, len(got), c.want, got)
		}
	}
	if got := newLines([]string{"a", "  b", "c"}, []string{"c", "b", "a", "a", "d"}); got != 2 {
		t.Errorf("%d new lines, want the second a and d", got)
	}
}

// portRepo has a file of a port that is still to be written, and its test.
func portRepo(t *testing.T) string {
	return newRepo(t, map[string]string{
		"src/port.rs":   "//! The port.\n//! Not written yet.\nuse std::fmt;\n\npub fn first(x: u32) -> u32 {\n    todo!()\n}\n\npub fn second(x: u32) -> u32 {\n    todo!()\n}\n",
		"tests/port.rs": "fn numbers() {}\n",
	})
}

const (
	portBrief = "Finish `src/port.rs`."
	portCheck = `grep -q finished src/port.rs || { echo "thread 'numbers' panicked at src/port.rs:6:5: not yet implemented"; exit 101; }`
)

// header is an edit of the comments and the imports alone.
func header() step {
	return use("edit_file", "path", "src/port.rs", "old_text", "//! Not written yet.\nuse std::fmt;\n", "new_text", "//! Written.\nuse std::fmt::{self, Write};\nuse std::io;\n")
}

// body writes the first function, over n lines.
func body(n int) step {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "    let v%d = x + %d;\n", i, i)
	}
	return use("edit_file", "path", "src/port.rs", "old_text", "pub fn first(x: u32) -> u32 {\n    todo!()\n", "new_text", "pub fn first(x: u32) -> u32 {\n"+b.String())
}

func TestEditJobTrivialEditIsNoFirstVersion(t *testing.T) {
	t.Parallel()
	job := Job{Repo: portRepo(t), Brief: portBrief, Check: portCheck, DraftRequests: 4}
	finish := use("edit_file", "path", "src/port.rs", "old_text", "    todo!()\n", "new_text", "    x // finished\n")
	res, e := runSteps(t, job,
		use("read_file", "path", "src/port.rs"), look(), header(), use("run_tests"), // told after these
		look(), look(), look(), look(), // and after these
		body(12), look(), look(), look(), look(), // 9 is the first version
		finish, use("run_tests"))
	wantStatus(t, res, StatusPass)
	const rest = ", then run the tests and read the difference. The expected values in the tests are correct. Still to be written: todo!() in src/port.rs (2 places)."
	for n, want := range map[int]string{
		5: "You have made 4 requests, and your changes so far hold no new code. Write a first version now" + rest,
		9: "You have made 8 requests, and your changes so far hold no new code. Write a first version now" + rest,
	} {
		if got := e.last(n); !strings.HasSuffix(got, "\n\n"+want) {
			t.Errorf("before request %d: %q", n, got)
		}
	}
	// From the first version on, the count is that of the requests since the last change.
	contains(t, e.last(14), "You have made 4 requests since your last change to a file. Make the next change now", "Still to be written: todo!() in src/port.rs (1 place).")
	if res.FirstVersionAt != 9 || res.DraftNudges != 3 {
		t.Errorf("the first version: %s", res.Line())
	}

	// A change of a few lines is not enough by itself, but the run of the tests on it is.
	res, e = runSteps(t, job, use("read_file", "path", "src/port.rs"), look(), body(3), look(), look(), use("run_tests"), look(), look(), finish, use("run_tests"))
	wantStatus(t, res, StatusPass)
	contains(t, e.last(5), "You have made 4 requests, and your changes so far hold 3 lines of new code. If that is the whole change, run the tests now. If not, write a first version of the rest now")
	if res.FirstVersionAt != 6 {
		t.Errorf("the first version: %s", res.Line())
	}
}

// A task whose right answer is two lines is never nagged about its size, also when the reminder
// was given before, and ends as soon as its tests pass.
func TestEditJobSmallFixIsNotNagged(t *testing.T) {
	t.Parallel()
	for before, nudges := range map[int]int{3: 0, 4: 1, 9: 1} {
		job := Job{Repo: answerRepo(t), Check: answerCheck, DraftRequests: 4}
		if before == 9 {
			job.DraftRequests = 9
		}
		res, e := runSteps(t, job, append(repeat(look(), before), fix(), use("run_tests"))...)
		wantStatus(t, res, StatusPass)
		if got := e.last(before + 2); strings.Contains(got, "You have made") || strings.Contains(got, staleText) {
			t.Errorf("after the fix: %q", got)
		}
		if e.count() != before+2 || res.DraftNudges != nudges || res.StaleReminders != 0 || res.FirstVersionAt != before+2 {
			t.Errorf("%d requests: %s", e.count(), res.Line())
		}
	}
}

func TestEditJobSteps(t *testing.T) {
	t.Parallel()
	system := func(steps string, first int) (string, Result) {
		long := look()
		long.tokens = StepTokens + 1
		exact := look()
		exact.tokens = StepTokens
		res, e := runSteps(t, Job{Repo: answerRepo(t), Check: answerCheck, Steps: steps, FirstReplyTokens: first}, long, exact, fix(), use("run_tests"))
		wantStatus(t, res, StatusPass)
		return e.requests[0][0].Content, res
	}
	off, res := system("", 0)
	if res.LargestReply != StepTokens+1 || res.LongReplies != 1 {
		t.Errorf("largest and long replies: %s", res.Line())
	}
	if same, _ := system(StepsOff, 0); same != off || strings.Contains(off, "small steps") {
		t.Errorf("the prompt with the steps off:\n%s", same)
	}
	for first, number := range map[int]string{0: "4,000", 6000: "4,000", 2500: "2,500", 800: "800"} {
		on, _ := system(StepsSmall, first)
		text := fmt.Sprintf(stepsText, number)
		if !strings.Contains(on, text+"The task:\n") || strings.Replace(on, text, "", 1) != off {
			t.Errorf("the prompt with the steps on and %d:\n%s", first, on)
		}
	}
	res, _ = runSteps(t, Job{Repo: answerRepo(t), Check: answerCheck, Steps: "large"})
	wantStatus(t, res, StatusError)
	contains(t, res.Error, "--steps is small or off")
}
