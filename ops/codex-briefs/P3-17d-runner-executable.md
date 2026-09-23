# Brief P3-17d: the bundled test runner must be executable

Reviewer's fresh-HOME test (no Node on PATH, real downloads): the CLI listed abc-001 from the server, downloaded and
unpacked the bundle, set up Node 22.20.0 and `npm ci`, and played a blind run with exactly the same tokens as the repo
copy (4,856). Then the included tests could not run: `scripts/run-tests.sh: Permission denied`, shown to the player as
`unexpected end of JSON input` / `tests not run`. The bundle writes every regular file as 0644, and the CLI executes the
runner directly. With the bit restored by hand, the tests ran on the downloaded Node and passed 3 of 3.

Do not take modes from the source: the published copy under `<data dir>/challenges/` stores files as 0640 (publish
drops the bit), and `admin build-bundles` reads that copy. Instead, in the bundle:

- `scripts/run-tests.sh`: mode 0755
- every other regular file: 0644; directories: 0755

Output stays byte-identical across builds (the digest changes once, which is expected).

## Tests

- The abc-001 bundle's `scripts/run-tests.sh` header has mode 0755 and every other file 0644, when built from the repo
  copy and when built from a published copy whose files are 0640.
- Extend the existing publish/route test so the served bundle, extracted with Go's `archive/tar`, has the 0755 runner.

Same rules: no commits, never touch the server, no new dependencies, no em dashes. Clean-environment `go vet ./...` and
`go test -count=1 ./...` from `server/`; report changes per file.
