#!/usr/bin/env bash
# Shared stdlib unittest reporter, embedded here to keep the public bundle minimal.
# The CLI supplies its managed runtime first on PATH. No pip or system fallback.
set -euo pipefail
ROOT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
if [[ $# != 2 || ( "$1" != public && "$1" != grade ) ]]; then
  echo "Usage: $0 <public|grade> <workspace>" >&2
  exit 2
fi
if ! command -v python3 >/dev/null 2>&1; then
  echo "Python 3.12.12 is required. Run puddle challenge setup first." >&2
  exit 2
fi
export PYTHONDONTWRITEBYTECODE=1 TZ=UTC LC_ALL=C.UTF-8 PYTHONHASHSEED=0
# -I ignores PYTHON* variables; -B explicitly disables bytecode. Tests never
# depend on hashes or collection iteration order, since -I also ignores the seed.
exec python3 -I -B - "$ROOT_DIR" "$1" "$2" "${VITEST_JSON_OUTPUT:--}" <<'PY'
import contextlib
import json
import os
from pathlib import Path
import sys
import traceback
import unittest

root, mode, workspace, output = sys.argv[1:]
repo = Path(workspace).resolve()
tests = Path(root) / ("tests/public" if mode == "public" else "secret/tests/grade")
if sys.version_info[:3] != (3, 12, 12):
    print("Environment error: Python 3.12.12 is required (use the managed runtime).", file=sys.stderr)
    sys.exit(2)
if not repo.is_dir() or not tests.is_dir():
    print("Environment error: workspace or test directory is missing.", file=sys.stderr)
    sys.exit(2)
os.environ["PUDDLE_TEST_REPO"] = str(repo)
sys.path.insert(0, str(repo / "src"))

class Report(unittest.TextTestResult):
    def __init__(self, *args):
        super().__init__(*args)
        self.rows = {}

    def startTest(self, test):
        super().startTest(test)
        self.rows[test.id()] = {"fullName": test.id(), "status": "failed", "failureMessages": []}

    def addSuccess(self, test):
        super().addSuccess(test)
        if not any(t is test for t, _ in self.failures + self.errors):
            self.rows[test.id()]["status"] = "passed"

    def addSubTest(self, test, subtest, err):
        super().addSubTest(test, subtest, err)
        if err is not None:
            self.rows[test.id()]["status"] = "failed"
            self.rows[test.id()]["failureMessages"] = [self.message(test, err)]
            # unittest does not call addSuccess after a failing subtest.

    # A failure's message is the exception as Python prints it ("AssertionError: Lists
    # differ: ..." and the diff after it), not the traceback's last line, which for an
    # assertEqual diff is only a "?   ^" marker line. A test module that did not import
    # (unittest's _FailedTest) raises an ImportError holding the whole import traceback,
    # hidden test source included: its message is the first line and the error at the end.
    # Messages stop at 2000 characters, as the other runners' do.
    def addFailure(self, test, err):
        super().addFailure(test, err)
        self.detail(test, err)

    def addError(self, test, err):
        super().addError(test, err)
        self.detail(test, err)

    def detail(self, test, err):
        if test.id() in self.rows:
            self.rows[test.id()]["failureMessages"] = [self.message(test, err)]

    def message(self, test, err):
        text = "".join(traceback.format_exception_only(err[0], err[1])).strip()
        lines = [line.strip() for line in text.splitlines() if line.strip()]
        if test.id().startswith("unittest.loader._FailedTest.") and len(lines) > 1:
            text = lines[0] + ": " + lines[-1]
        return text[:2000] or err[0].__name__

with contextlib.redirect_stdout(sys.stderr):
    suite = unittest.defaultTestLoader.discover(str(tests), pattern="test_*.py")
    result = unittest.TextTestRunner(stream=sys.stderr, resultclass=Report, verbosity=1).run(suite)
for test, message in result.failures + result.errors + result.expectedFailures + result.skipped:
    if test.id() in result.rows and not result.rows[test.id()]["failureMessages"]:
        result.rows[test.id()]["failureMessages"] = [message.strip().splitlines()[-1] if message.strip() else "Test did not pass"]
for test in result.unexpectedSuccesses:
    result.rows[test.id()]["failureMessages"] = ["Unexpected success for an expected failure"]
rows = list(result.rows.values())
if not rows:
    rows = [{"fullName": "no tests discovered", "status": "failed", "failureMessages": ["No tests discovered"]}]
passed = sum(row["status"] == "passed" for row in rows)
report = {
    "numTotalTests": len(rows), "numPassedTests": passed,
    "numFailedTests": len(rows) - passed, "numPendingTests": 0,
    "success": passed == len(rows),
    "testResults": [{"name": mode, "assertionResults": rows}],
}
text = json.dumps(report, sort_keys=True) + "\n"
if output == "-":
    sys.stdout.write(text)
else:
    try:
        Path(output).write_text(text, encoding="utf-8")
    except OSError as error:
        print("Environment error: cannot write report: " + str(error), file=sys.stderr)
        sys.exit(2)
sys.exit(0 if report["success"] else 1)
PY
