package main

import (
	"html"
	"html/template"
	"path"
	"strings"
)

// Light syntax colouring for the Codebase tab: comments, strings, numbers and keywords, chosen
// by the file's extension, for the languages of the challenges. It only ever wraps pieces of
// the text in <span class="tk-c|tk-s|tk-n|tk-k">: every byte of the file is written once, in
// order, escaped, so the text never changes (a test checks this for every file of every
// challenge). It is a simple scanner, not a parser: a piece it reads wrong (a regex literal, a
// Dart raw string) only gets the wrong colour, and a string never runs past its line unless
// the language lets it. An unknown extension is plain text.

type codeLang struct {
	line      []string  // line comment marks
	block     [2]string // block comment open and close
	quotes    string    // string quotes; such a string ends at its line's end at the latest
	multi     string    // quotes whose strings may span lines (` in Go and TypeScript)
	raw       bool      // the multi-line strings have no escapes (Go raw strings)
	triple    bool      // ''' and """ strings (Python, Dart)
	hashSpace bool      // # starts a comment only at a line's start or after a space (YAML)
	fold      bool      // keywords ignore case (SQL)
	keywords  map[string]bool
}

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

var (
	cLike   = [2]string{"/*", "*/"}
	tsWords = wordSet("abstract any as async await boolean break case catch class const constructor continue debugger declare default delete do else enum export extends false finally for from function get if implements import in instanceof interface keyof let new null number of private protected public readonly return set static string super switch this throw true try type typeof undefined unknown var void while yield")
	cWords  = wordSet("auto bool break case char class const continue default delete do double else enum extern false float for goto if inline int long namespace new nullptr private protected public register return short signed sizeof static struct switch template this true typedef typename union unsigned using virtual void volatile while")
)

var codeLangs = map[string]*codeLang{
	".go":   {line: []string{"//"}, block: cLike, quotes: `"'`, multi: "`", raw: true, keywords: wordSet("break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var nil true false iota")},
	".dart": {line: []string{"//"}, block: cLike, quotes: `"'`, triple: true, keywords: wordSet("abstract as assert async await base break case catch class const continue covariant default deferred do dynamic else enum export extends extension external factory false final finally for get if implements import in interface is late library mixin new null on operator part required rethrow return sealed set show static super switch sync this throw true try typedef var void when while with yield")},
	".ts":   {line: []string{"//"}, block: cLike, quotes: `"'`, multi: "`", keywords: tsWords},
	".tsx":  {line: []string{"//"}, block: cLike, quotes: `"'`, multi: "`", keywords: tsWords},
	".js":   {line: []string{"//"}, block: cLike, quotes: `"'`, multi: "`", keywords: tsWords},
	".jsx":  {line: []string{"//"}, block: cLike, quotes: `"'`, multi: "`", keywords: tsWords},
	".mjs":  {line: []string{"//"}, block: cLike, quotes: `"'`, multi: "`", keywords: tsWords},
	".py":   {line: []string{"#"}, quotes: `"'`, triple: true, keywords: wordSet("False None True and as assert async await break class continue def del elif else except finally for from global if import in is lambda nonlocal not or pass raise return try while with yield match case self")},
	".sql":  {line: []string{"--"}, block: cLike, quotes: `'"`, fold: true, keywords: wordSet("add all alter and as asc begin between by case check commit constraint create cross default delete desc distinct drop else end exists foreign from full group having if in index inner insert integer int into is join key left like limit not null offset on or order outer primary references returning right rollback select set table text then transaction union unique update using values view when where with real boolean varchar timestamp coalesce count sum avg min max over partition")},
	".c":    {line: []string{"//"}, block: cLike, quotes: `"'`, keywords: cWords},
	".h":    {line: []string{"//"}, block: cLike, quotes: `"'`, keywords: cWords},
	".cpp":  {line: []string{"//"}, block: cLike, quotes: `"'`, keywords: cWords},
	".css":  {block: cLike, quotes: `"'`},
	".json": {quotes: `"`, keywords: wordSet("true false null")},
	".yaml": {line: []string{"#"}, hashSpace: true, quotes: `"'`, keywords: wordSet("true false null")},
	".yml":  {line: []string{"#"}, hashSpace: true, quotes: `"'`, keywords: wordSet("true false null")},
	".asm":  {line: []string{";"}},
}

