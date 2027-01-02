package work

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ollama/ollama/api"
	"modelpuddle.com/puddle/internal/compaction"
	"modelpuddle.com/puddle/internal/harness"
)

// Context compaction in an edit job. It follows the benchmark's summary-first compaction
// (harness 0.3.4-dev on, internal/agent/refresh.go), with its rules and the same shared code
// (internal/compaction), not the chat's (compact.go):
//
//  1. summarize: the model is asked for a summary while the tool results are still whole.
//     Only when that request does not fit are the oldest results stubbed first. NoSummary
//     leaves this step out.
//  2. elide, elide_all: when there is no summary to trust, old tool results are stubbed.
//  3. Then one message gives the task again, what the harness knows for sure (the files changed
//     so far and the runs of the check), the current contents of the files the model most likely
//     needs, and the last output of the check.
//
// These things differ from the benchmark, each because of what a real edit job did:
//
//   - A summary is not used when most of what it would be made from is stubs, or when it holds
//     tool calls: such a summary was invented. One that was cut is used up to its last full line.
//   - The summary is short, and the conversation restarts at about a third of the window instead
//     of two thirds: a job that only read compacted fourteen times in forty minutes.
//   - Files come back by how much they are needed, not the latest first: the file to change, read
//     first after each compaction, was left out twelve times. The visible tests come right
//     after the changed files: they were left out four times in five and read again each time.
//   - The harness's record outranks the summary: one said "Nothing changed yet" after the whole
//     file had been written.
//   - The summary request offers the tools, though it asks for no call: without them the engine
//     reads the whole prompt again, which took 14 to 65 seconds each time.
//   - The end of a long reply is carried over until the model changes a file, in place of its
//     whole thinking, and the compaction right after such a reply waits while there is room.
//   - The reminder to write a first version, or to run the tests, is given again: it went with
//     the tool result it was attached to.
//   - The record ends with what is finished: the edits that are in the files and the tests that
//     passed in the last run, so that the model does not do them again.
//   - The threshold can be set (CompactAt), and with FitReply a reply that needs more than the room
//     left is dropped and asked for again after a compaction.
//   - A job has no limit on its compactions.

// The numbers of an edit job's compaction. Percentages are of the window.
const (
	restartTarget  = 30 // old tool output is dropped until the conversation is this small
	restartCeiling = 40 // files that are not changed or named to be changed fill it up to here

	summaryReply = 4096 // the most tokens of a summary
	summaryLeast = 200  // the fewest bytes of a cut summary that is still used

	longReply     = 4000 // tokens that make a reply long
	longReplyEnd  = 4000 // the bytes of it that are carried over, and of any thinking that stays
	longReplyRoom = 8192 // tokens that must be free for the compaction after it to wait

	compactGap = 15 // percent between the threshold and the most that files given again fill

	finishedFiles = 20   // files named as finished
	finishedTests = 30   // tests named as finished
	finishedBytes = 1500 // and the most bytes of their names
)

// summaryPrompt asks for the summary. What the message after the compaction says anyway is
// left out of it. What the reply must not hold comes last: of the first five asked for in
// 400 words, two held the model's next tool call instead and two reached the limit.
const summaryPrompt = "The conversation is close to filling the context window, so its older part will be replaced by your summary, and you will go on from that summary. Write at most 400 words. Do not repeat the task and do not copy code: you get the task, the list of the files you changed, the files you need most, and the last test output again. Write the most important first, with exact names and values:\n1. What to do next, and how.\n2. What you found out: files, functions, causes, decisions.\n3. Which parts of the change are written, and which are still missing.\n4. What you tried that did not work.\nAnswer now with the summary as plain text and nothing else. Do not plan or think further first. Do not call a tool: a reply with a tool call is thrown away."

// jobCompaction is the benchmark's compaction rules with an edit job's numbers. at is the job's
// threshold, 0 for the benchmark's. With a lower one the files given again fill less of the
// window, or the conversation would be over the threshold right after a compaction.
func jobCompaction(rules harness.CompactionRules, at int) *harness.CompactionRules {
	if at > 0 {
		rules.ThresholdPercent = at
		rules.RefreshCeilingPercent = min(rules.RefreshCeilingPercent, at-compactGap)
	}
	rules.TargetPercent = restartTarget
	rules.SummaryPrompt, rules.SummaryReplyCap = summaryPrompt, summaryReply
	return &rules
}

