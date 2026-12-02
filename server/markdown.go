package main

import (
	"html"
	"html/template"
	"regexp"
	"strings"
)

var (
	mdBullet   = regexp.MustCompile(`^\s*[-*+]\s+(.*)$`)
	mdNumbered = regexp.MustCompile(`^\s*\d+[.)]\s+(.*)$`)
	mdHeading  = regexp.MustCompile(`^#{1,6}\s+(.*)$`)
	mdCode     = regexp.MustCompile("`([^`]+)`")
	mdBold     = regexp.MustCompile(`\*\*([^*]+)\*\*`)
)

// modelMarkdown renders a model's message as a small, safe subset of Markdown: paragraphs,
// headings (as bold lines), bullet and numbered lists, fenced code, code spans and bold.
// Every character of the text is HTML-escaped first, so the model's own HTML shows as text;
// the only tags in the result are the ones this function writes.
func modelMarkdown(text string) template.HTML {
	var b strings.Builder
	var para []string
	list := ""
	flush := func() {
		if len(para) > 0 {
			b.WriteString("<p>" + strings.Join(para, "<br>") + "</p>")
			para = nil
		}
	}
	closeList := func() {
		if list != "" {
			b.WriteString("</" + list + ">")
			list = ""
		}
	}
	item := func(tag, body string) {
		flush()
		if list != tag {
			closeList()
			b.WriteString("<" + tag + ">")
			list = tag
		}
		b.WriteString("<li>" + mdInline(body) + "</li>")
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "```"):
			flush()
			closeList()
			var code []string
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
				code = append(code, lines[i])
			}
			b.WriteString("<pre><code>" + html.EscapeString(strings.Join(code, "\n")) + "</code></pre>")
		case trimmed == "":
			flush()
			closeList()
		case mdBullet.MatchString(line):
			item("ul", mdBullet.FindStringSubmatch(line)[1])
		case mdNumbered.MatchString(line):
			item("ol", mdNumbered.FindStringSubmatch(line)[1])
		case mdHeading.MatchString(trimmed):
			flush()
			closeList()
			b.WriteString("<p><strong>" + mdInline(mdHeading.FindStringSubmatch(trimmed)[1]) + "</strong></p>")
		default:
			closeList()
			para = append(para, mdInline(trimmed))
		}
	}
	flush()
	closeList()
	return template.HTML(b.String())
}

// mdInline escapes one line and then marks up its code spans and bold text. Code spans are
// cut out first, so a ** inside one stays literal.
func mdInline(s string) string {
	parts := mdCode.Split(s, -1)
	codes := mdCode.FindAllStringSubmatch(s, -1)
	var b strings.Builder
	for i, p := range parts {
		b.WriteString(mdBold.ReplaceAllString(html.EscapeString(p), "<strong>$1</strong>"))
		if i < len(codes) {
			b.WriteString("<code>" + html.EscapeString(codes[i][1]) + "</code>")
		}
	}
	return b.String()
}

// codeSpans renders a challenge's description, plain text, with its Markdown code spans
// (`x`) as <code>. Every character is HTML-escaped and kept, line breaks included; the code
// tags are the only markup in the result.
func codeSpans(text string) template.HTML {
	var b strings.Builder
	last := 0
	for _, m := range mdCode.FindAllStringSubmatchIndex(text, -1) {
		b.WriteString(html.EscapeString(text[last:m[0]]))
		b.WriteString("<code>" + html.EscapeString(text[m[2]:m[3]]) + "</code>")
		last = m[1]
	}
	b.WriteString(html.EscapeString(text[last:]))
	return template.HTML(b.String())
}
