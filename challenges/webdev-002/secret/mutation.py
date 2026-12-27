"""Mutation check for webdev-002 (gate 3).

Applies secret/solution.patch to a copy of repo/, then makes one mutant at a time of the code
the reference fix wrote and runs the grade tests against it. A mutant is killed when the grade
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
REFS = "src/engine/references.ts"
GRAPH = "src/engine/graph.ts"
LIMIT_SECONDS = 120

RANGE_LOOP = "for (const address of rangeCells({ start: current.start, end: current.end })) {"
ADD_KEY = "            keys.add(cellKey(target, address));\n"
VISITED_CHECK = """      if (visited.has(cell)) {
        return;
      }
"""
VISITED_ADD = "      visited.add(cell);\n"
CHILDREN = """      for (const dependent of this.dependentsOf(cell)) {
        visit(dependent);
      }
"""
PUSH = "      finished.push(cell);\n"

# (name, file, old, new, equivalent-because or None)
MUTANTS = [
    ("range-start-corner-only", REFS, RANGE_LOOP,
     "for (const address of rangeCells({ start: current.start, end: current.start })) {", None),
    ("range-end-corner-only", REFS, RANGE_LOOP,
     "for (const address of rangeCells({ start: current.end, end: current.end })) {", None),
    ("range-first-column-only", REFS, RANGE_LOOP,
     "for (const address of rangeCells({ start: current.start, end: { row: current.end.row, col: current.start.col } })) {",
     None),
    ("range-first-row-only", REFS, RANGE_LOOP,
     "for (const address of rangeCells({ start: current.start, end: { row: current.start.row, col: current.end.col } })) {",
     None),
    ("range-skip-first-cell", REFS, RANGE_LOOP,
     "for (const address of rangeCells({ start: current.start, end: current.end }).slice(1)) {", None),
    ("range-skip-last-cell", REFS, RANGE_LOOP,
     "for (const address of rangeCells({ start: current.start, end: current.end }).slice(0, -1)) {", None),
    ("range-own-sheet", REFS, "keys.add(cellKey(target, address));", "keys.add(cellKey(sheetId, address));", None),
    ("range-no-keys", REFS, ADD_KEY, "", None),
    ("range-target-negated", REFS,
     """      case "range": {
        const target = current.sheet === null ? sheetId : resolveSheet(current.sheet);
        if (target !== undefined) {""",
     """      case "range": {
        const target = current.sheet === null ? sheetId : resolveSheet(current.sheet);
        if (target === undefined) {""", None),
    ("order-no-visited-check", GRAPH, VISITED_CHECK, "", None),
    ("order-no-visited-add", GRAPH, VISITED_ADD, "", None),
    ("order-mark-after-children", GRAPH, VISITED_ADD + CHILDREN, CHILDREN + VISITED_ADD, None),
    ("order-preorder", GRAPH, VISITED_ADD + CHILDREN + PUSH, VISITED_ADD + PUSH + CHILDREN, None),
    ("order-not-reversed", GRAPH, "return finished.reverse();", "return finished;", None),
    ("order-sorted", GRAPH, "return finished.reverse();", "return finished.sort();", None),
    ("order-drop-first", GRAPH, "return finished.reverse();", "return finished.reverse().slice(1);", None),
    ("order-drop-last", GRAPH, "return finished.reverse();", "return finished.reverse().slice(0, -1);", None),
    ("order-walk-precedents", GRAPH, "for (const dependent of this.dependentsOf(cell)) {",
     "for (const dependent of this.precedentsOf(cell)) {", None),
    ("order-first-changed-only", GRAPH, "    for (const cell of changed) {\n      visit(cell);",
     "    for (const cell of [...changed].slice(0, 1)) {\n      visit(cell);", None),
    ("order-last-changed-only", GRAPH, "    for (const cell of changed) {\n      visit(cell);",
     "    for (const cell of [...changed].slice(-1)) {\n      visit(cell);", None),
    ("order-dependents-reversed", GRAPH, "for (const dependent of this.dependentsOf(cell)) {",
     "for (const dependent of [...this.dependentsOf(cell)].reverse()) {",
     "any depth-first visiting order of the dependents gives a valid reverse postorder"),
    ("order-changed-reversed", GRAPH, "    for (const cell of changed) {\n      visit(cell);",
     "    for (const cell of [...changed].reverse()) {\n      visit(cell);",
     "the roots can be visited in any order; reverse postorder stays topological"),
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
    work = tempfile.mkdtemp(prefix="webdev-002-mutation-")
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
