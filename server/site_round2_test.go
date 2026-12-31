package main

import (
	"strings"
	"testing"
)

// cssRuleBody is the body of the style.css rule with exactly this selector inside media ("" for
// none); it fails the test without one.
func cssRuleBody(t *testing.T, media, selector string) string {
	t.Helper()
	for _, r := range cssRules(t) {
		if r.media == media && r.selector == selector {
			return r.body
		}
	}
	t.Fatalf("style.css has no rule %s{} in %q", selector, media)
	return ""
}

const phone = "@media(max-width:560px)"

// A challenge board makes every span of its model cells an inline block (the board keeps names
// on one line). An inline block that does not fit is dropped whole for the ellipsis, so on a
// phone a long name showed as only "…": there the name is plain inline text, cut where it ends.
func TestPhoneChallengeBoardCutsLongModelNames(t *testing.T) {
	if body := cssRuleBody(t, "", ".challenge-layout .model-name span"); !strings.Contains(body, "display:inline-block") {
		t.Fatalf("the challenge board rule this one answers changed: %s", body)
	}
	if body := cssRuleBody(t, phone, ".table-scroll td.model-name .model-link span"); body != "display:inline" {
		t.Errorf("a long model name must be inline text on a phone: %s", body)
	}
	env := newBenchEnv(t)
	env.bench(env.alice, benchOpts{model: "a-model-with-a-very-long-name:30b", patch: []byte(fixPatch)})
	if table := boardTable(t, env.get("/c/abc-001")); !strings.Contains(table, `<a class="model-link" href="/model/a-model-with-a-very-long-name:30b"><span>a-model-with-a-very-long-name:30b</span></a></span>`) {
		t.Errorf("the rule's selector no longer matches the board's markup: %s", table)
	}
}

// Tables on the site collapse their borders, and a table with collapsed borders has no padding:
// the thinking tag must not be laid out as one on phones. The tag on model pages keeps its own
// size, which centres its text.
func TestPhoneThinkingTagKeepsItsPadding(t *testing.T) {
	body := cssRuleBody(t, phone, ".table-scroll .model-name .tag.thinking")
	if strings.Contains(body, "table") || strings.Contains(body, "padding") || !strings.Contains(body, "display:block") || !strings.Contains(body, "width:fit-content") {
		t.Errorf("phone thinking tag: %s", body)
	}
	if body = cssRuleBody(t, "", ".tag.thinking"); !strings.Contains(body, "padding:2px 5px") {
		t.Errorf("thinking tag: %s", body)
	}
	if body = cssRuleBody(t, "", ".model-tags .tag.thinking"); body != "margin-left:0;padding:4px 8px;font-size:.7rem" {
		t.Errorf("model page thinking tag: %s", body)
	}
}

// Beside the board, a challenge's title has a narrow column (255px at 1101px wide, 341px from
// 1440px): its size must leave room for the longest word of a title, SimulationCraft, which is
// about 8 times the font size wide.
func TestChallengeTitleFitsItsColumn(t *testing.T) {
	if body := cssRuleBody(t, "@media(min-width:1101px)", ".challenge-intro h1"); body != "font-size:clamp(1.75rem,2.7vw,2.4rem)" {
		t.Errorf("challenge title size: %s", body)
	}
	for _, x := range []struct{ window, column float64 }{{1101, 255}, {1280, 299}, {1440, 341}, {1920, 341}} {
		if size := min(max(28, .027*x.window), 38.4); 8*size > x.column {
			t.Errorf("at %.0fpx a 15-letter word is about %.0fpx wide in a %.0fpx column", x.window, 8*size, x.column)
		}
	}
}