// againIntro opens the message that follows a compaction. Only the latest one is kept.
const againIntro = "Older parts of this conversation were removed to save context. This is what you need to go on."

// memory is what a job keeps of the model's tool calls, whatever a compaction removes.
type memory struct {
	seq     int
	edited  map[string]int            // by path: when it was last changed
	deleted map[string]bool           // the changed files that are gone
	read    map[string]int            // by path: when it was last read
	reads   map[string]int            // and how often
	calls   map[string]string         // by the id of a read_file call: its path
	last    map[string]map[string]any // by path: the arguments of its last read_file call
	lastID  map[string]string         // and the call's id
}

// note records a tool call that worked.
func (m *memory) note(name, path, id string, args map[string]any, changed bool) {
	if m.edited == nil {
		*m = memory{edited: map[string]int{}, deleted: map[string]bool{}, read: map[string]int{}, reads: map[string]int{}, calls: map[string]string{}, last: map[string]map[string]any{}, lastID: map[string]string{}}
	}
	m.seq++
	switch {
	case changed:
		m.edited[path], m.deleted[path] = m.seq, name == "delete_file"
	case name == "read_file":
		m.read[path], m.calls[id], m.last[path], m.lastID[path] = m.seq, path, args, id
		m.reads[path]++
	}
}

// latest are the keys of m, the latest first.
func latest(m map[string]int) []string {
	var paths []string
	for p := range m {
		paths = append(paths, p)
	}
	slices.SortFunc(paths, func(a, b string) int { return cmp.Compare(m[b], m[a]) })
	return paths
}

// order is the files the model changed or read, the most needed first: those it changed, the
// visible tests, those the brief or --files names (the ones it may change before the protected
// ones), those the last output of the check names, and the rest; within each, the most read and
// then the latest read. named is how many of them come before the protected ones.
func (r *jobRun) order() (paths []string, named int) {
	m := &r.memory
	brief, check := r.Brief+"\n"+strings.Join(r.Files, "\n"), r.last.text(r.CheckLimit)
	paths = latest(m.edited)
	rank := map[string]int{}
	var rest []string
	for p := range m.read {
		if _, ok := m.edited[p]; ok {
			continue
		}
		switch {
		case r.visibleTest(p, check):
			rank[p] = 1
		case names(brief, p) && !r.w.protected.match(p):
			rank[p] = 2
		case names(brief, p):
			rank[p] = 3
		case names(check, p):
			rank[p] = 4
		default:
			rank[p] = 5
		}
		rest = append(rest, p)
	}
	slices.SortFunc(rest, func(a, b string) int {
		return cmp.Or(cmp.Compare(rank[a], rank[b]), cmp.Compare(m.reads[b], m.reads[a]), cmp.Compare(m.read[b], m.read[a]))
	})
	named = len(paths)
	for _, p := range rest {
		if rank[p] <= 2 {
			named++
		}
	}
	return append(paths, rest...), named
}

// names says whether text names the file: by its path, the end of its path or its name alone.
func names(text, file string) bool {
	words := strings.FieldsFunc(text, func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.IsDigit(c) && !strings.ContainsRune("_-+@./", c)
	})
	return slices.ContainsFunc(words, func(word string) bool {
		word = strings.TrimRight(strings.TrimPrefix(word, "./"), ".")
		return word != "" && (strings.HasSuffix("/"+file, "/"+word) || strings.HasSuffix("/"+word, "/"+file))
	})
}

// thought is the end of the model's last long reply since it last changed a file. Such a reply
// is where it decides what to write.
type thought struct {
	end       string // empty when there is none
	thinking  string // the reply's whole thinking, to find it in the conversation
	held      bool   // a compaction waited for it
	compacted bool   // a compaction came after it
}

// remember keeps the end of a long reply.
func (r *jobRun) remember(m api.Message, tokens int) {
	if tokens < longReply {
		return
	}
	r.long = thought{}
	if all := strings.TrimSpace(m.Thinking + "\n\n" + m.Content); all != "" && !repeats(all) {
		r.long = thought{end: endOf(all, longReplyEnd), thinking: m.Thinking}
	}
}

// endOf is the last limit bytes of text or a little less, from the start of a line when there
// is one in their first half.
func endOf(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	text = text[len(text)-limit:]
	if i := strings.IndexByte(text, '\n'); i >= 0 && i < limit/2 {
		return text[i+1:]
	}
	for len(text) > 0 && !utf8.RuneStart(text[0]) {
		text = text[1:]
	}
	return text
}

