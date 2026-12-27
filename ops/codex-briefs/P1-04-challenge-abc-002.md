# Brief P1-04: second challenge, abc-002 (medium, needs a few prompts)

You built abc-001 (P1-01..03) in this session. Build a second challenge, **abc-002**, in
`challenges/abc-002/`, following abc-001's structure and every convention exactly:
`challenge.yaml`, `description.md`, `README.md` (maintainer notes), `repo/` (React + TypeScript +
Vite, same pinned toolchain and Node 22.20.0, exact dependency pins, lockfile), `tests/public/`,
`secret/tests/grade/`, `secret/solution.patch`, `secret/alt-fixes/`, `secret/invalid-fixes/`,
`scripts/run-tests.sh`, `scripts/verify.sh`. Reuse abc-001's dependency set if possible so the
grading image stays small. Check `server/deploy/grader-selftest.sh` and `server/publish.go` for
anything they expect (fixture names, fields) and satisfy it.

## The design goal

Difficulty **medium**. Owner: "a challenge that requires a few prompts back and forth." So:

- **Two related defects** behind one user-visible complaint, where fixing the obvious one does
  not finish the job. A good shape: a search box whose results are wrong in two ways, for
  example (a) a debounce that fires more than once per settled query, and (b) out-of-order
  responses where a slow earlier request overwrites the newer query's results. Choose what makes
  a clean, fair, deterministic puzzle; this is a suggestion.
- `description.md` states only the symptom, in plain words, like abc-001's (one or two
  sentences). No hints about the cause.
- Public tests (3 or 4) catch the first defect clearly and the second only partly, so a model
  that fixes one thing sees tests still failing and the player must steer again. Hidden grade
  tests (6 to 8) cover both defects and edge cases, and must accept every reasonable correct fix.
- Small enough for a 4B model with a 16k context: about 5 source files, each under 80 lines,
  readable names, no dead code that exists only to confuse.
- Fully deterministic tests (fake timers, controlled promises; no real network, no sleeps).
- `featured_model: qwen3:4b-instruct`, `harness_version: 0.1.1-dev`, `allowed_paths: [src/]`,
  `status` as abc-001 uses, a title in abc-001's style.

## Proof required (the reviewer re-runs all of it)

- `verify.sh` in the clean environment passes: the unfixed repo fails the public tests; the
  reference solution passes public and hidden; at least 3 alt-fixes (genuinely different
  correct approaches, e.g. AbortController vs request-id guard vs ignoring stale results) pass
  both; at least 4 invalid-fixes fail hidden while some pass public (for example: only the
  debounce fixed; only the race fixed; a fix that drops the loading state; a fix that breaks
  the first search). Every patch must apply with GNU `patch -p1` (abc-001's ref-guard.patch had
  a miscounted hunk header: do not repeat that).
- No tests or secrets inside `repo/`. `repo/node_modules` is installed locally but never
  published (publish omits it).

## Rules

Do not run anything that talks to Ollama (the reviewer runs live model attempts). No commits,
never touch the server, no new tools beyond abc-001's, no em dashes. Clean environment:
`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/usr/bin:/bin:/usr/sbin:/sbin"`.

## Report

The two defects in one paragraph (for the reviewer only; this never ships), each fixture and its
public/hidden result, and the verify output.
