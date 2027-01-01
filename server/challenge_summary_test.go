package main

import (
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every challenge in the repository has a short description, and so has webdev-001 (abc-001's
// name on the live site); no entry is left over from a challenge that is gone. Each is one line
// of plain text, 25 words at most, and says more than the title.
func TestChallengeSummaries(t *testing.T) {
	dirs, err := filepath.Glob("../challenges/*/challenge.yaml")
	if err != nil || len(dirs) < 15 {
		t.Fatalf("challenges: %v %d", err, len(dirs))
	}
	titles := map[string]string{"webdev-001": ""}
	for _, p := range dirs {
		dir := filepath.Dir(p)
		m, err := readChallenge(dir)
		if err != nil {
			t.Fatal(err)
		}
		if titles[m.ID] = m.Title; challengeSummaries[m.ID] == "" {
			t.Errorf("%s has no short description: add one to challengeSummaries", m.ID)
		}
	}
	for id, s := range challengeSummaries {
		title, ok := titles[id]
		if !ok {
			t.Errorf("%s is no challenge in the repository", id)
		}
		if n := len(strings.Fields(s)); n > 25 || n < 8 {
			t.Errorf("%s: %d words", id, n)
		}
		if strings.Join(strings.Fields(s), " ") != s || strings.ContainsAny(s, "`*#<>\u2014") || !strings.HasSuffix(s, ".") || strings.HasPrefix(s, "-") {
			t.Errorf("%s is not one line of plain sentences: %q", id, s)
		}
		if strings.EqualFold(strings.TrimSuffix(s, "."), strings.TrimSuffix(title, ".")) {
			t.Errorf("%s only repeats its title", id)
		}
	}
	if challengeSummaries["webdev-001"] != challengeSummaries["abc-001"] {
		t.Error("abc-001 and webdev-001 are the same challenge")
	}
}

// A challenge with no short description gets the start of its ticket.
func TestChallengeSummaryFallback(t *testing.T) {
	long := strings.Repeat("This sentence is thirty long. ", 10)
	for _, c := range []struct{ ticket, want string }{
		{"Fix the\n`src/a.js` **bug**.\n\nSecond paragraph.", "Fix the src/a.js bug."},
		{"# Title\r\n\r\n- a list\n- of two\r\n\r\n1. one\r\n\r\n```sh\nrun\n```\r\n\r\nThe text. More.", "The text. More."},
		{"No full stop here", "No full stop here"},
		{long, strings.TrimSpace(strings.Repeat("This sentence is thirty long. ", 6))},
		{strings.Repeat("word ", 60) + "end. Next.", strings.Repeat("word ", 60) + "end."},
		{"# Only a title", ""},
		{"", ""},
	} {
		if got := challengeSummary("new-001", c.ticket); got != c.want {
			t.Errorf("challengeSummary(%q)\n got %q\nwant %q", c.ticket, got, c.want)
		}
	}
	if got := challengeSummary("go-002", "The ticket."); got != challengeSummaries["go-002"] {
		t.Errorf("go-002: %q", got)
	}
}

// The page shows the short description under the button, and so do its description tags. The
// whole ticket is on the page once, in the dialog, closed or open, with or without an entry.
func TestChallengePageShortDescription(t *testing.T) {
	env := newRoundsEnv(t, "rust-005", "new-001", "new-002")
	ticket, err := os.ReadFile("../challenges/rust-005/description.md")
	if err != nil {
		t.Fatal(err)
	}
	for id, text := range map[string]string{"rust-005": string(ticket), "new-001": "Fix \"<b>\" in `a.js`.\n\nThen **stop**.", "new-002": "# Only a title"} {
		if _, err = env.db.Exec("UPDATE challenges SET description=? WHERE id=?", text, id); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ id, short, full string }{
		{"rust-005", challengeSummaries["rust-005"], string(ticketMarkdown(string(ticket)))},
		{"new-001", `Fix "<b>" in a.js.`, "<p>Fix &#34;&lt;b&gt;&#34; in <code>a.js</code>.</p><p>Then <strong>stop</strong>.</p>"},
		{"new-002", "", "<h4>Only a title</h4>"},
	} {
		for _, query := range []string{"", "?view=details", "?view=details&sort=tokens"} {
			page := env.get("/c/" + c.id + query)
			dialog, outside := dialogPart(t, page)
			if n := strings.Count(page, c.full); n != 1 || !strings.Contains(dialog, `<div class="ticket">`+c.full+`</div>`) {
				t.Errorf("%s%s: the whole ticket is on the page %d times, want once, in the dialog", c.id, query, n)
			}
			if open := strings.Contains(dialog, `data-path="/c/`+c.id+`" open>`); open != (query != "") {
				t.Errorf("%s%s: dialog open %v", c.id, query, open)
			}
			left := outside[strings.Index(outside, `class="challenge-details"`):]
			left = left[:strings.Index(left, "</aside>")]
			shown := regexp.MustCompile(`<p class="description">([^<]*)</p></div>$`).FindStringSubmatch(left)
			meta := c.short
			if c.short == "" {
				if meta = siteDescription; strings.Contains(left, `class="description"`) {
					t.Errorf("%s: an empty short description", c.id)
				}
			} else if shown == nil || html.UnescapeString(shown[1]) != c.short || strings.Count(left, `class="description"`) != 1 {
				t.Errorf("%s%s: short description in %s", c.id, query, left)
			}
			for _, tag := range []string{`<meta name="description" content="`, `<meta property="og:description" content="`} {
				_, after, _ := strings.Cut(page, tag)
				if got, _, _ := strings.Cut(after, `"`); html.UnescapeString(got) != meta || strings.Count(page, tag) != 1 {
					t.Errorf("%s%s: %s%s", c.id, query, tag, got)
				}
			}
		}
	}
}
