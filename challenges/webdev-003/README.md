# webdev-003 maintainer notes

This draft hard challenge contains a small laser and CNC cut planner in `repo/` (a React app
that reads a job file of plates, meshes each plate, prices it and exports SVG, DXF and STL),
visible tests in `tests/public/`, server-only tests and fix fixtures in `secret/`, and the
isolated test and acceptance runners in `scripts/`. The player workspace contains no tests;
the runner copies it to a fresh temporary directory and adds the selected tests there. The
ticket is `description.md`.

`src/` is 2,370 lines over 29 files (2,199 lines of TypeScript and TSX, 524 of them in
`src/mesh/`, plus 171 lines of `styles.css`), inside the 1k to 3k range Bench v2 Phase 3 sets
for hard.

## The bug (spoiler)

Plates are meshed by ear clipping (`src/mesh/ears.ts`) on one ring: each cut-out is first
joined into the outline by a seam (`src/mesh/cutouts.ts`), rightmost cut-out first. The seam
runs right from the cut-out's rightmost corner to the first edge it meets; `seamPoint` puts a
corner there (a copy of the edge's end when the seam lands exactly on a corner) and `stitch`
walks the ring round the cut-out and back: anchor, entry, round the cut-out, entry copy, anchor
copy, then the corner after the anchor.

When the seam lands on the far end of the edge it hit, the anchor copy and the corner after it
sit at the same place side by side. `joinCutout` means to drop that repeat, but calls
`dropRepeat(seam.anchorReturn.prev)`, which compares the entry copy with the anchor copy
(never the same place), so nothing is dropped. With the repeat left in, later seams and the
ear test see a zero-length edge, the clipper stalls, and its fallback clips triangles that are
not ears: overlapping triangles, triangles over cut-outs, a net area that is too big, a
"mesh needed repairs" warning and an STL whose walls do not close. The call on the way in,
`dropRepeat(seam.anchor.prev)`, is right and needed: it catches a seam that lands on the start
of the edge (the edge's own corner and the anchor). Without it, plates crowded with cut-outs
go wrong too, so a fix has to keep the way-in cleanup while correcting the way out.

The symptom (net area, the preview, the STL) shows up in `planner.ts`, `measure.ts` and
`export/stl.ts`; the cause is one argument in `cutouts.ts`, and it only bites when a seam
lands exactly on a corner at the end of an edge, and the repeat it leaves only does damage
when a later seam or ear runs into it. That almost always takes two or more cut-outs (one
random one-cut-out plate in 20,000 goes wrong). Both of the gusset's seams land on outline
corners, (90,20) and (80,60).
A fix needs two things right:

1. the right corner on the return side of the seam (`seam.anchorReturn` against its
   successor, or the pair checked from either side); and
2. only true repeats may go. The obvious tool, `tidy` in `src/mesh/tidy.ts`, also drops
   corners that merely line up. Called on the joined ring it fixes the area and the overlaps
   (so the public tests pass) but takes out corners that other triangles already use, so the
   mesh gets T-junctions: edges used once that are not on the outline, a wrong triangle count,
   and an STL that is not closed.

The model has to run the ticket's job, look at the joined ring or the clipper's stalls, and
follow them back to the seam cleanup.

## Settings

- `allowed_paths: [src/]`, `status: draft`, `kind: webdev`, Node 22.20.0, the same exact
  dependency pins and lockfile layout as webdev-002 (React, Vite, Vitest, TypeScript). No
  new npm dependencies.
- `context_window: 65536`, the Bench v2 Phase 0 value for every new challenge.
- `max_requests_per_turn: 60`, the Phase 3 default shared by every other Bench v2 challenge.
  It is enough for the expected path (read the ticket, run the public tests, read
  `planner.ts`, `triangulate.ts`, `cutouts.ts`, `ears.ts`, `corner.ts` and `tidy.ts`, print
  the joined ring for the ticket's job, patch one line, rerun) with room for a few wrong
  turns, and it is the same for every model. There was no reason to differ.
- The Vitest environment is `node` (the tests call the planner and the mesher directly, no
  DOM), and the per-test limit is 10 seconds. The four random tests set their own 60-second
  limit; each takes 1 to 3 seconds on an idle Mac and up to 9 under load. No test uses timers, the network or the file
  system.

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

`run-tests.sh` and `verify.sh` are webdev-002's, with these changes in `verify.sh`:

- pinned counts: 3 public tests, 13 grade tests, 1 public and 4 grade `[regression]` tests,
  3 alt fixes, 6 invalid fixes, of which 4 must pass the public tests. Any difference fails;
- `join-in-given-order` and `price-from-rings` are expected to fail the public tests; every
  other invalid fix must pass public and fail grade.

`secret/make-patches.py` regenerates every patch from snippets against `repo/src`; edit the
snippets there rather than the patches. `secret/mutation.py` is the gate 3 mutation check
and `secret/repeat.sh` the gate 4 flake check. Set `TMPDIR` to keep their temporary copies
somewhere specific.

## Public tests

1. `[regression] prices a plate with one cut-out at the outline minus the cut-out`: existing
   behaviour.
2. `prices the corner gusset at its outline minus its two cut-outs`: the ticket's job; the
   buggy app gives 6,250 mm².
3. `meshes the corner gusset without overlapping triangles or repairs`: mesh area, pairwise
   overlap and the repairs warning on the ticket's job.

## Grade tests

Thirteen tests, one per file; `secret/TRACE.md` maps each to the ticket sentence it enforces
and lists what the tests deliberately do not check. Every mesh is checked by one oracle
(`meshProblems` in `secret/tests/grade/support.ts`) that does not depend on which triangles a
fix picks: orientation, exact area, no overlaps, triangles inside the plate, every inner edge
shared by two triangles with the open edges exactly the outline and cut-outs, and the triangle
count every triangulation of the used corners has. Four are `[regression]` tests (one-cut-out
job plates, outlines without cut-outs, rows and grids of squares, 20,000 random one-cut-out
plates) and pass on the untouched repo. The rest are the ticket's job (quote, mesh, STL),
eleven fixed plates with two to five cut-outs, two seeded random sets of 15,000 plates with
one to five cut-outs, and 10,000 random plates crowded with four to eight small cut-outs. Seeds are fixed, so every run checks the same plates.

## Fix fixtures

- `secret/solution.patch`: `dropRepeat(seam.anchorReturn)` instead of
  `dropRepeat(seam.anchorReturn.prev)`.
- `secret/alt-fixes/reuse-corner.patch`: `seamPoint` returns the hit corner itself instead
  of a copy when the seam lands on a corner, so there is never a repeat, and the cleanup goes.
- `secret/alt-fixes/drop-seam-copies.patch`: checks each seam copy against both neighbours
  and drops it when either sits at its place, returning a corner still in the ring.
- `secret/alt-fixes/sweep-joined-ring.patch`: leaves `joinCutout` alone and drops every
  repeat (and only repeats) from the whole ring once all cut-outs are joined, in
  `triangulate.ts`.
- `secret/invalid-fixes/tidy-after-seam.patch`: `tidy` over the ring after each seam. Passes
  public; fails grade on T-junctions (2/13).
- `secret/invalid-fixes/tidy-joined-ring.patch`: `tidy` over the joined ring in
  `triangulate.ts`. Same result (2/13).
- `secret/invalid-fixes/tidy-return-side.patch`: `tidy` only round the return side of the
  seam. Passes public; fails grade (3/13).
- `secret/invalid-fixes/compare-with-previous.patch`: makes `dropRepeat` compare with the
  corner before. It happens to fix the ticket's plate, so it passes public and the gusset's
  own grade tests, but fails the fixed and random multi-cut-out plates (7/13).
- `secret/invalid-fixes/join-in-given-order.patch`: joins cut-outs in input order instead
  of right to left. Fails public and grade.
- `secret/invalid-fixes/price-from-rings.patch`: prices from the outline and cut-out areas
  instead of the mesh, hiding the symptom in the quote. Fails the public preview test.

The grader self-test uses `secret/invalid-fixes/empty-dependencies.patch` if present,
otherwise the first sorted invalid fix. Here that is `compare-with-previous.patch`, which
passes public (3/3) and fails grade (7/13).

## Gates (Bench v2 Phase 3)

1. Trace: `secret/TRACE.md` maps all 13 grade tests (and the 3 public tests) to the six
   numbered parts of the ticket.
2. Fixes: `scripts/verify.sh` gives OVERALL PASS with exact counts pinned (3 public tests, 13
   grade tests, 1 public and 4 grade regressions). The reference and the 3 alt fixes pass 3/3
   public and 13/13 grade, three times each. All 6 invalid fixes fail grade; 4 of them
   (`compare-with-previous`, `tidy-after-seam`, `tidy-return-side`, `tidy-joined-ring`) pass
   public. The buggy repo passes 1/3 public and 4/13 grade (the 4 regressions).
3. Mutation: `secret/mutation.py` applies 29 mutants to the reference (23 in `cutouts.ts`, 6 in
   `ears.ts`). 5 are equivalent, each with its reason in the script
   (`seam-start-not-copied`, `join-ties-reversed`, `close-up-after-kept`,
   `close-up-before-kept`, `close-up-from-after`); the run checks that each really passes.
   Killed: 24 of 24 non-equivalent (100%).
4. Flake: `secret/repeat.sh` on the reference gave 20 of 20 green runs in a row (3/3 public,
   13/13 grade each run), under `nice -n 15` beside a running benchmark sweep.
5. Originality: see below.
6. Pilots: not run by the author (lead only).

## Originality

The app, the mesher, the tests and the fixtures were written from scratch for this
challenge. The bug is modelled on a class of issue known from public ear-clipping
triangulators (mapbox/earcut issue #219: after a hole is bridged into the outer ring, the
cleanup of repeated points starts from the wrong vertex and multi-hole shapes get overlapping
triangles), but no code, comment or test was copied or adapted from earcut or any other
project. The design differs throughout: a `Corner` ring with explicit seam copies and a
`Seam` record, a horizontal ray to the nearest upward edge, a clipper
that never drops collinear corners (so meshes are conforming), its own stall accounting, and a
job-file planner, pricing and STL walls built from the mesh's border. Identifiers, comments,
messages, the sample job and the materials are this challenge's own. `src/` contains no
licence headers, URLs or attributions (checked by grep; the only URL is the SVG namespace).

Accepted risk (from review): the mesher's overall shape mirrors the standard
ear-clipping-with-holes design that earcut and textbook descriptions share: take cut-outs
rightmost first, cast a ray right to the nearest edge (`findHit`), stitch the cut-out into the
ring through copies (`stitch`, `joinCutout`), then clip ears. A model that knows earcut will
recognise the structure. The names, the data structures and the code are this challenge's own,
and the correct fix (start the return-side cleanup at `seam.anchorReturn` instead of the corner
before it) differs from earcut's code.

## Publish notes

- Status stays `draft` until the reviewer worker signs off gate 1, the droplet grader runs
  the 20-run flake check and the self-test, and the pilot (gate 6) shows separation.
- `harness_version: 0.1.3-dev` matches the other Phase 3 drafts; set it to the release that
  ships the challenge.
- Published challenges never change: any later fix to the tests or ticket means a new id.
