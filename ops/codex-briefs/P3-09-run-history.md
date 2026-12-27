# Brief P3-09: boards show each player's other runs

Owner decision (PLAN.md section 15, 2026-09-23, "boards keep every run"). Today the challenge
board keeps only each player's best passing run and hides the rest. Players want to compare their
own attempts.

## Required

1. Ranking is unchanged: one ranked row per player, their best passing run on the current board
   (`blind` or `informed`) and model, same ordering, same First Solve rule.
2. Directly under each ranked row, when that player has other runs on the same challenge, board
   and model: a collapsed `<details>` whose summary reads `1 more run` or `N more runs`. Opened, it
   lists those runs newest first: tokens (grouped, `9,120 (8,000/1,120)`), turns, date, status, and
   a `View` link to `/r/<id>`. Include `passed` and `failed` runs; show failed ones as `failed`
   (clearly marked, never ranked). Leave out `queued`, `grading` and `rejected`. The ranked run
   itself is not repeated in the list.
3. Players with no passing run on the board still get no ranked row (unchanged).
4. No JavaScript (the CSP forbids inline script); `<details>` only. Keep the table readable on a
   phone: the nested list sits in one full-width cell (`colspan`) under the player's row.
   Style it quietly (smaller, muted) in the existing stylesheet.
5. One extra query for the whole board is fine; do not issue one query per player.
6. Tests: a player with three runs (best, a worse pass, a failed one) shows one ranked row and
   `2 more runs` listing the worse pass and the failed run newest first; a player with one run
   shows no `<details>`; runs on the other board or another model never appear in the list; a
   rejected run never appears; relabelling a run with `set-run-mode` moves it between boards'
   histories.
7. Document the board behavior in `server/API.md` if it describes pages; otherwise no doc change.

## Rules

No commits, never touch the server, no new dependencies, no em dashes. Clean-environment
`go vet ./...` and `go test ./...`
(`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`).

## Report

Changes per file and the test output.
