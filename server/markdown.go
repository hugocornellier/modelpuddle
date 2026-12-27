package main

import (
	"html"
	"html/template"
	"regexp"
	"strconv"
	"strings"
)

var (
	mdBullet   = regexp.MustCompile(`^\s*[-*+]\s+(.*)$`)
	mdNumbered = regexp.MustCompile(`^\s*\d+[.)]\s+(.*)$`)
	mdHeading  = regexp.MustCompile(`^#{1,6}\s+(.*)$`)
	mdCode     = regexp.MustCompile("`([^`]+)`")
	mdBold     = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	mdStart    = regexp.MustCompile(`^\s*(\d+)[.)]\s`)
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

// ticketMarkdown renders a challenge's ticket (its description.md) with the same safe subset
// as modelMarkdown: everything is escaped first, and the only tags are the ones written here
// (no raw HTML, no links). Tickets are written hard-wrapped, so the lines of a paragraph or of
// a list item join with a space as Markdown joins them, a line right under a list item goes on
// with that item, and a blank line between items keeps the list (and its numbering) going.
func ticketMarkdown(text string) template.HTML {
	var b strings.Builder
	var para, item []string
	list, gap := "", false
	flushPara := func() {
		if len(para) > 0 {
			b.WriteString("<p>" + mdInline(strings.Join(para, " ")) + "</p>")
			para = nil
		}
	}
	flushItem := func() {
		if item != nil {
			b.WriteString("<li>" + mdInline(strings.Join(item, " ")) + "</li>")
			item = nil
		}
	}
	closeList := func() {
		flushItem()
		if list != "" {
			b.WriteString("</" + list + ">")
			list = ""
		}
	}
	startItem := func(tag, line, body string) {
		flushPara()
		flushItem()
		if list != tag {
			closeList()
			b.WriteString("<" + tag)
			if m := mdStart.FindStringSubmatch(line); tag == "ol" && m != nil {
				if n, e := strconv.Atoi(m[1]); e == nil && n != 1 {
					b.WriteString(` start="` + strconv.Itoa(n) + `"`)
				}
			}
			b.WriteString(">")
			list = tag
		}
		item = []string{strings.TrimSpace(body)}
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "```"):
			flushPara()
			closeList()
			var code []string
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
				code = append(code, lines[i])
			}
			b.WriteString("<pre><code>" + html.EscapeString(strings.Join(code, "\n")) + "</code></pre>")
		case trimmed == "":
			flushPara()
			flushItem()
			gap = list != ""
			continue
		case mdBullet.MatchString(line):
			startItem("ul", line, mdBullet.FindStringSubmatch(line)[1])
		case mdNumbered.MatchString(line):
			startItem("ol", line, mdNumbered.FindStringSubmatch(line)[1])
		case mdHeading.MatchString(trimmed):
			flushPara()
			closeList()
			b.WriteString("<h4>" + mdInline(mdHeading.FindStringSubmatch(trimmed)[1]) + "</h4>")
		case item != nil && !gap:
			item = append(item, trimmed)
		default:
			closeList()
			para = append(para, trimmed)
		}
		gap = false
	}
	flushPara()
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

// descriptionHTML renders a challenge's description (its description.md as stored) for the
// challenge page. A description that uses none of the Markdown ticketMarkdown knows beyond
// code spans (headings, bullet and numbered lists, bold, fenced code) renders exactly as it
// always has: one <p class="description"> of plain text, its paragraphs kept by blank lines,
// its code spans as <code>. One that uses any of them renders with ticketMarkdown in a <div>,
// so a heading, a list item or bold text shows as such and not as raw marks. Both paths
// escape every character of the text; the only tags are the renderers' own.
func descriptionHTML(raw string) template.HTML {
	if !hasTicketMarks(raw) {
		return `<p class="description">` + codeSpans(normalizeDescription(raw)) + `</p>`
	}
	return `<div class="description description-md">` + ticketMarkdown(raw) + `</div>`
}

// hasTicketMarks reports whether text has a line ticketMarkdown would render as a heading, a
// list item or fenced code, or bold text outside a code span.
func hasTicketMarks(text string) bool {
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || mdBullet.MatchString(line) || mdNumbered.MatchString(line) || mdHeading.MatchString(trimmed) {
			return true
		}
	}
	return mdBold.MatchString(mdCode.ReplaceAllString(normalizeDescription(text), ""))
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
