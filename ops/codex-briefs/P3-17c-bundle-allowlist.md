# Brief P3-17c: public bundles carry only what the CLI needs

Review finding (blocker): the bundle includes the challenge's `README.md`. For abc-001 that file is the maintainer
notes: it states the solution, every alternative fix and every hidden grade test. Any player could read the answer
in `~/.puddle`, which breaks the Blind board. `scripts/verify.sh` is maintainer tooling that needs `secret/`; the CLI
never runs it (it only runs `scripts/run-tests.sh`).

Make the bundle an exact allowlist:

- `challenge.yaml`, `description.md`
- `repo/` (still without `node_modules/`, `.git/`, `dist/`)
- `tests/public/`
- `scripts/run-tests.sh` (required: refuse to build if it is missing or not a regular file)

Nothing else at the top level, nothing else under `scripts/` or `tests/`. Keep every existing refusal (a `secret`
path component, `grade_tests` paths, symlinks, devices) and the byte-identical output.

## Tests

- The abc-001 bundle's full entry list equals the expected set exactly (no `README.md`, no `scripts/verify.sh`,
  nothing under `secret/`).
- A challenge with extra top-level files (e.g. `NOTES.md`, `solution.md`) and an extra script under `scripts/`
  builds a bundle without them.
- A missing or non-regular `scripts/run-tests.sh` is refused.

Update the bundle description in `API.md`. Same rules: no commits, never touch the server, no new dependencies, no em
dashes. Clean-environment `go vet ./...` and `go test -count=1 ./...` from `server/`; report changes per file.
