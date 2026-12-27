# Brief P3-02: submissions, hidden-test grading, and the leaderboard (server slice 2)

Slice 1 (sign-in + CLI connection) is accepted. Build the submission side, per the "planned"
parts of `API.md` (update them to match what you build). Same boundaries: only `server/`; do not
touch `../cli/`. Same evidence rules and clean-environment rule.

## Publishing challenges to the server

An admin command, `modelpuddle-server admin publish <challenge-dir>`, copies a challenge into
`$PUDDLE_DATA_DIR/challenges/<id>/` INCLUDING `secret/` (the server is the one place hidden tests
live), and records it. It refuses an existing id with different content (compare a content hash):
that is what makes released challenges immutable. It also builds the grading image (below).

## Grading (untrusted code: treat it that way)

Per challenge, a Docker image built at publish time: `FROM node:<node_version from
challenge.yaml>-slim`, copy `repo/package.json` + lockfile, `npm ci`, then the rest of `repo/`.
To grade a submission:
1. Start a fresh container from that image with `--network none`, a non-root user, memory, CPU,
   PID and time limits, no host mounts except a read-only input dir, and `--rm`.
2. Apply the submitted patch to the pristine repo inside the container. REJECT the submission
   before running anything if the patch touches any path outside `allowed_paths` (`src/`), uses
   `..`, absolute paths, symlinks, or binary hunks.
3. Copy in `tests/public` and `secret/tests/grade`, run vitest once with the JSON reporter, read
   the result from stdout or a result file, and destroy the container.
4. Record: public passed/total, hidden passed/total, pass = every test passed. Never return which
   hidden test failed, only counts ("4 of 6 hidden tests passed").
Run gradings through a queue with concurrency 1 (the droplet has 1 vCPU / 2 GB). The grader must
report a clear error (not a crash) if Docker is unavailable.

## Submissions

`POST /api/runs` (Bearer token), multipart `trace.jsonl` + `final.patch` + `challenge_id`.
Validate BEFORE queuing: sizes (trace at most 5 MB, patch at most 256 KB), the trace parses,
schema version known, `challenge_id` matches the trace's `run.start`, `run.end` present with
reason `done`, the SHA-256 of the uploaded patch equals `final_patch_sha256` in `run.end`, and the
patch paths are allowed. Store the trace and patch under `$PUDDLE_DATA_DIR/runs/<run-id>/`
(write to a temp file, fsync, atomic rename, then insert the DB row in one transaction).
Score fields from the trace: total tokens (with in/out split), human turns, model identity
(name, quant, digest), harness version. Label them self-reported in the data model.
Response: run id, status (`queued` then `passed` / `failed` / `rejected`), and the permalink.
`GET /api/runs/<id>` lets the CLI poll for the result.

## Pages

- `/c/<id>`: the challenge page and its leaderboard. Default board = the challenge's
  `featured_model`, other models as tabs. One row per player (their best passing run); sort by
  total tokens, then human turns, then submission time (earliest wins ties). Columns: rank,
  player, tokens (in/out), turns, model + quant, date, link to the run. A First Solve badge on the
  first passing run ever for the challenge. The acceptance rate (passing / all submitted).
- `/r/<run-id>`: the run permalink. Header: player, challenge, model, result, score. Body: the
  full conversation from the trace: user messages, model replies, each tool call with its result
  collapsed under a `<details>` element, test results, and the final patch as a diff. Everything
  escaped; no inline scripts.
- `/`: add the list of published challenges with each one's acceptance rate and best score.
- The player's display name is their Google name; never show emails.

## Tests (clean environment)

End-to-end: publish a fixture challenge, submit (a) a passing run, (b) a run whose patch touches
`tests/`, (c) a run with a mismatched patch hash, (d) an invalid fix that passes public but
fails hidden, and check each outcome, the leaderboard order, tie-breaking, best-per-player and
First Solve. Grading tests that need Docker must SKIP with a clear message when Docker is absent
(it is absent on the Mac) and must run for real on the droplet: provide
`server/deploy/grader-selftest.sh` that the reviewer runs there against the real abc-001.

## Report

1. What changed, per file; any new dependencies (justify).
2. `go vet` + `go test ./...` in the clean environment.
3. The updated API.md for `/api/runs` and `/api/runs/<id>`.
4. Exactly what the reviewer must run on the droplet: publish abc-001, build the grading image,
   run the grader self-test.

## Also fix (from the slice-1 review)

- Behind Caddy every request's `RemoteAddr` is `127.0.0.1`, so the rate limiter treats all
  visitors as one client. In prod, key rate limits on the client IP from `X-Forwarded-For` as set
  by Caddy (trust it only when `RemoteAddr` is loopback), and test it.
- Slice 1 is LIVE at https://modelpuddle.com. Keep every slice-1 behaviour and the DB schema
  compatible: add new migrations, never edit `001_auth.sql`.
