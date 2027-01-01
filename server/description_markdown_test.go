package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// rust-005's ticket shows its title line and sections as headings, its two reports as a
// numbered list with bold leads, and no raw Markdown marks, in the page's dialog.
func TestTicketRust005(t *testing.T) {
	b, e := os.ReadFile("../challenges/rust-005/description.md")
	if e != nil {
		t.Fatal(e)
	}
	env := newRoundsEnv(t, "rust-005")
	if _, e = env.db.Exec("UPDATE challenges SET description=? WHERE id='rust-005'", string(b)); e != nil {
		t.Fatal(e)
	}
	got := ticketPart(t, env.get("/c/rust-005"))
	for _, want := range []string{
		`<h4>Lumen watering rota: wrong slot counts and rejected durations</h4><p><code>rota</code> is the small library`,
		`<ol><li><strong>A slot that is already running is not counted.</strong> The series <code>Series::new(0, 10, 4)</code> has the slots`,
		`so it must return <code>2</code>.</li><li><strong>A plain number is rejected.</strong> <code>duration(&#34;90&#34;)</code> returns`,
		`the last part may leave out its unit.</li></ol><p>Fix the library in <code>src/</code>.</p><h4>The specification</h4><p>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rust-005 lacks %s\nin %s", want, got)
		}
	}
	noCode := regexp.MustCompile(`<code>.*?</code>`).ReplaceAllString(got, "")
	text := regexp.MustCompile(`<[^>]+>`).ReplaceAllString(noCode, "")
	if strings.Contains(text, "**") || strings.Contains(text, "`") || strings.Contains(noCode, ">#") || regexp.MustCompile(`\d+\. \*\*`).MatchString(text) {
		t.Errorf("raw marks left: %s", text)
	}
	for _, m := range regexp.MustCompile(`</?([a-z0-9]+)([^>]*)>`).FindAllStringSubmatch(got, -1) {
		if !map[string]bool{"p": true, "h4": true, "ol": true, "ul": true, "li": true, "code": true, "strong": true}[m[1]] || m[2] != "" {
			t.Errorf("unexpected tag %s", m[0])
		}
	}
}

// ticketPart is the ticket shown in page's dialog.
func ticketPart(t *testing.T, page string) string {
	t.Helper()
	dialog, _ := dialogPart(t, page)
	_, ticket, ok := strings.Cut(dialog, `<div class="ticket">`)
	if !ok {
		t.Fatalf("no ticket in the dialog: %s", dialog)
	}
	ticket, _, _ = strings.Cut(ticket, "</div>")
	return ticket
}
