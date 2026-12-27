# Brief P3-15e: privacy page bullets break after their first line (live bug)

`content/privacy.md` wraps each bullet over several lines, with continuation lines indented two spaces. The page's
renderer (`privacy` in pages.go) treats each continuation line as a new paragraph, so every bullet shows its first line
in the list style and the rest as a loose paragraph (visible on the live site in Chrome and Firefox). It also strips
`**bold**` markers without rendering bold.

1. Join a bullet's indented continuation lines into that bullet (one list item per `- `), and render the items as a real
   `<ul><li>` list (style it like the current `.policy-list` look, or better, consistent with the site).
2. Render `**text**` as `<strong>` (escaped content; html/template, no `template.HTML` from raw input).
3. Plain paragraphs that wrap over several lines are also joined into one paragraph.

Tests: the rendered privacy page has one `<li>` per bullet in the file, each containing its full text (for example the
first item contains both "your Google account ID and" and "you can change it."); bold lead-ins render as `<strong>`; no
bullet text appears outside its `<li>`. Same rules; clean-environment `go vet ./...` and `go test -count=1 ./...`; report
changes per file.
