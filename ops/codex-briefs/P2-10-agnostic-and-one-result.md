# Brief P2-10: no featured model, one test result (CLI and TUI wording)

Owner's calls (2026-09-23): challenges are model-agnostic, with no featured or recommended model anywhere
("remove that and don't hint towards that. just remove it entirely"). Players never read "public" or "hidden"
test wording: a result is `All tests passed` or `N of M tests passed`. The server brief P3-13 does the same on
the website.

## Required

1. **Model choice.** Nothing preselects, stars or labels a model because the challenge names it. Remove
   `★ featured for this challenge` and every use of `Meta.FeaturedModel` (keep parsing the yaml key; the
   challenge format is frozen). The picker starts on the model the player used last (remember it in the puddle
   home's config), else the first installed model alphabetically. Script mode without `--model` uses the
   last-used model, else fails with a clear error that lists the installed models.
2. **Test wording** everywhere a player reads it (TUI, plain mode, script mode, submit output):
   - Local runs: `Running tests…`; status `tests 3/3` instead of `3/3 public`; `No score: the tests did not
     pass`.
   - Submitting: `Submitting and waiting for the full test suite…`.
   - Verdict: `PASSED · Blind · All tests passed` or `FAILED · Blind · 5 of 6 tests passed`, counted from the
     server's `hidden_result` (the full suite, which contains every public test); fall back to `public_result`
     when it is absent, and say `Tests could not run` when there are no counts. When a failed run's public
     tests all passed, add `Passed the included tests, but not the full suite.` Then the score line and the
     permalink as today.
   - The words "public" and "hidden" must not appear in player-facing output (code identifiers and API field
     names keep them).
3. Update the goldens and tests. Check the TUI in a terminal emulator (`ops/review/drive_tui.py`) at 80, 100
   and 120 columns if you can; goldens alone miss redraw bugs (Lesson 9). If you cannot run it, say so.
4. No harness version change: this is display only. Confirm that no trace field and no prompt or tool text
   changes.

## Rules

**Never write, rebuild or delete `cli/build/puddle`** (build to `build/p2-10/puddle`). **Do not run anything
that talks to Ollama.** No commits, never touch the server, no new dependencies, no em dashes. Clean-environment
`go vet ./...` and `go test ./...`
(`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`).

## Report

Changes per file, the test output, and the exact verdict text for a passed run, a failed run, and a failed run
whose public tests all passed.
