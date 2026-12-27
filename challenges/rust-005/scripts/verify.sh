#!/usr/bin/env bash
# Maintainer only. RUST_BIN is the CLI-managed Rust 1.100.1 runtime's absolute
# bin directory (the one `puddle challenge setup` prints). Checks exact counts
# for the stub, the reference fix, every alternative and every wrong fix
# through scripts/run-tests.sh, each on a fresh copy of repo/, then runs the
# server grading script (server/rust_grader.go, when this challenge sits in the
# repo) with /work mapped to a temporary copy. Each secret/defect-fixes patch
# alone must pass exactly the two guards and its own two hidden tests.
set -euo pipefail
if [[ -n "${RUST_BIN:-}" ]]; then export PATH="$RUST_BIN:$PATH"; fi
if ! version=$(rustc --version 2>/dev/null) || [[ "$version" != "rustc 1.100.1 "* ]]; then
  echo "Environment error: set RUST_BIN to the pinned CLI Rust 1.100.1 bin directory." >&2
  exit 2
fi
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
temp=$(mktemp -d)
trap 'rm -rf "$temp"' EXIT
public_total=2 grade_total=28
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
check() { # label patch-or-empty want-public-passed want-grade-passed [want-grade-passed-names]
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
  if [[ -n "${5:-}" ]]; then
    names=$(grep -o '"fullName":"[^"]*","status":"passed"' "$temp/$label-grade.json" | sed 's/.*:://; s/",.*//' | sort | tr '\n' ' ')
    if [[ $names != "$5" ]]; then echo "FAIL $label: passed $names, want $5"; fail=1; return; fi
  fi
  echo "ok    $label: public $got_public, grade $c"
  rm -rf "${temp:?}/$label"
}

check stub "" 0 2
check solution "$root/secret/solution.patch" $public_total $grade_total
alts=("$root"/secret/alt-fixes/*.patch)
if (( ${#alts[@]} < 2 )); then echo "FAIL need two alternatives"; fail=1; fi
for patch in "${alts[@]}"; do check "alt-$(basename "$patch")" "$patch" $public_total $grade_total; done
invalid_grade() { # patch name -> expected grade passes (public is always full)
  case $1 in
    01-reported-only.patch) echo 6 ;;
    02-reported-and-medium.patch) echo 12 ;;
    03-all-but-expert.patch) echo 18 ;;
    04-count-saturating.patch) echo 26 ;;
    05-agenda-next-tick.patch) echo 27 ;;
    06-agenda-no-jump.patch) echo 27 ;;
    07-equality-first-slot.patch) echo 27 ;;
    08-equality-first-slot-and-period.patch) echo 26 ;;
    09-span-len-subtract.patch) echo 27 ;;
    10-duration-max-bound.patch) echo 27 ;;
    11-blocker-first-overlap.patch) echo 27 ;;
    12-count-gap-max.patch) echo 27 ;;
    13-hash-phase.patch) echo 27 ;;
  esac
}
known_invalid=13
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
check injected-test-file "$injected" 0 2

# Each defect fix alone: the guards and that defect's own two tests pass, nothing else.
guards="duration_lowest_tick span_len_full_line"
own() { # defect patch name -> its two hidden tests
  case $1 in
    01-*) echo "count_slot_started_before_window count_window_with_negative_anchor" ;;
    02-*) echo "duration_last_part_without_unit duration_negative_without_unit" ;;
    03-*) echo "parse_width_equal_to_period series_width_equal_to_period" ;;
    04-*) echo "duration_repeated_later_unit duration_repeated_unit" ;;
    05-*) echo "agenda_with_unsorted_blackouts cancelled_with_unsorted_blackouts" ;;
    06-*) echo "busy_window_across_anchor busy_window_before_anchor" ;;
    07-*) echo "count_near_max rota_count_near_min" ;;
    08-*) echo "duration_plus_sign duration_sign_inside" ;;
    09-*) echo "rota_count_one_tick_gap rota_count_two_blackouts_in_one_slot" ;;
    10-*) echo "agenda_long_blackout agenda_narrow_slots_before_blackout" ;;
    11-*) echo "equal_series_with_huge_periods equal_single_slot_series" ;;
    12-*) echo "black_out_across_two_blackouts count_after_black_out" ;;
    13-*) echo "hash_equal_series hash_single_slot_series" ;;
  esac
}
fixes=("$root"/secret/defect-fixes/*.patch)
if (( ${#fixes[@]} != 13 )); then echo "FAIL want 13 defect fixes"; fail=1; fi
for patch in "${fixes[@]}"; do
  name=$(basename "$patch") pub=0
  case $name in 01-*|02-*) pub=1 ;; esac
  want=$(printf '%s\n' $guards $(own "$name") | sort | tr '\n' ' ')
  check "defect-$name" "$patch" $pub 4 "$want"
done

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
if (( fail )); then echo "rust-005: FAILED"; exit 1; fi
echo "rust-005: all checks passed"
