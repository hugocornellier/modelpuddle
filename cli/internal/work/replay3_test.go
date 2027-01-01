package work

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"modelpuddle.com/puddle/internal/compaction"
)

// Two more real jobs replayed, as in replay_test.go: the order of the replies, their tokens, the
// bytes of their thinking, what they read and wrote and the sizes of the files are the recorded
// ones, every text is made up, and the replies are fixed. Nothing here needs the fixed code, so
// that the same file runs on the code before it, for the numbers to compare.

// recorded is such a job.
type recorded struct {
	files        map[string]string
	brief, check string
	target, test string   // the file to change, and the test file the check runs
	given        []string // the files whose way back is reported
	steps        []step
	summaries    []step // the answers to the summary requests, in their order
	first        int    // the step that wrote the first version
}

// rows makes n lines that read_file shows with about size bytes, each made by line from its number.
func rows(size, n int, line func(i int) string) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		text := line(i)
		text += " " + strings.Repeat("-", max(1, size/n-len(text)-len(fmt.Sprint(i))-4))
		b.WriteString(text + "\n")
	}
	return b.String()
}

func plainRows(name string) func(int) string {
	return func(i int) string { return fmt.Sprintf("row %d %s", i, name) }
}

// testRows are those of a test file, with a test every 25 lines.
func testRows(i int) string {
	if i%25 == 0 {
		return fmt.Sprintf("fn case_number_%d() { //", i)
	}
	return fmt.Sprintf("    check(%d); //", i)
}

func codeRows(i int) string { return fmt.Sprintf("    let v%d = take(%d); //", i, i) }

func readLines(path string, from, to int) step {
	return use("read_file", "path", path, "start_line", from, "end_line", to)
}

// edits changes one line for each number, as the recorded small edits did.
func edits(path string, lines ...int) []step {
	var all []step
	for _, n := range lines {
		all = append(all, use("edit_file", "path", path, "old_text", fmt.Sprintf("let v%d = take(%d);", n, n), "new_text", fmt.Sprintf("let v%d = give(%d);\n    let w%d = v%d.max(1);", n, n, n, n)))
	}
	return all
}

// failing is a check that fails with size bytes of output, until the file holds the word.
func failing(target, test string, size int) string {
	return fmt.Sprintf(`if grep -q finished %s; then echo "test result: ok"; else i=0; while [ $i -lt %d ]; do i=$((i+1)); echo "test case_number_$((i*25)) ... FAILED"; echo "thread 'case_number_$((i*25))' panicked at %s:$((i*25+3)):5: not the expected value"; done; exit 101; fi`, target, size/130, test)
}

func finish(path string, n int) step {
	return use("edit_file", "path", path, "old_text", fmt.Sprintf("let v%d = take(%d);", n, n), "new_text", "let finished = true;")
}

