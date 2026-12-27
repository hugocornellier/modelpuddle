# Brief P3-11: demo players (seed the boards honestly, remove before launch)

The owner wants the boards filled for now with more players and runs. Real Google accounts are not
available, so the admin creates **demo players**. Their runs are real (real local models, real
traces, graded by the real grader); only the accounts are synthetic. They must be **visibly
marked** everywhere and **removable in one command** before launch.

## Required

1. Migration `005`: `users.demo` INTEGER NOT NULL DEFAULT 0, only 0 or 1. Existing users stay 0.
2. `modelpuddle-server admin demo-user create <display-name>`: inserts a user with `demo=1`, a
   synthetic `google_sub` that can never collide with Google's (for example `demo:<random>`), an
   email under the reserved `.invalid` TLD, and the given display name (reuse the name rules the
   site applies; refuse a name already used by any user). Prints the user id and name.
3. `admin demo-submit <demo-display-name> <blind|informed> <run-dir>`: reads `trace.jsonl` and
   `final.patch` from `<run-dir>` and runs **exactly the same validation and storage path as
   `POST /api/runs`** (same parser, size limits, patch and challenge checks, `storeRun` with status
   `queued`), so the normal grader grades it. Refuse non-demo users. Print the run id and
   permalink. Factor the shared path out of the HTTP handler rather than duplicating it.
4. `admin demo-list` (demo users with passed/failed/total run counts) and `admin demo-purge
   [--yes]`: dry run by default listing what would go; with `--yes` deletes every run of every
   demo user (row then directory, with the same symlink-safe directory handling as `delete-run`),
   then the demo users and their sessions/CLI tokens. Refuse while any demo run is `grading`.
5. **Marking:** wherever a demo player's name appears (board rows, history, record history, run
   page, First Solve context), show a small `demo` tag next to it, styled quietly in the existing
   stylesheet (the `.tag` family). Home page counts and Best Blind include demo runs (that is the
   point), but the Best Blind value gets the `demo` tag when its run belongs to a demo player.
6. `deploy/admin.sh` must be able to run the new commands in the web unit's sandbox as it does
   `delete-run` today; the run directory to import will be under `/var/lib/modelpuddle/import/`.
7. Tests: create (and duplicate-name refusal), submit refuses a real user and invalid mode,
   submitted demo run is queued with the right mode and graded like any other, tags render on
   every surface, purge dry run changes nothing, purge removes rows, directories, users and
   tokens and leaves real users' runs untouched, purge refuses while grading, migration keeps
   existing users non-demo.
8. Document in `server/API.md` (admin section) and add a line to `ops/SERVER.md`'s pre-launch
   checklist: "Run `admin demo-purge --yes`".

## Rules

No commits, never touch the server, no new dependencies, no em dashes. Clean-environment
`go vet ./...` and `go test ./...`
(`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`).

## Report

Changes per file, test output, and the exact droplet commands for create, submit and purge.
