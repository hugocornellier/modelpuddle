# webdev-002 maintainer notes

This draft hard challenge contains a small budget spreadsheet in `repo/` (a React grid over a
formula engine in `src/engine/`), visible tests in `tests/public/`, server-only tests and fix
fixtures in `secret/`, and the isolated test and acceptance runners in `scripts/`. The player
workspace contains no tests; the runner copies it to a fresh temporary directory and adds the
selected tests there. The ticket is `description.md`.

`src/` is 2,854 lines of TypeScript over 26 files (2,025 in `src/engine/`), plus `styles.css`, inside the 1k to 3k
range Bench v2 Phase 3 sets for hard.

## The bug (spoiler)

The symptom shows up in `src/engine/workbook.ts`, whose single recalculation path
(`recalculate`, used by `setCell`, `setCells`, `fill`, undo, redo and `fromJSON`) evaluates the
cells `DependencyGraph.affectedBy` returns. The two root causes sit in other files:

1. `src/engine/references.ts` `collectReferences` registers only the two corner cells of a
   range as dependencies, so editing a cell inside `B1:B5` never reaches `=SUM(B1:B5)`.
2. `src/engine/graph.ts` `affectedBy` returns the affected cells in breadth-first discovery
   order. A formula can then be evaluated before a formula it reads, and keeps the stale
   value. The comment on `affectedBy` never promised an order, so nothing looks wrong there.

Both have to be fixed, and each has its own conditions: the range expansion must cover every
cell of a range over several columns, written from either corner, on the range's own sheet;
the order must be topological for any typing order and position and must still terminate on
circular references (which keep showing `#CYCLE!`). Each public test exposes one cause, so a
model has to run the tests and read across files to find both.

## Settings

- `allowed_paths: [src/]`, `status: draft`, `kind: webdev`, Node 22.20.0, the same exact
  dependency pins and lockfile as webdev-001 (`abc-001`). No new npm dependencies.
- `context_window: 65536`. This deliberately differs from webdev-001, whose
  `challenge.yaml` has no `context_window` and so runs at the harness default. Bench v2
  Phase 0 enforces 65536 for every new challenge, the same as python-001, go-001, sql-001,
  dart-001, flutter-001 and decompile-001.
- `max_requests_per_turn: 60`, the Phase 3 default shared by every other Bench v2 challenge.
  It is enough for the expected path (read the ticket, run the tests, read `workbook.ts`,
  `graph.ts`, `references.ts` and `address.ts`, patch two files, rerun) with room for a few
  wrong turns, and it is the same for every model. There was no reason to differ.
- The Vitest environment is `node` (the tests drive the `Workbook` class directly, no DOM),
  and the per-test and hook limits are 10 seconds. No test uses timers, the network or the
  file system; a whole grade run takes about a second of test time.

## Prerequisites and verification

```sh
cd repo
npm install
cd ..
./scripts/run-tests.sh public
./scripts/run-tests.sh grade
./scripts/verify.sh
python3 -I secret/mutation.py
./secret/repeat.sh
```

`run-tests.sh` and `verify.sh` follow webdev-001 and abc-002 exactly (see the abc-001 README
for how they work), with these changes in `verify.sh`:

- pinned counts: 3 public tests, 13 grade tests, 1 public and 3 grade `[regression]` tests,
  3 alt fixes, 8 invalid fixes, of which 6 must pass the public tests. Any difference fails;
- `order-only` and `range-only` are expected to fail the public tests (each public test
  exposes one of the two causes); every other invalid fix must pass public and fail grade.

`secret/make-patches.py` regenerates every patch from snippets against `repo/src`; edit the
snippets there rather than the patches. `secret/mutation.py` is the gate 3 mutation check
and `secret/repeat.sh` the gate 4 flake check. Set `TMPDIR` to keep their temporary copies
somewhere specific.

## Public tests

1. `[regression] shows the results of typed formulas`: existing behaviour.
2. `updates a formula that reads another formula, whatever order they were typed in`: fails
   on the buggy order (B3 is evaluated before B2).
3. `updates a SUM over a range when a cell inside the range changes`: fails on the corner-only
   range dependencies.

## Grade tests

Thirteen tests, one per file; `secret/TRACE.md` maps each to the ticket sentence it enforces
and lists what the tests deliberately do not check. The first three restate the public
tests. Three are `[regression]` tests of existing behaviour (typed formulas, `#CYCLE!`, a
broken loop recovering) and pass on the untouched repo.

## Fix fixtures

