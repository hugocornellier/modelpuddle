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
totals = (2, 14)
stub = (0, 0)
# Each invalid fix: (public passed, grade passed, hidden tests it must fail).
invalid = {
    "01-distinct-total.patch": (2, 13, {"test_sales_with_the_same_total_both_count"}),
    "02-line-cents.patch": (2, 12, {"test_revenue_is_what_the_customer_paid", "test_demo_week_follows_the_rules"}),
    "03-utc-range.patch": (2, 12, {"test_late_evening_on_the_last_day_is_included", "test_range_edges_east_of_utc"}),
    "04-toronto-offset.patch": (2, 8, {"test_days_east_of_utc", "test_half_hour_offset", "test_local_midnight_starts_the_new_day",
                                       "test_range_edges_east_of_utc", "test_demo_week_follows_the_rules",
                                       "test_offset_comes_from_the_shop_settings"}),
    "05-whole-hours.patch": (2, 13, {"test_half_hour_offset"}),
    "06-count-lines.patch": (2, 9, {"test_items_add_up_quantities", "test_days_east_of_utc", "test_every_shop_gets_every_day",
                                    "test_revenue_is_what_the_customer_paid", "test_demo_week_follows_the_rules"}),
    "07-void-kept.patch": (2, 12, {"test_voided_sales_stay_out", "test_demo_week_follows_the_rules"}),
    "08-offsets-by-shop-name.patch": (2, 13, {"test_offset_comes_from_the_shop_settings"}),
    "09-offsets-by-shop-id.patch": (2, 13, {"test_offset_comes_from_the_shop_settings"}),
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
                failed = {row["fullName"].rsplit(".", 1)[-1] for row in rows if row["status"] != "passed"}
                assert failed == failing, (label, "wrong hidden failures", sorted(failed))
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
        check("invalid-" + patch.stem, patch, invalid[patch.name][:2], invalid[patch.name][2])
print(root.name + ": all checks passed")
PY
