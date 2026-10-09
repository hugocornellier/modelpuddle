package web

import (
	"bytes"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// Elements that never hold a page's main text.
var skipped = map[string]bool{
	"head": true, "script": true, "style": true, "noscript": true, "template": true, "svg": true, "math": true,
	"canvas": true, "iframe": true, "object": true, "video": true, "audio": true, "img": true, "picture": true,
	"nav": true, "footer": true, "aside": true, "form": true, "button": true, "select": true, "dialog": true,
}

var blocks = map[string]bool{
	"p": true, "div": true, "section": true, "article": true, "main": true, "header": true, "figure": true,
	"figcaption": true, "details": true, "summary": true, "dl": true, "dt": true, "dd": true, "blockquote": true,
	"address": true, "table": true,
}

var (
	spaces     = regexp.MustCompile(`\s+`)
	blankLines = regexp.MustCompile(`\n{3,}`)
)

// toMarkdown turns an HTML page into compact markdown: headings, paragraphs,
// lists, links, code and table rows. Scripts, navigation and other page chrome
// are dropped, and <main> (or a lone <article>) is preferred over the body.
func toMarkdown(b []byte, base *url.URL) (title, text string) {
	doc, err := html.Parse(bytes.NewReader(b))
	if err != nil {
		return "", string(b)
	}
	if t := first(doc, func(n *html.Node) bool { return element(n, "title") }); t != nil {
		title = strings.TrimSpace(spaces.ReplaceAllString(textContent(t), " "))
	}
	r := &renderer{base: base}
	r.node(mainContent(doc))
	return title, tidy(r.b.String())
}

func mainContent(doc *html.Node) *html.Node {
	if main := first(doc, isMain); main != nil {
		return main
	}
	var articles []*html.Node
	walk(doc, func(n *html.Node) {
		if element(n, "article") {
			articles = append(articles, n)
		}
	})
	if len(articles) == 1 {
		return articles[0]
	}
	if body := first(doc, func(n *html.Node) bool { return element(n, "body") }); body != nil {
		return body
	}
	return doc
}

type renderer struct {
	b     strings.Builder
	base  *url.URL
	lists []int // one per open list: 0 for bullets, otherwise the next number
}

func (r *renderer) node(n *html.Node) {
	switch n.Type {
	case html.TextNode:
		r.text(n.Data)
		return
	case html.DocumentNode:
		r.children(n)
		return
	case html.ElementNode:
	default:
		return
	}
	if skipped[n.Data] || hidden(n) {
		return
	}
	switch n.Data {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		if heading := r.inline(n); heading != "" {
			r.paragraph()
			r.b.WriteString(strings.Repeat("#", int(n.Data[1]-'0')) + " " + heading)
			r.paragraph()
		}
	case "br":
		r.b.WriteString("\n")
	case "hr":
		r.paragraph()
		r.b.WriteString("---")
		r.paragraph()
	case "pre":
		r.paragraph()
		r.b.WriteString("```\n" + strings.Trim(textContent(n), "\n") + "\n```")
		r.paragraph()
	case "code":
		if code := strings.TrimSpace(spaces.ReplaceAllString(textContent(n), " ")); code != "" {
			r.text("`" + code + "`")
		}
	case "a":
		r.link(n)
	case "ul", "ol":
		next := 0
		if n.Data == "ol" {
			next = 1
		}
		if len(r.lists) == 0 {
			r.paragraph()
		}
		r.lists = append(r.lists, next)
		r.children(n)
		r.lists = r.lists[:len(r.lists)-1]
		if len(r.lists) == 0 {
			r.paragraph()
		}
	case "li":
		r.item(n)
	case "tr":
		var cells []string
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if element(c, "td") || element(c, "th") {
				cells = append(cells, r.inline(c))
			}
		}
		r.line()
		r.b.WriteString("| " + strings.Join(cells, " | ") + " |")
		r.line()
	default:
		if blocks[n.Data] {
			r.paragraph()
			r.children(n)
			r.paragraph()
		} else {
			r.children(n)
		}
	}
}

func (r *renderer) children(n *html.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		r.node(c)
	}
}

// item writes one list item on a single line, with nested lists below it.
func (r *renderer) item(n *html.Node) {
	depth := len(r.lists)
	marker := "- "
	if depth > 0 && r.lists[depth-1] > 0 {
		marker = strconv.Itoa(r.lists[depth-1]) + ". "
		r.lists[depth-1]++
	}
	r.line()
	r.b.WriteString(strings.Repeat("  ", max(0, depth-1)) + marker)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if element(c, "ul") || element(c, "ol") {
			r.node(c)
			continue
		}
		sub := &renderer{base: r.base}
		sub.node(c)
		r.text(sub.b.String())
	}
}

func (r *renderer) link(n *html.Node) {
	label := r.inline(n)
	href := r.resolve(attr(n, "href"))
	switch {
	case label == "":
	case href == "" || href == label:
		r.text(label)
	default:
		r.text("[" + label + "](" + href + ")")
	}
}

func (r *renderer) resolve(href string) string {
	href = strings.TrimSpace(href)
	if href == "" || strings.HasPrefix(href, "#") {
		return ""
	}
	u, err := r.base.Parse(href)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return u.String()
}

// inline renders an element's children as one line of text.
func (r *renderer) inline(n *html.Node) string {
	sub := &renderer{base: r.base}
	sub.children(n)
	return strings.TrimSpace(spaces.ReplaceAllString(sub.b.String(), " "))
}

// text writes text with runs of whitespace collapsed, and no space at the
// start of a line.
func (r *renderer) text(s string) {
	s = spaces.ReplaceAllString(s, " ")
	if r.atBreak() {
		s = strings.TrimLeft(s, " ")
	}
	r.b.WriteString(s)
}

func (r *renderer) atBreak() bool {
	s := r.b.String()
	return s == "" || s[len(s)-1] == ' ' || s[len(s)-1] == '\n'
}

func (r *renderer) line() {
	if s := r.b.String(); s != "" && !strings.HasSuffix(s, "\n") {
		r.b.WriteString("\n")
	}
}

func (r *renderer) paragraph() {
	s := r.b.String()
	switch {
	case s == "" || strings.HasSuffix(s, "\n\n"):
	case strings.HasSuffix(s, "\n"):
		r.b.WriteString("\n")
	default:
		r.b.WriteString("\n\n")
	}
}

func tidy(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t")
	}
	return strings.TrimSpace(blankLines.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

func hidden(n *html.Node) bool {
	for _, a := range n.Attr {
		switch a.Key {
		case "hidden":
			return true
		case "aria-hidden":
			if a.Val == "true" {
				return true
			}
		case "style":
			if strings.Contains(strings.ReplaceAll(a.Val, " ", ""), "display:none") {
				return true
			}
		}
	}
	return false
}

func element(n *html.Node, name string) bool { return n.Type == html.ElementNode && n.Data == name }

func isMain(n *html.Node) bool {
	return element(n, "main") || (n.Type == html.ElementNode && attr(n, "role") == "main")
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func first(n *html.Node, match func(*html.Node) bool) *html.Node {
	if match(n) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := first(c, match); found != nil {
			return found
		}
	}
	return nil
}

func walk(n *html.Node, visit func(*html.Node)) {
	visit(n)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, visit)
	}
}

func textContent(n *html.Node) string {
	var b strings.Builder
	walk(n, func(n *html.Node) {
		switch {
		case n.Type == html.TextNode:
			b.WriteString(n.Data)
		case element(n, "br"):
			b.WriteString("\n")
		}
	})
	return b.String()
}
