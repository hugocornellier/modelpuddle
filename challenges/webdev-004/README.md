# webdev-004 maintainer notes

This draft medium challenge contains a small 2D platformer level editor and playtest
("Ledge playtest") in `repo/`: a React canvas over a collision and physics library in
`src/math/`, `src/geometry/`, `src/collision/`, `src/dynamics/` and `src/editor/`. Visible tests
are in `tests/public/`, server-only tests and fix fixtures in `secret/`, and the isolated test
and acceptance runners in `scripts/`. The player workspace contains no tests; the runner
copies it to a fresh temporary directory and adds the selected tests there. The ticket is
`description.md`.

`src/` is 1,280 lines of TypeScript over 23 files (about 150 of them UI: `App.tsx`,
`ui/draw.ts`, `main.tsx`), plus `styles.css` (58 lines).

## The bug (spoiler)

The symptom shows up in `World.step` (`src/dynamics/world.ts`), which resolves each touching
pair through `collide` (`src/collision/narrowphase.ts`) and `resolveContact`
(`src/dynamics/solver.ts`). The root cause is in `separatingPush`
(`src/collision/separation.ts`), the separating-axis test both `collide` and `pushOut` use.
It picks the axis whose projected spans share the least length (`sharedLength` in
`src/math/span.ts`) and only then works out the way out along that axis. When one span lies
inside the other, the shared length is the inner span's length, not the distance needed to
separate. In the ticket the player's x span (16) lies inside the platform's (160), so x ties
with y at 16, x is tested first and wins, and the player is pushed 80 px left instead of
20 px up.

The fix compares the real way out on every axis, the smaller of `b.max - a.min` and
`a.max - b.min`, and keeps its direction (`axis` or `neg(axis)`). The axes are folded to point
right or up, so the sign must come from which way out is shorter; a fix that drops the sign
still passes the public tests (they push up, along +y) and fails as soon as the shapes are
swapped or the platform is added to the world first.

Why medium: one function in one file, but three calls away from the symptom, written in the
textbook SAT shape, so it looks right. The public example is a 16/16 tie, which invites a
"prefer the vertical axis" patch, and the sign and containment cases each invite a partial fix.

## Settings

- `allowed_paths: [src/]`, `status: draft`, `kind: webdev`, Node 22.20.0, the same exact
  dependency pins and lockfile as webdev-002 (package renamed `ledge-playtest-app`). No new
  npm dependencies.
- `context_window: 65536`, as every Bench v2 challenge.
- `max_requests_per_turn: 60`, the Phase 3 default. The expected path (read the ticket, run
  the tests, follow `world.ts` to `narrowphase.ts`, `separation.ts` and `span.ts`, patch one
  function, rerun, maybe try a swapped case) needs about 15 to 25 requests, so 60 leaves room
  for wrong turns without being a hint. There was no reason to differ.
- The Vitest environment is `node` (no DOM); per-test and hook limits are 10 seconds. No test
  uses timers, the network or the file system; a grade run takes well under a second of test
  time. The random tests use fixed seeds (mulberry32).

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

`run-tests.sh` is webdev-002's unchanged. `verify.sh` is webdev-002's with these changes:

- pinned counts: 2 public tests, 11 grade tests, 1 public and 2 grade `[regression]` tests,
  3 alt fixes, 4 invalid fixes, all 4 of which must pass the public tests. Any difference
  fails;
- no half fixes, so every invalid fix is expected to pass public and fail grade.

`secret/make-patches.py` regenerates every patch from snippets against `repo/src`; edit the
snippets there rather than the patches. `secret/mutation.py` is the gate 3 mutation check
and `secret/repeat.sh` the gate 4 flake check. Set `TMPDIR` to keep their temporary copies
somewhere specific.

## Public tests

1. `[regression] a player that lands slightly into a platform ends up standing on it`:
   existing behaviour (2 px in, no containment).
2. `a small player that sank 20 px into a wide platform is pushed back up on top`: the
   ticket's example; fails on the buggy library (left edge -16).

## Grade tests

