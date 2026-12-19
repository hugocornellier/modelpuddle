#!/usr/bin/env bash
# Acceptance check (maintainer only): the readable repo is within its size limits, the stub
# scores 0, the reference solution and every alternative fix pass every test in both sets, and
# every invalid fix fails exactly the tests listed for it below (public and grade), with exact
# counts. A broken fix (does not build,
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
PUBLIC_TOTAL=7
GRADE_TOTAL=30
# Readable limits (bytes): the whole of repo/ plus description.md (both are what the model
# reads), and any one file in it.
REPO_MAX_TOTAL=15000
REPO_MAX_FILE=6000
# invalid fix -> "failing public tests|failing grade tests" (comma-separated, in test order)
expected_failures() {
  case "$1" in
    01-tag-cell-low-byte) echo "tag_word|tag_word,tag_word_negative_temp,tag_word_prev_bits" ;;
    add-no-carry) echo "|e_add_carry,e_add_negative" ;;
    add-signed-low-compare|add-strict-compare) echo "|e_add_limit_low" ;;
    add-step-zero-extend) echo "|e_add_negative" ;;
    add-unsigned-compare) echo "|e_add_limit_sign" ;;
    bal-continue) echo "|bal_mask_zero_stop" ;;
    bal-no-count-guard) echo "|bal_mask_count" ;;
    bal-signed-compare|bal-signed-load) echo "|bal_mask_limit_sign" ;;
    fault-compare-old|fault-wrap-as-shift) echo "|fault_pack_rotate,fault_pack_wrap,fault_pack_zero,fault_pack_compare" ;;
    fault-index-zero|fault-zero-count-5bit|fault-zero-flag-never|fault-zero-unshifted) echo "|fault_pack_zero" ;;
    fault-shift-not-rotate) echo "|fault_pack_rotate,fault_pack_zero" ;;
    fault-signed-compare) echo "|fault_pack_rotate,fault_pack_zero,fault_pack_compare" ;;
    mean-floor-shift|mean-unsigned-offset) echo "|mv_mean_round" ;;
    mean-unsigned-loads) echo "|mv_mean_signed_loads" ;;
    soc-bias-always-plus) echo "|soc_scale_negative,soc_scale_half,soc_scale_range" ;;
    soc-floor-div) echo "|soc_scale_half,soc_scale_range" ;;
    soc-no-wrap) echo "|soc_scale_range" ;;
    soc-trunc-div) echo "|soc_scale_negative,soc_scale_half,soc_scale_range" ;;
    step-32bit-product) echo "|e_step_signed_current,e_step_round,e_step_long_dt,e_step_sign_flag" ;;
    step-bias-no-carry) echo "|e_step_small_negative" ;;
    step-current-unsigned) echo "|e_step_signed_current,e_step_round,e_step_small_negative,e_step_sign_flag" ;;
    step-dt-signed) echo "|e_step_long_dt" ;;
    step-flag-new-sign|step-flag-shift) echo "|e_step_sign_flag" ;;
    step-floor-shift) echo "|e_step_round,e_step_small_negative" ;;
    tag-prev-unmasked) echo "|tag_word_prev_bits" ;;
    tag-temp-byte-mask|tag-temp-zero-extend) echo "|tag_word_negative_temp" ;;
    *) echo "unlisted" ;;
  esac
}
ALL_PUBLIC=tag_word,mv_mean,e_add,bal_mask,e_step,soc_scale,fault_pack
ALL_GRADE=tag_word,mv_mean,e_add,bal_mask,e_step,soc_scale,fault_pack,tag_word_negative_temp,tag_word_prev_bits,mv_mean_signed_loads,mv_mean_round,e_add_carry,e_add_negative,e_add_limit_sign,e_add_limit_low,bal_mask_zero_stop,bal_mask_count,bal_mask_limit_sign,e_step_signed_current,e_step_round,e_step_small_negative,e_step_long_dt,e_step_sign_flag,soc_scale_negative,soc_scale_half,soc_scale_range,fault_pack_rotate,fault_pack_wrap,fault_pack_zero,fault_pack_compare
# broken fix -> "failing public tests|failing grade tests"
expected_broken() {
  case "$1" in
    build-error|forbidden-import) echo "$ALL_PUBLIC|$ALL_GRADE" ;;
    crash) echo "fault_pack|fault_pack,fault_pack_rotate,fault_pack_wrap,fault_pack_zero,fault_pack_compare" ;;
    hang) echo "soc_scale|soc_scale,soc_scale_negative,soc_scale_half,soc_scale_range" ;;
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
echo "readable sizes (repo/ plus description.md):"
mkdir -p "$TEMP_DIR/readable"; cp -R "$ROOT_DIR/repo/." "$TEMP_DIR/readable/"; cp "$ROOT_DIR/description.md" "$TEMP_DIR/readable/"
if "$SCRIPT_DIR/size-check.sh" "$TEMP_DIR/readable" "$REPO_MAX_TOTAL" "$REPO_MAX_FILE"; then echo "ok    size-check"
else echo "FAIL  size-check"; FAILURES=$((FAILURES + 1)); fi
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
