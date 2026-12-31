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
