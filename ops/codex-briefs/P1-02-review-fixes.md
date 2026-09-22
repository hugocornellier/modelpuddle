# Brief P1-02: review findings on abc-001. Fix all four.

The reviewer re-ran everything independently. Most of your work is good and stays as is:
the app code in `repo/src/`, `description.md`, `challenge.yaml`, the patches, and the test
BEHAVIOURS are all approved. Do NOT change `repo/src/`, `description.md`, or what any test
asserts. Same hard boundaries as P1-01 (only this directory, no git writes).

## Finding 1 (BLOCKER): a valid fix fails your tests

A module-level per-user cache is a correct fix for "request it once per user". Your tests
fail it: 1 public test and 4 grade tests, with
`AssertionError: expected "vi.fn()" to be called 1 times, but got 0 times`.
Cause: all tests in a file share module state and reuse user "ada", so test 1 fills the
cache and later tests never see a request. P1-01 explicitly said no test may fail a per-user
cache. You did not check this.

Required:
- Tests must not leak module state into each other. Preferred: ONE test per file (vitest
  isolates module state per file by default), so public = 3 files, grade = 6 files. If you
  choose another approach, prove it isolates. Warning: `vi.resetModules()` plus a dynamic
  import of only the component re-evaluates React while @testing-library/react keeps the
  old instance, which breaks hooks. Don't go down that path unless you import both fresh.
- Also use a distinct user id in every test, as defence in depth.
- Add this exact file content as a new valid fix, `secret/alt-fixes/module-cache.patch`
  (generate the patch from the buggy `repo/src/useProfile.ts` to this):

```ts
import { useEffect, useState } from "react";

import { fetchProfile, type Profile } from "./api";

const profileRequests = new Map<string, Promise<Profile>>();

export function useProfile(userId: string) {
  const [profile, setProfile] = useState<Profile | null>(null);
  const [isLoading, setIsLoading] = useState(true);
  const [error, setError] = useState<Error | null>(null);

  useEffect(() => {
    let cancelled = false;

    setIsLoading(true);
    let request = profileRequests.get(userId);
    if (!request) {
      request = fetchProfile({ userId, fields: ["name", "email"] });
      profileRequests.set(userId, request);
    }
    request
      .then((nextProfile) => {
        if (!cancelled) {
          setProfile(nextProfile);
        }
      })
      .catch((reason: unknown) => {
        if (!cancelled) {
          setError(reason instanceof Error ? reason : new Error("Unable to load profile"));
        }
      })
      .finally(() => {
        if (!cancelled) {
          setIsLoading(false);
        }
      });

    return () => {
      cancelled = true;
    };
  }, [userId]);

  return { profile, isLoading, error };
}
```

- Also add `secret/alt-fixes/primitive-dependency.patch`: the buggy file with only the
  dependency list changed from `[options]` to `[options.userId]`. (It passes today; keep it
  guarded.)

## Finding 2 (BLOCKER): the regression check tests nothing

`verify.sh` runs regression tests with `TEST_NAME_PATTERN='^\[regression\]'`. Vitest matches
that pattern against the FULL test name, which starts with the describe block, so it matches
nothing: the output is "Tests 3 skipped (3)" and "Tests 6 skipped (6)", zero tests execute,
vitest exits 0, and verify.sh prints PASS. Your report said each regression test was
"confirmed passing on the unmodified repo". That was not verified.

Required:
- Fix the filter so it actually selects the `[regression]` tests.
- EVERY vitest invocation in verify.sh must assert how many tests actually executed (use
  vitest's JSON reporter or parse its summary), and FAIL otherwise:
  - regression runs: exactly the number of `[regression]` tests in that set (count them from
    the test files, do not hard-code);
  - full runs: exactly the total number of tests in that set.
  - Zero executed is always a FAIL.
- Print the executed counts in the verify.sh table so a reader can see them.

## Finding 3: the pinned Node version is not enforced

`run-tests.sh` runs vitest through `#!/usr/bin/env node`, i.e. whatever `node` is first on
PATH. This machine has nvm Node 22.20.0 AND Homebrew Node 20.19.2 (your first `npm install`
hit the wrong one). `run-tests.sh` must read `node_version` from `challenge.yaml`, compare it
with `node --version`, and exit 2 with a clear message on mismatch.

## Finding 4: temp directory inside the challenge

`run-tests.sh` creates `.codex-tmp/` inside the challenge folder. Our tool's name leaks into
the package, and a hard kill leaves it behind to be committed. Use the system temp directory
(`mktemp -d`, which honours `$TMPDIR`). Only if that genuinely breaks vitest resolution: use a
neutrally named `.run-tmp/`, add a `.gitignore` for it in this directory, and explain why in
README.md.

## Report (every claim must show its evidence)

1. What you changed, file by file.
2. The full `verify.sh` output, verbatim, including executed-test counts.
3. For each finding: the command you ran that proves it is fixed, and its output. In
   particular, show `module-cache.patch` passing public and grade, and show the regression runs
   executing 2 (public) and 3 (grade) tests (or whatever the correct counts are).
4. Anything you are unsure about.
Do not write "confirmed" without the output that confirms it.
