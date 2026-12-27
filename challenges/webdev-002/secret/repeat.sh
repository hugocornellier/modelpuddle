#!/usr/bin/env bash
# Flake check for webdev-002 (gate 4): applies secret/solution.patch to a temporary copy of
# repo/ and runs the public and grade tests on it RUNS times (default 20). Every run of both
# sets must pass with the full test count.

set -uo pipefail

SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
ROOT_DIR=$(cd "$SCRIPT_DIR/.." && pwd)
RUNS=${RUNS:-20}
WORK_DIR=$(mktemp -d)
trap 'rm -rf "$WORK_DIR"' EXIT

mkdir "$WORK_DIR/repo" "$WORK_DIR/reports"
tar -C "$ROOT_DIR/repo" --exclude='./node_modules' -cf - . | tar -C "$WORK_DIR/repo" -xf -
if ! (cd "$WORK_DIR/repo" && patch --batch --forward -p1 -s < "$ROOT_DIR/secret/solution.patch"); then
  echo "Could not apply secret/solution.patch." >&2
  exit 2
fi

executed() {
  node -e 'const r = require(process.argv[1]); console.log(`${r.numPassedTests}/${r.numPassedTests + r.numFailedTests}`)' "$1"
}

green=0
for ((run = 1; run <= RUNS; run++)); do
  row="run $run:"
  ok=1
  for test_set in public grade; do
    report="$WORK_DIR/reports/$test_set-$run.json"
    if VITEST_JSON_OUTPUT="$report" bash "$ROOT_DIR/scripts/run-tests.sh" "$test_set" "$WORK_DIR/repo" > "$WORK_DIR/reports/$test_set-$run.log" 2>&1; then
      count=$(executed "$report")
      if [[ "$test_set" == public ]]; then expected=3/3; else expected=13/13; fi
      if [[ "$count" != "$expected" ]]; then
        ok=0
      fi
      row="$row $test_set PASS $count"
    else
      row="$row $test_set FAIL $(executed "$report" 2>/dev/null || echo none)"
      ok=0
      sed -n '1,80p' "$WORK_DIR/reports/$test_set-$run.log" >&2
    fi
  done
  echo "$row"
  green=$((green + ok))
done

echo "green runs: $green of $RUNS"
[[ "$green" == "$RUNS" ]]
