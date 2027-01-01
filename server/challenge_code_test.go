package main

import (
	"context"
	"html"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// codeFixture publishes the abc-001 fixture with a few more workspace files: a README, a file
// holding HTML, a binary file, a lockfile over 256 KB, a nested folder, a dotfile, an empty
// folder and a node_modules folder.
func codeFixture(t *testing.T) *app {
	t.Helper()
	source := fixtureChallenge(t)
	extra := map[string]string{
		"repo/README.md":               "# Fix it\n",
		"repo/src/page.html":           "<script>alert(1)</script> & done\n\tindented\n",
		"repo/src/lib/util.js":         "x\n",
		"repo/assets/logo.bin":         "\x00\x01\x02",
		"repo/.gitignore":              "node_modules\n",
		"repo/package-lock.json":       strings.Repeat(`{"a":1}`+"\n", 40000),
		"repo/node_modules/x/index.js": "dependency",
		"secret/solution.patch":        "the answer",
		"tests/public/visible.test.js": "public test",
		"secret/tests/grade/b.test.js": "hidden test",
		"scripts/other.sh":             "#!/bin/sh\n",
	}
	for name, content := range extra {
		p := filepath.Join(source, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(source, "repo", "empty", "deeper"), 0700); err != nil {
		t.Fatal(err)
	}
	c := config{dataDir: t.TempDir()}
	db, err := openDB(c.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := publishChallenge(context.Background(), c, db, source, func(context.Context, string, string, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	return &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
}

func codeGet(t *testing.T, a *app, target, frame string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("GET", target, nil)
	if frame != "" {
		req.Header.Set("Turbo-Frame", frame)
	}
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, req)
	return w
}

var codeSpan = regexp.MustCompile(`<span class="tk-[cskn]">|</span>`)

var codeTreeFile = regexp.MustCompile(`data-file="([^"]*)"`)

// The files of the fixture's workspace, in tree order: at each level folders first, then
// files, each by name.
var codeFixtureFiles = []string{"assets/logo.bin", "src/lib/util.js", "src/a.js", "src/page.html", ".gitignore", "README.md", "package-lock.json", "package.json"}

func TestChallengeCodeRoute(t *testing.T) {
	a := codeFixture(t)
	w := codeGet(t, a, "/c/abc-001/code", "challenge-code")
	body := w.Body.String()
	if w.Code != 200 || w.Header().Get("X-Robots-Tag") != "noindex, nofollow" || !strings.HasPrefix(w.Header().Get("Cache-Control"), "private") || w.Header().Get("ETag") == "" {
		t.Fatalf("code route: %d %v", w.Code, w.Header())
	}
	var listed []string
	for _, m := range codeTreeFile.FindAllStringSubmatch(body, -1) {
		listed = append(listed, m[1])
	}
	if !reflect.DeepEqual(listed, codeFixtureFiles) {
		t.Fatalf("listed files: %q", listed)
	}
	if !strings.HasPrefix(body, `<turbo-frame id="challenge-code"`) || strings.Contains(body, "<html") ||
		!strings.Contains(body, `data-file="README.md" rel="nofollow" aria-current="page">README.md</a>`) || strings.Count(body, `aria-current="page"`) != 1 ||
		!strings.Contains(body, `<span class="code-path">README.md</span><small>1 line · 9 bytes</small>`) ||
		!strings.Contains(body, `<summary>assets</summary>`) || !strings.Contains(body, `<summary>lib</summary>`) || strings.Contains(body, "empty") ||
		!strings.Contains(body, `<code># Fix it`+"\n</code>") {
		t.Fatalf("first file or tree markup: %s", body)
	}
	for _, hidden := range []string{"node_modules", "secret", "solution", "visible.test", "grade", "challenge.yaml", "description.md", "run-tests", "other.sh"} {
		if strings.Contains(body, hidden) {
			t.Fatalf("not model-visible but shown: %s", hidden)
		}
	}

	// A file holding HTML shows as text, with its line count and numbers; the tree marks it.
	w = codeGet(t, a, "/c/abc-001/code?file=src%2Fpage.html", "challenge-code")
	body = w.Body.String()
	if w.Code != 200 || strings.Contains(body, "<script>") ||
		!strings.Contains(body, "<code>&lt;script&gt;alert(1)&lt;/script&gt; &amp; done\n\tindented\n</code>") ||
		!strings.Contains(body, `<pre class="code-gutter" aria-hidden="true">1`+"\n"+`2</pre>`) ||
		!strings.Contains(body, `<small>2 lines · 43 bytes</small>`) ||
		!strings.Contains(body, `data-file="src/page.html" rel="nofollow" aria-current="page"`) || strings.Count(body, `aria-current="page"`) != 1 ||
		!strings.Contains(body, `href="/c/abc-001/code?file=src%2Flib%2Futil.js"`) {
		t.Fatalf("html file: %s", body)
	}

	// Binary and over-size files.
	if body := codeGet(t, a, "/c/abc-001/code?file=assets/logo.bin", "challenge-code").Body.String(); !strings.Contains(body, `<p class="code-note">binary file, 3 bytes</p>`) || strings.Contains(body, "code-gutter") {
		t.Fatalf("binary file: %s", body)
	}
	w = codeGet(t, a, "/c/abc-001/code?file=package-lock.json", "challenge-code")
	body = w.Body.String()
	shown := body[strings.Index(body, `<pre class="code-text"><code>`)+len(`<pre class="code-text"><code>`) : strings.Index(body, `</code></pre>`)]
	if w.Code != 200 || !strings.Contains(body, `<p class="code-note">This file is 312.5 KB. Only the first 256 KB are shown.</p>`) ||
		!strings.Contains(body, `<small>32768 lines · 312.5 KB</small>`) ||
		strings.Count(shown, "\n") != 32768 || len(html.UnescapeString(codeSpan.ReplaceAllString(shown, ""))) != codeViewLimit {
		t.Fatalf("cut file: %d %d", strings.Count(shown, "\n"), len(shown))
	}

	// Paths are only ever looked up in the listing.
	for _, target := range []string{"/c/abc-001/code?file=nope.js", "/c/abc-001/code?file=..%2F..%2Fetc%2Fpasswd", "/c/abc-001/code?file=../../etc/passwd", "/c/abc-001/code?file=secret%2Fsolution.patch", "/c/abc-001/code?file=node_modules%2Fx%2Findex.js", "/c/abc-001/code?file=%2FREADME.md", "/c/abc-001/code?file=", "/c/zzz-999/code", "/c/..%2F..%2Fetc/code"} {
		if w := codeGet(t, a, target, "challenge-code"); w.Code != 404 || w.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
			t.Fatalf("%s: %d %v", target, w.Code, w.Header())
		}
	}

	// The same answer again is a 304; outside the frame the reader goes to the page.
	etag := codeGet(t, a, "/c/abc-001/code?file=src%2Fa.js", "challenge-code").Header().Get("ETag")
	req := httptest.NewRequest("GET", "/c/abc-001/code?file=src%2Fa.js", nil)
	req.Header.Set("Turbo-Frame", "challenge-code")
	req.Header.Set("If-None-Match", etag)
	rec := httptest.NewRecorder()
	a.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match: %d", rec.Code)
	}
	if w := codeGet(t, a, "/c/abc-001/code?file=src%2Fa.js", ""); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/c/abc-001?view=code&file=src%2Fa.js" || w.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
		t.Fatalf("outside the frame: %d %v", w.Code, w.Header())
	}
}

// dialogPart splits a challenge page into the code dialog and everything outside it.
func dialogPart(t *testing.T, page string) (dialog, outside string) {
	t.Helper()
	start := strings.Index(page, `<dialog class="info-dialog code-dialog"`)
	if start < 0 {
		t.Fatalf("no code dialog: %s", page)
	}
	end := start + strings.Index(page[start:], "</dialog>") + len("</dialog>")
	return page[start:end], page[:start] + page[end:]
}

func TestChallengeCodeDialog(t *testing.T) {
	a := codeFixture(t)
	if _, err := a.db.Exec("UPDATE challenges SET description=? WHERE id='abc-001'", "Fix the bug in\n`src/a.js` <b>now</b>.\n\n- one\n- two"); err != nil {
		t.Fatal(err)
	}
	w := codeGet(t, a, "/c/abc-001", "")
	page := w.Body.String()
	if w.Code != 200 || w.Header().Get("X-Robots-Tag") != "" {
		t.Fatalf("page: %d %v", w.Code, w.Header())
	}
	dialog, outside := dialogPart(t, page)
	if !strings.Contains(outside, `<a class="button primary code-open" href="/c/abc-001?view=details" data-code-open`) || !strings.Contains(outside, ">View Codebase and Details</a>") {
		t.Fatal("button missing")
	}
	for _, gone := range []string{"Challenge facts", "Play it", "This challenge never changes.", "<dt>Mode</dt>", "puddle login"} {
		if strings.Contains(outside, gone) {
			t.Fatalf("still outside the dialog: %s", gone)
		}
	}
	if strings.Contains(dialog, `data-path="/c/abc-001" open`) || !strings.Contains(dialog, `data-code-tab="details" data-turbo-prefetch="false" aria-current="page">Ticket details</a>`) ||
		!strings.Contains(dialog, `<div class="code-panel off" data-code-panel="code"><turbo-frame id="challenge-code" src="/c/abc-001/code" loading="lazy"`) {
		t.Fatalf("closed dialog: %s", dialog)
	}
	for _, want := range []string{
		"<p>Fix the bug in <code>src/a.js</code> &lt;b&gt;now&lt;/b&gt;.</p><ul><li>one</li><li>two</li></ul>",
		"<h3 class=\"section-label\">Challenge facts</h3>", "<dt>Mode</dt><dd>Agentic</dd>", "<dt>Tests</dt>", "<dt>Context window</dt>", "<dt>Thinking</dt>", "<dt>Acceptance</dt>",
		"<h3 class=\"section-label\">Play it</h3>", `<span class="ps">$ </span>puddle login`, "--challenge abc-001 --submit</pre>",
		`<p class="notice">This challenge never changes. If it turns out to be broken, a fixed version ships under a new ID.</p>`,
		`<a class="info-dialog-close" href="/c/abc-001" data-code-close aria-label="Close"`,
	} {
		if !strings.Contains(dialog, want) {
			t.Fatalf("dialog lacks %q: %s", want, dialog)
		}
	}
	// Failed runs only shows when there are failed runs; its row sits in the dialog.
	start := strings.Index(challengeBody, "<dialog")
	if start < 0 || !strings.Contains(challengeBody[start:strings.Index(challengeBody, "</dialog>")], "<dt>Failed runs</dt>") {
		t.Fatal("Failed runs fact not in the dialog")
	}

	// ?view=details: open on the ticket, and the board's own parameters are kept.
	page = codeGet(t, a, "/c/abc-001?sort=tokens&model=old&view=details", "").Body.String()
	dialog, _ = dialogPart(t, page)
	if !strings.Contains(dialog, `data-path="/c/abc-001" open>`) || !strings.Contains(dialog, `<div class="code-panel ticket-panel" data-code-panel="details">`) ||
		!strings.Contains(dialog, `<div class="code-panel off" data-code-panel="code">`) ||
		!strings.Contains(dialog, `href="/c/abc-001?sort=tokens" data-code-close`) ||
		!strings.Contains(dialog, `href="/c/abc-001?sort=tokens&amp;view=code" data-code-tab="code" data-turbo-prefetch="false">Codebase</a>`) ||
		!strings.Contains(page, `href="/c/abc-001?sort=tokens&amp;view=details" data-code-open`) || strings.Contains(page, "model=old") {
		t.Fatalf("view=details: %s", dialog)
	}

	// ?view=code: open on the code, its first file shown in place.
	w = codeGet(t, a, "/c/abc-001?view=code", "")
	dialog, _ = dialogPart(t, w.Body.String())
	if w.Code != 200 || w.Header().Get("X-Robots-Tag") != "noindex" || !strings.Contains(dialog, `data-path="/c/abc-001" open>`) ||
		!strings.Contains(dialog, `data-code-tab="code" data-turbo-prefetch="false" aria-current="page">Codebase</a>`) ||
		!strings.Contains(dialog, `<div class="code-panel ticket-panel off" data-code-panel="details">`) ||
		!strings.Contains(dialog, `<div class="code-panel" data-code-panel="code"><turbo-frame id="challenge-code" data-turbo-prefetch="false"><div class="code-view" data-code-file="README.md">`) {
		t.Fatalf("view=code: %d %s", w.Code, dialog)
	}
	w = codeGet(t, a, "/c/abc-001?view=code&file=src%2Fpage.html", "")
	dialog, _ = dialogPart(t, w.Body.String())
	if w.Code != 200 || !strings.Contains(dialog, `data-code-file="src/page.html"`) || !strings.Contains(dialog, "&lt;script&gt;alert(1)&lt;/script&gt; &amp; done") || strings.Contains(dialog, "<script>") {
		t.Fatalf("view=code&file: %d %s", w.Code, dialog)
	}
	for _, target := range []string{"/c/abc-001?view=code&file=nope.js", "/c/abc-001?view=code&file=..%2F..%2Fetc%2Fpasswd"} {
		if w := codeGet(t, a, target, ""); w.Code != 404 {
			t.Fatalf("%s: %d", target, w.Code)
		}
	}
	// Any other view is the closed dialog; the board's frame requests are not changed.
	if page := codeGet(t, a, "/c/abc-001?view=other", "").Body.String(); strings.Contains(page, `data-path="/c/abc-001" open`) {
		t.Fatal("unknown view opened the dialog")
	}
	if frame := codeGet(t, a, "/c/abc-001?sort=tokens", "leaderboard").Body.String(); strings.Contains(frame, "code-dialog") || !strings.HasPrefix(frame, `<turbo-frame id="leaderboard"`) {
		t.Fatalf("board frame: %s", frame)
	}
}

// The button that opens the dialog sits under the title and its tags, before the short
// description and the board, once per page, and it leads to the ticket details with the board's
// settings kept.
func TestChallengeCodeButtonAtTop(t *testing.T) {
	a := codeFixture(t)
	for target, href := range map[string]string{
		"/c/abc-001":                          "/c/abc-001?view=details",
		"/c/abc-001?sort=tokens":              "/c/abc-001?sort=tokens&amp;view=details",
		"/c/abc-001?sort=tokens&view=code":    "/c/abc-001?sort=tokens&amp;view=details",
		"/c/abc-001?sort=tokens&view=details": "/c/abc-001?sort=tokens&amp;view=details",
	} {
		w := codeGet(t, a, target, "")
		_, page := dialogPart(t, w.Body.String())
		button := `<a class="button primary code-open" href="` + href + `" data-code-open aria-haspopup="dialog" aria-controls="code-dialog" data-turbo-prefetch="false">View Codebase and Details</a>`
		// The page carries theme.js inline, which names data-code-open too, so count the label.
		if w.Code != 200 || strings.Count(page, button) != 1 || strings.Count(page, ">View Codebase and Details</a>") != 1 {
			t.Fatalf("%s: status %d, want the button once: %s", target, w.Code, button)
		}
		last := -1
		for _, part := range []string{"<h1>", `<div class="model-tags">`, button, `<p class="description">`, `<turbo-frame id="leaderboard"`} {
			at := strings.Index(page, part)
			if at <= last {
				t.Fatalf("%s: %q is missing or out of order", target, part)
			}
			last = at
		}
	}
}

func TestChallengeCodeWithoutBundle(t *testing.T) {
	c, db, _ := deleteFixture(t)
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	for _, target := range []string{"/c/abc-001", "/c/abc-001?view=details", "/c/abc-001?view=code"} {
		w := codeGet(t, a, target, "")
		dialog, outside := dialogPart(t, w.Body.String())
		if w.Code != 200 || !strings.Contains(outside, ">View Codebase and Details</a>") || !strings.Contains(dialog, "Challenge facts") ||
			!strings.Contains(dialog, `<p class="code-note">The code for this challenge is not available.</p>`) || strings.Contains(dialog, "<turbo-frame") {
			t.Fatalf("%s: %d %s", target, w.Code, dialog)
		}
	}
	if w := codeGet(t, a, "/c/abc-001/code", "challenge-code"); w.Code != 404 {
		t.Fatalf("code route without a bundle: %d", w.Code)
	}
	// A stored digest whose file is gone is the same as no bundle.
	if _, err := db.Exec("UPDATE challenges SET bundle_sha256=? WHERE id='abc-001'", strings.Repeat("ab", 32)); err != nil {
		t.Fatal(err)
	}
	if w := codeGet(t, a, "/c/abc-001?view=code", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "The code for this challenge is not available.") {
		t.Fatalf("missing bundle file: %d", w.Code)
	}
	if w := codeGet(t, a, "/c/abc-001/code", "challenge-code"); w.Code != 404 {
		t.Fatalf("code route, missing bundle file: %d", w.Code)
	}
}

// TestChallengeCodeEveryChallenge builds every challenge's bundle the way publish does and
// checks that the Codebase tab lists exactly the model's workspace: the regular files under
// repo/ that the bundle carries (no node_modules, .git or dist), and nothing of secret/, the
// tests or the scripts.
func TestChallengeCodeEveryChallenge(t *testing.T) {
	dirs, err := filepath.Glob(filepath.Join("..", "challenges", "*", "challenge.yaml"))
	if err != nil || len(dirs) < 10 {
		t.Fatalf("challenges: %v %d", err, len(dirs))
	}
	for _, yaml := range dirs {
		root := filepath.Dir(yaml)
		meta, err := readChallenge(root)
		if err != nil {
			t.Fatalf("%s: %v", root, err)
		}
		bundle, _, err := buildChallengeBundle(root, meta)
		if err != nil {
			t.Fatalf("%s: %v", root, err)
		}
		l, err := codeListingFromBundle(bundle)
		if err != nil {
			t.Fatalf("%s: %v", root, err)
		}
		var want, listed []string
		texts := map[string]bool{}
		filepath.WalkDir(filepath.Join(root, "repo"), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				t.Fatal(err)
			}
			if d.IsDir() && (d.Name() == "node_modules" || d.Name() == ".git" || d.Name() == "dist") {
				return filepath.SkipDir
			}
			if d.Type().IsRegular() {
				rel, _ := filepath.Rel(filepath.Join(root, "repo"), p)
				want = append(want, filepath.ToSlash(rel))
			}
			return nil
		})
		for _, f := range l.Files {
			listed = append(listed, f.Path)
			texts[f.Text] = true
			for _, part := range strings.Split(f.Path, "/") {
				if part == "secret" || part == "node_modules" {
					t.Fatalf("%s lists %s", root, f.Path)
				}
			}
			if got, ok := l.file(f.Path); !ok || got.Path != f.Path {
				t.Fatalf("%s: index out of step at %s", root, f.Path)
			}
		}
		sort.Strings(want)
		got := append([]string(nil), listed...)
		sort.Strings(got)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s lists %q, workspace has %q", root, got, want)
		}
		if len(listed) == 0 || l.First == "" {
			t.Fatalf("%s: nothing to show", root)
		}
		for i := 1; i < len(listed); i++ {
			if !treeLess(listed[i-1], listed[i]) {
				t.Fatalf("%s: %s before %s", root, listed[i-1], listed[i])
			}
		}
		// No hidden test, reference solution or public test file shows up under another name.
		for _, top := range []string{"secret", "tests"} {
			filepath.WalkDir(filepath.Join(root, top), func(p string, d fs.DirEntry, err error) error {
				if err != nil || !d.Type().IsRegular() {
					return nil
				}
				b, _ := os.ReadFile(p)
				if len(b) > 40 && texts[strings.ReplaceAll(string(b), "\r\n", "\n")] {
					rel, _ := filepath.Rel(root, p)
					if _, inRepo := l.file(strings.TrimPrefix(filepath.ToSlash(rel), top+"/")); !inRepo || top == "secret" {
						t.Fatalf("%s: the text of %s is shown", root, rel)
					}
				}
				return nil
			})
		}
		// Every file renders, and the shown text is the file's text.
		for _, f := range l.Files {
			body, err := renderCodeView(meta.ID, strings.Repeat("0", 64), l, f)
			if err != nil || !strings.Contains(string(body), `data-code-file="`+html.EscapeString(f.Path)+`"`) {
				t.Fatalf("%s %s: %v", root, f.Path, err)
			}
			if !f.Binary && !f.Cut {
				disk, err := os.ReadFile(filepath.Join(root, "repo", filepath.FromSlash(f.Path)))
				if err != nil || strings.ReplaceAll(string(disk), "\r\n", "\n") != f.Text {
					t.Fatalf("%s %s: text differs", root, f.Path)
				}
			}
		}
	}
}

