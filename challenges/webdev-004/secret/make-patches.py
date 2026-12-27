"""Generates every webdev-004 patch fixture from the snippets below.

Run with `python3 -I secret/make-patches.py`; it rewrites secret/*.patch from repo/src.
"""
import os
import re
import shutil
import subprocess
import sys
import tempfile

CHALLENGE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SEP = "src/collision/separation.ts"
SPAN = "src/math/span.ts"

# --- separation.ts -----------------------------------------------------------

LOOP_OLD = """  let bestAxis: Vec | null = null;
  let bestOverlap = Infinity;
  let bestMove = 0;

  for (const axis of axes) {
    const a = project(first, axis);
    const b = project(second, axis);
    const overlap = sharedLength(a, b);
    if (overlap <= 0) {
      return null;
    }
    if (overlap < bestOverlap) {
      bestOverlap = overlap;
      const forward = b.max - a.min;
      const backward = a.max - b.min;
      if (forward < backward) {
        bestAxis = axis;
        bestMove = forward;
      } else {
        bestAxis = neg(axis);
        bestMove = backward;
      }
    }
  }
"""

# Reference: compare the real way out on each axis (the shorter of the two), not the shared length.
LOOP_REFERENCE = """  let bestAxis: Vec | null = null;
  let bestMove = Infinity;

  for (const axis of axes) {
    const a = project(first, axis);
    const b = project(second, axis);
    const overlap = sharedLength(a, b);
    if (overlap <= 0) {
      return null;
    }
    const forward = b.max - a.min;
    const backward = a.max - b.min;
    const move = Math.min(forward, backward);
    if (move < bestMove) {
      bestMove = move;
      bestAxis = forward < backward ? axis : neg(axis);
    }
  }
"""

# Alt: each axis gives two candidate directions, each with its own distance; keep the shortest.
LOOP_BOTH_WAYS = """  let bestAxis: Vec | null = null;
  let bestMove = Infinity;

  for (const axis of axes) {
    const a = project(first, axis);
    const b = project(second, axis);
    const overlap = sharedLength(a, b);
    if (overlap <= 0) {
      return null;
    }
    const candidates: [Vec, number][] = [
      [axis, b.max - a.min],
      [neg(axis), a.max - b.min],
    ];
    for (const [direction, move] of candidates) {
      if (move < bestMove) {
        bestMove = move;
        bestAxis = direction;
      }
    }
  }
"""

# Alt: half the summed lengths minus the distance between the span centres; sign from the centres.
LOOP_CENTRES = """  let bestAxis: Vec | null = null;
  let bestMove = Infinity;

  for (const axis of axes) {
    const a = project(first, axis);
    const b = project(second, axis);
    const overlap = sharedLength(a, b);
    if (overlap <= 0) {
      return null;
    }
    const gap = spanCentre(a) - spanCentre(b);
    const move = (spanLength(a) + spanLength(b)) / 2 - Math.abs(gap);
    if (move < bestMove) {
      bestMove = move;
      bestAxis = gap > 0 ? axis : neg(axis);
    }
  }
"""
IMPORT_SPAN_OLD = 'import { project, sharedLength } from "../math/span";\n'
IMPORT_SPAN_CENTRES = 'import { project, sharedLength, spanCentre, spanLength } from "../math/span";\n'

# Wrong: prefer the vertical axis when two shared lengths tie (fixes the 16 x 16 ticket case only).
LOOP_PREFER_VERTICAL = LOOP_OLD.replace(
    "    if (overlap < bestOverlap) {\n",
    "    const tie = Math.abs(overlap - bestOverlap) <= 1e-9;\n"
    "    if ((overlap < bestOverlap && !tie) || (tie && bestAxis !== null && Math.abs(axis.y) > Math.abs(bestAxis.y))) {\n",
)

