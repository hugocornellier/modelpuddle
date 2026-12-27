# Brief P3-17: public challenge bundles and a challenge list for the CLI

The installed CLI (release 0.1.0) cannot play: it looks for `../challenges` on disk. Players must get challenges from the
server (PLAN section 3: per-challenge environment, pinned Node downloaded by puddle). The CLI side is P2-12; this is
`server/`. The contract below is shared; do not change it without saying so in the report.

## Contract

- `GET /api/challenges` (JSON, `Cache-Control: no-cache`):
  `{"challenges":[{"id":"abc-001","title":"...","difficulty":"easy","node_version":"22.20.0",
  "bundle":"/download/challenges/abc-001-<first 16 hex of sha256>.tar.gz","sha256":"<64 hex>","size":<bytes>}]}`,
  published challenges only, sorted by id.
- `GET /download/challenges/<id>-<16 hex>.tar.gz`: `application/gzip`, `Cache-Control: public, max-age=31536000,
  immutable`; strict allowlist on the name, 404 otherwise.

## Bundle

A gzipped tar with top-level entries `challenge.yaml`, `description.md`, `README.md` (if present), `repo/` (without
`node_modules/`, `.git/`, `dist/`), `tests/public/`, `scripts/`. **Never anything under `secret/`**: the builder must
refuse (error, no bundle) if a `secret/` path or any grade-test path from `challenge.yaml` would be included, and a test
must prove a bundle of abc-001 contains no hidden-test file names or contents. Regular files and directories only (no
symlinks, devices), modes 0644/0755, uid/gid 0, mtime 0, entries sorted, gzip without name or time: the same challenge
must give byte-identical bundles on every build. Build it during `admin publish` and store it under
`<data dir>/bundles/`; add `admin build-bundles [--yes]` (dry run by default) for already-published challenges.

## Tests

Contract shape and ordering; unpublished challenges absent; the route's allowlist and headers; determinism (two builds,
identical bytes); the secret exclusion (including a challenge whose `grade_tests` points outside `secret/`); no
symlinks; `node_modules` excluded; publish writes the bundle.

## Rules

No commits, never touch the server, no new dependencies, no em dashes. Clean-environment `go vet ./...` and
`go test -count=1 ./...`; report changes per file and the deploy steps (including `admin build-bundles`).
