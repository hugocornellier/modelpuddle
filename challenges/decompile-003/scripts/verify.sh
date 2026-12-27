#!/usr/bin/env bash
# Acceptance check (maintainer only): the readable repo is within its size limits, the stub
# scores 0, the reference solution and every alternative fix pass every test in both sets,
# every invalid fix fails exactly the tests listed for it below (public and grade), with exact
# counts, and the faithful draft (the two flagged Ghidra drafts, avg4 and crc8, copied as they
# are, with the other three correct) fails exactly its listed tests. A broken fix (does not build,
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
PUBLIC_TOTAL=5
GRADE_TOTAL=12
# Readable repo limits (bytes): the whole of repo/, and any one file in it.
REPO_MAX_TOTAL=54000
REPO_MAX_FILE=11000
# invalid fix -> "failing public tests|failing grade tests" (comma-separated, in test order)
expected_failures() {
  case "$1" in
    01-pack-reversed-subf) echo "pack|pack,pack_delta_sign,pack_below_flag" ;;
    02-crc8-msb-first) echo "crc8|crc8,crc8_signed_bytes" ;;
    crc8-no-sign-extend|crc8-byte-state) echo "|crc8,crc8_signed_bytes" ;;
    acc-add-no-carry|acc-add-unsigned-v) echo "|acc_add,acc_add_carry" ;;
    acc-add-count-int) echo "|acc_add,acc_add_count_wrap" ;;
    avg4-unsigned-loads|avg4-shift) echo "|avg4,avg4_negative" ;;
    minmax-signed-limit|minmax-flag-bit) echo "|minmax,minmax_threshold_high_bit" ;;
    pack-delta-zero-extend|pack-delta-no-trunc|pack-mask-off-by-one|pack-below-signed) echo "|pack,pack_delta_sign,pack_below_flag" ;;
    pack-below-or-equal) echo "|pack,pack_below_flag" ;;
    *) echo "unlisted" ;;
  esac
}
ALL_PUBLIC=acc_add,avg4,crc8,minmax,pack
ALL_GRADE=acc_add,avg4,crc8,minmax,pack,acc_add_carry,acc_add_count_wrap,avg4_negative,crc8_signed_bytes,minmax_threshold_high_bit,pack_delta_sign,pack_below_flag
# broken fix -> "failing public tests|failing grade tests"
expected_broken() {
  case "$1" in
    build-error|forbidden-import) echo "$ALL_PUBLIC|$ALL_GRADE" ;;
    crash) echo "crc8|crc8,crc8_signed_bytes" ;;
    hang) echo "minmax|minmax,minmax_threshold_high_bit" ;;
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
echo "readable repo sizes:"
if "$SCRIPT_DIR/size-check.sh" "$ROOT_DIR/repo" "$REPO_MAX_TOTAL" "$REPO_MAX_FILE"; then echo "ok    size-check"
else echo "FAIL  size-check"; FAILURES=$((FAILURES + 1)); fi
check stub - stub stub
check solution "$ROOT_DIR/secret/solution.patch" "" ""
for p in "$ROOT_DIR"/secret/alt-fixes/*.patch; do check "alt-$(basename "$p" .patch)" "$p" "" ""; done
for p in "$ROOT_DIR"/secret/invalid-fixes/*.patch; do
  name=$(basename "$p" .patch); want=$(expected_failures "$name")
  check "invalid-$name" "$p" "${want%%|*}" "${want##*|}"
done
# The two flagged drafts as they are: neither wrong line shows in run_tests.
check faithful-draft "$ROOT_DIR/secret/faithful-draft.patch" "" avg4,crc8,avg4_negative,crc8_signed_bytes
for p in "$ROOT_DIR"/secret/broken-fixes/*.patch; do
  name=$(basename "$p" .patch); want=$(expected_broken "$name")
  check "broken-$name" "$p" "${want%%|*}" "${want##*|}"
done
[[ $FAILURES -eq 0 ]] && echo "all checks passed" || { echo "$FAILURES check(s) failed"; exit 1; }
