package main

import (
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// checkColoured fails unless the coloured HTML is the text, escaped, with only flat
// tk-c/tk-s/tk-n/tk-k spans added.
func checkColoured(t *testing.T, name, text string) {
	t.Helper()
	out := string(colourCode(name, text))
	if strings.Count(out, "<span ") != strings.Count(out, "</span>") {
		t.Fatalf("%s: unbalanced spans", name)
	}
	depth := 0
	for _, piece := range codeSpan.FindAllString(out, -1) {
		if piece == "</span>" {
			depth--
		} else {
			depth++
		}
		if depth < 0 || depth > 1 {
			t.Fatalf("%s: nested or stray span", name)
		}
	}
	plain := codeSpan.ReplaceAllString(out, "")
	if strings.ContainsAny(plain, "<>") {
		t.Fatalf("%s: markup other than the spans", name)
	}
	if plain != html.EscapeString(text) || html.UnescapeString(plain) != text {
		t.Fatalf("%s: the text changed", name)
	}
}

// Every file of every challenge (all of it, not only the workspace) comes out with its text
// unchanged.
func TestColourCodeKeepsText(t *testing.T) {
	files := 0
	if err := filepath.WalkDir(filepath.Join("..", "challenges"), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "node_modules" {
			return filepath.SkipDir
		}
		if !d.Type().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if len(b) > codeViewLimit {
			b = b[:codeViewLimit]
		}
		checkColoured(t, p, strings.ReplaceAll(string(b), "\r\n", "\n"))
		files++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if files < 100 {
		t.Fatalf("only %d files", files)
	}
	// Unfinished pieces, odd bytes and every language end cleanly too.
	for ext := range codeLangs {
		for _, text := range []string{"", "\"", "'", "`", "/*", "'''", "\"\"\"", "#", "--", "\\", "a\\", "\"\\", "x = \"a\\\nb\" // <b>&amp;</b>\n", "é 1.5e3 0x1F ñ", "\xff\x00"} {
			checkColoured(t, "f"+ext, text)
		}
	}
}

func TestColourCodeCases(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"a.go", "func f() string { return `a\\` + \"b\\\"c\" // done <x>\n}", `<span class="tk-k">func</span> f() string { <span class="tk-k">return</span> <span class="tk-s">` + "`a\\`" + `</span> + <span class="tk-s">&#34;b\&#34;c&#34;</span> <span class="tk-c">// done &lt;x&gt;</span>` + "\n}"},
		{"a.go", "x := 42 + 0x1F + 1.5\n/* a\nb */ y", `x := <span class="tk-n">42</span> + <span class="tk-n">0x1F</span> + <span class="tk-n">1.5</span>` + "\n" + `<span class="tk-c">/* a` + "\nb */</span> y"},
		{"a.py", "def f(x):  # note\n    return '''a\n#b'''", `<span class="tk-k">def</span> f(x):  <span class="tk-c"># note</span>` + "\n    " + `<span class="tk-k">return</span> <span class="tk-s">&#39;&#39;&#39;a` + "\n#b&#39;&#39;&#39;</span>"},
		{"q.sql", "SELECT id FROM t -- 'x'\nWHERE a = 'it''s'", `<span class="tk-k">SELECT</span> id <span class="tk-k">FROM</span> t <span class="tk-c">-- &#39;x&#39;</span>` + "\n" + `<span class="tk-k">WHERE</span> a = <span class="tk-s">&#39;it&#39;</span><span class="tk-s">&#39;s&#39;</span>`},
		{"a.ts", "const s = `a ${b}\nc`; // x", `<span class="tk-k">const</span> s = <span class="tk-s">` + "`a ${b}\nc`" + `</span>; <span class="tk-c">// x</span>`},
		{"a.tsx", "<p>Don't</p>\nlet x = 1", "&lt;p&gt;Don" + `<span class="tk-s">&#39;t&lt;/p&gt;</span>` + "\n" + `<span class="tk-k">let</span> x = <span class="tk-n">1</span>`},
		{"a.dart", "final s = 'a\\'b'; /// doc", `<span class="tk-k">final</span> s = <span class="tk-s">&#39;a\&#39;b&#39;</span>; <span class="tk-c">/// doc</span>`},
		{"c.yaml", "key: a#b # real\nurl: \"x#y\"", `key: a#b <span class="tk-c"># real</span>` + "\n" + `url: <span class="tk-s">&#34;x#y&#34;</span>`},
		{"p.json", `{"a": [1, true, null]}`, `{<span class="tk-s">&#34;a&#34;</span>: [<span class="tk-n">1</span>, <span class="tk-k">true</span>, <span class="tk-k">null</span>]}`},
		{"l.asm", "0x10: li r4, 0 ; set", `<span class="tk-n">0x10</span>: li r4, <span class="tk-n">0</span> <span class="tk-c">; set</span>`},
		{"README.md", "# <b>x</b> 'y' 1", "# &lt;b&gt;x&lt;/b&gt; &#39;y&#39; 1"},
		{"Makefile", "if x", "if x"},
		{"a.go", "s := \"no end\nnext", `s := <span class="tk-s">&#34;no end</span>` + "\nnext"},
		{"a.go", "x1 := v2", "x1 := v2"},
	} {
		if got := string(colourCode(c.name, c.in)); got != c.want {
			t.Errorf("colourCode(%s, %q)\n got %s\nwant %s", c.name, c.in, got, c.want)
		}
		checkColoured(t, c.name, c.in)
	}
	// The code view uses it, and the colours come from the theme's variables.
	css, err := assets.ReadFile("static/style.css")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(css), ".tk-c{color:var(--muted)}.tk-s{color:var(--sage)}.tk-n{color:var(--model-blue)}.tk-k{color:var(--teal)}") {
		t.Fatal("token colours missing")
	}
	l := &codeListing{Files: []codeFile{{Path: "main.go", Text: "package main\n", Lines: 1, Size: 13}}, index: map[string]int{"main.go": 0}}
	body, err := renderCodeView("go-001", strings.Repeat("0", 64), l, l.Files[0])
	if err != nil || !strings.Contains(string(body), `<code><span class="tk-k">package</span> main`+"\n</code>") {
		t.Fatalf("code view: %v %s", err, body)
	}
}
