# Brief P1-03: verify.sh only passes inside your sandbox. Fix portability.

Round 2 review: every other fix is VERIFIED and stays exactly as is. Per-file isolation works,
the module-cache and primitive-dependency fixes pass, both invalid fixes still fail grade, the
regression runs execute 2 and 3 tests, Node 20 is refused with exit 2, and no temp dirs are
left behind. Change nothing except what is listed below.

## Finding (BLOCKER): verify.sh depends on ripgrep

`scripts/verify.sh` line 86 counts tests with `rg`. `rg` is bundled inside your sandbox, but it
is NOT installed on this machine or on the production server. Outside your sandbox,
`count_tests` returns 0, so every row reads "expected 0, got 3" (or 6) and verify.sh exits 1:

```
Executed-test count mismatch for buggy/public run 1: expected 0, got 3.
...
public       0            2            FAIL
grade        0            3            FAIL
OVERALL: FAIL
```

Root cause confirmed: with your bundled `rg` placed on PATH, the same script exits 0. Your
report's "verify.sh exited 0" was true only in your environment.

## Required

1. Use only tools that exist on stock macOS AND stock Ubuntu 24.04: bash 3.2-compatible syntax
   (macOS `/bin/bash` is 3.2.57), POSIX `grep`/`sed`/`awk`/`find`/`tar`/`shasum`, and the pinned
   `node`. No `rg`, `jq`, `timeout`, `realpath`, `mapfile`, associative arrays, or GNU-only flags.
   Counting tests with `grep -E` or with `node` are both fine.
2. The zero-count guard currently sets `OVERALL=FAIL` and keeps running the whole matrix. It
   must stop immediately: print a clear error and exit 2.
3. Add a preflight at the top of BOTH scripts: check every external command they use with
   `command -v`, and exit 2 naming anything missing.
4. Prove it in a clean environment. Run exactly this and include the full output in your
   report:

```
env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/usr/bin:/bin:/usr/sbin:/sbin" bash scripts/verify.sh
```

   That is the environment the reviewer uses. Also show the exit code.

## Report

1. The diff of what you changed (scripts and README only).
2. The full clean-environment verify.sh output and its exit code.
3. Evidence that the zero-count guard now exits immediately (e.g. run count_tests against an
   empty directory, or temporarily point it at one, and show the exit).
Nothing counts as verified unless it was run in the clean environment above.
