#!/usr/bin/env bash
# Maintainer only. RUST_BIN is the CLI-managed Rust 1.100.1 runtime's absolute
# bin directory (the one `puddle challenge setup` prints). Checks exact counts
# for the stub, the reference port, every alternative and every wrong port
# through scripts/run-tests.sh, each on a fresh copy of repo/, then runs the
# server grading script (server/rust_grader.go, when this challenge sits in the
# repo) with /work mapped to a temporary copy. The C++ side is checked by
# secret/oracle/regenerate.sh, which needs the original files.
set -euo pipefail
if [[ -n "${RUST_BIN:-}" ]]; then export PATH="$RUST_BIN:$PATH"; fi
if ! version=$(rustc --version 2>/dev/null) || [[ "$version" != "rustc 1.100.1 "* ]]; then
  echo "Environment error: set RUST_BIN to the pinned CLI Rust 1.100.1 bin directory." >&2
  exit 2
fi
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
# Everything this run writes goes into one folder under TMPDIR, removed at the end.
# macOS's mktemp ignores TMPDIR unless it gets a full template, so the shim in
# bin/ gives one to the plain mktemp calls of run-tests.sh and the grading script.
base=$(cd "${TMPDIR:-/tmp}" && pwd)
real_mktemp=$(command -v mktemp)
temp=$("$real_mktemp" -d "${base%/}/rust-rewrite-002.XXXXXXXX")
cleanup() {
  case "$temp" in
    "${base%/}"/rust-rewrite-002.????????) rm -rf "$temp" ;;
    *) echo "Not removing unexpected path: $temp" >&2 ;;
  esac
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
mkdir "$temp/bin" "$temp/tmp"
printf '%s\n' '#!/bin/sh' 'case "$*" in' \
  "\"\") exec \"$real_mktemp\" \"$temp/tmp/tmp.XXXXXXXX\" ;;" \
  "-d) exec \"$real_mktemp\" -d \"$temp/tmp/tmp.XXXXXXXX\" ;;" \
  "*) exec \"$real_mktemp\" \"\$@\" ;;" 'esac' >"$temp/bin/mktemp"
chmod +x "$temp/bin/mktemp"
export PATH="$temp/bin:$PATH" TMPDIR="$temp/tmp"
public_total=5 grade_total=40
fail=0

