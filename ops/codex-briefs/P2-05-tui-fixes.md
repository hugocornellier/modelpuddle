# Brief P2-05: TUI review. It breaks in a real terminal. Fix it, plus design polish.

Verified and kept: the engine is untouched (script mode still gives exactly 9,636 tokens),
`secret/` is never read, tests pass, the model badge is clear, the model picker works, the
colours are on brand. But the reviewer ran the REAL binary inside a terminal emulator (pyte) and
it breaks. Your golden snapshots could not catch this: they render `View()` once, never the
terminal's actual redraws. Same boundaries and evidence rules as before.

**Use the reviewer's harness yourself:** `../ops/review/drive_tui.py` drives the real binary in
a 100x30 emulated terminal and prints each screen a player sees. Set it up with
`python3 -m venv /tmp/tuivenv && /tmp/tuivenv/bin/pip install pyte`, then
`/tmp/tuivenv/bin/python ../ops/review/drive_tui.py <binary> ../challenges`.
Include its full output in your report. Also run it at 80x24.

## Blockers (seen live)

1. **The play screen garbles while the model streams.** Leftover characters stay at line ends
   and lines overprint each other. Captured at 100x30:
   ```
       The test is failing because the  fetchProfile  function is being called three times     ;
       dependency on  userId  that's causing the effect to re-run.                             , and th
     ▶ I will now search for any references to  userId  in the  useProfile  hook or its
     I dependencies.                                                                           ency on
   ```
   Almost certainly lines wider than the window (markdown output, code blocks, tabs, wide
   glyphs) so the terminal auto-wraps and the renderer's line accounting desyncs. Every line of
   every screen must be at most the window width in DISPLAY cells (ANSI-aware), with tabs
   expanded, including markdown and code blocks.
2. **The play screen is taller than the window.** At 100x30 the input's bottom edge and the
   whole status bar are off-screen. `View()` must return exactly the window height.
3. **Input typed while the model works is lost.** The player typed `/done` mid-reply; it never
   registered, and the run never ended (no `run.end`). Keep the input editable while the model
   works. Enter while working: queue the message (show it as queued) and send it when the reply
   finishes. `/done` while working: interrupt the reply, then finish the run.

Add a test that renders every screen, in every state (idle, streaming, tool lines, long code
reply, results), at 80x24, 100x30 and 160x50, and asserts: exactly H lines, every line at most
W display cells. The pyte harness is the live check on top of that.

## Design fixes (owner's requests + review)

4. **Claude Code-style input** (the owner asked for exactly this): no box and no "MESSAGE" label.
   A full-width rule above and below the input; a `❯ ` prompt in brand teal; a dim placeholder
   when empty (e.g. `Tell the model what to do…`); the status line sits under the bottom rule.
5. **Results banner is broken:** three misaligned green bars with a dark patch around the text.
   Make it one solid, aligned block (green for pass, red for fail).
6. **The model needs a speaker label** in the transcript, like `YOU` has, e.g. `◆ qwen3:4b-instruct`
   in teal. Right now its replies start after a blank line.
7. **Home screen:** the selected-row highlight breaks across the STATUS column; make it one
   continuous bar. Show `✓ Solved` in green. Format numbers with separators (`9,636`) on every
   screen. `1 challenge` / `2 challenges`. Give the header a real wordmark (e.g. `≋ modelpuddle`
   in brand teal on navy) instead of plain `puddle`.
8. **Status bar overflow:** at 100 columns the key hints run off the edge. Drop or shorten hints
   to fit; never overflow.
9. **Challenge page** has a large empty gap; tighten it so the start hint sits near the content.

## Report

1. What changed, per file.
2. `go vet` + `go test ./...` in the clean environment, including the new size test.
3. Full `drive_tui.py` output at 100x30 AND at 80x24: every screen fully visible (status bar
   included), no stray characters, `/done` typed mid-reply shown and then reaching results.
4. Script mode still gives 9,636 tokens with the one-line script.
5. Regenerated golden snapshots.
