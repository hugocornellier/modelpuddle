# Brief P2-12c: the challenge page while first-time setup runs

Reviewer's fresh-HOME TUI run (plain `puddle`, no Node on PATH) worked end to end: list, setup (~25 s), play, results
`All 3 included tests passed`, 4,856 tokens. It is a new player's first screen, and while setup runs it says:

- `Setting up this challenge to show its description…` in the description area, and the real progress line
  (`Setting up Node 22.20.0…`, `Installing challenge dependencies…`) far below, under the key hints;
- `Included tests  0` (not known yet);
- `↵  Start challenge`, although Enter is ignored until setup finishes.

While a challenge is being set up (and only then):

- the description area shows the current progress line (the same texts as today), plus `First time only.` under it;
- `Included tests` shows `-`;
- the hint reads `Setting up…    m models · esc back` instead of `↵  Start challenge    m models · esc back`;
- the separate progress line under the hints is not shown (it moved up).

When setup finishes, the page is exactly as today (description, real test count, `↵  Start challenge`). A setup
failure keeps today's error text and lets the player retry with Enter. Nothing the model sees changes; only TUI text on
the challenge page. Update the TUI tests/goldens for the setup state. Same rules as P2-12 (no commits, never write
`cli/build/puddle` or `~/.local/bin/puddle`, nothing that talks to Ollama, no em dashes); clean-environment
`go vet ./...` and `go test -count=1 ./...` from `cli/`; report changes per file.