counts() { # report.json -> "passed/total"
  local passed total
  passed=$(grep -o '"numPassedTests":[0-9]*' "$1" | head -1 | cut -d: -f2)
  total=$(grep -o '"numTotalTests":[0-9]*' "$1" | head -1 | cut -d: -f2)
  echo "${passed:-?}/${total:-?}"
}
workspace() { # name patch-or-empty
  cp -R "$root/repo" "$temp/$1"
  if [[ -n "$2" ]]; then (cd "$temp/$1" && patch -s -p1 --fuzz=0 --batch <"$2"); fi
}
check() { # label patch-or-empty want-public-passed want-grade-passed
  local label=$1 got_public="" mode want status c want_status
  workspace "$label" "$2"
  for mode in public grade; do
    if [[ $mode == public ]]; then want="$3/$public_total"; else want="$4/$grade_total"; fi
    status=0
    VITEST_JSON_OUTPUT="$temp/$label-$mode.json" bash "$root/scripts/run-tests.sh" "$mode" "$temp/$label" >"$temp/$label-$mode.log" 2>&1 || status=$?
    if (( status > 1 )); then echo "FAIL $label $mode: wrapper exit $status"; sed -n '1,20p' "$temp/$label-$mode.log"; fail=1; return; fi
    c=$(counts "$temp/$label-$mode.json")
    want_status=1; [[ $c == "$want" && ${want%/*} == "${want#*/}" ]] && want_status=0
    if [[ $c != "$want" || $status != "$want_status" ]]; then echo "FAIL $label $mode: $c (exit $status), want $want"; fail=1; return; fi
    if [[ $mode == public ]]; then got_public=$c; fi
  done
  echo "ok    $label: public $got_public, grade $c"
  rm -rf "${temp:?}/$label"
}

check stub "" 0 0
check solution "$root/secret/solution.patch" $public_total $grade_total
alts=("$root"/secret/alt-fixes/*.patch)
if (( ${#alts[@]} < 2 )); then echo "FAIL need two alternatives"; fail=1; fi
for patch in "${alts[@]}"; do check "alt-$(basename "$patch")" "$patch" $public_total $grade_total; done
invalid_grade() { # patch name -> expected grade passes (public is always full)
  case $1 in
    01-default-engine-only.patch) echo 35 ;;
    02-seed-sets-position-to-zero.patch) echo 38 ;;
    03-integers-round-toward-zero.patch) echo 38 ;;
    04-seed-clears-saved-gauss.patch) echo 39 ;;
    05-gauss-b-time-without-lower-bound.patch) echo 39 ;;
    06-exgauss-time-truncates-the-sum.patch) echo 39 ;;
    07-truncated-cdf-not-kept.patch) echo 39 ;;
    08-range-time-rounds-toward-zero.patch) echo 39 ;;
    09-draws-when-certain.patch) echo 37 ;;
    10-inverse-without-last-step.patch) echo 35 ;;
    11-unsigned-exgauss-truncates-twice.patch) echo 39 ;;
    12-seven-traps-at-once.patch) echo 31 ;;
  esac
}
known_invalid=12
bad=("$root"/secret/invalid-fixes/*.patch)
if (( ${#bad[@]} != known_invalid )); then echo "FAIL every invalid patch must declare expected counts"; fail=1; fi
for patch in "${bad[@]}"; do
  name=$(basename "$patch") want=$(invalid_grade "$(basename "$patch")")
  if [[ -z "$want" ]]; then echo "FAIL unknown invalid patch: $name"; fail=1; continue; fi
  check "invalid-$name" "$patch" $public_total "$want"
done
# Test files added to the repo are dropped by the wrapper: only the suites run.
injected="$temp/injected.patch"
printf '%s\n' '--- /dev/null' '+++ b/tests/zz_pass.rs' '@@ -0,0 +1,2 @@' '+#[test]' '+fn always_passes() {}' >"$injected"
check injected-test-file "$injected" 0 0

# The grading script, exactly as embedded in the server, with /work moved to a temp copy.
grader="$root/../../server/rust_grader.go"
if [[ -f "$grader" ]]; then
  script=$(sed -n '/^const rustGradingScript = `/,/`$/p' "$grader" | sed '1s/^const [A-Za-z]* = `//; $s/`$//')
  first_invalid=$(ls "$root"/secret/invalid-fixes/*.patch | sort | head -1)
  for run in "solution:$root/secret/solution.patch:$public_total:$grade_total" "invalid:$first_invalid:$public_total:$(invalid_grade "$(basename "$first_invalid")")"; do
    IFS=: read -r name patch want_public want_grade <<<"$run"
    work="$temp/grade-$name/work" input="$temp/grade-$name/input"
    mkdir -p "$work" "$input/public" "$input/grade"
    (cd "$root" && tar -cf - challenge.yaml description.md scripts/run-tests.sh repo tests/public) | tar -C "$work" -xf -
    cp -R "$root/tests/public/." "$input/public/"
    cp -R "$root/secret/tests/grade/." "$input/grade/"
    cp "$patch" "$input/final.patch"
    status=0
    (cd "$work/repo" && sh -c "${script//\/work/$work}" grader "$input") >"$temp/grade-$name.json" 2>"$temp/grade-$name.log" || status=$?
    if (( status != 0 )); then echo "FAIL grading $name: exit $status"; tail -20 "$temp/grade-$name.log"; fail=1; continue; fi
    result=$(cat "$temp/grade-$name.json")
    printf '%s\n' "${result%%,\"hidden\":*}" >"$temp/grade-$name-public.json"
    printf '%s\n' "${result#*,\"hidden\":}" >"$temp/grade-$name-hidden.json"
    p=$(counts "$temp/grade-$name-public.json") h=$(counts "$temp/grade-$name-hidden.json")
    if [[ $p == "$want_public/$public_total" && $h == "$want_grade/$grade_total" ]]; then
      echo "ok    grading $name ($(basename "$patch")): public $p, hidden $h"
    else
      echo "FAIL grading $name: public $p, hidden $h, want $want_public/$public_total and $want_grade/$grade_total"; fail=1
    fi
  done
else
  echo "skip  grading script: server/rust_grader.go not found next to challenges/"
fi
if (( fail )); then echo "rust-rewrite-002: FAILED"; exit 1; fi
echo "rust-rewrite-002: all checks passed"
