# Brief P2-06b: wire login and submit into the CLI and TUI

The TUI fixes are accepted, and a parallel worker built `cli/internal/account/` (login, Keychain,
submit client), already reviewed. Wire it in, following `cli/internal/account/README.md`
exactly. Do NOT change the account package's behaviour; if something in it blocks you, stop and
report instead of editing it. Same boundaries, evidence rules, clean environment.

## Commands (`cmd/puddle/main.go`)

`puddle login`, `puddle logout`, `puddle whoami`, `puddle submit [--last | <run-id>]`, each with
`--server <url>` / `PUDDLE_SERVER` via `account.ResolveServer`, and the DEV banner via
`account.ServerBanner` whenever the server is not production. `puddle play` also takes `--server`.
Update `puddle --help` and `cli/README.md` with the owner's exact flow.

## TUI

- Header: the signed-in name beside the model badge (from `account.WhoAmI`, fetched in the
  background with a short timeout so the UI never blocks), or `not signed in · puddle login`.
  Show the DEV tag when not on production.
- Results screen: `s` submits in the background (`account.Submit`), shows a spinner, then the
  verdict: a hidden-tests line (`4 of 6 hidden tests passed`), a pass/fail banner that uses the
  SERVER's verdict, and the permalink. Pressing `s` again after a successful submission must not
  submit twice. If not signed in, say `run: puddle login`.
- Everything still fits the window: re-run `../ops/review/drive_tui.py` at 100x30 and 80x24.

## Tests

The existing suites stay green; add wiring tests with the account package's fake server
(login command, whoami, submit from the results screen, double-submit prevention, not signed
in). Script mode still gives exactly 9,636 tokens.

## Report

Changes per file; clean-environment test output; `drive_tui.py` output at both sizes; the
owner's exact commands.

## Also (cosmetic, from the P2-05 live review)

While a reply is still streaming, its wrapped lines lose the transcript indent (they start at
column 0) and only line up once the reply completes. Keep the indent while streaming too.
