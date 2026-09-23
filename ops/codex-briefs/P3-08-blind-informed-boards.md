# Brief P3-08: Blind and Informed boards

Owner decision (PLAN.md section 15, 2026-09-23): each challenge gets two boards. **Blind** (the
headline): the player's prompts used no knowledge of the challenge's code or of other players'
solutions. **Informed**: they did (copy-and-improve allowed). The player declares the mode at
every submit; retries are allowed on both. Honor system; the admin can relabel a run. The CLI side
(P2-07) is being built in parallel against the contract below.

## Contract

- `POST /api/runs` accepts one more optional text field, `mode`: `blind` or `informed`. A missing
  field means `informed` (so older CLIs keep working); any other value is HTTP 400
  `invalid_request` and creates no run. Note `readSubmission` currently demands exactly three
  fields and rejects unknown names: `mode` must be accepted, at most once.
- `GET /api/runs/<id>` includes `"mode"`.

## Required

1. Migration `004`: `runs.mode`, NOT NULL, default `informed`, only `blind` or `informed`
   allowed. Existing rows become `informed`. Add an index that serves the board query.
2. Challenge page `/c/<id>`: board tabs **Blind** (default) and **Informed**, combined with the
   existing model tabs (`?board=blind|informed&model=...`), each with a one-line explanation. One
   row per player per board and model: their best run in that mode (same ordering as today).
   **First Solve is per board**: the first passing run in that mode.
3. Run page `/r/<id>` shows the mode. Home page shows each challenge's best Blind score (or "no
   blind solves yet"); the acceptance rate stays over all runs.
4. `modelpuddle-server admin set-run-mode <run-id> blind|informed [--yes]`: prints the run like
   `delete-run` does; without `--yes` changes nothing; refuses a `grading` run.
5. Tests: mode accepted, defaulted, rejected when invalid or repeated; boards separate the two
   modes; First Solve per board; relabelling moves a run between boards; the migration keeps
   existing runs as `informed`.
6. Document it all in `server/API.md`.

## Rules

No commits, never touch the server, no new dependencies, no em dashes. Clean-environment
`go vet ./...` and `go test ./...`
(`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`).

## Report

Changes per file; test output; confirm the deploy steps are still `deploy.sh` then
`grader-selftest.sh`.
