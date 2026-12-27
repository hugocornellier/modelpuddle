"""Mutation check for webdev-004 (gate 3).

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
SEP = "src/collision/separation.ts"
LIMIT_SECONDS = 120

INIT = "  let bestMove = Infinity;\n"
FORWARD = "    const forward = b.max - a.min;\n"
BACKWARD = "    const backward = a.max - b.min;\n"
MOVE = "    const move = Math.min(forward, backward);\n"
COMPARE = "    if (move < bestMove) {\n"
UPDATE = "      bestMove = move;\n"
SIGN = "      bestAxis = forward < backward ? axis : neg(axis);\n"

# (name, file, old, new, equivalent-because or None)
MUTANTS = [
    ("init-zero", SEP, INIT, "  let bestMove = 0;\n", None),
    ("forward-from-max", SEP, FORWARD, "    const forward = b.max - a.max;\n", None),
    ("forward-from-min", SEP, FORWARD, "    const forward = b.min - a.min;\n", None),
    ("backward-from-max", SEP, BACKWARD, "    const backward = a.max - b.max;\n", None),
    ("backward-from-min", SEP, BACKWARD, "    const backward = a.min - b.min;\n", None),
    ("move-longer-way", SEP, MOVE, "    const move = Math.max(forward, backward);\n", None),
    ("move-forward-only", SEP, MOVE, "    const move = forward;\n", None),
    ("move-backward-only", SEP, MOVE, "    const move = backward;\n", None),
    ("move-shared-length", SEP, MOVE, "    const move = overlap;\n", None),
    ("move-sum", SEP, MOVE, "    const move = forward + backward;\n", None),
    ("compare-greater", SEP, COMPARE, "    if (move > bestMove) {\n", None),
    ("compare-shared-length", SEP, COMPARE, "    if (overlap < bestMove) {\n", None),
    ("compare-always", SEP, COMPARE, "    if (true) {\n", None),
    ("no-best-update", SEP, UPDATE, "", None),
    ("best-update-overlap", SEP, UPDATE, "      bestMove = overlap;\n", None),
    ("sign-flipped", SEP, SIGN, "      bestAxis = forward < backward ? neg(axis) : axis;\n", None),
    ("sign-greater", SEP, SIGN, "      bestAxis = forward > backward ? axis : neg(axis);\n", None),
    ("sign-always-axis", SEP, SIGN, "      bestAxis = axis;\n", None),
    ("sign-always-negated", SEP, SIGN, "      bestAxis = neg(axis);\n", None),
    ("sign-from-overlap", SEP, SIGN, "      bestAxis = overlap < backward ? axis : neg(axis);\n", None),
    ("compare-or-equal", SEP, COMPARE, "    if (move <= bestMove) {\n",
     "only changes which axis wins an exact tie, and every tied axis is a shortest move"),
    ("sign-or-equal", SEP, SIGN, "      bestAxis = forward <= backward ? axis : neg(axis);\n",
     "only changes the direction when both ways out are equally short"),
    ("move-absolute", SEP, MOVE, "    const move = Math.min(Math.abs(forward), Math.abs(backward));\n",
     "both ways out are positive once the gap check has passed"),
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
    work = tempfile.mkdtemp(prefix="webdev-004-mutation-")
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
