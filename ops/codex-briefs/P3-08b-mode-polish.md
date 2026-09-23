# Brief P3-08b: polish after the P3-08 review

The reviewer verified P3-08 end to end (migration on a real pre-004 database, raw API probes,
both boards, per-board First Solve, relabelling). It is accepted apart from these small fixes.
Keep everything else exactly as it is.

1. `admin set-run-mode` on a run ID that does not exist prints the raw `sql: no rows in result
   set`. Print `run not found: <id>` instead and exit non-zero, with no change.
2. Run page `/r/<id>`: show the mode capitalized (`Blind` or `Informed`), not `blind`.
3. Run page: `1 turns` must read `1 turn` (plural only when the count is not 1).
4. Token counts on the run page and on the challenge board are printed ungrouped (`9636 tokens`,
   `9636 (8433/1203)`). Group thousands with commas (`9,636`, `9,636 (8,433/1,203)`), and the
   home page's best Blind score too. Tests must cover each.

## Rules

No commits, never touch the server, no new dependencies, no em dashes. Clean-environment
`go vet ./...` and `go test ./...`
(`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`).

## Report

Changes per file and the test output.