# Wrong: the real distance, but always along the folded axis: the sign is lost.
LOOP_NO_SIGN = """  let bestAxis: Vec | null = null;
  let bestMove = Infinity;

  for (const axis of axes) {
    const a = project(first, axis);
    const b = project(second, axis);
    const overlap = sharedLength(a, b);
    if (overlap <= 0) {
      return null;
    }
    const move = Math.min(Math.abs(b.max - a.min), Math.abs(a.max - b.min));
    if (move < bestMove) {
      bestMove = move;
      bestAxis = axis;
    }
  }
"""

# Wrong: uses the real distance only when the first shape's span lies inside the second's.
LOOP_ONE_CONTAINMENT = LOOP_OLD.replace(
    "    if (overlap < bestOverlap) {\n      bestOverlap = overlap;\n      const forward = b.max - a.min;\n      const backward = a.max - b.min;\n",
    "    const forward = b.max - a.min;\n    const backward = a.max - b.min;\n"
    "    const inside = a.min >= b.min && a.max <= b.max;\n"
    "    const measure = inside ? Math.min(forward, backward) : overlap;\n"
    "    if (measure < bestOverlap) {\n      bestOverlap = measure;\n",
)

# Wrong: the real distance, but the direction from the shapes' corner averages, not their spans.
LOOP_CORNER_AVERAGE = """  let bestAxis: Vec | null = null;
  let bestMove = Infinity;
  const average = (points: readonly Vec[]): Vec => {
    let x = 0;
    let y = 0;
    for (const point of points) {
      x += point.x;
      y += point.y;
    }
    return { x: x / points.length, y: y / points.length };
  };
  const offset = sub(average(first), average(second));

  for (const axis of axes) {
    const a = project(first, axis);
    const b = project(second, axis);
    const overlap = sharedLength(a, b);
    if (overlap <= 0) {
      return null;
    }
    const move = Math.min(b.max - a.min, a.max - b.min);
    if (move < bestMove) {
      bestMove = move;
      bestAxis = dot(offset, axis) >= 0 ? axis : neg(axis);
    }
  }
"""
IMPORT_VEC_OLD = 'import { neg, type Vec } from "../math/vector";\n'
IMPORT_VEC_DOT = 'import { dot, neg, sub, type Vec } from "../math/vector";\n'

# --- span.ts -----------------------------------------------------------------

SHARED_OLD = """/** How much of the axis both spans cover; zero or less when they are apart. */
export function sharedLength(a: Span, b: Span): number {
  return Math.min(a.max, b.max) - Math.max(a.min, b.min);
}
"""
# Alt: the shared length becomes the shorter way out, which is the same when neither span holds the other.
SHARED_EXIT = """/**
 * How far one span must slide, the shorter way, to stop overlapping the other;
 * zero or less when they are apart.
 */
export function sharedLength(a: Span, b: Span): number {
  return Math.min(b.max - a.min, a.max - b.min);
}
"""

PATCHES = {
    "secret/solution.patch": [(SEP, LOOP_OLD, LOOP_REFERENCE)],
    "secret/alt-fixes/both-ways.patch": [(SEP, LOOP_OLD, LOOP_BOTH_WAYS)],
    "secret/alt-fixes/span-centres.patch": [(SEP, IMPORT_SPAN_OLD, IMPORT_SPAN_CENTRES), (SEP, LOOP_OLD, LOOP_CENTRES)],
    "secret/alt-fixes/span-exit.patch": [(SPAN, SHARED_OLD, SHARED_EXIT)],
    "secret/invalid-fixes/prefer-vertical.patch": [(SEP, LOOP_OLD, LOOP_PREFER_VERTICAL)],
    "secret/invalid-fixes/no-sign.patch": [(SEP, LOOP_OLD, LOOP_NO_SIGN)],
    "secret/invalid-fixes/one-containment.patch": [(SEP, LOOP_OLD, LOOP_ONE_CONTAINMENT)],
    "secret/invalid-fixes/corner-average.patch": [(SEP, IMPORT_VEC_OLD, IMPORT_VEC_DOT), (SEP, LOOP_OLD, LOOP_CORNER_AVERAGE)],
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
        if old == new:
            sys.exit(f"{out}: snippet replacement changed nothing in {rel}")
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
