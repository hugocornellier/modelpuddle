"""Generates every webdev-003 patch fixture from the snippets below.

Run with `python3 -I secret/make-patches.py`; it rewrites secret/*.patch from repo/src.
"""
import os
import re
import shutil
import subprocess
import sys
import tempfile

CHALLENGE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CUTOUTS = "src/mesh/cutouts.ts"
EARS = "src/mesh/ears.ts"
TRIANGULATE = "src/mesh/triangulate.ts"
PLANNER = "src/planner.ts"

# --- cutouts.ts: the cleanup after a seam -------------------------------------

CLEANUP_OLD = """  dropRepeat(seam.anchor.prev);
  dropRepeat(seam.anchorReturn.prev);
  return seam.anchor;
}
"""
# Reference: on the way back the copy sits after entryReturn, so it is
# anchorReturn itself that may repeat its successor.
CLEANUP_FIXED = """  dropRepeat(seam.anchor.prev);
  dropRepeat(seam.anchorReturn);
  return seam.anchor;
}
"""

# Alt: never make a copy when the hit lands on a corner; the seam leaves
# from the corner itself, so there is nothing to drop.
SEAM_POINT_OLD = """  if (coincide(at, edge)) {
    point = twin(edge);
  } else if (coincide(at, edge.next)) {
    point = twin(edge.next);
  } else {"""
SEAM_POINT_REUSE = """  if (coincide(at, edge)) {
    return edge;
  } else if (coincide(at, edge.next)) {
    return edge.next;
  } else {"""
CLEANUP_NONE = """  return seam.anchor;
}
"""

# Alt: check the two seam copies against both neighbours and keep a live corner.
CLEANUP_BOTH_SIDES = """  const kept = dropCopy(seam.anchor);
  dropCopy(seam.anchorReturn);
  return kept;
}

/** Takes a seam copy out when either neighbour sits at its place; returns a corner still in the ring. */
function dropCopy(corner: Corner): Corner {
  if (coincide(corner, corner.prev) || coincide(corner, corner.next)) {
    const before = corner.prev;
    unlink(corner);
    return before;
  }
  return corner;
}
"""

# Alt: after every cut-out is joined, sweep the whole ring once for repeats.
JOIN_OLD = """    ring = joinCutouts(ring, rings, vertices);
"""
JOIN_SWEEP = """    ring = dropRepeats(joinCutouts(ring, rings, vertices));
"""
SWEEP_FUNCTION = """
/** Drops every corner that sits on its successor; returns a corner still in the ring. */
function dropRepeats(start: Corner): Corner {
  let ring = start;
  let corner = start.next;
  while (corner !== ring) {
    const next = corner.next;
    if (coincide(corner, next)) {
      unlink(corner);
    }
    corner = next;
  }
  if (coincide(ring, ring.next)) {
    const next = ring.next;
    unlink(ring);
    ring = next;
  }
  return ring;
}
"""
TRI_IMPORT_OLD = 'import { buildRing, ringSize, type Corner } from "./corner";\n'
TRI_IMPORT_SWEEP = 'import { buildRing, coincide, ringSize, unlink, type Corner } from "./corner";\n'

# --- wrong fixes -------------------------------------------------------------

CUT_IMPORT_OLD = 'import { coincide, insertAfter, rightmost, twin, unlink, Corner } from "./corner";\n'
CUT_IMPORT_TIDY = CUT_IMPORT_OLD + 'import { tidy } from "./tidy";\n'

# Tidy the whole ring after each seam: also drops corners that only line up,
# which are already part of a neighbouring edge, so the mesh gets T-junctions.
CLEANUP_TIDY_RING = """  return tidy(seam.anchor);
}
"""
# Tidy only round the return side of the seam.
CLEANUP_TIDY_RETURN = """  dropRepeat(seam.anchor.prev);
  return tidy(seam.entryReturn, seam.anchorReturn.next);
}
"""
JOIN_TIDY = """    ring = tidy(joinCutouts(ring, rings, vertices));
"""

