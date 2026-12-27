# abc-002 maintainer notes

This draft contains the player workspace in `repo/`, four public tests in `tests/public/`,
nine server tests and patch fixtures in `secret/`, and isolated runners in `scripts/`.
Only `repo/` and the public tests are player-facing. The player workspace contains no
tests or challenge-specific hints. The source has five small files.

## Verify

Use Node 22.20.0. Direct dependencies and their versions match abc-001 exactly; the
lockfile was regenerated for the neutral `book-search-app` package name. Run:

```sh
cd repo
npm ci
cd ..
./scripts/run-tests.sh public
./scripts/run-tests.sh grade
./scripts/verify.sh
```

The two direct test commands are expected to fail on the starting repo. The verifier
expects those failures, runs every patch three times against each test set, counts executed
tests from Vitest JSON, runs regression tests on the original repo, checks patch scope,
and hashes `repo/` before and after. It exits zero only if every expected outcome holds.
Both scripts check their external commands and the test runner enforces the Node pin.
Temporary copies live under the system temp directory and are removed on exit.

The clean-environment command used for acceptance is:

```sh
env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/usr/bin:/bin:/usr/sbin:/sbin" bash scripts/verify.sh
```

## Test intent

Each test is in a separate file, so module state cannot leak between cases. All requests
use a mocked `fetch`; fake timers and explicitly resolved promises control timing. The
tests do not rely on a particular debounce duration: they advance a full simulated second
after typing before checking requests or results.

Public tests cover the empty prompt and one successful result as regressions, plus one
request after rapid typing and a late older response after the latest result. Thus a
debounce-only change still leaves a visible failing test.

The grade suite restates all four public behaviors. It additionally checks the original
loading indicator and URL encoding as regressions, rejects an older result while a newer
request is pending, keeps the loading indicator until that newer request settles, and rejects
a late result after clearing the search. The four tests
marked `[regression]` pass on the original repo. The other tests follow the description's
requirements that requests are not duplicated and displayed results match the current
search. Nothing asserts hook internals or requires a particular cancellation technique.

## Patch fixtures

- `solution.patch`: clears the old timer and ignores results from an inactive effect.
- `alt-fixes/abort-controller.patch`: clears the timer and aborts the previous request.
- `alt-fixes/generation.patch`: clears the timer and gates results by request generation.
- `alt-fixes/latest-query-ref.patch`: compares responses with the latest query held in a ref.
- `alt-fixes/debounced-value.patch`: uses a separate debounced value and checks the latest
  query before displaying results.
- `invalid-fixes/debounce-only.patch`: fixes extra requests but allows stale results;
  public and grade fail.
- `invalid-fixes/race-only.patch`: ignores stale results but still sends extra requests;
  public and grade fail.
- `invalid-fixes/no-loading.patch`: fixes request timing and ordering but drops the existing
  loading indicator; public passes, grade fails.
- `invalid-fixes/empty-dependencies.patch`: identical compatibility fixture for the server's
  current `admin selftest <id>`, which requires this filename and a public-pass/grade-fail
  result. The filename reflects the first challenge's fixture, not this patch's mechanism.
- `invalid-fixes/clear-leak.patch`: fixes request timing and ordering for nonempty searches
  but allows a late result after clearing; public passes, grade fails.
- `invalid-fixes/loading-unguarded.patch`: guards stale books and errors, but allows an older
  request to clear the loading indicator for a newer pending search; public passes, grade fails.

Every patch is a unified diff for `src/useBookSearch.ts` and applies with `patch -p1`
from a fresh copy of `repo/`. The acceptance runner never patches the original repo.