func TestTicketMarkdown(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"One line\nwrapped here.\n\nSecond.", "<p>One line wrapped here.</p><p>Second.</p>"},
		{"# Title\n## Sub **x**", "<h4>Title</h4><h4>Sub <strong>x</strong></h4>"},
		{"Intro:\n- a\n- b `c<d`\n  more of b\n\nAfter.", "<p>Intro:</p><ul><li>a</li><li>b <code>c&lt;d</code> more of b</li></ul><p>After.</p>"},
		{"1. one\nwrapped one\n\n2. two\n\nEnd.", "<ol><li>one wrapped one</li><li>two</li></ol><p>End.</p>"},
		{"3. three\n4. four", `<ol start="3"><li>three</li><li>four</li></ol>`},
		{"Code:\n```go\nif a < b && c {\n\treturn \"x\"\n}\n```\nDone.", "<p>Code:</p><pre><code>if a &lt; b &amp;&amp; c {\n\treturn &#34;x&#34;\n}</code></pre><p>Done.</p>"},
		{"<script>alert(1)</script>\n<img src=x onerror=alert(1)>", "<p>&lt;script&gt;alert(1)&lt;/script&gt; &lt;img src=x onerror=alert(1)&gt;</p>"},
		{"[click](javascript:alert(1)) and <a href=\"javascript:alert(1)\">x</a>", "<p>[click](javascript:alert(1)) and &lt;a href=&#34;javascript:alert(1)&#34;&gt;x&lt;/a&gt;</p>"},
		{"Line\r\nnext", "<p>Line next</p>"},
		{"Code only: `**x**`, `# y` and `a*b`.", "<p>Code only: <code>**x**</code>, <code># y</code> and <code>a*b</code>.</p>"},
		{"one * star, a #tag and one ` backtick", "<p>one * star, a #tag and one ` backtick</p>"},
		{"1. **One.** The first\n   goes on `#x`.\n2. **Two.** Second.", "<ol><li><strong>One.</strong> The first goes on <code>#x</code>.</li><li><strong>Two.</strong> Second.</li></ol>"},
		{"```\nnot closed <b>", "<pre><code>not closed &lt;b&gt;</code></pre>"},
		{"", ""},
	} {
		if got := string(ticketMarkdown(c.in)); got != c.want {
			t.Errorf("ticketMarkdown(%q)\n got %s\nwant %s", c.in, got, c.want)
		}
	}
	// Every real ticket renders with no tag other than the renderer's own, and nothing lost.
	tags := regexp.MustCompile(`</?([a-z0-9]+)[^>]*>`)
	allowed := map[string]bool{"p": true, "h4": true, "ul": true, "ol": true, "li": true, "pre": true, "code": true, "strong": true}
	files, _ := filepath.Glob(filepath.Join("..", "challenges", "*", "description.md"))
	if len(files) < 10 {
		t.Fatalf("tickets: %d", len(files))
	}
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		out := string(ticketMarkdown(string(b)))
		for _, m := range tags.FindAllStringSubmatch(out, -1) {
			if !allowed[m[1]] || strings.Contains(m[0], "=") && !strings.HasPrefix(m[0], `<ol start="`) {
				t.Fatalf("%s: tag %s", p, m[0])
			}
		}
		// The words come out as they went in, less the Markdown marks.
		words := func(s string) string {
			return strings.Join(strings.Fields(strings.NewReplacer("**", "", "`", "").Replace(s)), " ")
		}
		var in []string
		fenced := false
		for _, line := range strings.Split(string(b), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "```") {
				fenced = !fenced
				continue
			}
			if !fenced {
				line = ticketMark.ReplaceAllString(line, "")
			}
			in = append(in, line)
		}
		if got, want := words(html.UnescapeString(inlineTags.ReplaceAllString(tags.ReplaceAllString(inlineTags.ReplaceAllString(out, "\x00"), " "), ""))), words(strings.Join(in, "\n")); got != want || got == "" {
			t.Fatalf("%s: text changed\n got %s\nwant %s", p, got, want)
		}
	}
}