// repeats says whether text ends in a loop: its last words are there again and again.
func repeats(text string) bool {
	const words = 60
	return len(text) > words && strings.Count(text, text[len(text)-words:]) > 3
}

// maybeCompact compacts before a request when the conversation has reached the threshold. Right
// after a long reply it waits while there is room: the next one may be the change.
func (r *jobRun) maybeCompact(ctx context.Context) error {
	before := r.win.now()
	if r.win.compacted || before*100 < r.rules.Compaction.ThresholdPercent*r.win.numCtx() {
		return nil
	}
	if r.long.end != "" && !r.long.compacted && before+longReplyRoom <= r.win.numCtx() {
		if !r.long.held {
			r.long.held = true
			r.res.CompactionsHeld++
			r.logf("compaction at about %d tokens waits: the last long reply led to no change yet", before)
		}
		return nil
	}
	_, err := r.compact(ctx, "threshold", before, before)
	return err
}

// compact makes one compaction. before is the size that triggered it and base the estimate
// of the messages as they are now. It reports whether there is more room, and an error only
// when the job was stopped.
func (r *jobRun) compact(ctx context.Context, trigger string, before, base int) (bool, error) {
	rules, s := r.rules.Compaction, r.s
	rate := r.win.counts().Rate()
	target := rules.TargetPercent * r.win.numCtx() / 100
	original := slices.Clone(s.Messages)
	est, step := base, "summarize"
	summary, why, err := r.summarize(ctx, rules, rate, &est)
	if err != nil {
		s.Messages = original
		return false, err
	}
	changed := summary != nil || est < base
	if summary == nil {
		step = "elide"
		r.logf("compaction: no summary (%s)", why)
		changed = r.forget(rate, &est) || changed
	}
	changed = r.trimThinking() || changed
	r.recount(rate, &est)
	if summary == nil {
		stubbed, thinking := compaction.Elide(s.Messages, rules, rules.KeepToolResults, target, rate, &est)
		changed = changed || stubbed+thinking > 0
	}
	if est > target {
		to := target
		if summary == nil {
			step, to = "elide_all", 0
		}
		stubbed, thinking := compaction.Elide(s.Messages, rules, 0, to, rate, &est)
		changed = changed || stubbed+thinking > 0
	}
	r.win.compacted = true
	r.same = sameCall{}
	if !changed {
		return false, nil
	}
	if s.History == nil {
		s.History = original
	}
	at := len(s.History)
	if summary != nil {
		s.History = append(s.History, *summary)
	}
	r.forget(rate, &est)
	r.recount(rate, &est)
	given := r.giveAgain(ctx, rules, rate, &est)
	est = max(est, 1)
	r.given, r.long.compacted = len(given.files), true
	record := CompactionRecord{At: at, Time: time.Now().UTC(), Trigger: trigger, Step: step, TokensBefore: before, TokensAfter: est, Given: given.files, LeftOut: given.leftOut}
	if r.long.end != "" {
		record.Conclusion = true
		r.res.ConclusionsCarried++
	}
	switch r.due() {
	case "":
	case staleText:
		record.Reminder = true
		r.res.StaleCarried++
	default:
		record.Reminder = true
		r.res.DraftCarried++
	}
	record.Shortened = given.shortened
	r.res.TestsShortened += len(given.shortened)
	s.Compactions = append(s.Compactions, record)
	r.res.Compactions = append(r.res.Compactions, [4]int{before, est, len(given.files), len(given.leftOut)})
	// The estimate stands in for the next reply's counts, at the same rate.
	s.Context = estimated(est, rate, len(s.Messages))
	r.logf("compaction (%s): from about %d to %d tokens; given again: %s", step, before, est, given.line)
	return true, nil
}

// estimated stands in for a reply's counts: est tokens at this rate for the first n messages.
func estimated(est int, rate float64, n int) *compaction.Counts {
	return &compaction.Counts{Prompt: est, Bytes: max(1, int(float64(est)/rate)), ReplyAt: n}
}

