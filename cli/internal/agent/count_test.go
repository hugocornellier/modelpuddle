package agent

import (
	"strings"
	"testing"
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