var inlineTags = regexp.MustCompile(`</?(code|strong)>|\x00`)

var ticketMark = regexp.MustCompile(`^\s*(#{1,6}|[-*+]|\d+[.)])\s+`)

// The dialog's script and styles: the few lines in theme.js, and the layout rules the brief
// asks for (line numbers not selectable, tabs 4 wide, the phone layout).
func TestChallengeCodeAssets(t *testing.T) {
	js, err := assets.ReadFile("static/theme.js")
	if err != nil {
		t.Fatal(err)
	}
	css, err := assets.ReadFile("static/style.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"a[data-code-open]", "[data-code-tab]", "[data-code-close]", "[data-code-files]", "history.replaceState", "turbo:frame-load", "showModal", "initCodeDialog();"} {
		if !strings.Contains(string(js), want) {
			t.Fatalf("theme.js lacks %s", want)
		}
	}
	for _, want := range []string{".info-dialog.code-dialog{width:min(1120px,94vw);height:86vh;", ".code-view{display:grid;grid-template-columns:260px minmax(0,1fr)", "user-select:none", "tab-size:4", ".code-scroll{flex:1 1 auto;min-height:0;overflow:auto}", "@media(max-width:700px){.info-dialog.code-dialog{width:100vw;height:100vh;", ".js .code-side:not(.open) .code-tree{display:none}"} {
		if !strings.Contains(string(css), want) {
			t.Fatalf("style.css lacks %s", want)
		}
	}
}
