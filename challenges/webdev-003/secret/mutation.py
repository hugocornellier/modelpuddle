"""Mutation check for webdev-003 (gate 3).

Applies secret/solution.patch to a copy of repo/, then makes one mutant at a time of the code
round the reference fix (the seam and the clipper) and runs the grade tests against it. A mutant is killed when the grade
run fails or passes its time limit. Equivalent mutants are listed with the reason and left out
of the score.

Run with `python3 -I secret/mutation.py` after `npm install` in repo/. Set TMPDIR to choose
where the temporary copies go.
"""
import os
import shutil
import signal
import subprocess
import sys
import tempfile

CHALLENGE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CUTOUTS = "src/mesh/cutouts.ts"
EARS = "src/mesh/ears.ts"
LIMIT_SECONDS = 180

# (name, file, old, new, equivalent-because or None)
MUTANTS = [
    # The fixed cleanup and its helper.
    ("drop-return-next", CUTOUTS, "  dropRepeat(seam.anchorReturn);\n", "  dropRepeat(seam.anchorReturn.next);\n", None),
    ("drop-return-removed", CUTOUTS, "  dropRepeat(seam.anchorReturn);\n", "", None),
    ("drop-return-prev", CUTOUTS, "  dropRepeat(seam.anchorReturn);\n", "  dropRepeat(seam.anchorReturn.prev);\n", None),
    ("drop-entry-return", CUTOUTS, "  dropRepeat(seam.anchorReturn);\n", "  dropRepeat(seam.entryReturn);\n", None),
    ("drop-anchor-removed", CUTOUTS, "  dropRepeat(seam.anchor.prev);\n", "", None),
    ("repeat-compares-prev", CUTOUTS, "  if (corner.next !== corner && coincide(corner, corner.next)) {\n    unlink(corner);",
     "  if (corner.prev !== corner && coincide(corner, corner.prev)) {\n    unlink(corner);", None),
    ("repeat-never", CUTOUTS, "  if (corner.next !== corner && coincide(corner, corner.next)) {\n    unlink(corner);",
     "  if (corner.next !== corner && false) {\n    unlink(corner);", None),
    ("repeat-unlinks-next", CUTOUTS, "  if (corner.next !== corner && coincide(corner, corner.next)) {\n    unlink(corner);",
     "  if (corner.next !== corner && coincide(corner, corner.next)) {\n    unlink(corner.next);",
     None),
    # Where the seam lands.
    ("seam-start-not-copied", CUTOUTS, "  if (coincide(at, edge)) {\n    point = twin(edge);\n  } else if",
     "  if (false) {\n    point = twin(edge);\n  } else if",
     "the new vertex sits at the edge's corner and the cleanup then drops that corner, so the mesh is the same up to the number of one vertex"),
    ("seam-end-not-copied", CUTOUTS, "  } else if (coincide(at, edge.next)) {", "  } else if (false) {", None),
    ("seam-end-copies-start", CUTOUTS, "    point = twin(edge.next);", "    point = twin(edge);", None),
    ("seam-point-snapped", CUTOUTS, "    point = new Corner(vertices.length, at.x, at.y);\n    vertices.push({ x: at.x, y: at.y });",
     "    point = new Corner(vertices.length, at.x, Math.round(at.y));\n    vertices.push({ x: at.x, y: Math.round(at.y) });", None),
    ("seam-inserted-before-edge", CUTOUTS, "  insertAfter(point, edge);\n  return point;", "  insertAfter(point, edge.prev);\n  return point;", None),
    # The stitch.
    ("stitch-no-entry-copy", CUTOUTS, "  const entryReturn = twin(entry);", "  const entryReturn = entry;", None),
    ("stitch-skips-after", CUTOUTS, "  anchorReturn.next = afterAnchor;\n  afterAnchor.prev = anchorReturn;",
     "  anchorReturn.next = afterAnchor.next;\n  afterAnchor.next.prev = anchorReturn;", None),
    # Finding the hit.
    ("hit-any-direction", CUTOUTS, "    if (corner.y <= entry.y && next.y >= entry.y && corner.y !== next.y) {",
     "    if (Math.min(corner.y, next.y) <= entry.y && Math.max(corner.y, next.y) >= entry.y && corner.y !== next.y) {", None),
    ("hit-strict-bottom", CUTOUTS, "    if (corner.y <= entry.y && next.y >= entry.y && corner.y !== next.y) {",
     "    if (corner.y < entry.y && next.y >= entry.y && corner.y !== next.y) {", None),
    ("hit-strict-top", CUTOUTS, "    if (corner.y <= entry.y && next.y >= entry.y && corner.y !== next.y) {",
     "    if (corner.y <= entry.y && next.y > entry.y && corner.y !== next.y) {", None),
    ("hit-left-too", CUTOUTS, "      if (x >= entry.x && x < hitX) {", "      if (x >= entry.x - 1 && x < hitX) {", None),
    ("hit-farthest", CUTOUTS, "      if (x >= entry.x && x < hitX) {", "      if (x >= entry.x && (x > hitX || hitX === Infinity)) {", None),
    ("join-left-to-right", CUTOUTS, "  return b.x - a.x || a.y - b.y;", "  return a.x - b.x || a.y - b.y;", None),
    ("join-ties-reversed", CUTOUTS, "  return b.x - a.x || a.y - b.y;", "  return b.x - a.x || b.y - a.y;",
     "cut-outs with the same rightmost x cannot meet each other's seam: every other corner of the second lies at or left of the seam's start, and cut-outs never touch"),
    # The clipper.
    ("ear-flats-ignored", EARS, "    if (bend(other) > 0) {\n      continue;", "    if (bend(other) >= 0) {\n      continue;", None),
    ("ear-copies-tested", EARS, "    if (coincide(other, a) || coincide(other, corner) || coincide(other, b)) {", "    if (coincide(other, corner)) {", None),
    ("ear-flat-turn-ok", EARS, "  if (turn(a, corner, b) <= 0) {", "  if (turn(a, corner, b) < 0) {", None),
    ("triangle-strict", CUTOUTS, "  return (ab >= 0 && bc >= 0 && ca >= 0) || (ab <= 0 && bc <= 0 && ca <= 0);",
     "  return (ab > 0 && bc > 0 && ca > 0) || (ab < 0 && bc < 0 && ca < 0);", None),
    ("close-up-after-kept", EARS, "  if (after.next !== after && coincide(after, after.next)) {\n    unlink(after.next);\n  }\n", "",
     "a repeat left in the ring after a clip gives a zero-length edge that no ear test accepts, and it is left over when clipping ends; the triangles are the same"),
    ("close-up-before-kept", EARS, "  if (before.next !== before && coincide(before, before.next)) {\n    const previous = before.prev;\n    unlink(before);\n    return previous;\n  }\n", "",
     "a repeat left in the ring after a clip gives a zero-length edge that no ear test accepts, and it is left over when clipping ends; the triangles are the same"),
    ("close-up-from-after", EARS, "    corner = closeUp(before, after);", "    closeUp(before, after);\n    corner = after;",
     "clipping may go on from any corner of the ring"),
]


