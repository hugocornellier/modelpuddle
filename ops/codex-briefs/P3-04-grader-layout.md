# Brief P3-04: the grader runs zero tests on the real droplet. Fix the test layout.

The separation (P3-03) is deployed and works: two users, WAL shared, website without docker,
grader without network. The self-test then graded the real abc-001 solution and got
`invalid_test_report: zero public or hidden tests discovered`. Your fake-docker tests could not
catch this; the reviewer reproduced it by hand inside the real grading image on the droplet.

## Root cause (reproduced)

The grader copies tests to `tests/public/` and `tests/grade/`. The challenge's tests import app
code by a path relative to their own location, `../src/SettingsPage`, which assumes each test
sits DIRECTLY in `tests/` (exactly how `challenges/abc-001/scripts/run-tests.sh` lays them out).
One level deeper, `../src` means `tests/src`, so every suite fails to load:

```
Error: Failed to resolve import "../src/SettingsPage" from "tests/public/loading-profile.test.tsx". Does the file exist?
report: numFailedTestSuites 9, numTotalTests 0
```

Control, same image: copy the public set flat into `tests/` and run `vitest run`: the suite
runs normally (1 failing test on the unpatched repo, as expected).

## Required

1. Grade with the SAME layout as the challenge's own runner: two vitest invocations inside the
   container, one per set. For each: empty `tests/`, copy that set's files directly into
   `tests/`, run vitest with the JSON reporter to its own report file. Classify public vs
   hidden by which invocation produced the result, not by path. Both sets have files with the
   same names (e.g. `one-request.test.tsx`), which is why they must not share one directory.
2. Keep the first 200 lines of vitest's output in the run's directory when grading fails with an
   internal error (like `invalid_test_report`), for the admin. Never show hidden test names or
   messages to players.
3. `admin publish` must refuse a challenge containing macOS junk (`._*`, `.DS_Store`) and name
   the files. (The first publish attempt shipped 41 `._` files from a Mac tar.)
4. Publishing the same content twice must succeed as a no-op (same content hash), so the
   self-test can be re-run.
5. A test asserting that each set's files land directly in `tests/` inside the grading script.

## Report

What changed; clean-environment test output; confirm `deploy.sh` + `grader-selftest.sh` are
the only droplet steps needed.
