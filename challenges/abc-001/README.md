# abc-001 maintainer notes

This draft challenge contains a small React settings application in `repo/`, visible tests
in `tests/public/`, server-only tests and fix fixtures in `secret/`, and isolated test and
acceptance runners in `scripts/`. The player workspace contains no tests; the runner copies
it to a fresh temporary directory and adds the selected tests there.

## Prerequisites and verification

Use Node 22.20.0. All direct dependencies are exact pins in `repo/package.json`, and the
lockfile was generated with npm 10.9.3 under that Node version.

```sh
cd repo
npm install
cd ..
./scripts/run-tests.sh public
./scripts/run-tests.sh grade
./scripts/verify.sh
```

`run-tests.sh <public|grade> [repo_dir]` first checks that `node --version` exactly matches
the `node_version` in `challenge.yaml`. It copies the selected repository into a fresh system
temporary directory without `node_modules`, symlinks the installed `repo/node_modules`,
copies the chosen tests to `tests/`, and runs Vitest once. Its exit trap removes the temporary
copy. A custom `repo_dir` is useful for manually checking a patched copy; patches must never
be applied to `repo/` itself. Before doing any work, the script reports any missing external
commands and exits with status 2.

`verify.sh` hashes the complete `repo/` tree, validates patch paths, creates a separate system
temporary copy for every patch, and runs every state/test-set combination three times. Every
invocation writes Vitest's JSON report; the verifier compares the executed count with a count
derived from the test files using the pinned Node runtime and rejects zero, missing, or
mismatched counts. A zero discovery count stops verification immediately with status 2.
The verifier also preflights its external commands, runs all tests whose full names contain
`[regression]` against the untouched buggy repo, checks for nested `.git` directories, and
confirms the final repository hash matches the initial hash. `VERIFY_TEST_ROOT` is available
as a diagnostic-only override for exercising the discovery guard against a separate test
tree.

## Public tests

1. `[regression] shows loading, then the user's name and email` holds the first mocked
   response so it can observe the loading state, then resolves it and checks both rendered
   fields. This is existing behavior of the original application.
2. `makes exactly one request after the page settles` checks the stated once-per-user
   requirement. Later mock calls remain pending, so the buggy implementation fails quickly
   without producing an unbounded async loop.
3. `[regression] requests the profile for the supplied user` checks the first request URL.
   This is existing behavior of the original application.

## Grade tests

The first three grade tests restate the three public behaviors rather than importing them.
The additional tests are:

4. `requests a changed user once and displays the new profile` checks the stated
   once-per-user requirement across a change from one user ID to another. It does not switch
   back, so a valid per-user cache is accepted.
5. `does not request again when a parent rerenders the same user` directly checks the stated
   once-per-user requirement when props are unchanged.
6. `[regression] displays an error when the profile request fails` checks existing rendered
   error behavior of the original application.

All tests render without `StrictMode`, replace global `fetch` with a Vitest mock, and use no
network. Vitest's per-test and hook limits are 1 second; the intentional failure assertions
settle after 30 ms. Each test has its own file, so Vitest isolates the application module
graph between tests, and every test uses a distinct user ID as an additional safeguard
against module-level cache leakage.

## Fix fixtures

- `secret/solution.patch` creates the request options inside the effect and depends on the
  primitive `userId`.
- `secret/alt-fixes/module-cache.patch` shares one request promise per user at module scope.
- `secret/alt-fixes/primitive-dependency.patch` depends on the primitive `options.userId`.
- `secret/alt-fixes/use-memo.patch` memoizes the options by `userId`.
- `secret/alt-fixes/serialized-dependency.patch` uses a stable serialized request key.
- `secret/invalid-fixes/empty-dependencies.patch` suppresses all later user changes.
- `secret/invalid-fixes/ref-guard.patch` allows only the component's first request.

Every patch is a unified diff relative to `repo/`, applies with `patch -p1`, and touches only
`src/useProfile.ts`. The invalid fixes satisfy the three public tests but fail the user-change
grade test.