def copy_repo(destination: str) -> None:
    shutil.copytree(os.path.join(CHALLENGE, "repo"), destination, ignore=shutil.ignore_patterns("node_modules"))


def run_grade(repo: str) -> str:
    process = subprocess.Popen(
        ["bash", os.path.join(CHALLENGE, "scripts", "run-tests.sh"), "grade", repo],
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
        start_new_session=True,
    )
    try:
        return "pass" if process.wait(timeout=LIMIT_SECONDS) == 0 else "fail"
    except subprocess.TimeoutExpired:
        os.killpg(process.pid, signal.SIGKILL)
        process.wait()
        return "timeout"


def main() -> int:
    work = tempfile.mkdtemp(prefix="webdev-003-mutation-")
    try:
        solved = os.path.join(work, "solved")
        copy_repo(solved)
        with open(os.path.join(CHALLENGE, "secret", "solution.patch"), "rb") as patch_file:
            subprocess.run(["patch", "--batch", "-p1", "-s"], cwd=solved, stdin=patch_file, check=True)
        if run_grade(solved) != "pass":
            print("The reference fix does not pass the grade tests; stopping.")
            return 2

        killed = survived = equivalent = 0
        print(f"{'MUTANT':32} {'GRADE':8} RESULT")
        for name, rel, old, new, reason in MUTANTS:
            mutant = os.path.join(work, name)
            shutil.copytree(solved, mutant)
            path = os.path.join(mutant, rel)
            text = open(path).read()
            if text.count(old) != 1:
                print(f"{name}: snippet not found exactly once in {rel}")
                return 2
            open(path, "w").write(text.replace(old, new))
            outcome = run_grade(mutant)
            shutil.rmtree(mutant)
            if reason is not None:
                equivalent += 1
                result = f"equivalent ({reason})"
                if outcome != "pass":
                    print(f"{name}: declared equivalent but the grade run gave {outcome}")
                    return 2
            elif outcome == "pass":
                survived += 1
                result = "SURVIVED"
            else:
                killed += 1
                result = "killed"
            print(f"{name:32} {outcome:8} {result}", flush=True)

        scored = killed + survived
        print()
        print(f"mutants: {len(MUTANTS)}, equivalent: {equivalent}, non-equivalent: {scored}")
        print(f"killed: {killed} of {scored} ({100 * killed / scored:.1f}%), survived: {survived}")
        return 0 if killed * 10 >= scored * 9 else 1
    finally:
        shutil.rmtree(work, ignore_errors=True)


if __name__ == "__main__":
    sys.exit(main())
