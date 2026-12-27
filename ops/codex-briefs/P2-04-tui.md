# Brief P2-04: the full-screen puddle TUI

The harness engine is accepted (P2-01 to P2-03). The owner wants a real interface before
playing: a mix of Claude Code and opencode, LeetCode-like challenge browsing, clearly visible
model selection, stylish and colourful. Build it ON TOP of the existing engine: no duplicated
agent logic. Same boundaries (only `cli/`), same clean-environment rule, same evidence rules.

## Entry points

- `puddle` (no arguments) opens the TUI.
- `puddle play <challenge-dir> --model <m>` opens the TUI directly on that challenge's play
  screen. `--plain` keeps today's line REPL. `--script <file>` always uses the plain path
  (tests and determinism checks depend on it: do not change its behaviour or output).
- Challenges come from a directory: `--challenges <dir>`, else `$PUDDLE_CHALLENGES`, else
  `../challenges` relative to the working directory. Each subdirectory with a
  `challenge.yaml` is a challenge. (Later they will come from the server.)

## Screens

1. **Challenge list (home).** A small wordmark header, the selected model badge top-right, and
   a table: ID, title, difficulty (colour-coded easy/medium/hard, from `challenge.yaml`
   `difficulty`), status (Solved / Attempted / blank), your best token count. Status and best
   come from LOCAL history: scan `$PUDDLE_HOME/runs/*/trace.jsonl`; a run counts as solved if it
   ended `done` with all public tests passing; best = lowest `total_tokens` among solved runs.
   `↑↓`/`j k` move, `enter` open, `/` filter by text, `m` model picker, `q` quit, `?` help.
2. **Challenge page.** Title, difficulty, the description rendered as markdown, a one-line
   Mode 1 reminder ("you see code only when the model shows it"), public/hidden test counts,
   your best for this challenge (and with which model), the featured model. `enter` start,
   `m` model picker, `esc` back.
3. **Model picker.** Models from Ollama `/api/tags`: name, parameter size, quantization, disk
   size, capabilities. Mark the challenge's `featured_model` with a star. The chosen model is
   remembered in `$PUDDLE_HOME/settings.json` and shown as a coloured badge in the header of
   EVERY screen. If Ollama is unreachable, say so clearly instead of crashing.
4. **Play screen** (Claude Code / opencode feel):
   - header bar: challenge id + title, model badge, harness version;
   - scrolling transcript: your messages; the model's text streaming live, rendered as markdown
     once each reply completes; each tool call as a styled one-liner with an icon and its
     one-line summary (e.g. `✎ edit_file src/useProfile.ts   1 edit`,
     `▶ run_tests   ✓ 3 passed` in green or `✗ 1 failed` in red); `[interrupted]` and
     `[reply cut at 2048 tokens]` markers; a spinner while the model is thinking;
   - input box at the bottom: `enter` sends; `ctrl+j` inserts a newline; up-arrow in an empty box
     recalls your previous message;
   - status bar: total tokens (with in/out split), turns, elapsed time, last test result, and key
     hints;
   - `esc` interrupts the current reply (like Claude Code); `ctrl+c` also interrupts; `ctrl+c`
     while idle shows "press ctrl+c again to quit" and only a second press quits (run ends
     `abandoned`); `/done` and `/quit` work as today; `pgup`/`pgdn` scroll.
5. **Results screen** (after `/done`): big pass/fail banner for the public tests, tokens (in/out),
   turns, time, comparison with your previous best for this challenge + model, the `final.patch`
   path, and "Hidden tests run when you submit (coming soon)". `enter` back to the list, `r`
   retry the same challenge.

## Rules

- **Mode 1 holds in the TUI:** never show the workspace path or raw tool results during play.
  (The final.patch path on the results screen is fine: the run is over.)
- **Never read `secret/`.** The TUI may read only `challenge.yaml`, `description.md`, `repo/`,
  `tests/public`, and `scripts/run-tests.sh`. Hidden tests are never run locally.
- **Style:** brand colours from the logo are the accents: navy `#2d3044` / `#36384d`, teal
  `#4da5c6` / `#4698b9`; plus a clear green for pass and red for fail. Use adaptive colours so it
  reads well on both dark and light terminal backgrounds. Keep every colour and style in one
  theme file. Minimum size 80x24; below that, show a "make the window bigger" message.
- **Dependencies:** you may add Charm's `charm.land/bubbletea/v2`, `charm.land/bubbles/v2`,
  `charm.land/lipgloss/v2`, a markdown renderer compatible with them (e.g. glamour, whichever
  version actually works with lipgloss v2; justify it), and Charm's `teatest` for tests only.
  Nothing else without justification. Check real versions with `go list -m -versions`.
- The engine's behaviour, trace format, token accounting and determinism must not change.
  The reviewer will re-run the P2-03 determinism check in `--script` mode and expect exactly
  9,636 tokens again.

## Tests and visual evidence

- Tests (teatest or direct Update/View calls) for: list navigation and filter; opening a
  challenge; picking a model (persisted, and shown in the header); a play session against the
  existing validating fake Ollama showing streamed text, tool lines and a status update;
  interrupting with `esc`; `/done` reaching the results screen with the right pass/fail.
- **Golden snapshots for the reviewer:** render each of the 5 screens at 100x30 into
  `internal/tui/testdata/golden/`, both as plain text (`.txt`, ANSI stripped) and with colours
  (`.ansi`). The reviewer will render the `.ansi` files to images to judge the look.
- `go vet` and `go test ./...` pass in the clean environment.

## Report (every claim with its evidence)

1. What changed, per file; the new dependencies with exact versions.
2. `go vet` + `go test ./...` in the clean environment.
3. The paths of the golden snapshots, and the plain-text version of each screen inline.
4. Proof that `--script` mode is unchanged: the one-line script with `qwen3:4b-instruct`,
   showing the totals.
5. Anything you are unsure about.
