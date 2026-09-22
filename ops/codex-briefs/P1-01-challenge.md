# Brief P1-01: build challenge abc-001 (draft)

You are the implementer. A reviewer will independently re-run and inspect everything you
produce. Work carefully; do not claim anything you did not verify by running it.

## Context (read, but this brief wins where they differ)

ModelPuddle is "LeetCode for agent operators": a player fixes a small broken repo by
prompting a local model through a CLI harness, and hidden tests on a server decide pass/fail.
Background: `../../PLAN.md` sections 1, 5, 6 and 9. You are building the FIRST challenge
package. It is a DRAFT: nothing is frozen yet.

## Hard boundaries

1. Create and modify files ONLY inside your working directory (`challenges/abc-001/`).
   Touch nothing outside it.
2. Do NOT run any git command that writes (no `git init`, `add`, `commit`, `stash`,
   `checkout`). There must be NO `.git` directory anywhere inside your working directory.
3. Use npm with Node 22 (already installed). Pin EXACT dependency versions in package.json
   (no `^` or `~`) and produce `package-lock.json`. Network is available for npm only.
4. Nothing inside `repo/` may hint at the bug: no comments, TODOs, names or files that point
   at it. `repo/` is exactly what a player receives; it must not mention ModelPuddle,
   challenges, tests-to-come, or the fix.
5. Keep dependencies minimal: react, react-dom, typescript, vite, @vitejs/plugin-react,
   vitest, jsdom, @testing-library/react (+ its required peer @testing-library/dom),
   @types/react, @types/react-dom. Nothing else unless strictly required; justify any extra.

## Required layout

```
challenges/abc-001/
  README.md                  maintainer notes: structure, how to verify
  description.md             player-facing problem text (exact text below)
  challenge.yaml             manifest (fields below)
  repo/                      the player's starting workspace
    package.json             neutral name, e.g. "settings-app"; exact pins
    package-lock.json
    index.html
    tsconfig.json
    vite.config.ts           also holds vitest config: environment jsdom,
                             include "tests/**/*.test.{ts,tsx}"
    src/
      main.tsx
      App.tsx
      api.ts                 fetchProfile(...) calls global fetch, returns Promise<Profile>
      useProfile.ts          contains THE BUG
      SettingsPage.tsx
  tests/public/              3 tests, shipped to the player (the visible spec)
  secret/
    tests/grade/             6 tests, server only
    solution.patch           reference fix
    alt-fixes/               at least 2 more VALID fixes, one .patch each
    invalid-fixes/           at least 2 plausible WRONG fixes, one .patch each
  scripts/
    run-tests.sh             usage: run-tests.sh <public|grade> [repo_dir]
    verify.sh                the full acceptance check (below)
```

Tests do NOT live inside `repo/`. `run-tests.sh` must: copy `repo_dir` (default `./repo`)
into a fresh temp directory EXCLUDING `node_modules`; symlink `node_modules` from `./repo`;
copy the chosen test set into `<tmp>/tests/`; run vitest once (no watch); exit non-zero on
failure. It must NEVER modify `repo/`. Tests import app code by relative path, e.g.
`../src/SettingsPage`.

Patches: unified diffs with paths relative to `repo/` (`a/src/useProfile.ts`), applicable
with `patch -p1` from the repo root. Always apply to a temp copy, never to `repo/`.

## The bug

In `useProfile(userId)`, an options object is built inline on every render and listed as the
effect dependency, e.g. `const options = { userId, fields: [...] }` ... `useEffect(..., [options])`.
It is a new object each render, so the effect re-runs, re-fetches, sets state, re-renders,
and loops. It must read like natural, plausible production code (the dependency IS listed, so
the react-hooks lint rule would not flag it). Otherwise the page works: it shows a loading
state, then the user's name and email.

## description.md (exact text)

> The settings page keeps re-requesting the user's profile from the server. It should
> request it once per user.

## Test rules (these are the heart of the task)

- vitest + @testing-library/react + jsdom. Render WITHOUT StrictMode. Mock `fetch` with
  `vi.fn`/`vi.spyOn`; no real network.
- Every test is deterministic and bounded: on the buggy code, failing tests must fail FAST
  (under 2 s each), never hang or time out the suite.
- Test BEHAVIOUR through the rendered page and the fetch mock, never implementation details
  (no mocking of `useProfile`, no reaching into module internals), so any reasonable valid fix
  passes.
- A grade test may assert ONLY (a) the requirement stated in description.md, or (b) behaviour
  the ORIGINAL buggy code already exhibits (regression tests). Nothing else. Mark regression
  tests with `[regression]` at the start of their test name, and confirm each one PASSES on the
  unmodified buggy repo.
- Do not over-constrain beyond the description. Example: a fix that caches per user so that
  switching BACK to a previous user does not refetch satisfies "once per user"; no test may
  fail it for that.
- Public (3 tests): loading state then name + email [regression]; exactly one request after
  the page settles; the request targets the right user [regression].
- Grade (6 tests): the three public behaviours (re-stated, not imported) plus: changing
  `userId` requests the new user exactly once more and shows the new user's data; re-rendering
  for the SAME user (e.g. a parent re-render) makes no extra request; one more of your choosing
  that obeys the rules above. Explain each in README.md.

## Fixes

- `solution.patch`: move the options into the effect (or equivalent) and depend on `userId`.
- `alt-fixes/`: at least 2 different valid approaches (e.g. `useMemo` on `userId`; a stable
  primitive dependency such as `JSON.stringify(options)`; hoisting the constant fields array).
- `invalid-fixes/`: at least 2 plausible wrong fixes that a weak model might produce, which
  pass the public tests but MUST fail grade. At minimum: empty dependency array `[]`; a
  `useRef` guard that fetches only once ever.

## verify.sh must check and print a clear PASS/FAIL table

1. Buggy repo: public FAILS; grade FAILS.
2. Every `[regression]` test PASSES on the buggy repo.
3. `solution.patch` and every `alt-fixes/*.patch`: public PASSES and grade PASSES.
4. Every `invalid-fixes/*.patch`: public PASSES and grade FAILS.
5. Every patch touches only files under `src/`.
6. `repo/` is byte-for-byte unchanged after verify.sh runs (hash before and after).
7. Determinism: each (repo state x test set) combination above runs 3 times with identical
   outcomes.
verify.sh exits 0 only if every check passes.

## challenge.yaml fields

`id: abc-001`, `status: draft`, `title`, `description: description.md`,
`node_version` (exact, the one you used), `allowed_paths: [src/]`,
`public_tests: tests/public`, `grade_tests: secret/tests/grade`, and placeholders marked
`TBD` for `harness_version`, `featured_model` and `caps` (max_turns, max_tokens,
wall_clock_seconds, command_timeout_seconds).

## Your final message (a report; the reviewer checks every line)

1. File tree (excluding node_modules).
2. Exact dependency versions.
3. The full verify.sh output, verbatim, from your last run.
4. Each grade test: what it asserts and which rule justifies it (description or regression).
5. Any deviation from this brief, and why.
6. Anything you are unsure about.
Do not report success unless verify.sh exits 0.
