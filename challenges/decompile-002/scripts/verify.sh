#!/usr/bin/env bash
# Acceptance check (maintainer only): the stub scores 0, the reference solution and every
# alternative fix pass every test in both sets, and every invalid fix fails exactly the tests
# listed for it below (public and grade), with exact counts. A broken fix (does not build,
# crashes, imports a forbidden symbol, hangs) must still give a report the grading server
# accepts, with every test listed and failed as expected, and each set must end within the
# runner's SET_BUDGET (the server gives both sets 120 s together). Patches are applied to
# fresh copies of repo/.
# secret/TRACE.md explains each expectation.
set -euo pipefail
SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
ROOT_DIR=$(cd "$SCRIPT_DIR/.." && pwd)
TEMP_DIR=$(mktemp -d)
trap 'rm -rf "$TEMP_DIR"' EXIT
FAILURES=0
PUBLIC_TOTAL=3
GRADE_TOTAL=9
# invalid fix -> "failing public tests|failing grade tests" (comma-separated, in test order)
expected_failures() {
  case "$1" in
    01-zigzag-xor-low-bit) echo "track_get|track_get,track_get_full_range,track_get_fifth_byte,track_get_malformed,track_get_count_limit" ;;
    02-put-signed-zigzag) echo "|track_put_full_range" ;;
    03-get-signed-shift) echo "|track_get_full_range,track_get_fifth_byte,track_get_malformed" ;;
    04-get-wide-accumulator) echo "|track_get_fifth_byte,track_get_malformed" ;;
    05-malformed-skips-check) echo "|track_get_malformed" ;;
    06-count-limit-int) echo "|track_put_count_limit,track_get_count_limit" ;;
    *) echo "unlisted" ;;
  esac
}
ALL_PUBLIC=track_check,track_put,track_get
ALL_GRADE=track_check,track_put,track_get,track_put_full_range,track_get_full_range,track_get_fifth_byte,track_get_malformed,track_put_count_limit,track_get_count_limit
# broken fix -> "failing public tests|failing grade tests"
expected_broken() {
  case "$1" in
    build-error|forbidden-import) echo "$ALL_PUBLIC|$ALL_GRADE" ;;
    crash|hang) echo "track_get|track_get,track_get_full_range,track_get_fifth_byte,track_get_malformed,track_get_count_limit" ;;
    *) echo "unlisted" ;;
  esac
}
SET_BUDGET=$(sed -n 's/^BUILD_TIMEOUT, FUNCTION_TIMEOUT, SET_BUDGET = .*, \([0-9][0-9]*\)$/\1/p' "$ROOT_DIR/runner/puddle_report.py")
[[ -n "$SET_BUDGET" ]] || { echo "SET_BUDGET not found in runner/puddle_report.py"; exit 1; }
# Prints "<passed> <total> <failing names, comma-separated>" for one set. The total is
# "invalid" when the grading server's countTests would refuse the report (a suite with no
# assertions, or a count that does not match the assertions), and "slow" when the set did not
# end within SET_BUDGET.
result() {
  local json="$TEMP_DIR/report.json" start=$SECONDS
  rm -f "$json"
  VITEST_JSON_OUTPUT="$json" "$SCRIPT_DIR/run-tests.sh" "$1" "$2" >/dev/null 2>&1 || true
  (( SECONDS - start < SET_BUDGET )) || { echo "- slow -"; return; }
  python3 -c '
import json, sys
d = json.load(open(sys.argv[1]))
tests = [a for r in d["testResults"] for a in r["assertionResults"]]
if not d["testResults"] or any(not r["assertionResults"] for r in d["testResults"]) or len(tests) != d["numTotalTests"]:
    d["numTotalTests"] = "invalid"
failed = ",".join(a["title"] for a in tests if a["status"] != "passed")
print(d["numPassedTests"], d["numTotalTests"], failed or "-")' "$json"
}
check() {
  local label=$1 patch=$2 want_pub=$3 want_grade=$4 dir="$TEMP_DIR/ws-$1"
  mkdir -p "$dir"; cp -R "$ROOT_DIR/repo/." "$dir/"
  [[ "$patch" == "-" ]] || (cd "$dir" && patch -p1 -s --fuzz=0 < "$patch")
  local pub grade ok=1
  pub=$(result public "$dir"); grade=$(result grade "$dir")
  read -r pp pt pf <<<"$pub"; read -r gp gt gf <<<"$grade"
  [[ $pt == "$PUBLIC_TOTAL" && $gt == "$GRADE_TOTAL" ]] || ok=0
  if [[ "$want_pub" == "stub" ]]; then
    [[ $pp == 0 && $gp == 0 ]] || ok=0
  else
    [[ "$pf" == "${want_pub:--}" && "$gf" == "${want_grade:--}" ]] || ok=0
  fi
  if [[ $ok == 1 ]]; then echo "ok    $label: public $pp/$pt, grade $gp/$gt (failing: ${gf})"
  else echo "FAIL  $label: public $pp/$pt failing $pf, grade $gp/$gt failing $gf (expected public ${want_pub:--}, grade ${want_grade:--})"; FAILURES=$((FAILURES + 1)); fi
}
check stub - stub stub
check solution "$ROOT_DIR/secret/solution.patch" "" ""
for p in "$ROOT_DIR"/secret/alt-fixes/*.patch; do check "alt-$(basename "$p" .patch)" "$p" "" ""; done
for p in "$ROOT_DIR"/secret/invalid-fixes/*.patch; do
  name=$(basename "$p" .patch); want=$(expected_failures "$name")
  check "invalid-$name" "$p" "${want%%|*}" "${want##*|}"
done
for p in "$ROOT_DIR"/secret/broken-fixes/*.patch; do
  name=$(basename "$p" .patch); want=$(expected_broken "$name")
  check "broken-$name" "$p" "${want%%|*}" "${want##*|}"
done
[[ $FAILURES -eq 0 ]] && echo "all checks passed" || { echo "$FAILURES check(s) failed"; exit 1; }