Eleven tests, one per file; `secret/TRACE.md` maps each to the ticket sentence it enforces
and lists what the tests deliberately do not check. The first two restate the public tests.
Two are `[regression]` tests (the shallow landing, and no push for separated shapes) and pass
on the untouched repo. The random tests compare against a brute-force shortest move (the
nearest edge of the convex hull of corner differences) in `secret/tests/grade/support.ts`.

## Fix fixtures

- `secret/solution.patch`: in `separatingPush`, `move = min(forward, backward)`, keep the
  smallest, direction `forward < backward ? axis : neg(axis)`.
- `secret/alt-fixes/both-ways.patch`: each axis gives two candidates, `[axis, forward]` and
  `[neg(axis), backward]`; keep the shortest candidate (no sign logic).
- `secret/alt-fixes/span-centres.patch`: half the summed span lengths minus the distance
  between the span centres; direction from the sign of the centre gap.
- `secret/alt-fixes/span-exit.patch`: a one-line change in `src/math/span.ts`:
  `sharedLength` returns `min(b.max - a.min, a.max - b.min)`, which equals the old value when
  neither span holds the other and still gives zero or less for separated spans, so
  `separation.ts` is untouched.
- `secret/invalid-fixes/prefer-vertical.patch`: keeps the shared length but breaks ties in
  favour of the more vertical axis. Fixes the 16/16 ticket case only; 7/11 grade.
- `secret/invalid-fixes/no-sign.patch`: the real distance, but always along the folded axis
  (sign lost). Passes the public tests (they push +y); 4/11 grade.
- `secret/invalid-fixes/one-containment.patch`: uses the real distance only when the first
  shape's span lies inside the second's. Fixes the player-first case only; 4/11 grade.
- `secret/invalid-fixes/corner-average.patch`: the real distance, but the direction from the
  vertex averages of the two shapes. Right for boxes and the fixed cases, wrong for some
  stretched polygons (12 of the 800 random polygon checks); 10/11 grade.

The grader self-test uses `secret/invalid-fixes/empty-dependencies.patch` if present,
otherwise the first sorted invalid fix. Here that is `corner-average.patch`, which passes
public (2/2) and fails grade (10/11).

## Gates (Bench v2 Phase 3)

Results recorded on 2026-12-13 on the Mac (Node 22.20.0):

1. Trace: `secret/TRACE.md` maps all 11 grade tests and both public tests to ticket
   sentences S1 to S11. Independent review still to do.
2. Fixes: `verify.sh` OVERALL PASS. Reference plus 3 alt fixes pass 2/2 public and 11/11
   grade; 4 invalid fixes pass 2/2 public and fail grade (prefer-vertical 7/11, no-sign 4/11,
   one-containment 4/11, corner-average 10/11); three runs of every state agree; the buggy
   repo passes exactly the 1 public and 2 grade regression tests.
3. Mutation: `secret/mutation.py`, 23 mutants of the reference fix, 3 equivalent (`<=` in
   the comparison or the sign choice only changes exact ties; `Math.abs` on the two ways out
   is a no-op once the gap check passed), 20 of 20 non-equivalent killed (100%).
4. Flakes: `secret/repeat.sh`, 20 of 20 runs green (public 2/2 and grade 11/11 each time).
   The droplet grader run and the post-deploy self-test are still to do.
5. Originality: see below.
6. Pilot: not run (lead's gate).

## Originality

The bug class comes from a real report against an open-source game library (a SAT resolver
comparing raw overlap instead of the separation, so a contained shape leaves by the wrong
side). The library here, the playtest, the tests and the fixtures were written from scratch:
no code, comments, names or tests were copied or adapted. The names (`Vec`,
`separatingPush`, `edgeNormals`, `sharedLength`, `pushOut`, `Body`, `World`, `loadLevel`,
"Ledge playtest"), the y-up world, the axis folding, the body and level formats and the
solver are this challenge's own. `src/`, the tests and the ticket contain no licence headers,
URLs, attributions or the original library's name (checked by grep).

## Publish notes

- Status stays `draft` until the reviewer signs off gate 1, the droplet grader runs the
  20-run flake check and the self-test, and the pilot (gate 6) shows separation.
- `harness_version: 0.1.3-dev` matches the other Phase 3 drafts; set it to the release that
  ships the challenge.
- Published challenges never change: any later fix to the tests or ticket means a new id.