// summarize asks the model for a summary of the conversation between the first message and
// the last replies, and puts it in their place. Without a summary to use it says why.
func (r *jobRun) summarize(ctx context.Context, rules *harness.CompactionRules, rate float64, est *int) (*api.Message, string, error) {
	if r.NoSummary {
		return nil, "turned off", nil
	}
	const head = 1 // the system message and the first message always stay
	ms := r.s.Messages
	tail := compaction.SummaryTail(ms, head, rules.SummaryKeepReplies)
	if tail <= head+1 {
		return nil, "nothing to summarize", nil
	}
	ask := api.Message{Role: "user", Content: rules.SummaryPrompt}
	send := *est - compaction.TokensFor(compaction.NonThinkingBytes(ms[tail:]), rate) + compaction.TokensFor(compaction.MessageBytes(ask), rate)
	was := send
	compaction.StubOldest(ms[head+1:tail], rules, r.win.numCtx()-rules.SummaryReplyCap, rate, &send)
	*est -= was - send
	if send+rules.SummaryReplyCap > r.win.numCtx() {
		return nil, "no room to ask for one", nil
	}
	stubs, whole := 0, 0
	for _, m := range ms[head+1 : tail] {
		switch {
		case m.Role == "user" && strings.HasPrefix(m.Content, againIntro):
			// The files in it took the place of the results that are stubs.
			whole += r.given
		case m.Role != "tool":
		case rules.IsStub(m.Content):
			stubs++
		default:
			whole++
		}
	}
	if stubs > whole {
		return nil, "most tool results are gone already", nil
	}
	req, _, err := r.client.RequestWithCap(append(slices.Clone(ms[:tail]), ask), rules.SummaryReplyCap)
	if err != nil {
		return nil, err.Error(), nil
	}
	req.KeepAlive = keepAlive
	r.requests++
	resp, took, chunks, err := r.client.Chat(ctx, req, nil)
	r.summaries += took
	r.res.SummarySeconds = int(r.summaries.Round(time.Second).Seconds())
	if ctx.Err() != nil {
		r.stopped(ctx, resp, chunks, took, true)
		return nil, "", ctx.Err()
	}
	if err != nil {
		// A failure that is not about the summary shows on the next request.
		return nil, err.Error(), nil
	}
	r.count(resp)
	r.logf("reply %d: %d tokens in %s (summary)", r.requests, resp.EvalCount, took.Round(100*time.Millisecond))
	text, cut := strings.TrimSpace(resp.Message.Content), resp.DoneReason == "length"
	if cut {
		r.res.SummariesCut++
	}
	switch {
	case len(resp.Message.ToolCalls) > 0 || callText.MatchString(text):
		return nil, "it holds tool calls", nil
	case cut:
		if text = usable(text); text == "" {
			return nil, "it was cut", nil
		}
		r.res.SummariesPartlyKept++
		r.logf("compaction: the summary was cut, its first %d bytes are used", len(text))
		text += "\n(The summary was cut here.)"
	case text == "":
		return nil, "it was empty", nil
	}
	carrier := api.Message{Role: "user", Content: rules.SummaryIntro + text}
	*est += compaction.TokensFor(compaction.MessageBytes(carrier), rate) - compaction.TokensFor(compaction.NonThinkingBytes(ms[head+1:tail]), rate)
	r.s.Messages = compaction.Rebuild(ms, head, tail, carrier)
	return &carrier, "", nil
}

// usable is a cut summary up to its last full line, or its last full sentence when it is one
// line. It is empty when too little is left or the summary was cut because it went in circles.
func usable(text string) string {
	if repeats(text) {
		return ""
	}
	end := strings.LastIndexByte(text, '\n')
	if end < summaryLeast {
		end = strings.LastIndex(text, ". ") + 1
	}
	if end < summaryLeast {
		return ""
	}
	return strings.TrimSpace(text[:end])
}

// trimThinking cuts the long thinking of the replies that stay to its end, and removes that of
// the reply whose end the next message carries. It reports whether there was any.
func (r *jobRun) trimThinking() bool {
	trimmed := false
	for i := range r.s.Messages {
		m := &r.s.Messages[i]
		if len(m.Thinking) <= longReplyEnd {
			continue
		}
		if trimmed = true; r.long.end != "" && m.Thinking == r.long.thinking {
			m.Thinking = ""
		} else {
			m.Thinking = endOf(m.Thinking, longReplyEnd)
		}
	}
	return trimmed
}

// recount lowers est to the size of the messages as they are: the shared steps do not count
// the thinking they drop. Thinking that the engine never saw makes the rate too low, so the
// rate is at least the usual one.
func (r *jobRun) recount(rate float64, est *int) {
	*est = min(*est, compaction.TokensFor(compaction.MessagesBytes(r.s.Messages)+r.win.tools, max(rate, compaction.FallbackTokensPerByte)))
}