func isIdentStart(c byte) bool {
	return c == '_' || c == '$' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

func isIdentByte(c byte) bool { return isIdentStart(c) || '0' <= c && c <= '9' }

// colourCode is the file's text, escaped, with its comments, strings, numbers and keywords in
// spans.
func colourCode(name, text string) template.HTML {
	lang := codeLangs[strings.ToLower(path.Ext(name))]
	if lang == nil {
		return template.HTML(html.EscapeString(text))
	}
	var b strings.Builder
	done := 0 // text[:done] is written
	span := func(class string, start, end int) {
		b.WriteString(html.EscapeString(text[done:start]))
		b.WriteString(`<span class="tk-` + class + `">` + html.EscapeString(text[start:end]) + `</span>`)
		done = end
	}
	lineEnd := func(i int) int {
		if n := strings.IndexByte(text[i:], '\n'); n >= 0 {
			return i + n
		}
		return len(text)
	}
	// stringEnd is where a string whose body starts at i ends, just past its closing quote q.
	stringEnd := func(i int, q string, multiline, escapes bool) int {
		for i < len(text) {
			switch {
			case escapes && text[i] == '\\' && i+1 < len(text) && (multiline || text[i+1] != '\n'):
				i += 2
			case strings.HasPrefix(text[i:], q):
				return i + len(q)
			case text[i] == '\n' && !multiline:
				return i
			default:
				i++
			}
		}
		return len(text)
	}
	for i := 0; i < len(text); {
		c, rest := text[i], text[i:]
		if comment := func() bool {
			for _, mark := range lang.line {
				if strings.HasPrefix(rest, mark) && (!lang.hashSpace || i == 0 || text[i-1] == ' ' || text[i-1] == '\t' || text[i-1] == '\n') {
					return true
				}
			}
			return false
		}(); comment {
			end := lineEnd(i)
			span("c", i, end)
			i = end
			continue
		}
		if lang.block[0] != "" && strings.HasPrefix(rest, lang.block[0]) {
			end := len(text)
			if n := strings.Index(text[i+len(lang.block[0]):], lang.block[1]); n >= 0 {
				end = i + len(lang.block[0]) + n + len(lang.block[1])
			}
			span("c", i, end)
			i = end
			continue
		}
		if lang.triple && (strings.HasPrefix(rest, `"""`) || strings.HasPrefix(rest, `'''`)) {
			end := stringEnd(i+3, rest[:3], true, true)
			span("s", i, end)
			i = end
			continue
		}
		if strings.IndexByte(lang.multi, c) >= 0 {
			end := stringEnd(i+1, string(c), true, !lang.raw)
			span("s", i, end)
			i = end
			continue
		}
		if strings.IndexByte(lang.quotes, c) >= 0 {
			end := stringEnd(i+1, string(c), false, true)
			span("s", i, end)
			i = end
			continue
		}
		if '0' <= c && c <= '9' {
			end := i + 1
			for end < len(text) && (isIdentByte(text[end]) || text[end] == '.' && end+1 < len(text) && '0' <= text[end+1] && text[end+1] <= '9') {
				end++
			}
			span("n", i, end)
			i = end
			continue
		}
		if isIdentStart(c) {
			end := i + 1
			for end < len(text) && isIdentByte(text[end]) {
				end++
			}
			word := text[i:end]
			if lang.fold {
				word = strings.ToLower(word)
			}
			if lang.keywords[word] {
				span("k", i, end)
			}
			i = end
			continue
		}
		i++
	}
	b.WriteString(html.EscapeString(text[done:]))
	return template.HTML(b.String())
}
