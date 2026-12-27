# webdev-003 ticket-to-test trace

The ticket (`description.md`) has six numbered parts (S1 is the opening sentence with the job it
gives). Each is quoted below by number, then every
grade test is mapped to the sentence it enforces. Tests marked `[regression]` check behaviour
the buggy app already has; they pass on the untouched repo (verify.sh checks this).

| # | Ticket sentence |
|---|---|
| S1 | Some plates with more than one cut-out get a wrong mesh, and so a wrong price. This job is one of them: units mm, material steel-s235, thickness 3, and six of the plate "Corner gusset" with outline polygon 10,0 60,10 90,20 80,60 100,100 40,80 and two cut-outs, cut polygon 30,30 50,60 40,50 and cut polygon 50,10 60,20 50,20. |
| S2 | The quote gives a net area of 6,250 mm², but our CAD says the finished plate is 4,600 mm², so the mass and the price are too high. |
| S3 | With "Show mesh" on, the preview has triangles lying over each other and over a cut-out, the quote says the mesh needed repairs, and the STL export will not load as a solid in our slicer. |
| S4 | Plates with a single cut-out are fine. |
| S5 | Every plate, whatever its outline and however many cut-outs it has, should get a mesh that covers exactly the plate: no triangle over a cut-out or outside the outline, no triangles overlapping, every edge inside the plate shared by two triangles, and no needless extra triangles. |
| S6 | The net area and the price should match the outline minus the cut-outs, and the STL should be a closed solid with walls only along the outline and the cut-outs. |

(S1 to S4 describe the symptom and the job; S5 and S6 are the requirements.)

"The mesh checks" below means `meshProblems` in `support.ts`, which is S5 clause by clause:
every triangle has some area (either winding is accepted: each triangle is turned
counter-clockwise before the checks); the triangle areas add up to the outline minus
the cut-outs (within 1e-9 relative); no two triangles overlap; every triangle's centroid lies
in the plate (not in a cut-out, not outside the outline); no edge is used by more than two
triangles and the edges used once add up to exactly the length of the outline plus the
cut-outs ("every edge inside the plate shared by two triangles"); and the triangle count is
`corners used + 2 × cut-outs - 2`, the count every triangulation of those corners has ("no
needless extra triangles"). None of these depend on which triangles a fix chooses.

## Grade tests

| File | Test | Sentence | What it checks |
|---|---|---|---|
| basics.test.ts | `[regression] meshes plates with one cut-out exactly` | S4, S5 | Five alu-5083 plates with one cut-out each (rect with a triangle, polygon with a quad, rounded rect with a circle, rounded strap with a slot, a plate with a slanted side and an off-grid circle whose seam lands mid-edge at a non-integer y) plan with no errors or issues and pass the mesh checks. Existing behaviour. |
| no-cutouts.test.ts | `[regression] meshes outlines without cut-outs exactly` | S5 "whatever its outline" | Four outlines (rect, L, star-like, E), each in both windings, pass the mesh checks. Existing behaviour. |
| cutouts-in-a-row.test.ts | `[regression] meshes rows and grids of square cut-outs exactly` | S5 "however many cut-outs" | A row of 4, a grid of 8 and a stepped row of 4 square cut-outs in a 100×60 plate pass the mesh checks. The buggy app already gets them right. |
| random-one.test.ts | `[regression] meshes random plates with one cut-out exactly` | S4, S5 | 20,000 seeded random plates (outline 3 to 6 corners, one cut-out of 3 or 4 corners) pass the mesh checks. Existing behaviour. |
| gusset-quote.test.ts | `prices the corner gusset at its outline minus its two cut-outs` | S2, S3 "the quote says the mesh needed repairs", S6 "net area and the price" | The ticket's job: net area 4,600 mm², mass 0.10833 kg, no issues, and the job total equals the plate total. Same job as the public tests. |
| gusset-mesh.test.ts | `meshes the corner gusset exactly` | S3 "triangles lying over each other and over a cut-out", "the quote says the mesh needed repairs", S5 | The ticket's plate passes the mesh checks, and its plan has no issues (so no "mesh needed repairs" warning). |
| gusset-stl.test.ts | `exports the corner gusset as a closed solid` | S3 "will not load as a solid", S6 "a closed solid with walls only along the outline and the cut-outs" | `plateStl` of the ticket's plate: every facet a triangle, every facet edge matched by exactly one reversed edge (closed and consistently oriented), and the upright wall area equals the cut length times the thickness. |
| two-cutouts.test.ts | `meshes plates with two cut-outs exactly` | S1, S5 "however many cut-outs" | Four fixed plates with two cut-outs (the first is the ticket's gusset at a tenth of the size) pass the mesh checks. |
| three-cutouts.test.ts | `meshes plates with three cut-outs exactly` | S1, S5 | Four fixed plates with three cut-outs pass the mesh checks. |
| many-cutouts.test.ts | `meshes plates with four or five cut-outs exactly` | S1, S5 | Three fixed plates with four or five cut-outs pass the mesh checks. |
| random-small.test.ts | `meshes random small plates with several cut-outs exactly` | S5 "whatever its outline and however many cut-outs" | 15,000 seeded random plates (outline 4 to 8 corners in an 8×8 box, 1 to 3 cut-outs of 3 or 4 corners) pass the mesh checks. |
| random-large.test.ts | `meshes random large plates with up to five cut-outs exactly` | S5 | 15,000 seeded random plates (outline 4 to 8 corners in a 10×10 box, 1 to 5 cut-outs of 3 or 4 corners) pass the mesh checks. |
| random-crowded.test.ts | `meshes random plates crowded with cut-outs exactly` | S5 "however many cut-outs" | 10,000 seeded random plates (outline 4 to 8 corners in a 12×12 box, 4 to 8 small triangular cut-outs) pass the mesh checks. |

All random plates come from `randomPlate` in `support.ts`: a fixed seeded generator
(mulberry-style), integer coordinates, simple rings, cut-outs strictly inside the outline and
apart from each other, random winding. The seeds are fixed (1 to N), so every run tests the
same plates.

## Public tests

| File | Test | Sentence |
|---|---|---|
| basics.test.ts | `[regression] prices a plate with one cut-out at the outline minus the cut-out` | S4, S6 |
| gusset-quote.test.ts | `prices the corner gusset at its outline minus its two cut-outs` | S2, S6 |
| gusset-preview.test.ts | `meshes the corner gusset without overlapping triangles or repairs` | S3 |

The public tests only check area, pairwise overlap and the repairs warning on the ticket's own
job. They do not check shared edges, the triangle count or the STL, and they use one plate.

## Behaviour the tests do not check

- Which triangles the mesh has, the order of triangles or vertices, where seams go, and how
  many vertices the mesh's vertex list holds (only corners used by a triangle are counted).
- The SVG and DXF exports, the UI, job-file parsing errors, nesting or pricing rules beyond
  net area, mass and the job total.
- Cut-outs that touch the outline or each other, or self-intersecting rings: the random
  generator never makes them, and the ticket does not ask about them.
