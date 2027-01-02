package work

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"modelpuddle.com/puddle/internal/compaction"
)

// A real job replayed: forty minutes in which a model read, thought and never changed a file,
// with fourteen compactions. The order of its replies, their tokens, the bytes of their
// thinking, what they read and the sizes of those files are the recorded ones; every text is
// made up. The replay shows what the harness does with such a job. It cannot show what a model
// would do with a better one: the replies are fixed.

// replayRate is the recorded job's tokens for each byte.
const replayRate = 0.342

// replayFiles are the files of the job: how many bytes read_file gives for each.
var replayFiles = map[string]int{
	"src/sim/cooldown.rs": 14108, "src/sim/event.rs": 14661, "src/sim/engine.rs": 4093, "src/util/timespan.rs": 6160, "src/sim/mod.rs": 107,
	"cpp/sim/cooldown.hpp": 5036, "cpp/sim/cooldown.cpp": 21436, "cpp/sim/event.cpp": 2248, "cpp/sim/event.hpp": 7804,
	"tests/charges.rs": 18832, "tests/expected/charges.txt": 7444, "tests/common/mod.rs": 3548, "Cargo.toml": 200,
}

// replayFile makes a file whose lines read_file shows with about 33 bytes each.
func replayFile(path string, size int) string {
	var b strings.Builder
	base := path[strings.LastIndex(path, "/")+1:]
	for n, shown := 1, 0; shown < size; n++ {
		line := fmt.Sprintf("row %d %s k%d ", n, base, n%6)
		line += strings.Repeat("-", max(1, 29-len(line)-len(fmt.Sprint(n))))
		shown += len(fmt.Sprint(n)) + 3 + len(line)
		b.WriteString(line + "\n")
	}
	return b.String()
}

const (
	replayTarget = "src/sim/cooldown.rs" // the file the job is about, which the model never changed
	replayModel  = "cpp/sim/cooldown.cpp"
	replayBrief  = `Finish the port of the cooldowns in ` + "`src/sim/cooldown.rs`" + `. The specification is ` + "`cpp/sim/cooldown.hpp` and `cooldown.cpp`" + `.

Write every function that is still empty, keep the order of the events, and use the operators of the time type. Do not change the tests, the specification or any other file.`
	replayCheck = `i=0; while [ $i -lt 40 ]; do i=$((i+1)); echo "test $i of tests/charges.rs failed at src/sim/cooldown.rs: not written yet"; done; grep -q written src/sim/cooldown.rs`
)

// reply is a recorded reply: its tokens, the bytes of its thinking and its calls.
func reply(tokens, thinking int, calls ...step) step {
	s := step{tokens: tokens, calls: calls}
	if thinking > 0 {
		var b strings.Builder
		for n := 0; b.Len() < thinking; n++ {
			// Numbers all over: a text that says the same again and again counts as a loop.
			fmt.Fprintf(&b, "Thought %d of %d leads to %d and that to %d.\n", n, 3*n, 5*n, 7*n)
		}
		s.thinking = b.String()[:thinking]
	}
	return s
}

func readAll(path string) step { return use("read_file", "path", path) }

func readPart(from, to int) step {
	return use("read_file", "path", replayModel, "start_line", from, "end_line", to)
}

func find(text, path string) step { return use("search", "text", text, "path", path) }