- `secret/solution.patch`: `rangeCells` (which normalises the corners) over the whole range
  in `collectReferences`, and a depth-first reverse-postorder `affectedBy` with a visited
  set.
- `secret/alt-fixes/kahn-order.patch`: min/max row and column loops for ranges; Kahn's
  algorithm over the affected formulas in `recalculate`, leaving `affectedBy` as it is.
- `secret/alt-fixes/evaluate-on-demand.patch`: `rangeCells`; `recalculate` evaluates each
  pending formula's precedents first, recursively.
- `secret/alt-fixes/repeat-until-stable.patch`: min/max loops; `recalculate` repeats the
  pass until no value changes (bounded by the number of formulas).
- `secret/invalid-fixes/evaluate-twice.patch` (W3): full ranges, two passes in BFS order.
  Fails the 12-link chain and the saved workbook.
- `secret/invalid-fixes/one-column-range.patch` (W1): only the first column of a range.
  Fails the several-column and reversed ranges.
- `secret/invalid-fixes/unsorted-range.patch` (W2): loops from start to end without
  normalising, so a reversed range keeps only its corners. Fails the reversed range.
- `secret/invalid-fixes/sort-by-position.patch` (W4): evaluates in sheet, row, column order.
  Fails the 12-link chain, formulas above their inputs, the saved workbook and the range of
  formulas.
- `secret/invalid-fixes/range-own-sheet.patch`: expands ranges on the formula's own sheet.
  Fails the range on another sheet.
- `secret/invalid-fixes/no-cycle-guard.patch`: depth-first order with no visited set, which
  recurses forever on a loop. Fails the three cycle tests (a fast stack overflow, no hang).
- `secret/invalid-fixes/range-only.patch`, `order-only.patch`: half fixes; each fails one
  public test.

The grader self-test uses `secret/invalid-fixes/empty-dependencies.patch` if present,
otherwise the first sorted invalid fix. Here that is `evaluate-twice.patch`, which passes
public (3/3) and fails grade (11/13).

## Gates (Bench v2 Phase 3)

Results recorded on 2026-11-27 on the Mac (Node 22.20.0):

1. Trace: `secret/TRACE.md`. The independent review passed it, with the two test changes
   in gate 2 and the cycle example in the ticket's last sentence.
2. Fixes: `verify.sh` OVERALL PASS. Reference plus 3 alt fixes pass 3/3 public and 13/13
   grade; 6 invalid fixes pass public and fail grade; 2 half fixes fail both; three runs of
   every state agree. Grade passes per invalid fix: evaluate-twice 11/13, sort-by-position
   9/13, no-cycle-guard 10/13, one-column-range 11/13, unsorted-range 12/13,
   range-own-sheet 12/13, range-only 8/13, order-only 7/13. After review, `chain-long`
   became a 12-link bottom-up chain (so a fixed few passes in sheet order no longer pass)
   and `cycle-range` was added (a total whose range includes its own cell), which catches a
   fix that skips the range expansion and recalculates until stable.
3. Mutation: `secret/mutation.py`, 22 mutants of the reference fix (9 in the range
   expansion, 13 in `affectedBy`), 2 equivalent (dependent visiting order and root order,
   both still a valid reverse postorder), 20 of 20 non-equivalent killed (100%). The first
   run left `range-skip-first-cell` alive, so `range-2d` now also changes A1. Rerun on the
   13-test set after review: still 20 of 20.
4. Flakes: `secret/repeat.sh`, 20 of 20 runs green (public 3/3 and grade 13/13 each time).
   The droplet grader run and the post-deploy self-test are still to do.
5. Originality: see below.
6. Pilot: not run (needs the Ollama engine and the reviewer worker).

## Originality

The app, the engine, the tests and the fixtures were written from scratch for this challenge.
Its shape (a tokenizer, a precedence-climbing parser, a dependency graph, Tarjan's algorithm for
cycles) is the textbook design of any spreadsheet engine, but no code was copied or adapted
from a public repository: identifiers, comments, error texts, the sample budget and the
function set are this challenge's own. `src/` contains no licence headers, URLs or
attributions (checked by grep), and the bug is a planted design flaw, not a known issue of
an existing project, so a model cannot recall the fix from a public commit.

## Publish notes

- Status stays `draft` until the reviewer worker signs off gate 1, the droplet grader runs
  the 20-run flake check and the self-test, and the pilot (gate 6) shows separation.
- `harness_version: 0.1.3-dev` matches the other Phase 3 drafts; set it to the release that
  ships the challenge.
- Published challenges never change: any later fix to the tests or ticket means a new id.
