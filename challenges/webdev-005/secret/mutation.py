"""Mutation check for webdev-005 (gate 3).

Applies secret/solution.patch to a copy of repo/, then makes one mutant at a time of the line
the reference fix wrote and of the offset-carrying code that line relies on, and runs the grade
tests against it. A mutant is killed when the grade run fails or passes its time limit.
Equivalent mutants are listed with the reason and left out of the score.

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
TIMELINE = "src/history/timeline.ts"
SPLICE = "src/text/splice.ts"
CURSOR = "src/cursor/cursor.ts"
LIMIT_SECONDS = 120

FIX = "      cursors: step.cursors.carry(again, 1),\n"
INSERT_LEAN = "        if (offset === oldPos && lean < 0) {\n"
CUT_START = "      if (offset <= oldPos) {\n        return newPos;\n"
CUT_INSIDE = "        return lean < 0 ? newPos : newPos + run.put.length;\n"
KEEP_END = "        if (offset < oldPos + run.keep) {\n"
HEAD = "    const head = this.isCaret ? anchor : splice.carry(this.head, lean);\n"


# The two cut-inside mutants only differ when an offset lies strictly inside text that is
# replaced by non-empty text. Typing over two selections that touch reaches that case: in
# "ab\ncd", Mod-Alt-ArrowDown then Shift-ArrowRight three times gives [0, 3] and [3, 5], the
# two replacements merge into one change, and the caret typing leaves for the first selection
# lies inside it. touching-selections.test.ts covers it.


def fix(cursors: str) -> str:
    return f"      cursors: {cursors},\n"


# (name, file, old, new, equivalent-because or None)
MUTANTS = [
    ("fix-lean-back", TIMELINE, FIX, fix("step.cursors.carry(again, -1)"), None),
    ("fix-forward-splice", TIMELINE, FIX, fix("step.cursors.carry(step.splice, 1)"), None),
    ("fix-not-carried", TIMELINE, FIX, fix("step.cursors"), None),
    ("fix-current-cursors", TIMELINE, FIX, fix("cursors"), None),
    ("fix-current-carried", TIMELINE, FIX, fix("cursors.carry(again, 1)"), None),
    ("fix-main-only", TIMELINE, FIX, fix("step.cursors.onlyMain().carry(again, 1)"), None),
    ("fix-carried-twice", TIMELINE, FIX, fix("step.cursors.carry(again, 1).carry(again, 1)"), None),
    ("fix-clamped-to-old-length", TIMELINE, FIX, fix("step.cursors.clamp(text.length).carry(again, 1)"), None),
    ("insert-lean-flipped", SPLICE, INSERT_LEAN, "        if (offset === oldPos && lean > 0) {\n", None),
    ("insert-always-before", SPLICE, INSERT_LEAN, "        if (offset === oldPos) {\n", None),
    ("insert-never-before", SPLICE, INSERT_LEAN, "        if (offset === oldPos && lean < -1) {\n",
     "no caller in src/ passes lean -1, so the branch never runs"),
    ("cut-start-goes-past", SPLICE, CUT_START, "      if (offset < oldPos) {\n        return newPos;\n", None),
    ("cut-start-after-put", SPLICE, CUT_START, "      if (offset <= oldPos) {\n        return newPos + run.put.length;\n", None),
    ("cut-inside-lean-flipped", SPLICE, CUT_INSIDE, "        return lean > 0 ? newPos : newPos + run.put.length;\n", None),
    ("cut-inside-always-start", SPLICE, CUT_INSIDE, "        return newPos;\n", None),
    ("cut-end-inclusive", SPLICE, "      if (offset < end) {\n", "      if (offset <= end) {\n",
     "with lean 1 an offset at the end of a change gives the same result as the keep run that always follows it "
     "(the writer merges neighbouring changes), and no caller passes lean -1"),
    ("keep-end-inclusive", SPLICE, KEEP_END, "        if (offset <= oldPos + run.keep) {\n", None),
    ("keep-offset-off-by-one", SPLICE, "          return newPos + Math.max(0, offset - oldPos);\n",
     "          return newPos + Math.max(0, offset - oldPos - 1);\n", None),
    ("tail-ignores-shift", SPLICE, "    return newPos + (offset - oldPos);\n", "    return offset;\n", None),
    ("head-lean-flipped", CURSOR, HEAD,
     "    const head = this.isCaret ? anchor : splice.carry(this.head, lean < 0 ? 1 : -1);\n", None),
    ("head-follows-anchor", CURSOR, HEAD, "    const head = anchor;\n", None),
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
    work = tempfile.mkdtemp(prefix="webdev-005-mutation-")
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
