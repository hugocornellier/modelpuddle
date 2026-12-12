#!/usr/bin/env bash
# verify.sh <c|rust|ruby>: maintainer check of a kind's smoke fixture, never bundled.
# Put the kind's runtime first on PATH (the bin directory `puddle challenge setup`
# prints, or the base image's toolchain). Checks exact counts for the stub, the
# reference fix and the wrong fix through scripts/run-tests.sh, then runs the
# server grading script with /work mapped to a temporary copy (no Docker needed).
set -euo pipefail
kind=${1:-}
case "$kind" in c|rust|ruby) ;; *) echo "usage: $0 <c|rust|ruby>" >&2; exit 2 ;; esac
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
fixture="$here/$kind-000"
grader="$here/../../server/${kind}_grader.go"
temp=$(mktemp -d)
trap 'rm -rf "$temp"' EXIT
fail=0

counts() { # report.json -> "passed/total"
  local passed total
  passed=$(grep -o '"numPassedTests":[0-9]*' "$1" | head -1 | cut -d: -f2)
  total=$(grep -o '"numTotalTests":[0-9]*' "$1" | head -1 | cut -d: -f2)
  echo "${passed:-?}/${total:-?}"
}
check() { # label got want
  if [[ "$2" == "$3" ]]; then echo "ok   $1: $2"; else echo "FAIL $1: $2, want $3"; fail=1; fi
}
workspace() { # name patch-or-empty
  cp -R "$fixture/repo" "$temp/$1"
  if [[ -n "$2" ]]; then (cd "$temp/$1" && patch -s -p1 --fuzz=0 --batch <"$2"); fi
}

invalid=$(ls "$fixture"/secret/invalid-fixes/*.patch | sort | head -1)
workspace stub ""
workspace solution "$fixture/secret/solution.patch"
workspace invalid "$invalid"
for run in stub:1/2:1/3 solution:2/2:3/3 invalid:2/2:2/3; do
  IFS=: read -r name want_public want_grade <<<"$run"
  for mode in public grade; do
    want=$want_public; [[ $mode == grade ]] && want=$want_grade
    status=0
    VITEST_JSON_OUTPUT="$temp/$name-$mode.json" bash "$fixture/scripts/run-tests.sh" "$mode" "$temp/$name" >"$temp/$name-$mode.log" 2>&1 || status=$?
    if (( status > 1 )); then echo "FAIL $name $mode: wrapper exit $status"; sed -n '1,20p' "$temp/$name-$mode.log"; fail=1; continue; fi
    check "$name $mode" "$(counts "$temp/$name-$mode.json")" "$want"
  done
done

# The grading script, exactly as embedded in the server, with /work moved to a temp copy.
script=$(sed -n "/^const ${kind}GradingScript = \`/,/\`\$/p" "$grader" | sed '1s/^const [A-Za-z]* = `//; $s/`$//')
for run in solution:2/2:3/3 invalid:2/2:2/3; do
  IFS=: read -r name want_public want_grade <<<"$run"
  work="$temp/grade-$name/work" input="$temp/grade-$name/input"
  mkdir -p "$work" "$input/public" "$input/grade"
  (cd "$fixture" && tar -cf - challenge.yaml description.md scripts/run-tests.sh repo tests/public) | tar -C "$work" -xf -
  cp -R "$fixture/tests/public/." "$input/public/"
  cp -R "$fixture/secret/tests/grade/." "$input/grade/"
  if [[ $name == solution ]]; then cp "$fixture/secret/solution.patch" "$input/final.patch"; else cp "$invalid" "$input/final.patch"; fi
  status=0
  (cd "$work/repo" && sh -c "${script//\/work/$work}" grader "$input") >"$temp/grade-$name.json" 2>"$temp/grade-$name.log" || status=$?
  if (( status != 0 )); then echo "FAIL grading $name: exit $status"; tail -20 "$temp/grade-$name.log"; fail=1; continue; fi
  result=$(cat "$temp/grade-$name.json")
  printf '%s\n' "${result%%,\"hidden\":*}" >"$temp/grade-$name-public.json"
  printf '%s\n' "${result#*,\"hidden\":}" >"$temp/grade-$name-hidden.json"
  check "grading $name public" "$(counts "$temp/grade-$name-public.json")" "$want_public"
  check "grading $name hidden" "$(counts "$temp/grade-$name-hidden.json")" "$want_grade"
done
if (( fail )); then echo "$kind smoke: FAILED"; exit 1; fi
echo "$kind smoke: all checks passed"
