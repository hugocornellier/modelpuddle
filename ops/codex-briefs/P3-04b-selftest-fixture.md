# Brief P3-04b: self-test uses a fixture GNU patch rejects; small grader hardening

P3-04 is accepted and deployed. The reviewer ran your grading script with the REAL vitest and
the real abc-001 tests (flat layout): buggy repo public 2/3 hidden 3/6; solution and all four
alt fixes 3/3 and 6/6; both invalid fixes public 3/3 hidden 5/6. Good.

## What failed on the droplet

`grader-selftest.sh` passed the WAL probe, the idempotent publish ("challenge abc-001 ready")
and the solution, then stopped:

```
invalid fix grading: patch_apply_failed: patch did not apply to pristine repo
```

Reproduced inside the real grading image (GNU patch 2.7.6, `patch -p1 --fuzz=0 --batch --dry-run`):
`solution.patch`, `invalid-fixes/empty-dependencies.patch` and `alt-fixes/use-memo.patch` apply;
`invalid-fixes/ref-guard.patch` fails with `Hunk #2 FAILED at 7.` Cause: its second hunk header
says `@@ -7,9 +7,15 @@` but the hunk has 10 old and 16 new lines. GNU patch stops one line early,
so the hunk has 3 lines of leading context and only 2 of trailing context, and GNU patch then
only allows it to match at end of file. macOS BSD patch has no such rule, which is why it
worked locally.

Do NOT edit anything under `challenges/`: the published copy is hash-checked and the fixture
will be corrected in a later challenge revision.

## Required

1. `admin selftest`: grade `secret/invalid-fixes/empty-dependencies.patch` as the invalid fix
   instead of `ref-guard.patch`. Keep the same pass criteria (solution passes everything; the
   invalid fix passes every public test and fails at least one hidden test).
2. `admin selftest`: print each result as soon as it is graded (one line for the solution,
   one for the invalid fix, with public and hidden counts), so a later failure still shows the
   earlier evidence.
3. Grading script: the diagnostics on stderr must never be able to fill the 256 KiB stderr
   cap and turn a valid grade into `output_limit`. Cut each diagnostic line to at most 500
   bytes (stock tools only: the image is `node:<ver>-slim`, Debian, with `sed`/`cut`/`head`).
   Add a test with a fake vitest that prints 200 lines of 5,000 bytes per set and assert the
   run still grades normally.

## Rules

Same as before: no commits, never touch the server, no new dependencies, stock tools only.
Evidence for every claim: clean-environment `go vet ./...` and `go test ./...` output
(`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`).

## Report

What changed per file, and the test output.
