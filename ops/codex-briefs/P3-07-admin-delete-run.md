# Brief P3-07: admin command to delete a run

The owner wants two runs removed from production (runs the reviewer submitted with knowledge
of the solution). There is no delete feature, and nobody hand-edits the production database, so
build a small, safe admin command. (PLAN section 12 needs run deletion before launch anyway.)

Schema facts: only the `runs` table references a run; the run's files live in
`$PUDDLE_DATA_DIR/runs/<id>/` (`trace.jsonl`, `final.patch`, maybe `grader-output-*.txt`).
First Solve is computed on the fly from the earliest passing run.

## Required

1. `modelpuddle-server admin delete-run <run-id> [--yes]`
   - Validate the id with `safeRunID`.
   - Always print what the run is: id, challenge, player display name, status, total tokens,
     model, submitted time (UTC). Never print emails or tokens.
   - Without `--yes`: change nothing, say what would be deleted, exit 0.
   - With `--yes`: refuse a run whose status is `grading`. Delete the DB row in a transaction
     first (so pages stop showing it), then remove the run directory. The directory path must be
     checked the same way `readQueuedPatch` checks it (no symlinks for `runs/` or the run dir).
   - Idempotent cleanup: if the row is already gone but the directory exists, `--yes` removes the
     directory; if neither exists, say so and exit non-zero.
2. `deploy/admin.sh <web|grader> <admin args...>`: runs `modelpuddle-server admin ...` inside the
   named unit's sandbox (`modelpuddle.service` or `modelpuddle-grader.service`), exactly like
   `grader-selftest.sh` does. Move the unit-property parsing into one shared POSIX sh file that
   both scripts source, so there is a single implementation. Update `deploy.sh` to install the new
   files next to `grader-selftest.sh` in `/usr/local/lib/modelpuddle/`.
3. Tests: dry run changes nothing; `--yes` removes the row and the directory; a `grading` run is
   refused; an invalid id is refused; a symlinked run directory is refused; after deleting a
   later passing run, the leaderboard no longer shows it and First Solve still points at the
   earliest passing run; row-gone-but-directory-present cleanup works.
4. Document both in `server/API.md`.

## Rules

No commits, never touch the server, no new dependencies. POSIX sh, stock Ubuntu 24.04 tools.
Clean-environment `go vet ./...`, `go test ./...` and `sh -n` on the scripts
(`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`).

## Report

Changes per file; test output; the exact droplet commands to delete one run (dry run, then `--yes`).
