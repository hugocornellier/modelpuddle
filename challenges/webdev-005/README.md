# webdev-005 maintainer notes

This draft medium challenge contains a headless note editor core in `repo/` (an immutable text
buffer, splices that describe edits, cursors and selections, an undo timeline, an editing
session with commands and a keymap, and a small `Note` wrapper), visible tests in
`tests/public/`, server-only tests and fix fixtures in `secret/`, and the isolated test and
acceptance runners in `scripts/`. The player workspace contains no tests; the runner copies it
to a fresh temporary directory and adds the selected tests there. The ticket is
`description.md`.

`src/` is 1,244 lines of TypeScript over 10 files (`src/text/` 451, `src/session/` 484,
`src/cursor/` 157, `src/history/` 150, `src/notes/` 76, `src/index.ts` 9), close to the top of
the roughly 600 to 1200 range Bench v2 Phase 3 sets for medium.

## The bug (spoiler)

The symptom shows up after Ctrl+Z and Ctrl+Shift+Z, which go through `press` in
`src/session/keymap.ts` and `EditSession.undo` / `redo` in `src/session/session.ts`. The root
cause is in `src/history/timeline.ts`, `Timeline.take`: when it applies a step and files the
opposite step on the other list, it stores the session's current cursors (wherever the user
last clicked) as the cursors that opposite step will restore. The first Undo of an edit is
right (its step was recorded with the cursors from before the edit), so the bug only shows on
a Redo, or on an Undo that follows a Redo, and only when the cursor moved in between.

The fix is one line: the opposite step's cursors must be the cursors this step restores,
carried through the opposite step's own splice (`again`, the reverse of the step just
applied), leaning forward (`step.cursors.carry(again, 1)`). Both the direction and the lean
matter: carrying through `step.splice` (the forward direction) gives offsets in the wrong text,
and leaning back leaves the cursor in front of text that comes back at its position.

Why medium: the code is small and the fix is a line, but the symptom is two files away from
the cause, the first Undo works, the public test only shows the second Undo, and the obvious
fixes (put the cursor at the end of the change, keep the cursors from before the edit, record
the cursors after the edit, lean back, carry only the main cursor) pass the public tests and
fail the hidden ones. The model has to understand which text each offset lives in.

The bug follows a real one: CodeMirror's history restored the selection of a redone or
re-undone change without mapping it through the inverted change with forward bias (codemirror
issue 1668, fixed in @codemirror/commands commit beecd58). Only the idea is reused; see
Originality.

## Settings

- `allowed_paths: [src/]`, `status: draft`, `kind: webdev`, Node 22.20.0, the same exact
  dependency pins as webdev-002 (`abc-001`); the lockfile is webdev-002's with the package
  name changed to `note-editor-core`. No new npm dependencies. No `index.html`: the package is
  headless and the tests drive `EditSession` directly.
- `context_window: 65536`, the Bench v2 Phase 0 value for every new challenge.
- `max_requests_per_turn: 60`, the Phase 3 default shared by every other Bench v2 challenge.
  The expected path (read the ticket, run the tests, read `keymap.ts`, `session.ts`,
  `timeline.ts`, `splice.ts` and `cursor.ts`, change one line, rerun) needs about 15 requests,
  so 60 leaves room for wrong turns and is the same for every model. There was no reason to
  differ.
- The Vitest environment is `node`, the per-test and hook limits are 10 seconds (same
  `vite.config.ts` as webdev-002). Tests use a fake clock passed to the session, no timers, no
  network, no file system; a whole grade run takes well under a second of test time.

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

`run-tests.sh` is byte-identical to webdev-002's, and `verify.sh` is webdev-002's with these
changes:

- pinned counts: 2 public tests, 13 grade tests, 1 public and 4 grade `[regression]` tests,
  3 alt fixes, 6 invalid fixes, of which 5 must pass the public tests. Any difference fails;
- `forward-splice` is expected to fail the public tests (carrying through the forward
  splice puts the cursor of the second Undo at 22); every other invalid fix must pass public
  and fail grade.

`secret/make-patches.py` regenerates every patch from snippets against `repo/src`; edit the
snippets there rather than the patches. `secret/mutation.py` is the gate 3 mutation check
and `secret/repeat.sh` the gate 4 flake check. Set `TMPDIR` to keep their temporary copies
somewhere specific.

## Public tests

1. `[regression] undoes a run of typing as one step and redoes it`: existing behaviour.
2. `puts the cursor back at the removed text when undoing again after a redo`: the ticket's
   example. Fails on the buggy editor (cursor 0 instead of 16). It does not check the cursor
   right after the Redo, on purpose.

## Grade tests

Thirteen tests, one per file; `secret/TRACE.md` maps each to the ticket sentence it enforces
and lists what the tests deliberately do not check. The first two restate the public tests.
Four are `[regression]` tests (typing undone as one step, repeated undo/redo cycles with no
clicks, grouping by click and pause, typing over two selections that touch) and pass on the
untouched repo. The others cover a click
before Redo, three cursors, a Tab indent before the cursor, a forward Delete run, a Backspace
run, a word typed over, a Shift+Home selection before a Tab, and 40 seeded random sequences of
80 operations checked against a small model in the test.

## Fix fixtures