// forget removes the message an earlier compaction added: a new one takes its place.
func (r *jobRun) forget(rate float64, est *int) bool {
	before := len(r.s.Messages)
	r.s.Messages = slices.DeleteFunc(slices.Clone(r.s.Messages), func(m api.Message) bool {
		old := m.Role == "user" && strings.HasPrefix(m.Content, againIntro)
		if old {
			*est -= compaction.TokensFor(compaction.MessageBytes(m), rate)
		}
		return old
	})
	return len(r.s.Messages) < before
}

// againFile is a file given again: its path, its contents as read_file gives them, and the
// messages that this makes redundant.
type againFile struct {
	path, text string
	redundant  func(api.Message) bool
	test       bool   // one of the visible tests
	part       bool   // text is only a part of it
	short      string // a test's shortened form, for when text does not fit
}

// shorten is f in its shortened form. What the model read of it before stays: it may hold more.
func (f againFile) shorten() againFile {
	f.text, f.short, f.redundant = f.short, "", func(api.Message) bool { return false }
	return f
}

// again reads a file for the message after a compaction. A file too long for one read is
// given from where the model last read it.
func (r *jobRun) again(ctx context.Context, path string) (againFile, error) {
	out, _, err := r.edit.call(ctx, "read_file", map[string]any{"path": path})
	if err != nil {
		return againFile{}, err
	}
	m := &r.memory
	f := againFile{path: path, text: out, redundant: func(msg api.Message) bool { return m.calls[msg.ToolCallID] == path }}
	// Every line of a file starts with its number; a notice that the rest is missing does not.
	if notice := out[strings.LastIndex(out, "\n")+1:]; strings.HasPrefix(notice, "(") && strings.Contains(out, "\n") {
		f.part = true
		id := m.lastID[path]
		f.redundant = func(msg api.Message) bool { return id != "" && msg.ToolCallID == id }
		if args := m.last[path]; args != nil {
			if part, _, err := r.edit.call(ctx, "read_file", args); err == nil {
				f.text = part
			}
		}
	}
	return f, nil
}

// givenAgain is what the message after a compaction holds: the files, those left out, and a
// line for the log. shortened are those of the files of which it holds only the shortened form.
type givenAgain struct {
	files, leftOut, shortened []string
	line                      string
}

// record is what the harness knows for sure about the work so far, in words: a summary is the
// model's memory and can be wrong.
func (r *jobRun) record(ctx context.Context) string {
	m := &r.memory
	files := "You have not changed any file yet."
	var written, deleted []string
	if edited := latest(m.edited); len(edited) > 0 {
		var list []string
		for _, p := range edited {
			if m.deleted[p] {
				list, deleted = append(list, p+" (deleted)"), append(deleted, p)
				continue
			}
			before, _ := git(ctx, r.w.dir, r.w.env, nil, "cat-file", "blob", r.w.tree+":"+p) // a new file has none
			after, err := r.w.read(p, measureBytes)
			switch {
			case err != nil:
				list = append(list, p)
			case string(before) == string(after):
				list = append(list, p+" (the same as at the start again)")
			default:
				written = append(written, p)
				now := strings.Split(strings.TrimSuffix(string(after), "\n"), "\n")
				list = append(list, fmt.Sprintf("%s (%s now, %d new or changed)", p, plural(len(now), "line"), newLines(strings.Split(string(before), "\n"), now)))
			}
		}
		files = "Files you changed so far: " + strings.Join(list, ", ")
	}
	last := "passed"
	if !r.last.ok {
		last = fmt.Sprintf("failed (exit code %d)", r.last.code)
	}
	tests := fmt.Sprintf("The tests (%s) ran %s, the first time before you started. The last run %s", r.Check, plural(r.checks, "time"), last)
	switch {
	case r.edited:
		tests += ", and you changed files after it."
	case r.any && r.checks > 1:
		tests += ", on the files as they are now."
	default:
		tests += "."
	}
	return "This is the harness's own record. It is exact: where your summary or memory says something else, the record is right.\n" + files + "\n" + tests + r.finished(written, deleted)
}

