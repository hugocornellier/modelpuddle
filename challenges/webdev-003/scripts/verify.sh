#!/usr/bin/env bash

set -uo pipefail

MISSING_COMMANDS=""
for required_command in awk basename bash dirname find grep mkdir mktemp node patch rm sed tar; do
  if ! command -v "$required_command" >/dev/null 2>&1; then
    MISSING_COMMANDS="$MISSING_COMMANDS $required_command"
  fi
done
if [[ -n "$MISSING_COMMANDS" ]]; then
  echo "Missing required command(s):$MISSING_COMMANDS" >&2
  exit 2
fi

SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
ROOT_DIR=$(cd "$SCRIPT_DIR/.." && pwd)
TEST_ROOT=${VERIFY_TEST_ROOT:-"$ROOT_DIR"}
VERIFY_DIR=$(mktemp -d)

cleanup_verify() {
  local status=$?
  rm -rf "$VERIFY_DIR"
  trap - EXIT
  exit "$status"
}
trap cleanup_verify EXIT

hash_repo() {
  node --input-type=module - "$ROOT_DIR/repo" <<'NODE'
import { createHash } from "node:crypto";
import { lstatSync, readFileSync, readdirSync, readlinkSync } from "node:fs";
import { join, relative } from "node:path";

const root = process.argv[2];
const hash = createHash("sha256");

function visit(directory) {
  const entries = readdirSync(directory, { withFileTypes: true })
    .sort((left, right) => left.name.localeCompare(right.name));
  for (const entry of entries) {
    const absolute = join(directory, entry.name);
    const path = relative(root, absolute);
    const stat = lstatSync(absolute);
    if (stat.isDirectory()) {
      hash.update(`D\0${path}\0`);
      visit(absolute);
    } else if (stat.isSymbolicLink()) {
      hash.update(`L\0${path}\0${readlinkSync(absolute)}\0`);
    } else if (stat.isFile()) {
      hash.update(`F\0${path}\0`);
      hash.update(readFileSync(absolute));
      hash.update("\0");
    }
  }
}

visit(root);
console.log(hash.digest("hex"));
NODE
}

copy_repo() {
  local destination=$1
  mkdir -p "$destination"
  tar -C "$ROOT_DIR/repo" --exclude='./node_modules' -cf - . | tar -C "$destination" -xf -
}

