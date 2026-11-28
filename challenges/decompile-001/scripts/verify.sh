#!/usr/bin/env bash
# Acceptance check (maintainer only): the stub scores 0, the reference solution and every
# alternative fix pass every function in both sets, every invalid fix fails at least one
# function in the public set. A broken fix (does not build, crashes, imports a forbidden symbol,
# hangs) must still give a report the grading server accepts, with every function listed and
# exactly the functions listed for it below failed in both sets, and each set must end within
# the runner's SET_BUDGET (the server gives both sets 120 s together). Every report is checked
# the way the grading server counts it. Patches are applied to fresh copies of repo/.
set -euo pipefail
SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
ROOT_DIR=$(cd "$SCRIPT_DIR/.." && pwd)
TEMP_DIR=$(mktemp -d)
trap 'rm -rf "$TEMP_DIR"' EXIT
FAILURES=0
EXPECTED_TOTAL=$(python3 -c 'import json,re,sys; c=json.load(open(sys.argv[1])); print(len(re.findall(r"TODO: translate ", open(sys.argv[2]+"/repo/"+c["stub_source"]).read())))' "$ROOT_DIR/runner/config.json" "$ROOT_DIR")
SET_BUDGET=$(sed -n 's/^BUILD_TIMEOUT, FUNCTION_TIMEOUT, SET_BUDGET = .*, \([0-9][0-9]*\)$/\1/p' "$ROOT_DIR/runner/puddle_report.py")
[[ -n "$SET_BUDGET" ]] || { echo "SET_BUDGET not found in runner/puddle_report.py"; exit 1; }
ALL=meter_reset,meter_add,meter_remaining,meter_is_full,meter_level
# broken fix -> the functions it fails, in both sets
expected_broken() {
  case "$1" in
    build-error|forbidden-import) echo "$ALL" ;;
    crash) echo "meter_level" ;;
    hang) echo "meter_remaining" ;;
    *) echo "unlisted" ;;
  esac
}
# Prints "<passed> <total> <failing names, comma-separated> <seconds>" for one set. The total
# is "invalid" when the grading server's countTests would refuse the report (a suite with no
# assertions, or a count that does not match the assertions).
result() {
  local json="$TEMP_DIR/report.json" start
  rm -f "$json"
  start=$SECONDS
  VITEST_JSON_OUTPUT="$json" "$SCRIPT_DIR/run-tests.sh" "$1" "$2" >/dev/null 2>&1 || true
  python3 -c '
import json, sys
d = json.load(open(sys.argv[1]))
tests = [a for r in d["testResults"] for a in r["assertionResults"]]
if not d["testResults"] or any(not r["assertionResults"] for r in d["testResults"]) or len(tests) != d["numTotalTests"]:
    d["numTotalTests"] = "invalid"
failed = ",".join(a["title"] for a in tests if a["status"] != "passed")
print(d["numPassedTests"], d["numTotalTests"], failed or "-", sys.argv[2])' "$json" $((SECONDS - start))
}
passed_count() {
  local r; r=$(result "$1" "$2"); r=${r% * *}; echo "$r"
}
check_broken() {
  local label=$1 patch=$2 want=$3 dir="$TEMP_DIR/ws-$1" set r ok=1 line=""
  mkdir -p "$dir"; cp -R "$ROOT_DIR/repo/." "$dir/"
  (cd "$dir" && patch -p1 -s --fuzz=0 < "$patch")
  for set in public grade; do
    r=$(result "$set" "$dir"); read -r passed total failed secs <<<"$r"
    [[ "$total" == "$EXPECTED_TOTAL" && "$failed" == "$want" && "$secs" -lt "$SET_BUDGET" ]] || ok=0
    line+=" $set $passed/$total in ${secs}s, failed $failed;"
  done
  if [[ $ok == 1 ]]; then echo "ok    $label:$line (expected $want)"; else echo "FAIL  $label:$line (expected $want, under ${SET_BUDGET}s)"; FAILURES=$((FAILURES + 1)); fi
}
check() {
  local label=$1 patch=$2 expect=$3 dir="$TEMP_DIR/ws-$1"
  mkdir -p "$dir"; cp -R "$ROOT_DIR/repo/." "$dir/"
  [[ "$patch" == "-" ]] || (cd "$dir" && patch -p1 -s --fuzz=0 < "$patch")
  local pub grade ok=1
  pub=$(passed_count public "$dir"); grade=$(passed_count grade "$dir")
  case "$expect" in
    zero) [[ "${pub%% *}" == 0 && "${grade%% *}" == 0 ]] || ok=0 ;;
    all) [[ "${pub%% *}" == "${pub##* }" && "${grade%% *}" == "${grade##* }" && "${pub##* }" == "$EXPECTED_TOTAL" ]] || ok=0 ;;
    some-fail) [[ "${pub%% *}" != "${pub##* }" ]] || ok=0 ;;
  esac
  if [[ $ok == 1 ]]; then echo "ok    $label: public $pub, grade $grade (expected $expect)"; else echo "FAIL  $label: public $pub, grade $grade (expected $expect)"; FAILURES=$((FAILURES + 1)); fi
}
check stub - zero
check solution "$ROOT_DIR/secret/solution.patch" all
for p in "$ROOT_DIR"/secret/alt-fixes/*.patch; do check "alt-$(basename "$p" .patch)" "$p" all; done
for p in "$ROOT_DIR"/secret/invalid-fixes/*.patch; do check "invalid-$(basename "$p" .patch)" "$p" some-fail; done
for p in "$ROOT_DIR"/secret/broken-fixes/*.patch; do name=$(basename "$p" .patch); check_broken "broken-$name" "$p" "$(expected_broken "$name")"; done
[[ $FAILURES -eq 0 ]] && echo "all checks passed" || { echo "$FAILURES check(s) failed"; exit 1; }