// optionsJob is the job in which the first edit changed only the header of the file. The design
// of the whole port was lost in the compaction right after it, and was made twice more.
func optionsJob() recorded {
	const target, test = "src/sim/option.rs", "tests/options.rs"
	const hpp, cpp = "cpp/sim/option.hpp", "cpp/sim/option.cpp"
	const utilCpp, utilHpp = "cpp/util/util.cpp", "cpp/util/util.hpp"
	const timespan, lib, mod = "src/util/timespan.rs", "src/lib.rs", "src/sim/mod.rs"
	const expected, common = "tests/expected/options.txt", "tests/common/mod.rs"
	header := "//! The options of a simulation: how they are named, read and printed.\n//!\n//! The specification is the class in the two files of the original program.\n//! Nothing of it is written yet, only the names that the tests use.\n\nuse std::collections::BTreeMap;\nuse std::fmt;\nuse crate::util::timespan::Timespan;\n"
	edited := "//! The options of a simulation: how they are named, read and printed.\n//!\n//! A port of the class in the two files of the original program.\n\nuse std::collections::{BTreeMap, HashMap};\nuse std::fmt::{self, Write};\nuse crate::util::timespan::{self, Timespan};\n"
	stub := header + rows(5300, 188, func(i int) string {
		switch i % 19 {
		case 1:
			return fmt.Sprintf("pub fn part_%d() { //", i)
		case 2:
			return "    todo!() //"
		case 3:
			return "} //"
		}
		return fmt.Sprintf("// part %d", i)
	})
	j := recorded{
		files: map[string]string{
			target: stub, test: rows(16521, 308, testRows), hpp: rows(5445, 160, plainRows("option.hpp")), cpp: rows(23800, 800, plainRows("option.cpp")),
			utilCpp: rows(3641, 110, plainRows("util.cpp")), utilHpp: rows(1782, 55, plainRows("util.hpp")),
			timespan: rows(6160, 190, plainRows("timespan.rs")), lib: rows(423, 12, plainRows("lib.rs")), mod: rows(68, 3, plainRows("mod.rs")),
			expected: rows(6317, 190, plainRows("options.txt")), common: rows(3548, 110, plainRows("common")), "Cargo.toml": "[package]\n",
		},
		brief:  "Finish the port of the options in `" + target + "`. The specification is `" + cpp + "` and `option.hpp`.\n\nWrite every function that is still empty. Do not change the tests, the specification or any other file.",
		check:  ": cargo test --test options; " + failing(target, test, 2000),
		target: target, test: test,
		given: []string{target, test, hpp, cpp, utilCpp, utilHpp, timespan, lib, mod, expected, common},
		summaries: []step{
			{tokens: 4096, done: "length", thinking: strings.Repeat("The summary must hold the design. ", 200), content: findings(2433)},
			reply(51, 0, readAll(cpp)), // it went on with its work in place of a summary
			{tokens: 4096, done: "length", thinking: reply(4096, 12000).thinking},
		},
	}
	j.steps = []step{
		reply(68, 30, readAll(hpp), readAll(cpp)),
		reply(71, 0, readLines(cpp, 674, 9999), readAll(utilCpp)),
		reply(83, 96, readAll(target), readAll(test)),
		reply(129, 178, readAll(expected), readAll(common), readAll(utilHpp)),
		reply(10874, 34538, readAll(timespan), readAll(lib), readAll(mod)),
		// This one filled the window and was dropped. With room for it, it asks for what the next did.
		reply(27726, 86000, readLines(cpp, 1, 673), readAll(utilCpp)),
		reply(168, 354, readLines(cpp, 1, 673), readAll(utilCpp)),
		reply(20868, 66022, use("edit_file", "path", target, "old_text", header, "new_text", edited)),
		reply(213, 505, readAll(test), readLines(timespan, 1, 120)),
		reply(19845, 64838, use("delete_file", "path", target)),
		reply(8018, 0, use("edit_file", "path", target, "old_text", "", "new_text", rows(33000, 887, codeRows))),
		reply(241, 677, readLines(target, 546, 887)),
		reply(85, 243, use("run_tests")),
		reply(3395, 4893, edits(target, 20, 60, 100, 140, 180, 220, 260, 300, 340, 380, 420, 460, 500)...),
		reply(181, 228, edits(target, 540)...),
		reply(15, 0, use("run_tests")),
		reply(485, 1386, readLines(cpp, 1, 260), readLines(test, 140, 320)),
		reply(111, 209, readLines(cpp, 260, 673)),
		reply(2904, 7803, edits(target, 580)[0], finish(target, 620)),
		reply(112, 269, use("run_tests")),
	}
	j.first = 10
	return j
}

// stringsJob is the job whose only summary said that nothing was changed yet, after the whole
// file had been written.
func stringsJob() recorded {
	const target, test = "src/util/strings.rs", "tests/strings.rs"
	const cpp, hpp = "cpp/util/util.cpp", "cpp/util/util.hpp"
	const lib, mod = "src/lib.rs", "src/util/mod.rs"
	const expected, common = "tests/expected/strings.txt", "tests/common/mod.rs"
	rest := rows(3000, 115, func(i int) string {
		if i%12 == 2 {
			return "    todo!() //"
		}
		return fmt.Sprintf("// part %d", i)
	})
	j := recorded{
		files: map[string]string{
			target: "//! Text helpers.\n\nuse std::fmt;\n\n" + rest, test: rows(6054, 207, testRows), cpp: rows(14802, 481, plainRows("util.cpp")), hpp: rows(3615, 110, plainRows("util.hpp")),
			lib: rows(423, 12, plainRows("lib.rs")), mod: rows(90, 3, plainRows("mod.rs")), expected: rows(8317, 178, plainRows("strings.txt")), common: rows(3548, 110, plainRows("common")), "Cargo.toml": "[package]\n",
		},
		brief:  "Finish the port of the text helpers in `" + target + "`. The specification is `" + cpp + "` and `util.hpp`.\n\nWrite every function that is still empty. Do not change the tests, the specification or any other file.",
		check:  ": cargo test --test strings; " + failing(target, test, 1000),
		target: target, test: test,
		given:     []string{target, test, cpp, hpp, lib, mod, expected, common},
		summaries: []step{{tokens: 1147, content: "Nothing changed yet.\n" + findings(3000)}},
	}
	j.steps = []step{
		reply(62, 21, readAll(target), readAll(hpp)),
		reply(28, 0, readAll(cpp)),
		reply(73, 68, readAll(test), readAll(common)),
		reply(30, 0, readAll(expected)),
		reply(3733, 12452, readLines(cpp, 126, 160), use("list_files", "path", "cpp")),
		reply(21596, 68412, readAll(mod), readAll(lib)),
		reply(6230, 0, use("edit_file", "path", target, "old_text", rest, "new_text", rows(18300, 535, codeRows))),
		reply(2271, 7372, readLines(target, 1, 60)),
		reply(110, 361, use("run_tests")),
		reply(309, 129, edits(target, 40)...),
		reply(651, 0, edits(target, 80)...),
		reply(305, 847, readLines(target, 92, 140)),
		reply(586, 0, edits(target, 120)...),
		reply(298, 0, edits(target, 130)...),
		reply(77, 251, use("run_tests")),
		reply(824, 2368, readLines(target, 150, 185)),
		reply(477, 1547, readLines(test, 55, 100)),
		reply(700, 2412, find("row 40", expected)),
		reply(410, 1182, readLines(expected, 33, 50)),
		reply(1026, 3156, readLines(target, 136, 175)),
		reply(823, 2641, readAll(common)),
		reply(2924, 8045, edits(target, 160)...),
		reply(304, 0, edits(target, 170)...),
		reply(15, 0, use("run_tests")),
		reply(584, 1376, edits(target, 200)...),
		reply(86, 256, use("run_tests")),
		reply(698, 2020, edits(target, 240)...),
		reply(238, 0, finish(target, 260)),
		reply(15, 0, use("run_tests")),
	}
	j.first = 6
	return j
}

