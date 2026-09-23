# Brief P2-06c: CLI follow-ups from the P2-06b review

P2-06b is accepted and committed. The reviewer tested it end to end against a local dev server
(real server code; grader through a docker shim): login with curl as the browser, whoami,
`submit --last` (PASSED, public 3/3, hidden 6/6), TUI `s` with the verdict and permalink, a second
`s` that did not resubmit, and logout. Four follow-ups. Same boundaries, evidence rules and clean
environment as before.

**The owner is using `cli/build/puddle`. Never write, rebuild or delete that file.** Build to
`build/p2-06c/puddle` instead.

**Do not run anything that talks to Ollama** (script mode, `drive_tui.py`, live runs): the owner
may be playing, and every run unloads the model under them. Use the existing fakes. The
reviewer will run script mode (must stay 9,636 tokens) and `drive_tui.py` afterwards.

## 1. Runs with an interrupted reply must not be submitted

Ollama reports no usage for a cancelled reply, so the trace leaves that reply's counts null and
`run.end` totals leave it out entirely. The reviewer submitted a run where `/done` cut the model
off: the server accepted it, and its score left out the whole last request. On a passing run that
is roughly 2,500 of 9,636 tokens (the final request's prompt plus its streamed reply), which would
let an interrupted run beat an honest one. `cli/README.md` already says interrupted replies are
not ready for scored submission; enforce it.

- `puddle submit` and the TUI `s` key refuse a run whose trace contains a reply with unknown
  usage, before any upload, with a plain message such as: `This run was cut off mid-reply, so its
  token count is incomplete and it cannot be submitted. Let the model finish before /done.`
- The results screen says this up front for such runs and does not offer `s submit`.
- Use the trace itself to decide (the source of truth that gets uploaded), not TUI state.
- Tests: an interrupted run is refused by both paths with no request reaching the fake server;
  a normal run still submits.

## 2. Streaming reply must not jump when it completes

A reply still streaming renders as plain text at a 2-space indent, wrapped at `w-2`. When it
completes, `t.markdown(item.Text, m.width-8)` re-renders it at a 4-space indent with a narrower
wrap, so the whole reply shifts right and re-wraps at the moment it finishes. Render the
streaming text with the same left margin and wrap width as the completed form, so completion
changes styling only, not layout. Prove it with a test that uses the TUI's fake model: render
one frame mid-stream and one after completion, and assert that the same paragraph starts at the
same column and wraps at the same width in both.

## 3. Wording and number formatting

- `1 turns` appears in the TUI verdict and in `puddle submit` output. Use `1 turn`.
- `puddle submit` prints `9636 tokens (8433 in / 1203 out)`. Group digits like the TUI
  (`9,636`). For this item only you may change the formatting in
  `internal/account` (`FormatVerdict`); nothing else in that package.

## 4. No em dashes in user-facing text

The owner never wants em dashes (U+2014) in any output. Replace every one in `cli/`: the help
header (`puddle — play local model challenges`), the results line
(`No score — public tests did not pass`), and the empty `BEST` cell placeholder (use `-`).
Use commas, colons, parentheses or separate sentences. Update goldens accordingly. Add a test
that fails if any non-test Go source or `README.md` under `cli/` contains U+2014.

## Rules

No commits, never touch the server, no new dependencies. Evidence for every claim; clean
environment:
`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`.

## Report

Changes per file; clean-environment `go vet ./...` and `go test ./...` output; the two test
frames for item 2; the refused-submission output for item 1 (from a test with a fake server).