// finished names what is done already, from the files and the last run of the check alone: a
// model that lost its older messages wrote the same code and looked at the same tests again.
// Tests that passed before the model changed anything are not work of its own.
func (r *jobRun) finished(written, deleted []string) string {
	var done []string
	if len(written) > 0 {
		done = append(done, "- These edits are in the files: "+listed(written, finishedFiles)+". Do not make them again. Change only what is still missing or wrong.")
	}
	if len(deleted) > 0 {
		done = append(done, "- Deleted: "+listed(deleted, finishedFiles)+".")
	}
	if r.onEdit {
		when := ""
		if r.edited {
			when = " (you changed files after that run)"
		}
		passed := passedTests(r.last.output)
		switch {
		case len(passed) > 0:
			done = append(done, "- Passed in the last run of the tests"+when+": "+listed(passed, finishedTests)+".")
		case r.last.ok:
			done = append(done, "- The last run of the tests passed"+when+".")
		}
	}
	if len(done) == 0 {
		return ""
	}
	return "\n\nFinished, do not redo (seen by the harness, not taken from your summary):\n" + strings.Join(done, "\n")
}

// listed joins names, at most n of them and about finishedBytes, and counts the rest.
func listed(names []string, n int) string {
	size, shown := 0, 0
	for _, name := range names[:min(n, len(names))] {
		if size += len(name) + 2; size > finishedBytes && shown > 0 {
			break
		}
		shown++
	}
	text := strings.Join(names[:shown], ", ")
	if left := len(names) - shown; left > 0 {
		text += fmt.Sprintf(" and %d more", left)
	}
	return text
}

// passedTest matches the line of a test that passed, as cargo test and unittest, go test -v,
// pytest -v, TAP, and the usual JavaScript reporters print it.
var passedTest = regexp.MustCompile(`^\s*(?:test (.+?) \.\.\. ok|(\S+ \(\S+\)) \.\.\. ok|--- PASS: (\S+)(?: \(.*\))?|(\S+::.+?) PASSED(?:\s+\[.*\])?|ok \d+ - (.+?)|[✓✔] (.+?)(?: \([\d.]+ ?m?s\))?)\s*$`)

// failedLine matches a line that tells of a failure.
var failedLine = regexp.MustCompile(`FAIL|^\s*not ok |[✕✖✗×]`)