// replaySteps are the recorded replies without the summaries, and at the end the change that
// the model never made, so that the job ends. Each long reply ends with its own decision.
func replaySteps() []step {
	const event, engine, timespan, mod = "src/sim/event.rs", "src/sim/engine.rs", "src/util/timespan.rs", "src/sim/mod.rs"
	const hpp, eventCpp, eventHpp = "cpp/sim/cooldown.hpp", "cpp/sim/event.cpp", "cpp/sim/event.hpp"
	const charges, expected, common = "tests/charges.rs", "tests/expected/charges.txt", "tests/common/mod.rs"
	none := find("no such text", ".")
	target, model := readAll(replayTarget), readAll(replayModel)
	steps := []step{
		reply(59, 0, target, readAll(hpp)),
		reply(30, 0, model),
		reply(44, 0, readPart(617, 9999)),
		reply(76, 65, readAll(event), readAll(timespan)),
		reply(78, 88, readAll(charges), readAll(engine)),
		reply(325, 1173, readAll(expected)),
		reply(22198, 66066, none, none), // compaction 1 of the recorded job came after this
		reply(117, 0, target, readAll(event)),
		reply(80, 0, model, readAll(timespan)), // 2
		reply(149, 0, target, readAll(event)),
		reply(150, 0, readPart(617, 654), readAll(engine)),
		reply(138, 0, readAll(charges), readAll(common)),
		reply(19435, 56612, readAll(hpp), find("row 10", hpp)), // the reminder, and 3
		reply(98, 0, target, readAll(event)),
		reply(99, 0, model), // 4
		reply(73, 0, readPart(617, 9999), target),
		reply(126, 0, readAll(charges)),
		reply(349, 1057, readAll(timespan)),
		reply(70, 0, readAll(expected)),
		reply(12537, 38774, readAll(eventCpp), readAll(eventHpp)), // 5
		reply(6897, 19771, readPart(1, 120)),
		reply(66, 0, readPart(120, 330)),
		reply(4579, 12314, readPart(330, 617)), // 6
		reply(160, 0, target, readAll(event)),
		reply(155, 0, readPart(1, 330)),
		reply(105, 0, readPart(617, 9999), readAll(hpp)),
		reply(182, 0, readAll(charges), readAll(timespan)),
		reply(70, 0, readAll(engine), readAll(expected)),
		// This one filled the window and was dropped, so what it asked for is not known. With
		// room for it, it asks for what the next one did.
		reply(16415, 48000, target, readAll(event)), // 7
		reply(148, 0, target, readAll(event)),
		reply(205, 0, readPart(1, 180)),
		reply(58, 0, readPart(180, 420)),
		reply(58, 0, readPart(420, 617)),
		reply(113, 0, readAll(common), readAll(mod)),
		reply(191, 0, find("k3", "src"), none),
		reply(9264, 28639, find("row 10", event), find("row 20", eventHpp)), // 8
		reply(330, 1008, readAll(eventCpp), readAll(eventHpp)),
		reply(255, 720, target),
		reply(6214, 22104, readAll(timespan), readPart(617, 9999), readAll(hpp)), // 9
		reply(140, 0, readAll(event), readAll(engine)),
		reply(107, 0, readPart(1, 300)),
		reply(58, 0, readPart(300, 617)),
		reply(633, 2513, readAll(charges)),
		reply(51, 0, readAll(expected)), // 10
		reply(138, 0, target, readAll(event)),
		reply(211, 0, readPart(1, 300), readAll(timespan)),
		reply(107, 0, readPart(617, 9999)),
		reply(14933, 42165, readAll(eventCpp), readAll(eventHpp)), // 11
		reply(299, 1049, target),
		reply(107, 0, readPart(1, 340)),
		reply(111, 0, readPart(340, 616)), // 12
		reply(151, 0, readAll(event), readAll(engine)),
		reply(99, 0, readPart(1, 340)),
		reply(44, 0, readPart(616, 9999)),
		reply(56, 0, readAll(charges)),
		reply(36, 0, readAll(expected)),
		reply(9865, 41708, readAll(common)), // 13
		reply(138, 0, target),
		reply(109, 0, readAll(event), readAll(timespan)),
		reply(74, 0, model), // 14
		reply(175, 0, target, readPart(560, 9999)),
		reply(299, 0, readPart(1, 330)),
		reply(110, 0, readAll(charges)),
		reply(113, 0, readAll(expected)),
	}
	for i := range steps {
		if s := &steps[i]; s.tokens >= 4000 {
			s.thinking += "\n" + replayDecision(i) + " Now let me write the code."
		}
	}
	return append(steps, use("edit_file", "path", replayTarget, "old_text", "row 1 cooldown.rs", "new_text", "written"), use("run_tests"))
}

func replayDecision(i int) string {
	return fmt.Sprintf("Decision %d: start() cancels the event before it makes a new one.", i)
}

