package agent

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"modelpuddle.com/puddle/internal/harness"
)

// Under token_count "new" the totals count each prompt token once, a reply without both
// counts (cut by a time limit) is skipped as the server skips it, and the engine's own sum is
// kept as PromptTokensReported. An older bench harness keeps the plain sum.
func TestCountReplyNewTokens(t *testing.T) {
	cfg, err := harness.ForBench(harness.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	a := &Agent{Config: cfg}
	for _, r := range [][2]int{{900, 100}, {1300, 50}, {0, 0}, {1200, 20}} {
		a.countReply(r[0], r[1])
	}
	if a.PromptTokens != 1200 || a.EvalTokens != 170 || a.Total() != 1370 || a.PromptTokensReported != 3400 {
		t.Fatalf("new: prompt %d, eval %d, total %d, reported %d", a.PromptTokens, a.EvalTokens, a.Total(), a.PromptTokensReported)
	}
	old, err := harness.Load("0.2.5-dev")
	if err != nil {
		t.Fatal(err)
	}
	b := &Agent{Config: old}
	for _, r := range [][2]int{{900, 100}, {1300, 50}, {0, 0}, {1200, 20}} {
		b.countReply(r[0], r[1])
	}
	if b.PromptTokens != 3400 || b.EvalTokens != 170 || b.Total() != 3570 {
		t.Fatalf("0.2.5-dev: prompt %d, eval %d", b.PromptTokens, b.EvalTokens)
	}
}

// The reply-cut notice quotes the end of the cut thinking: all of it when short, else the
// last chars characters (whole runes) after "...", and the plain notice when there was none.
func TestReplyCutThinkingText(t *testing.T) {
	plain := ReplyCutText(8192)
	if ReplyCutThinkingText(8192, "  \n", 4000) != plain || ReplyCutThinkingText(8192, "some thought", 0) != plain {
		t.Fatal("no thinking must give the plain notice")
	}
	short := ReplyCutThinkingText(8192, "  I should edit parse.js next.\n", 4000)
	if short != "Your reply reached the 8192-token limit before any tool call, so it was cut off. Your thinking ended with:\n\nI should edit parse.js next.\n\nGo on from there, keep it short, and call a tool now." {
		t.Fatalf("short: %q", short)
	}
	thinking := strings.Repeat("é", 5000) + " the end"
	long := ReplyCutThinkingText(8192, thinking, 4000)
	quote := strings.TrimSuffix(strings.TrimPrefix(long, "Your reply reached the 8192-token limit before any tool call, so it was cut off. Your thinking ended with:\n\n"), "\n\nGo on from there, keep it short, and call a tool now.")
	if !utf8.ValidString(long) || !strings.HasPrefix(quote, "...") || !strings.HasSuffix(quote, " the end") || utf8.RuneCountInString(quote) != 3+4000 {
		t.Fatalf("long quote: %d runes, starts %q", utf8.RuneCountInString(quote), quote[:12])
	}
}

// The words a model gets after a cut, whole: the limit is named only when the reply hit it.
func TestCutCallText(t *testing.T) {
	const split = "Do not send the same large content again. Split it: first use edit_file to put in a short skeleton with a different placeholder comment for each section, then use edit_file to replace one placeholder per reply, at most about 100 lines each."
	for _, tc := range []struct {
		name, tool, cause string
		ranEarlier        bool
		inARow            int
		want              string
	}{
		{"reply cap", "edit_file", cutReply, false, 1, "Your last reply hit the output limit (32768 tokens) before the edit_file call was complete. The call was NOT run and nothing was written. " + split},
		{"tool not named", "", cutReply, false, 1, "Your last reply hit the output limit (32768 tokens) before the tool call was complete. The call was NOT run and nothing was written. " + split},
		{"full window", "edit_file", cutWindow, false, 1, "Your last reply ran out of context room before the edit_file call was complete. The call was NOT run and nothing was written. Do not send the same large content again. Keep your next reply short: one edit_file call of at most about 100 lines."},
		{"one of the two limits", "", cutLimit, false, 1, "Your last reply was cut off before the tool call was complete. The call was NOT run and nothing was written. " + split},
		{"unknown", "", cutUnknown, false, 1, "Your last reply was cut off before the tool call was complete. The call was NOT run and nothing was written. " + split},
		{"after calls that ran", "", cutUnknown, true, 1, "Your last reply was cut off before the tool call was complete. The call was NOT run; the calls before it in the same reply were run. " + split},
		{"third in a row", "", cutReply, false, 3, "This is cut number 3 in a row. You must change your approach. Your last reply hit the output limit (32768 tokens) before the tool call was complete. The call was NOT run and nothing was written. " + split},
	} {
		if got := CutCallText(tc.tool, tc.cause, 32768, tc.ranEarlier, tc.inARow); got != tc.want {
			t.Errorf("%s:\n%s\nwant\n%s", tc.name, got, tc.want)
		}
	}
}

// The cause comes from the run's own speed and the conversation's size.
func TestCutCause(t *testing.T) {
	const window = 65536
	for _, tc := range []struct {
		name                string
		window, used, cap   int
		tokens              int
		generation, latency time.Duration
		want                string
	}{
		{"no speed measured yet", window, 1457, 32768, 0, 0, 12 * time.Minute, cutUnknown},
		{"no cap", window, 1457, 0, 1000, 20 * time.Second, 12 * time.Minute, cutUnknown},
		{"ran to the reply cap", window, 1457, 32768, 1000, 20 * time.Second, 12 * time.Minute, cutReply},
		{"far too short for any limit", window, 42241, 8192, 1000, 9 * time.Second, 11 * time.Second, cutUnknown},
		{"filled the window", window, 50031, 32768, 700, 10 * time.Second, 511 * time.Second, cutWindow},
		{"the limits are close", window, 32768, 32768, 700, 10 * time.Second, 511 * time.Second, cutLimit},
		{"just inside the margin", window, 65536 - 32768 - 4095, 32768, 700, 10 * time.Second, 511 * time.Second, cutLimit},
		{"at the margin", window, 65536 - 32768 - 4096, 32768, 700, 10 * time.Second, 511 * time.Second, cutReply},
		{"over the window", window, 70000, 32768, 700, 10 * time.Second, time.Second, cutWindow},
		{"no window", 0, 70000, 32768, 700, 10 * time.Second, 511 * time.Second, cutReply},
	} {
		a := &Agent{ctxPrompt: tc.used, ctxBytes: 1, genTokens: tc.tokens, genTime: tc.generation}
		a.Config.NumCtx = tc.window
		if got := a.cutCause(tc.latency, tc.cap); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// A long cut reply keeps its start and its end in the trace, never half a character.
func TestKeepEnds(t *testing.T) {
	for _, s := range []string{"", "short", strings.Repeat("a", 10)} {
		if got := keepEnds(s, 10); got != s {
			t.Errorf("%q became %q", s, got)
		}
	}
	if got, want := keepEnds("abcdeXXXfghij", 10), "abcde\n[3 bytes left out]\nfghij"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if got, want := keepEnds("abcd\u00e9XXX\u00e9fghi", 10), "abcd\n[7 bytes left out]\nfghi"; got != want || !utf8.ValidString(got) {
		t.Errorf("%q, want %q", got, want)
	}
}
