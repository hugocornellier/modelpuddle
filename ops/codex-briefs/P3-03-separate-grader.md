# Brief P3-03: take Docker away from the web process

Slice 2 review: the sandbox is well built (no network, non-root, `--cap-drop ALL`,
no-new-privileges, limits, read-only input, timeout, capped output), upload validation is solid,
and the rate limiter fix is in. You flagged the real problem yourself, correctly: grading runs as
a goroutine inside the web process (`main.go:66`), so the web user would need the `docker` group,
which is effectively root. The web process is internet-facing. That is not acceptable, so it is
not deployed. Fix it. Same boundaries (only `server/`), evidence rules, clean environment.

## Required design

1. **Two roles, one binary.** `modelpuddle-server serve` (web + API) never executes Docker and
   never needs the docker group. `modelpuddle-server grader` is a loop that claims `queued` runs
   from the database, grades them, and writes results. Remove the in-process grading goroutine.
2. **Separate users.** Web runs as `modelpuddle` (no docker). Grader runs as a new system user
   `modelpuddle-grader`, with supplementary groups `docker` and `modelpuddle`. The grader has no
   network listener at all.
3. **Shared data, group permissions.** `/var/lib/modelpuddle` owned `modelpuddle:modelpuddle`,
   mode `2770` (setgid), both units `UMask=0007`, so the SQLite DB, its WAL/SHM files, runs and
   challenges are group read/write. Verify SQLite WAL works with two processes as two users.
4. **Treat queued jobs as untrusted.** Assume the web process could be compromised and write
   anything into the database or the runs directory. So the grader must: re-validate the patch
   (allowed paths, no `..`, no symlinks, no binary hunks) before running anything; derive the
   image name itself from the challenge id and its published content hash, never read an image
   name from a row; add `--pull never` so it can only use locally built images; keep every
   existing sandbox flag; and only grade rows in `queued` state, claiming them atomically.
5. **Units.** `deploy/modelpuddle.service` (web; no docker; `UMask=0007`) and a new
   `deploy/modelpuddle-grader.service` (`User=modelpuddle-grader`,
   `SupplementaryGroups=docker modelpuddle`, `IPAddressDeny=any` to forbid network use, the
   same hardening as the web unit plus access to the Docker socket).

## Tests (clean environment)

- The `serve` role never executes Docker: route every external command through one injectable
  runner and assert, across the whole submission e2e test, that the web role calls it zero times.
- The grader, with a fake `docker` executable, receives exactly the expected arguments,
  including `--network none`, `--pull never`, `--cap-drop ALL` and an image name it derived
  itself; a row carrying a tampered image name or a tampered patch is rejected, not run.
- Two claimers never grade the same run.

## Deliver

Updated `deploy/deploy.sh`, `deploy/grader-selftest.sh`, both unit files, and an exact,
copy-pasteable list of droplet commands for the reviewer: create `modelpuddle-grader`, set
groups and permissions, install both units, publish abc-001, build its image, run the grader
self-test. The reviewer runs them; you do not deploy.

## Report

What changed per file; test output in the clean environment; the droplet command list.