- `secret/solution.patch`: `cursors: step.cursors.carry(again, 1)` in `Timeline.take`.
- `secret/alt-fixes/carry-when-taken.patch`: files the opposite step with the uncarried
  cursors and a `carried` flag, and carries them through the step's own splice when the step
  is taken.
- `secret/alt-fixes/own-carry-helper.patch`: carries the cursors with a helper of its own
  over `Splice.regions()` instead of `Splice.carry`.
- `secret/alt-fixes/session-sets-cursors.patch`: leaves `take` alone and has the session
  overwrite the newest opposite step's cursors after each undo and redo (a new
  `Timeline.setNewestCursors`).
- `secret/invalid-fixes/end-of-change.patch` (W1): a single caret at the end of the last
  region the opposite step changes. Grade 9/13: fails three cursors, the indent and both
  selection tests.
- `secret/invalid-fixes/forward-splice.patch` (W2): carries through the step's forward
  splice instead of the inverse. Fails the public ticket test (public 1/2, grade 3/13), so
  verify expects public FAIL.
- `secret/invalid-fixes/lean-back.patch` (W3): carries through the inverse with the backward
  lean. Grade 6/13: fails every test where text comes back at the cursor (redo after typing,
  Delete, Backspace, three cursors, the Shift+Home selection, the cycles, random).
- `secret/invalid-fixes/saved-cursors-uncarried.patch` (W4): the opposite step keeps the
  restored cursors as they are, not carried. Grade 4/13 (only the regression tests pass).
- `secret/invalid-fixes/main-cursor-only.patch` (W5): carries only the main cursor. Grade 12/13:
  fails the three-cursor test.
- `secret/invalid-fixes/cursors-after-edit.patch` (W7): records the cursors right after each
  edit and swaps the two sets on every undo and redo. Grade 10/13: fails the forward Delete
  test (the second Undo gives 16, not 22), the word typed over and the random sequences.

The grader self-test uses `secret/invalid-fixes/empty-dependencies.patch` if present,
otherwise the first sorted invalid fix, and needs it to pass public and fail hidden. Here that
is `cursors-after-edit.patch` (public 2/2, grade 10/13). The W2 fixture is named
`forward-splice.patch` so that it, which fails public, never sorts first.

## Gates (Bench v2 Phase 3)

Results recorded on 2026-12-13 on the Mac (Node 22.20.0):

1. Trace: `secret/TRACE.md` maps all 13 grade tests (and the 2 public ones) to the twelve
   sentences of the two-paragraph ticket, with the exact phrase each test enforces. The
   independent review (2026-12-13) asked for the ticket wording now in `description.md`
   (first Undo vs later steps, each end of a selection, no wording that echoes the code).
2. Fixes: `verify.sh` OVERALL PASS. Reference plus 3 alt fixes pass 2/2 public and 13/13
   grade; 5 invalid fixes pass public and fail grade (grade passes: main-cursor-only 12/13,
   cursors-after-edit 10/13, end-of-change 9/13, lean-back 6/13, saved-cursors-uncarried
   4/13); forward-splice fails both (public 1/2, grade 3/13); three runs of every state
   agree; the regression tests pass on the buggy repo (1/1 public, 4/4 grade). The buggy
   repo passes 1/2 public and 4/13 grade.
3. Mutation: `secret/mutation.py`, 21 mutants (8 of the fix line in `Timeline.take`, 11 of
   `Splice.carry`, 2 of `Cursor.carry`), 2 declared equivalent with the reason in the
   script, 19 of 19 non-equivalent killed (100%). The two equivalents (`cut-end-inclusive`,
   `insert-never-before`) give the same result for every input, because no caller passes
   lean -1 and the writer merges neighbouring changes. The two `cut-inside-*` mutants were
   first declared equivalent; the review showed two touching selections (Mod-Alt-ArrowDown,
   then Shift-ArrowRight three times in "ab\ncd") typed over together reach them, so the
   `[regression]` test `touching-selections` was added and kills both. The first run left
   `head-lean-flipped` alive, so `selection-at-indent` was added (a selection whose head
   sits where an indent comes back).
4. Flakes: `secret/repeat.sh`, 20 of 20 runs green (public 2/2 and grade 13/13 each
   time). The droplet grader run and the post-deploy self-test are still to do.
5. Originality: see below.
6. Pilot: not run (lead's gate).

## Originality

The editor core, the tests and the fixtures were written from scratch for this challenge. The
bug idea (an undo history that restores the selection of a redone change without mapping it
through the inverted change) comes from CodeMirror issue 1668, but no CodeMirror code, names
or structure are used: there is no ChangeSet, ChangeDesc, invertedDesc, EditorSelection,
transaction, state field or facet; the splice is a run list of keep and change runs, the
history is two plain step lists with time-based grouping, and every identifier, comment and
text is this challenge's own. `src/` contains no licence headers, URLs or attributions
(checked by grep), so a model cannot find the fix by recognising the project.

## Publish notes

- Status stays `draft` until the reviewer worker signs off gate 1, the droplet grader runs
  the 20-run flake check and the self-test, and the pilot (gate 6) shows separation.
- `harness_version: 0.1.3-dev` matches the other Phase 3 drafts; set it to the release that
  ships the challenge.
- Published challenges never change: any later fix to the tests or ticket means a new id.