# Hide the symptom: price from the rings instead of the mesh.
PRICE_OLD = "        netArea: meshArea(plan.mesh.vertices, plan.mesh.triangles),\n"
PRICE_RINGS = "        netArea: outlineArea(plan),\n"

# Look at the corner before instead of after.
REPEAT_OLD = "  if (corner.next !== corner && coincide(corner, corner.next)) {\n"
REPEAT_PREV = "  if (corner.prev !== corner && coincide(corner, corner.prev)) {\n"

# Join the cut-outs in the order they were given.
ORDER_OLD = "  entries.sort(rightToLeft);\n"

FIX = [(CUTOUTS, CLEANUP_OLD, CLEANUP_FIXED)]

PATCHES = {
    "secret/solution.patch": FIX,
    "secret/alt-fixes/reuse-corner.patch": [(CUTOUTS, SEAM_POINT_OLD, SEAM_POINT_REUSE), (CUTOUTS, CLEANUP_OLD, CLEANUP_NONE)],
    "secret/alt-fixes/drop-seam-copies.patch": [(CUTOUTS, CLEANUP_OLD, CLEANUP_BOTH_SIDES)],
    "secret/alt-fixes/sweep-joined-ring.patch": [
        (TRIANGULATE, TRI_IMPORT_OLD, TRI_IMPORT_SWEEP),
        (TRIANGULATE, JOIN_OLD, JOIN_SWEEP),
        (TRIANGULATE, "  mesh.stats = clipEars(ring, (triangle) => mesh.triangles.push(triangle));\n  return mesh;\n}\n",
         "  mesh.stats = clipEars(ring, (triangle) => mesh.triangles.push(triangle));\n  return mesh;\n}\n" + SWEEP_FUNCTION),
    ],
    "secret/invalid-fixes/tidy-after-seam.patch": [(CUTOUTS, CUT_IMPORT_OLD, CUT_IMPORT_TIDY), (CUTOUTS, CLEANUP_OLD, CLEANUP_TIDY_RING)],
    "secret/invalid-fixes/tidy-return-side.patch": [(CUTOUTS, CUT_IMPORT_OLD, CUT_IMPORT_TIDY), (CUTOUTS, CLEANUP_OLD, CLEANUP_TIDY_RETURN)],
    "secret/invalid-fixes/tidy-joined-ring.patch": [(TRIANGULATE, JOIN_OLD, JOIN_TIDY)],
    "secret/invalid-fixes/compare-with-previous.patch": [(CUTOUTS, REPEAT_OLD, REPEAT_PREV)],
    "secret/invalid-fixes/join-in-given-order.patch": [(CUTOUTS, ORDER_OLD, "")],
    "secret/invalid-fixes/price-from-rings.patch": [(PLANNER, PRICE_OLD, PRICE_RINGS)],
}


def build(out: str, edits) -> None:
    work = tempfile.mkdtemp()
    for side in ("a", "b"):
        shutil.copytree(os.path.join(CHALLENGE, "repo", "src"), os.path.join(work, side, "src"))
    for rel, old, new in edits:
        path = os.path.join(work, "b", rel)
        text = open(path).read()
        if text.count(old) != 1:
            sys.exit(f"{out}: snippet not found exactly once in {rel}:\n{old}")
        open(path, "w").write(text.replace(old, new))
    diff = subprocess.run(["diff", "-ruN", "a", "b"], cwd=work, capture_output=True, text=True).stdout
    diff = re.sub(r"^diff -ruN .*\n", "", diff, flags=re.M)
    diff = re.sub(r"^((?:---|\+\+\+) \S+)\t.*$", r"\1", diff, flags=re.M)
    if not diff:
        sys.exit(f"{out}: empty diff")
    target = os.path.join(CHALLENGE, out)
    os.makedirs(os.path.dirname(target), exist_ok=True)
    open(target, "w").write(diff)
    shutil.rmtree(work)
    print(f"{out}: {diff.count(chr(10))} lines")


for out, edits in PATCHES.items():
    build(out, edits)
