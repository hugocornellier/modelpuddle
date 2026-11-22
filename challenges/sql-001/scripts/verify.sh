#!/usr/bin/env bash
# Maintainer only. Set PYTHON_BIN to the managed runtime's bin directory.
set -euo pipefail
if [[ -n "${PYTHON_BIN:-}" ]]; then export PATH="$PYTHON_BIN:$PATH"; fi
ROOT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
exec python3 -I -B - "$ROOT_DIR" <<'PY'
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

if sys.version_info[:3] != (3, 12, 12):
    print("Environment error: set PYTHON_BIN to the pinned CLI Python 3.12.12 bin directory.", file=sys.stderr)
    sys.exit(2)
root = Path(sys.argv[1])
is_python = root.name == "python-001"
totals = (3, 7) if is_python else (1, 5)
stub = (2, 3) if is_python else (0, 2)
invalid = {
    "01-leading-parent.patch": (3, 5), "02-string-prefix.patch": (3, 6),
} if is_python else {
    "01-subtract-one.patch": (1, 3), "02-null-total.patch": (1, 3),
}

with tempfile.TemporaryDirectory(prefix="puddle-verify-") as temp:
    temp = Path(temp)

    def check(label, patch, expected):
        workspace = temp / label
        shutil.copytree(root / "repo", workspace)
        if patch is not None:
            with patch.open("rb") as source:
                subprocess.run(["patch", "-p1", "--fuzz=0", "--batch"],
                               cwd=workspace, stdin=source, check=True,
                               stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        counts = []
        for index, mode in enumerate(("public", "grade")):
            output = temp / (label + "-" + mode + ".json")
            env = dict(os.environ, VITEST_JSON_OUTPUT=str(output))
            run = subprocess.run([str(root / "scripts/run-tests.sh"), mode, str(workspace)],
                                 env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
            if not output.is_file():
                raise AssertionError(label + ": missing report: " + run.stderr)
            report = json.loads(output.read_text(encoding="utf-8"))
            rows = [row for suite in report["testResults"] for row in suite["assertionResults"]]
            passed = sum(row["status"] == "passed" for row in rows)
            assert len(rows) == totals[index] > 0, (label, mode, "wrong test count", report)
            assert passed == report["numPassedTests"] == expected[index], (label, mode, report)
            assert report["numTotalTests"] == totals[index], (label, mode, report)
            assert report["numFailedTests"] == totals[index] - passed, (label, mode, report)
            assert report["numPendingTests"] == 0, (label, mode, report)
            assert report["success"] == (passed == totals[index]), (label, mode, report)
            assert run.returncode == (0 if passed == totals[index] else 1), (label, mode, run.stderr)
            counts.append(str(passed) + "/" + str(len(rows)))
        print("ok    " + label + ": public " + counts[0] + ", grade " + counts[1])

    check("stub", None, stub)
    check("solution", root / "secret/solution.patch", totals)
    alts = sorted((root / "secret/alt-fixes").glob("*.patch"))
    assert len(alts) >= 2
    for patch in alts:
        check("alt-" + patch.stem, patch, totals)
    bad = sorted((root / "secret/invalid-fixes").glob("*.patch"))
    assert {p.name for p in bad} == set(invalid), "Every invalid patch must declare its expected counts"
    for patch in bad:
        check("invalid-" + patch.stem, patch, invalid[patch.name])
print(root.name + ": all checks passed")
PY