func findings(size int) string {
	var b strings.Builder
	for n := 0; b.Len() < size; n++ {
		fmt.Fprintf(&b, "- Finding %d: function %d has to come before function %d.\n", n, 3*n, 5*n)
	}
	return b.String()
}

func TestEditJobReplayFirstVersions(t *testing.T) {
	t.Parallel()
	for name, make := range map[string]func() recorded{"options": optionsJob, "strings": stringsJob} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			j := make()
			for i := range j.steps {
				if s := &j.steps[i]; s.tokens >= 4000 && s.thinking != "" {
					s.thinking += "\n" + replayDecision(i) + " Now let me write the code."
				}
			}
			asks := 0
			e := &scripted{t: t, steps: j.steps, realCounts: true, rate: replayRate, answer: func(string) step {
				asks++
				if asks > len(j.summaries) {
					return step{tokens: 900, content: findings(2600)}
				}
				return j.summaries[asks-1]
			}}
			res := runEngine(t, context.Background(), Job{Repo: newRepo(t, j.files), Check: j.check, Brief: j.brief, Protect: []string{"cpp", "tests", "Cargo.toml"}}, e)
			wantStatus(t, res, StatusPass)
			if e.count() != len(j.steps) {
				t.Errorf("%d requests for %d replies", e.count(), len(j.steps))
			}
			s, _ := trace(t, res)
			const told = "Write a first version now"
			seen, toldAt := 0, 0
			for i, request := range e.requests {
				last := request[len(request)-1].Content
				if toldAt == 0 && strings.Contains(last, told) {
					toldAt = i + 1
					t.Logf("REPLAY %s: first told to write before request %d; the first version is reply %d", name, toldAt, j.first+1)
				}
				if !strings.HasPrefix(last, againIntro) || seen == len(s.Compactions) {
					continue
				}
				c := s.Compactions[seen]
				seen++
				// The templates of this family of models leave out the thinking before the last user
				// message, which this is. So only what stands in a text reaches the model.
				all := text(request)
				var given, left []string
				for _, path := range j.given {
					if strings.Contains(last, "=== "+path+" ===\n") {
						given = append(given, path)
					} else {
						left = append(left, path)
					}
				}
				design := "none yet"
				for k := i - 1; k >= 0; k-- {
					if k < len(j.steps) && strings.Contains(j.steps[k].thinking, "Now let me write the code.") {
						end := strings.TrimSpace(*e.thoughts[k])
						design = fmt.Sprintf("of reply %d kept: %v", k+1, strings.Contains(all, end[len(end)-60:]))
						break
					}
				}
				size := compaction.TokensFor(compaction.MessagesBytes(request), replayRate) + 1100 // and the tools
				t.Logf("REPLAY %s: compaction %d before request %d (%s, %s): %d to %d tokens (really %d); reminder: %v; conclusion %s; given %v; left out %v", name, seen, i+1, c.Trigger, c.Step, c.TokensBefore, c.TokensAfter, size, strings.Contains(last, told), design, given, left)
				if !slices.Contains(given, j.target) && i != j.first || !slices.Contains(given, j.test) {
					t.Errorf("compaction %d: the target or the visible test is not given back", seen)
				}
				if toldAt > 0 && i <= j.first && (!strings.Contains(last, told) || strings.HasSuffix(design, "false")) {
					t.Errorf("compaction %d: the reminder or the design is gone before there is a first version", seen)
				}
				if i > j.first {
					lines := strings.Index(last, "\nFiles you changed so far: "+j.target+" (")
					if lines < 0 || !strings.Contains(last[lines:], " new or changed)\nThe tests (") {
						t.Errorf("compaction %d: no record of the change", seen)
					}
				}
			}
			t.Logf("REPLAY %s: %d compactions in %d requests, %d summary requests", name, seen, e.count(), asks)
			if seen != len(s.Compactions) || seen == 0 {
				t.Errorf("saw %d of %d compactions", seen, len(s.Compactions))
			}
		})
	}
}