// passedTests are the names of the tests that passed by the output of a run. A name that is
// also in a line about a failure is left out, and so is a test that was skipped.
func passedTests(output string) []string {
	var names, failed []string
	for _, line := range strings.Split(output, "\n") {
		if failedLine.MatchString(line) {
			failed = append(failed, line)
		} else if m := passedTest.FindStringSubmatch(line); m != nil {
			name := strings.Join(m[1:], "") // one of them matched
			if !strings.Contains(name, "# SKIP") && !strings.Contains(name, "# TODO") && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	return slices.DeleteFunc(names, func(name string) bool {
		return slices.ContainsFunc(failed, func(line string) bool { return strings.Contains(line, name) })
	})
}

// giveAgain adds the message that follows a compaction and stubs the results it makes
// redundant. The message takes at most RefreshPercent of the window and the conversation
// with it at most RefreshCeilingPercent, or restartCeiling for a file that is neither changed
// nor a visible test nor named to be changed. The harness's record, the repair text, the end of
// a long reply and the reminder are always in it. A visible test that does not fit, or that
// would take the visible tests over half of the message, is shortened.
func (r *jobRun) giveAgain(ctx context.Context, rules *harness.CompactionRules, rate float64, est *int) givenAgain {
	ms := r.s.Messages
	has := func(text string) bool {
		return slices.ContainsFunc(ms[min(2, len(ms)):], func(m api.Message) bool { return strings.Contains(m.Content, text) })
	}
	changed := r.record(ctx)
	if r.repair != "" && !has(r.repair) {
		changed += "\n\nAfter the tests passed you were told:\n" + r.repair
	}
	if r.long.end != "" {
		changed += "\n\nYour last long reply was removed too. It ended with:\n\n" + r.long.end + "\n\nGo on from there. Do not work it out again."
	}
	reminder, output := r.due(), r.last.text(r.CheckLimit)
	var files []againFile
	first := 0 // how many of them may go up to the higher ceiling
	paths, named := r.order()
	for i, p := range paths {
		if f, err := r.again(ctx, p); err == nil {
			if f.test = r.visibleTest(p, output); f.test {
				if whole, err := r.w.read(p, measureBytes); err == nil {
					if s := shortened(p, string(whole), output); f.part || len(s) < len(f.text) {
						f.short = s
					}
				}
			}
			if files = append(files, f); i < named {
				first++
			}
		}
	}
	saving := func(f againFile) int {
		n := 0
		for _, m := range ms {
			if m.Role == "tool" && f.redundant(m) {
				n += compaction.StubSaving(rules, m.Content, rate)
			}
		}
		return n
	}
	limit, ceiling := rules.RefreshPercent*r.win.numCtx()/100, rules.RefreshCeilingPercent*r.win.numCtx()/100
	lower := min(ceiling, restartCeiling*r.win.numCtx()/100)
	tokens := func(text string) int { return compaction.TokensFor(len(text), rate) }
	fits := func(ceiling int, task string, files []againFile, omitted []string, check string) bool {
		n, saved := tokens(againText(rules, task, changed, files, omitted, check, reminder)), 0
		for _, f := range files {
			saved += saving(f)
		}
		return n <= limit && *est+n-saved <= ceiling
	}
	pathsOf := func(files []againFile) []string {
		var p []string
		for _, f := range files {
			p = append(p, f.path)
		}
		return p
	}
	// As in the benchmark, each try counts the files not taken so far as left out.
	task, check := "The task again:\n"+strings.TrimSpace(r.Brief), ""
	if tokens(task) > limit/2 || !fits(ceiling, task, nil, pathsOf(files), "") {
		task = ""
	}
	if r.checks > 1 && !has(output) {
		check = rules.RefreshTests
		if r.edited {
			check = rules.RefreshTestsStale
		}
		if check += "\n" + output; !fits(ceiling, task, nil, pathsOf(files), check) {
			check = ""
		}
	}
	var chosen []againFile
	var omitted, short []string
	tests := 0 // tokens of the visible tests so far
	for i, f := range files {
		if i == first {
			ceiling = lower
		}
		forms := []againFile{f}
		if f.short != "" {
			if forms = append(forms, f.shorten()); f.part || tests+tokens(f.text) > limit/2 {
				forms = forms[1:]
			}
		}
		taken := false
		for _, form := range forms {
			if try := append(slices.Clone(chosen), form); fits(ceiling, task, try, append(slices.Clone(omitted), pathsOf(files[i+1:])...), check) {
				if chosen, taken = try, true; f.test {
					tests += tokens(form.text)
				}
				if f.short != "" && form.short == "" {
					short = append(short, f.path)
				}
				break
			}
		}
		if !taken {
			omitted = append(omitted, f.path)
		}
	}
	for _, f := range chosen {
		*est -= saving(f)
		for i := range ms {
			if ms[i].Role == "tool" && f.redundant(ms[i]) && compaction.StubSaving(rules, ms[i].Content, rate) > 0 {
				ms[i].Content = rules.StubText(len(ms[i].Content))
			}
		}
	}
	msg := api.Message{Role: "user", Content: againText(rules, task, changed, chosen, omitted, check, reminder)}
	*est += compaction.TokensFor(compaction.MessageBytes(msg), rate)
	r.s.add(msg)
	line := fmt.Sprintf("task %t, last test output %t, end of a long reply %t, reminder %t, files %s", task != "", check != "", r.long.end != "", reminder != "", strings.Join(pathsOf(chosen), ", "))
	if len(omitted) > 0 {
		line += "; left out: " + strings.Join(omitted, ", ")
	}
	if len(short) > 0 {
		line += "; shortened: " + strings.Join(short, ", ")
	}
	return givenAgain{pathsOf(chosen), omitted, short, line}
}

// againText is the message that follows a compaction. The reminder comes last, where a reminder
// after a tool result would be.
func againText(rules *harness.CompactionRules, task, record string, files []againFile, omitted []string, check, reminder string) string {
	parts := []string{againIntro}
	if task != "" {
		parts = append(parts, task)
	}
	parts = append(parts, record)
	if len(files) > 0 {
		parts = append(parts, rules.RefreshIntro)
	}
	for _, f := range files {
		parts = append(parts, "=== "+f.path+" ===\n"+f.text)
	}
	if len(omitted) > 0 {
		parts = append(parts, rules.OmittedText(omitted))
	}
	if check != "" {
		parts = append(parts, check)
	}
	if reminder != "" {
		parts = append(parts, reminder)
	}
	return strings.Join(parts, "\n\n")
}
