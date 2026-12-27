package main

import (
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A description with headings, lists, bold or fenced code renders them as such on the
// challenge page; one without renders as the plain paragraph it always was. Either way every
// character is escaped and code spans keep their text as written.
func TestDescriptionHTMLMarks(t *testing.T) {
	md := func(s string) string { return `<div class="description description-md">` + s + `</div>` }
	for _, c := range []struct{ in, want string }{
		{"Plain line\nwrapped `a*b`.\n\nSecond <b>.", "<p class=\"description\">Plain line wrapped <code>a*b</code>.\n\nSecond &lt;b&gt;.</p>"},
		{"Code only: `**x**` and `# y`.", `<p class="description">Code only: <code>**x**</code> and <code># y</code>.</p>`},
		{"one * star and a #tag", `<p class="description">one * star and a #tag</p>`},
		{"# Title\n\n## Sub\n\n### Third\n\nText.", md("<h4>Title</h4><h4>Sub</h4><h4>Third</h4><p>Text.</p>")},
		{"Say **this** and `**not this**`.", md("<p>Say <strong>this</strong> and <code>**not this**</code>.</p>")},
		{"Two:\n\n1. **One.** The first\n   goes on `#x`.\n2. **Two.** Second.\n\nAfter.", md("<p>Two:</p><ol><li><strong>One.</strong> The first goes on <code>#x</code>.</li><li><strong>Two.</strong> Second.</li></ol><p>After.</p>")},
		{"- a\n- b", md("<ul><li>a</li><li>b</li></ul>")},
		{"# <script>alert(1)</script>\n\n**<img src=x onerror=alert(1)>** [x](javascript:alert(1))", md("<h4>&lt;script&gt;alert(1)&lt;/script&gt;</h4><p><strong>&lt;img src=x onerror=alert(1)&gt;</strong> [x](javascript:alert(1))</p>")},
	} {
		if got := string(descriptionHTML(c.in)); got != c.want {
			t.Errorf("descriptionHTML(%q)\n got %s\nwant %s", c.in, got, c.want)
		}
	}
}

// Every description in the repository without the new marks renders byte for byte as the
// page rendered it before (the old template fragment, run here as it was).
func TestDescriptionHTMLUnchangedForPlain(t *testing.T) {
	old := template.Must(template.New("old").Funcs(pageFuncs).Parse(`<p class="description">{{codeSpans .}}</p>`))
	var files []string
	for _, pattern := range []string{"../challenges/*/description.md", "../testdata/kinds/*/description.md"} {
		m, e := filepath.Glob(pattern)
		if e != nil {
			t.Fatal(e)
		}
		files = append(files, m...)
	}
	compared := 0
	var marked []string
	for _, p := range files {
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		raw := string(b)
		if hasTicketMarks(raw) {
			marked = append(marked, filepath.Base(filepath.Dir(p)))
			continue
		}
		var want strings.Builder
		if e = old.Execute(&want, normalizeDescription(raw)); e != nil {
			t.Fatal(e)
		}
		if got := string(descriptionHTML(raw)); got != want.String() {
			t.Errorf("%s changed:\n got %s\nwant %s", p, got, want.String())
		}
		compared++
	}
	if compared < 15 {
		t.Fatalf("only %d plain descriptions compared", compared)
	}
	for _, id := range []string{"rust-005", "go-002"} {
		if !strings.Contains(","+strings.Join(marked, ",")+",", ","+id+",") {
			t.Errorf("%s should use Markdown marks; marked: %v", id, marked)
		}
	}
	t.Logf("%d plain descriptions unchanged; with marks: %v", compared, marked)
}

// rust-005's ticket shows its title line and sections as headings, its two reports as a
// numbered list with bold leads, and no raw Markdown marks, on the page itself.
func TestDescriptionHTMLRust005(t *testing.T) {
	b, e := os.ReadFile("../challenges/rust-005/description.md")
	if e != nil {
		t.Fatal(e)
	}
	got := string(descriptionHTML(string(b)))
	for _, want := range []string{
		`<div class="description description-md"><h4>Lumen watering rota: wrong slot counts and rejected durations</h4><p><code>rota</code> is the small library`,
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
		if !map[string]bool{"div": true, "p": true, "h4": true, "ol": true, "ul": true, "li": true, "code": true, "strong": true}[m[1]] || m[2] != "" && m[0] != `<div class="description description-md">` {
			t.Errorf("unexpected tag %s", m[0])
		}
	}

	env := newRoundsEnv(t, "rust-005", "dart-002")
	if _, e = env.db.Exec("UPDATE challenges SET description=? WHERE id='rust-005'", string(b)); e != nil {
		t.Fatal(e)
	}
	page := env.get("/c/rust-005")
	if !strings.Contains(page, got) || strings.Contains(page, `<p class="description">`) {
		t.Errorf("/c/rust-005 does not show the rendered description")
	}
	if strings.Contains(page, `content="#`) || strings.Contains(page, `content="&lt;`) || strings.Contains(page, `content="<`) {
		t.Errorf("/c/rust-005 meta tags carry the description")
	}
	if plain := env.get("/c/dart-002"); !strings.Contains(plain, `<p class="description">Desc</p>`) {
		t.Errorf("/c/dart-002 plain description changed")
	}
}
