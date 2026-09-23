package main

import (
	"html"
	"html/template"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestPrivacyListsAndWrappedText(t *testing.T) {
	c, db, _ := deleteFixture(t)
	a := &app{c: c, db: db, pending: map[string]authPending{}, limits: map[string]bucket{}}
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/privacy", nil))
	if w.Code != 200 {
		t.Fatalf("privacy: HTTP %d", w.Code)
	}
	body := pageWithoutStyle(w.Body.String())
	start := strings.Index(body, `<article class="privacy-page narrow">`)
	end := strings.Index(body, `</article>`)
	if start < 0 || end < start {
		t.Fatal("privacy article missing")
	}
	article := body[start:end]
	if strings.Count(article, `<ul class="policy-list">`) != 1 || strings.Count(article, "</ul>") != 1 {
		t.Fatal("privacy bullets are not one real list")
	}
	source, err := assets.ReadFile("content/privacy.md")
	if err != nil {
		t.Fatal(err)
	}
	var expected []string
	for _, raw := range strings.Split(string(source), "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(raw, "- "):
			expected = append(expected, strings.TrimPrefix(line, "- "))
		case strings.HasPrefix(raw, "  ") && len(expected) > 0 && line != "":
			expected[len(expected)-1] += " " + line
		}
	}
	items := regexp.MustCompile(`(?s)<li>(.*?)</li>`).FindAllStringSubmatch(article, -1)
	if len(items) != len(expected) {
		t.Fatalf("got %d list items, want %d", len(items), len(expected))
	}
	removeTags := regexp.MustCompile(`<[^>]+>`)
	for i, item := range items {
		got := html.UnescapeString(removeTags.ReplaceAllString(item[1], ""))
		want := strings.ReplaceAll(strings.ReplaceAll(expected[i], "**", ""), "`", "")
		if got != want {
			t.Fatalf("bullet %d lost or moved text: got %q, want %q", i+1, got, want)
		}
	}
	if !strings.Contains(items[0][1], "your Google account ID and") || !strings.Contains(items[0][1], "you can change it.") || !strings.Contains(items[0][1], "<strong>Your Google account basics</strong>") {
		t.Fatal("first bullet is incomplete or its lead-in is not bold")
	}
	outsideItems := regexp.MustCompile(`(?s)<li>.*?</li>`).ReplaceAllString(article, "")
	outsideText := html.UnescapeString(removeTags.ReplaceAllString(outsideItems, ""))
	for _, raw := range strings.Split(string(source), "\n") {
		if strings.HasPrefix(raw, "  ") && strings.TrimSpace(raw) != "" && strings.Contains(outsideText, strings.TrimSpace(raw)) {
			t.Fatalf("bullet continuation escaped its list item: %q", strings.TrimSpace(raw))
		}
	}
	if !strings.Contains(article, "This page explains what we collect, why, and what appears on the site.") || !strings.Contains(article, "<strong>Everything you submit is visible to everyone:</strong>") {
		t.Fatal("wrapped paragraph or bold paragraph text is wrong")
	}
	if strings.Contains(article, "<script") || strings.Contains(article, " style=") {
		t.Fatal("privacy rendered unsafe markup")
	}
}

func TestPrivacyBoldEscapesContent(t *testing.T) {
	tmpl := template.Must(template.New("inline").Parse(`{{range .}}{{if .Bold}}<strong>{{.Text}}</strong>{{else}}{{.Text}}{{end}}{{end}}`))
	var out strings.Builder
	if err := tmpl.Execute(&out, privacyParts("**<script>** and <b>")); err != nil {
		t.Fatal(err)
	}
	if out.String() != "<strong>&lt;script&gt;</strong> and &lt;b&gt;" {
		t.Fatalf("privacy inline content was not escaped: %q", out.String())
	}
}