// TestEditJobReplay uses nothing that only the fixed code has, so that it runs on the code
// before it too, for the numbers to compare.
func TestEditJobReplay(t *testing.T) {
	t.Parallel()
	summaries := map[string]func(asked string) step{
		// As long as asked: 400 words, or the usual length of the recorded ones.
		"summaries as asked": func(asked string) step {
			if strings.Contains(asked, "at most 400 words") {
				return reply(900, 0)
			}
			return reply(3700, 0)
		},
		// Or a model that always writes until it is cut, at the limit of the request.
		"summaries at the limit": func(asked string) step {
			s := reply(8192, 0)
			if strings.Contains(asked, "at most 400 words") {
				s = reply(4096, 0)
			}
			s.done = "length"
			return s
		},
	}
	for name, answer := range summaries {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{}
			for path, size := range replayFiles {
				files[path] = replayFile(path, size)
			}
			steps := replaySteps()
			e := &scripted{t: t, steps: steps, realCounts: true, rate: replayRate, answer: func(asked string) step {
				s := answer(asked)
				for n := 0; len(s.content) < int(float64(s.tokens)/replayRate); n++ {
					s.content += fmt.Sprintf("- Finding %d: the function to write next and what it must do.\n", n)
				}
				return s
			}}
			res := runEngine(t, context.Background(), Job{Repo: newRepo(t, files), Check: replayCheck, Brief: replayBrief, Protect: []string{"cpp", "tests", "Cargo.toml"}}, e)
			wantStatus(t, res, StatusPass)
			s, _ := trace(t, res)
			change := len(steps) - 2 // the request answered with the first change
			compactions, toldAt, sum, really, most := 0, 0, 0, 0, 0
			for i, request := range e.requests[:change+1] {
				var all strings.Builder
				for _, m := range request {
					all.WriteString(m.Thinking + m.Content)
				}
				const told = "without changing a file. Write a first version now"
				last := request[len(request)-1].Content
				if toldAt == 0 && strings.Contains(last, told) {
					toldAt = i + 1
				}
				if toldAt > 0 && !strings.Contains(all.String(), told) {
					t.Errorf("request %d: the reminder of request %d is gone", i+1, toldAt)
				}
				if !strings.HasPrefix(last, againIntro) || compactions == len(s.Compactions) {
					continue
				}
				c := s.Compactions[compactions]
				compactions++
				size := compaction.TokensFor(compaction.MessagesBytes(request), replayRate) + 1100 // and the tools
				sum, really, most = sum+c.TokensAfter, really+size, max(most, size)
				var given []string
				for path := range replayFiles {
					if strings.Contains(last, "=== "+path+" ===\n") {
						given = append(given, path)
					}
				}
				t.Logf("compaction %d before request %d (%s, %s): from %d to %d tokens (really %d); given %v", compactions, i+1, c.Trigger, c.Step, c.TokensBefore, c.TokensAfter, size, given)
				if off := c.TokensAfter - size; off < -size/10 || off > size/10 {
					t.Errorf("compaction %d: estimated %d tokens, but it is %d", compactions, c.TokensAfter, size)
				}
				if !strings.Contains(last, "=== "+replayTarget+" ===\n1: row 1 cooldown.rs") {
					t.Errorf("compaction %d: the file to change is not given back", compactions)
				}
				for j := i - 1; j >= 0; j-- {
					if steps[j].tokens >= 4000 {
						// A reply that the window cut never came to its decision: its last words count.
						end := strings.TrimSpace(*e.thoughts[j])
						if !strings.Contains(all.String(), end[len(end)-60:]) {
							t.Errorf("compaction %d: the end of reply %d is gone", compactions, j+1)
						}
						break
					}
				}
			}
			if compactions != len(s.Compactions) || toldAt == 0 || compactions == 0 {
				t.Fatalf("saw %d of %d compactions, told at request %d", compactions, len(s.Compactions), toldAt)
			}
			t.Logf("REPLAY %s: %d compactions in %d requests, after one %d tokens on average (estimated %d), at most %d; the recorded job made 14", name, compactions, change, really/compactions, sum/compactions, most)
			if compactions > replayMost || most > restartMost {
				t.Errorf("%d compactions, %d tokens after one at most", compactions, most)
			}
		})
	}
}

// The limits of the replay. The code before made 13 and 14 compactions of it. Most of what is
// left comes from the replies themselves: they are as long as the recorded ones and read the
// same files again, also those that were just given back.
const (
	replayMost  = 11    // compactions
	restartMost = 30000 // tokens after one
)
