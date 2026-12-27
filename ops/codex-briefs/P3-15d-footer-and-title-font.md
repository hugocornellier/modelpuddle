# Brief P3-15d: footer at the bottom, preload the title font

Review of P3-15b/c passed (colours, rotation, Settings errors, inline CSS hash verified independently). Two small items:

1. On short pages (Settings, an empty profile) the footer sits right after the content with empty space below it (a
   player reported it). Make the page fill at least the viewport height and push the footer to the bottom: for
   example `body{min-height:100vh;min-height:100dvh;display:flex;flex-direction:column}` and the main content
   `flex:1 0 auto`. Long pages must look exactly as today; nothing may overflow sideways at 390 px.
2. Also preload `/static/plex-sans-semibold.woff2` (the page titles use it; a Firefox HAR showed it requested last, so
   titles swap font late on a first visit). Same form as the other two preloads.

Tests: the preload set is exactly the three fonts; the layout rule is present. Same rules; clean-environment
`go vet ./...` and `go test -count=1 ./...`; report changes per file.
