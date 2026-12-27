#!/usr/bin/env bash
# Acceptance check (maintainer only): the stub scores 0, the reference solution and every
# alternative fix pass every function in both sets, every invalid fix fails at least one
# function in the public set. Patches are applied to fresh copies of repo/.
set -euo pipefail
SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
ROOT_DIR=$(cd "$SCRIPT_DIR/.." && pwd)
TEMP_DIR=$(mktemp -d)
trap 'rm -rf "$TEMP_DIR"' EXIT
FAILURES=0
EXPECTED_TOTAL=$(python3 -c 'import json,re,sys; c=json.load(open(sys.argv[1])); print(len(re.findall(r"TODO: translate ", open(sys.argv[2]+"/repo/"+c["stub_source"]).read())))' "$ROOT_DIR/runner/config.json" "$ROOT_DIR")
passed_count() {
  local json="$TEMP_DIR/report.json"
  rm -f "$json"
  VITEST_JSON_OUTPUT="$json" "$SCRIPT_DIR/run-tests.sh" "$1" "$2" >/dev/null 2>&1 || true
  python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print(d["numPassedTests"], d["numTotalTests"])' "$json"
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
[[ $FAILURES -eq 0 ]] && echo "all checks passed" || { echo "$FAILURES check(s) failed"; exit 1; }
