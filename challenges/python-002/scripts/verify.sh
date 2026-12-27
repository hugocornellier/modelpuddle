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
totals = (5, 14)
stub = (4, 7)
FIVE_KG = "test_shipping.Limits.test_ticket_order_of_five_kilograms"
SEVERAL = "test_shipping.Limits.test_several_items_reaching_two_kilograms"
TWENTY_KG = "test_shipping.Limits.test_ticket_order_of_twenty_kilograms_ships_as_one_parcel"
ONE_GRAM = "test_shipping.Limits.test_one_gram_over_a_limit_moves_up"
ONE_GRAM_PARCEL = "test_shipping.Limits.test_one_gram_over_twenty_kilograms_needs_a_second_parcel"
# Expected public and grade counts, and the exact grade tests each invalid fix fails.
invalid = {
    "01-bisect-left-only.patch": ((5, 11), {FIVE_KG, SEVERAL, TWENTY_KG}),
    "02-round-in-quote.patch": ((5, 12), {ONE_GRAM, TWENTY_KG}),
    "03-tolerance-in-bands-only.patch": ((5, 13), {TWENTY_KG}),
    "04-round-to-ten-grams.patch": ((5, 12), {ONE_GRAM, ONE_GRAM_PARCEL}),
    "05-tolerance-one-gram.patch": ((5, 12), {ONE_GRAM, ONE_GRAM_PARCEL}),
}

with tempfile.TemporaryDirectory(prefix="puddle-verify-") as temp:
    temp = Path(temp)

    def check(label, patch, expected, failing=None):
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
            if mode == "grade" and failing is not None:
                failed = {row["fullName"] for row in rows if row["status"] != "passed"}
                assert failed == failing, (label, "wrong failing tests", sorted(failed))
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
        check("invalid-" + patch.stem, patch, *invalid[patch.name])
print(root.name + ": all checks passed")
PY
