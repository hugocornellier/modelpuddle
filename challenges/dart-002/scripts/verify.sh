#!/usr/bin/env bash
# Maintainer only. FLUTTER_BIN and PUB_CACHE must point at the prepared runtime.
set -euo pipefail
export PATH="${FLUTTER_BIN:?Set FLUTTER_BIN to Flutter 3.47.9 bin}:$PATH"
export FLUTTER_STORAGE_BASE_URL=http://127.0.0.1:9 PUB_HOSTED_URL=http://127.0.0.1:9
ROOT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
exec python3 -I -B -u - "$ROOT_DIR" <<'PY'
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

root = Path(sys.argv[1])
totals = (4, 16)
stub = (3, 6)
invalid = {
    "01-space-only-fold.patch": (4, 13),
    "02-fold-only.patch": (4, 12),
    "03-crlf-only-unfold.patch": (4, 15),
    "04-raw-text-values.patch": (4, 12),
    "05-split-before-decode-naive.patch": (4, 14),
    "06-keep-literal-newlines.patch": (4, 13),
    "07-collapse-wrap-spaces.patch": (4, 15),
    "08-list-unescape-commas-only.patch": (4, 15),
}
# A hung test run fails the check instead of stalling the script.
TIMEOUT = 600

with tempfile.TemporaryDirectory(prefix="puddle-verify-") as temp:
    temp = Path(temp)

    def check(label, patch, expected):
        workspace = temp / label
        shutil.copytree(root / "repo", workspace)
        if patch is not None:
            with patch.open("rb") as source:
                subprocess.run(["patch", "-p1", "--fuzz=0", "--batch"],
                               cwd=workspace, stdin=source, check=True,
                               stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=TIMEOUT)
        counts = []
        for index, mode in enumerate(("public", "grade")):
            output = temp / (label + "-" + mode + ".json")
            env = dict(os.environ, VITEST_JSON_OUTPUT=str(output))
            run = subprocess.run([str(root / "scripts/run-tests.sh"), mode, str(workspace)],
                                 env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True,
                                 timeout=TIMEOUT)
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
            for row in rows:
                assert row["fullName"] and row["status"] in ("passed", "failed")
                assert row["status"] == "passed" or row["failureMessages"], row
            counts.append(str(passed) + "/" + str(len(rows)))
        print("ok    " + label + ": public " + counts[0] + ", grade " + counts[1])

    check("stub", None, stub)
    check("solution", root / "secret/solution.patch", totals)
    alts = sorted((root / "secret/alt-fixes").glob("*.patch"))
    assert len(alts) >= 3
    for patch in alts:
        check("alt-" + patch.stem, patch, totals)
    bad = sorted((root / "secret/invalid-fixes").glob("*.patch"))
    assert {p.name for p in bad} == set(invalid), "Every invalid patch must declare its expected counts"
    for patch in bad:
        check("invalid-" + patch.stem, patch, invalid[patch.name])
    # Patches adding tests/configs must not replace or suppress genuine suites.
    for target, content in {
        "test/zz_test.dart": "import 'package:flutter_test/flutter_test.dart';\nvoid main() { test('dummy', () {}); }\n",
        "lib/nested/zz_test.dart": "invalid submitted test\n",
        "lib/flutter_test_config.dart": "import 'dart:async';\nFuture<void> testExecutable(FutureOr<void> Function() main) async {}\n",
        "test/flutter_test_config.dart": "import 'dart:async';\nFuture<void> testExecutable(FutureOr<void> Function() main) async {}\n",
    }.items():
        lines = content.splitlines()
        patch = temp / "injection.patch"
        patch.write_text("--- /dev/null\n+++ b/" + target + "\n@@ -0,0 +1," + str(len(lines)) + " @@\n" + "".join("+" + line + "\n" for line in lines))
        check("injected-" + target.replace("/", "-"), patch, stub)
    # Real compiler/load failures, zero tests and skipped tests produce failures.
    probe = temp / "probe"
    shutil.copytree(root, probe, ignore=shutil.ignore_patterns('.dart_tool', 'build'))
    for label, source in {
        "compile-error": "this is not valid Dart;\n",
        "zero-tests": "void main() {}\n",
        "skipped": "import 'package:flutter_test/flutter_test.dart';\nvoid main() { test('skipped', () {}, skip: true); }\n",
    }.items():
        (probe / "tests/public/challenge_test.dart").write_text(source)
        output = temp / (label + '.json')
        run = subprocess.run([str(probe / 'scripts/run-tests.sh'), 'public', str(probe / 'repo')],
                             env=dict(os.environ, VITEST_JSON_OUTPUT=str(output)), capture_output=True, text=True,
                             timeout=TIMEOUT)
        assert output.is_file(), (label, run.stderr)
        report = json.loads(output.read_text())
        assert run.returncode == 1 and report['numTotalTests'] > 0 and report['numFailedTests'] > 0 and not report['success'], (label, report, run.stderr)
        print('ok    ' + label + ': failing nonempty report')
print(root.name + ": all checks passed")
PY