patch_is_scoped() {
  awk '
    /^(---|\+\+\+) / {
      path = $2
      sub(/^[ab]\//, "", path)
      if (path != "/dev/null" && path !~ /^src\//) bad = 1
      seen = 1
    }
    END { exit (!seen || bad) }
  ' "$1"
}

count_tests() {
  local test_set=$1
  local kind=$2
  local test_dir

  if [[ "$test_set" == public ]]; then
    test_dir="$TEST_ROOT/tests/public"
  else
    test_dir="$TEST_ROOT/secret/tests/grade"
  fi
  if [[ ! -d "$test_dir" ]]; then
    echo "Test directory does not exist: $test_dir" >&2
    return 2
  fi

  node --input-type=module - "$test_dir" "$kind" <<'NODE'
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";

const root = process.argv[2];
const kind = process.argv[3];
const expression = kind === "regression"
  ? /^\s*(?:it|test)\s*\(\s*["'`]\[regression\]/gm
  : /^\s*(?:it|test)\s*\(/gm;
let count = 0;

function visit(directory) {
  const entries = readdirSync(directory, { withFileTypes: true });
  for (const entry of entries) {
    const path = join(directory, entry.name);
    if (entry.isDirectory()) {
      visit(path);
    } else if (/\.test\.(?:ts|tsx)$/.test(entry.name)) {
      count += readFileSync(path, "utf8").match(expression)?.length ?? 0;
    }
  }
}

visit(root);
console.log(count);
NODE
}

executed_count() {
  node --input-type=module - "$1" <<'NODE'
import { readFileSync } from "node:fs";

const report = JSON.parse(readFileSync(process.argv[2], "utf8"));
if (!Number.isInteger(report.numPassedTests) || !Number.isInteger(report.numFailedTests)) {
  process.exit(1);
}
console.log(report.numPassedTests + report.numFailedTests);
NODE
}

if ! PUBLIC_TEST_COUNT=$(count_tests public all); then
  echo "Could not count public tests." >&2
  exit 2
fi
if ! GRADE_TEST_COUNT=$(count_tests grade all); then
  echo "Could not count grade tests." >&2
  exit 2
fi
if ! PUBLIC_REGRESSION_COUNT=$(count_tests public regression); then
  echo "Could not count public regression tests." >&2
  exit 2
fi
if ! GRADE_REGRESSION_COUNT=$(count_tests grade regression); then
  echo "Could not count grade regression tests." >&2
  exit 2
fi

if [[ "$PUBLIC_TEST_COUNT" == 0 || "$GRADE_TEST_COUNT" == 0 || "$PUBLIC_REGRESSION_COUNT" == 0 || "$GRADE_REGRESSION_COUNT" == 0 ]]; then
  echo "Test discovery returned zero; public=$PUBLIC_TEST_COUNT, grade=$GRADE_TEST_COUNT, public_regression=$PUBLIC_REGRESSION_COUNT, grade_regression=$GRADE_REGRESSION_COUNT." >&2
  exit 2
fi

# Exact counts for this challenge. Changing a test or a fixture means updating these.
EXPECTED_PUBLIC_TESTS=3
EXPECTED_GRADE_TESTS=13
EXPECTED_PUBLIC_REGRESSIONS=1
EXPECTED_GRADE_REGRESSIONS=4
EXPECTED_ALT_FIXES=3
EXPECTED_INVALID_FIXES=6
EXPECTED_PUBLIC_PASSING_INVALID_FIXES=4

OVERALL=PASS

ALT_FIX_COUNT=$(find "$ROOT_DIR/secret/alt-fixes" -name '*.patch' | wc -l | tr -d ' ')
INVALID_FIX_COUNT=$(find "$ROOT_DIR/secret/invalid-fixes" -name '*.patch' | wc -l | tr -d ' ')
COUNT_NAMES=(public_tests grade_tests public_regressions grade_regressions alt_fixes invalid_fixes)
COUNT_ACTUAL=("$PUBLIC_TEST_COUNT" "$GRADE_TEST_COUNT" "$PUBLIC_REGRESSION_COUNT" "$GRADE_REGRESSION_COUNT" "$ALT_FIX_COUNT" "$INVALID_FIX_COUNT")
COUNT_EXPECTED=("$EXPECTED_PUBLIC_TESTS" "$EXPECTED_GRADE_TESTS" "$EXPECTED_PUBLIC_REGRESSIONS" "$EXPECTED_GRADE_REGRESSIONS" "$EXPECTED_ALT_FIXES" "$EXPECTED_INVALID_FIXES")

echo "Pinned counts"
printf "%-46s %-10s %-10s %-10s\n" "COUNT" "EXPECTED" "ACTUAL" "RESULT"
printf "%-46s %-10s %-10s %-10s\n" "-----" "--------" "------" "------"
for ((index = 0; index < ${#COUNT_NAMES[@]}; index++)); do
  if [[ "${COUNT_ACTUAL[$index]}" == "${COUNT_EXPECTED[$index]}" ]]; then
    count_result=PASS
  else
    count_result=FAIL
    OVERALL=FAIL
  fi
  printf "%-46s %-10s %-10s %-10s\n" "${COUNT_NAMES[$index]}" "${COUNT_EXPECTED[$index]}" "${COUNT_ACTUAL[$index]}" "$count_result"
done
echo

REPO_HASH_BEFORE=$(hash_repo)

echo "Patch scope"
printf "%-46s %-10s\n" "PATCH" "RESULT"
printf "%-46s %-10s\n" "-----" "------"

PATCH_FILES=(
  "$ROOT_DIR/secret/solution.patch"
  "$ROOT_DIR"/secret/alt-fixes/*.patch
  "$ROOT_DIR"/secret/invalid-fixes/*.patch
)

for patch_file in "${PATCH_FILES[@]}"; do
  patch_label=${patch_file#"$ROOT_DIR/"}
  if patch_is_scoped "$patch_file"; then
    scope_result=PASS
  else
    scope_result=FAIL
    OVERALL=FAIL
  fi
  printf "%-46s %-10s\n" "$patch_label" "$scope_result"
done

STATE_NAMES=("buggy")
STATE_DIRS=("$ROOT_DIR/repo")
PUBLIC_EXPECTED=("FAIL")
GRADE_EXPECTED=("FAIL")

add_patched_state() {
  local name=$1
  local patch_file=$2
  local public_expected=$3
  local grade_expected=$4
  local state_dir="$VERIFY_DIR/$name"

  copy_repo "$state_dir"
  if ! (cd "$state_dir" && patch --batch --forward -p1 < "$patch_file") > "$VERIFY_DIR/$name.patch.log" 2>&1; then
    echo "Could not apply $patch_file:" >&2
    sed -n '1,120p' "$VERIFY_DIR/$name.patch.log" >&2
    OVERALL=FAIL
  fi

  STATE_NAMES+=("$name")
  STATE_DIRS+=("$state_dir")
  PUBLIC_EXPECTED+=("$public_expected")
  GRADE_EXPECTED+=("$grade_expected")
}

add_patched_state "solution" "$ROOT_DIR/secret/solution.patch" PASS PASS
for patch_file in "$ROOT_DIR"/secret/alt-fixes/*.patch; do
  patch_name=$(basename "$patch_file" .patch)
  add_patched_state "alt:$patch_name" "$patch_file" PASS PASS
done
PUBLIC_PASSING_INVALID=0
for patch_file in "$ROOT_DIR"/secret/invalid-fixes/*.patch; do
  patch_name=$(basename "$patch_file" .patch)
  case "$patch_name" in
    join-in-given-order|price-from-rings) public_expected=FAIL ;;
    *) public_expected=PASS ;;
  esac
  if [[ "$public_expected" == PASS ]]; then
    PUBLIC_PASSING_INVALID=$((PUBLIC_PASSING_INVALID + 1))
  fi
  add_patched_state "invalid:$patch_name" "$patch_file" "$public_expected" FAIL
done
if [[ "$PUBLIC_PASSING_INVALID" != "$EXPECTED_PUBLIC_PASSING_INVALID_FIXES" ]]; then
  echo "Expected $EXPECTED_PUBLIC_PASSING_INVALID_FIXES invalid fixes that pass the public tests, found $PUBLIC_PASSING_INVALID." >&2
  OVERALL=FAIL
fi

echo
echo "Test matrix (three runs per state and test set)"
printf "%-30s %-8s %-9s %-23s %-20s %-10s\n" "STATE" "SET" "EXPECTED" "EXECUTED" "RUNS" "RESULT"
printf "%-30s %-8s %-9s %-23s %-20s %-10s\n" "-----" "---" "--------" "--------" "----" "------"

run_matrix_row() {
  local state_name=$1
  local state_dir=$2
  local test_set=$3
  local expected=$4
  local expected_count=$5
  local outcomes=()
  local counts=()
  local first_outcome=""
  local row_result=PASS
  local run_number

  for run_number in 1 2 3; do
    local log_file="$VERIFY_DIR/test-${state_name//:/-}-$test_set-$run_number.log"
    local report_file="$VERIFY_DIR/test-${state_name//:/-}-$test_set-$run_number.json"
    local outcome
    if VITEST_JSON_OUTPUT="$report_file" bash "$ROOT_DIR/scripts/run-tests.sh" "$test_set" "$state_dir" > "$log_file" 2>&1; then
      outcome=PASS
    else
      outcome=FAIL
    fi
    outcomes+=("$outcome")
    local executed=INVALID
    if [[ -f "$report_file" ]]; then
      executed=$(executed_count "$report_file" 2>> "$log_file") || executed=INVALID
    fi
    counts+=("$executed/$expected_count")
    if [[ "$executed" != "$expected_count" || "$executed" == 0 ]]; then
      row_result=FAIL
      echo "Executed-test count mismatch for $state_name/$test_set run $run_number: expected $expected_count, got $executed." >&2
      sed -n '1,160p' "$log_file" >&2
    fi
    if [[ -z "$first_outcome" ]]; then
      first_outcome=$outcome
    elif [[ "$outcome" != "$first_outcome" ]]; then
      row_result=FAIL
    fi
    if [[ "$outcome" != "$expected" ]]; then
      row_result=FAIL
      echo "Unexpected $outcome for $state_name/$test_set run $run_number:" >&2
      sed -n '1,160p' "$log_file" >&2
    fi
  done

  if [[ "$row_result" != PASS ]]; then
    OVERALL=FAIL
  fi
  local joined_outcomes
  local joined_counts
  joined_outcomes=$(IFS=,; echo "${outcomes[*]}")
  joined_counts=$(IFS=,; echo "${counts[*]}")
  printf "%-30s %-8s %-9s %-23s %-20s %-10s\n" \
    "$state_name" "$test_set" "$expected" "$joined_counts" "$joined_outcomes" "$row_result"
}

for ((index = 0; index < ${#STATE_NAMES[@]}; index++)); do
  run_matrix_row "${STATE_NAMES[$index]}" "${STATE_DIRS[$index]}" public "${PUBLIC_EXPECTED[$index]}" "$PUBLIC_TEST_COUNT"
  run_matrix_row "${STATE_NAMES[$index]}" "${STATE_DIRS[$index]}" grade "${GRADE_EXPECTED[$index]}" "$GRADE_TEST_COUNT"
done

echo
echo "Regression tests on unmodified buggy repo"
printf "%-12s %-12s %-12s %-10s\n" "SET" "EXPECTED" "EXECUTED" "RESULT"
printf "%-12s %-12s %-12s %-10s\n" "---" "--------" "--------" "------"
for test_set in public grade; do
  if [[ "$test_set" == public ]]; then
    expected_count=$PUBLIC_REGRESSION_COUNT
  else
    expected_count=$GRADE_REGRESSION_COUNT
  fi
  regression_log="$VERIFY_DIR/regression-$test_set.log"
  regression_report="$VERIFY_DIR/regression-$test_set.json"
  if TEST_NAME_PATTERN='\[regression\]' VITEST_JSON_OUTPUT="$regression_report" bash "$ROOT_DIR/scripts/run-tests.sh" "$test_set" "$ROOT_DIR/repo" > "$regression_log" 2>&1; then
    regression_result=PASS
  else
    regression_result=FAIL
    OVERALL=FAIL
    sed -n '1,160p' "$regression_log" >&2
  fi
  regression_executed=INVALID
  if [[ -f "$regression_report" ]]; then
    regression_executed=$(executed_count "$regression_report" 2>> "$regression_log") || regression_executed=INVALID
  fi
  if [[ "$regression_executed" != "$expected_count" || "$regression_executed" == 0 ]]; then
    regression_result=FAIL
    OVERALL=FAIL
    echo "Regression executed-test count mismatch for $test_set: expected $expected_count, got $regression_executed." >&2
    sed -n '1,160p' "$regression_log" >&2
  fi
  printf "%-12s %-12s %-12s %-10s\n" "$test_set" "$expected_count" "$regression_executed" "$regression_result"
done

REPO_HASH_AFTER=$(hash_repo)
if [[ "$REPO_HASH_BEFORE" == "$REPO_HASH_AFTER" ]]; then
  HASH_RESULT=PASS
else
  HASH_RESULT=FAIL
  OVERALL=FAIL
fi

if [[ -d "$ROOT_DIR/.git" ]] || find "$ROOT_DIR" -mindepth 2 -type d -name .git -print -quit | grep -q .; then
  GIT_RESULT=FAIL
  OVERALL=FAIL
else
  GIT_RESULT=PASS
fi

echo
echo "Integrity checks"
printf "%-34s %-10s\n" "CHECK" "RESULT"
printf "%-34s %-10s\n" "-----" "------"
printf "%-34s %-10s\n" "repo byte hash unchanged" "$HASH_RESULT"
printf "%-34s %-10s\n" "no nested .git directory" "$GIT_RESULT"

echo
echo "OVERALL: $OVERALL"

if [[ "$OVERALL" == PASS ]]; then
  exit 0
fi
exit 1
