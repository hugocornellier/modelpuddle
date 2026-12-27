# webdev-004 ticket-to-test trace

The ticket (`description.md`) has eleven sentences. Each is quoted below by number, then every
grade test is mapped to the sentence it enforces. Tests marked `[regression]` check behaviour
the buggy library already has; they pass on the untouched repo (verify.sh checks this).

| # | Ticket sentence |
|---|---|
| S1 | A small character that lands hard on a wide platform gets shoved out the side instead of back up on top. |
| S2 | In the playtest (y points up), the platform is a 160 by 32 block covering x 0 to 160 and y 0 to 32. |
| S3 | The player is a 16 by 16 box. |
| S4 | After a fast fall it ends a frame with its feet at y = 12, 20 px into the platform, covering x 64 to 80. |
| S5 | On the next world step the player is moved 80 px sideways, to x -16 to 0, out of the left side of the platform. |
| S6 | It should be pushed 20 px straight up instead, so that it stands on the platform with its feet at y = 32 and its x unchanged. |
| S7 | Whenever two shapes overlap, the push the library works out (the one the world step applies, and the one "pushOut" returns for moving the first shape out of the second) should be the shortest move that separates them, in the direction that separates them. |
| S8 | The order of the two shapes must not matter: swapping them in "pushOut" should give the same distance in the opposite direction, and the world step should settle an overlap the same way whichever of the two bodies was added to the world first. |
| S9 | A shape that is completely inside another should leave by the nearest side. |
| S10 | Shapes that do not overlap should get no push. |
| S11 | All of this applies to boxes and convex polygons, turned or not. |

(S1 and S5 are the symptom; S2 to S4 set up the example; S6 to S11 are the requirements.)

"Shortest move that separates them" is checked against a brute-force answer in the support
file (`shortestSeparatingMove`): the set of moves that keep two convex shapes overlapping is
the convex hull of the pairwise differences of their corners, so the shortest way out is the
nearest edge of that hull. When several directions are equally short, any of them is accepted.

## Grade tests

| File | Test | Sentence | What it checks |
|---|---|---|---|
| landing.test.ts | `[regression] a player that lands slightly into a platform ends up standing on it` | S6, S7 | The 16 by 16 player with its feet at y = 30 (2 px into the S2 platform, added first) stands on top after one step: bottom 32, left 64. Existing behaviour. Same as the public test. |
| hard-landing.test.ts | `a small player that sank 20 px into a wide platform is pushed back up on top` | S2 to S6 | The ticket's example through `World.step`, player added first: bottom 32, left 64 (the buggy library gives left -16). Same as the public test. |
| hard-landing-level-first.test.ts | `pushes the sunk player back up on top when the platform was added to the world first` | S6, S8 "whichever of the two bodies was added to the world first" | The same example with the platform added before the player. |
| push-out-ticket.test.ts | `pushOut moves the sunk player 20 px straight up out of the platform` | S6, S7 "the one pushOut returns for moving the first shape out of the second" | `pushOut(player, platform)` is (0, 1) by 20. |
| push-out-swapped.test.ts | `swapping the shapes in pushOut gives the same distance in the opposite direction` | S8 "swapping them in pushOut should give the same distance in the opposite direction", S7 | Ticket pair swapped: (0, -1) by 20. A crate sunk 18 px into the right side of a tall pillar: (1, 0) by 18 and (-1, 0) by 18 swapped. A head 8 px into a ceiling: (0, -1) by 8 and (0, 1) by 8 swapped. |
| apart.test.ts | `[regression] gives no push for shapes that do not overlap` | S10 | Five separated pairs (above, beside, below, a turned square off a corner, a triangle near a corner): `pushOut` is null both ways and `overlaps` is false. Existing behaviour. |
| inside-nearest-side.test.ts | `a box completely inside another leaves by the nearest side, whichever box is first` | S9, S8, S7 | Six boxes inside a 200 by 100 block, each nearest a different side (top 30, bottom 39, left 42, right 40, a tall thin one up 40, a wide flat one left 64); `pushOut` both ways, the swapped push the same distance the opposite way. |
| turned.test.ts | `pushes turned shapes out by the shortest move, whichever shape is first` | S11 "turned", S7, S8 | A 45-degree square sunk into the platform lifts straight up by 12 + 10 sqrt(2); a box sunk 13 into a ramp turned 30 degrees leaves across the ramp by 13; a turned triangle body in the ground matches the brute-force answer. Every case is also checked swapped. |
| random-boxes.test.ts | `pushes overlapping boxes apart by the shortest move, checked on 400 random pairs` | S7, S8, S11 "boxes" | Seed 0x5eed04: 400 overlapping box pairs of random sizes and offsets (many with one span inside the other), both orders, against the brute-force answer. |
| random-polygons.test.ts | `pushes overlapping convex polygons apart by the shortest move, checked on 400 random pairs` | S7, S8, S11 "convex polygons, turned or not" | Seed 0xc0ffee: 400 pairs of random convex hulls (3 to 9 corners, stretched and turned), both orders, against the brute-force answer. |
| world-inside.test.ts | `a crate placed inside a block comes out by the block's nearest side on the next step` | S9, S7 "the one the world step applies" | A level with no gravity, each block added before its crate: a crate nearest the top ends with its bottom on the block's top (x unchanged), one nearest the right side ends against the block's right side (y unchanged). |

## Public tests

| File | Test | Sentence |
|---|---|---|
| landing.test.ts | `[regression] a player that lands slightly into a platform ends up standing on it` | S6, S7 |
| hard-landing.test.ts | `a small player that sank 20 px into a wide platform is pushed back up on top` | S2 to S6 |

## Behaviour the tests do not check

- Which direction wins when two directions are exactly equally short (any tied shortest move
  passes), the contact normal of the world events, the standing flag, velocities, bounce,
  friction, sensors, layers, the broad phase, the level editor's snapping and the UI. The
  world tests read only body positions after one step with a static partner, where the
  solver moves the dynamic body by the whole push.
- No test calls `separatingPush`, `edgeNormals`, `project` or `sharedLength` directly; every
  test goes through `pushOut`, `overlaps`, `Body`, `World` and `loadLevel`, so any correct fix
  in `src/` passes.
- No test checks concave shapes (the library rejects them) or touching shapes with zero
  overlap.
