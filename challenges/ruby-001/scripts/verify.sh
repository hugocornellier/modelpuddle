#!/usr/bin/env bash
# Maintainer only, never bundled. RUBY_BIN is the CLI-managed Ruby 4.0.9 bin
# directory (puddle challenge setup prints it), or the base image's toolchain.
#
# 1. Every patch applies to a fresh copy of repo/ with patch -p1 --fuzz=0 --batch
#    and touches only src/.
# 2. Through scripts/run-tests.sh: exact passed/total counts for the stub, the
#    reference fix, every alt fix and every invalid fix, a consistent summary, a
#    failure message on every failed row, and the wrapper's exit status.
# 3. The server's ruby grading script, exactly as embedded in
#    server/ruby_grader.go, run with /work mapped to a temporary copy (no Docker),
#    for the reference fix and every alt and invalid fix, with the same counts.
set -euo pipefail
if [[ -n "${RUBY_BIN:-}" ]]; then export PATH="$RUBY_BIN:$PATH"; fi
if [[ "$(ruby -e 'print RUBY_VERSION' 2>/dev/null)" != "4.0.9" ]]; then
  echo "Environment error: set RUBY_BIN to the pinned CLI Ruby 4.0.9 bin directory." >&2
  exit 2
fi
ROOT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
GRADER="$ROOT_DIR/../../server/ruby_grader.go"
temp=$(mktemp -d)
trap 'rm -rf "$temp"' EXIT
fail=0
PUBLIC_TOTAL=8
GRADE_TOTAL=20

# label -> "public-passed grade-passed"; every patch must be listed (bash 3.2, no maps).
DECLARED=10
want_for() {
  case $1 in
    stub) echo "7 14" ;;
    solution) echo "8 20" ;;
    alt-01-byte-at-a-time-ending) echo "8 20" ;;
    alt-02-hold-ending-bytes) echo "8 20" ;;
    alt-03-decode-from-the-start) echo "8 20" ;;
    invalid-01-check-carried-bytes-only) echo "8 17" ;;
    invalid-02-ending-offset-from-start) echo "8 11" ;;
    invalid-03-collect-whole-body-first) echo "8 16" ;;
    invalid-04-check-only-complete-endings) echo "8 17" ;;
    invalid-05-check-final-lf-only) echo "8 16" ;;
  esac
}

# report.json mode passed total -> prints problems, empty when the report is right
check_report() {
  ruby -rjson -e '
    path, mode, want_passed, want_total = ARGV
    want_passed = Integer(want_passed); want_total = Integer(want_total)
    r = JSON.parse(File.read(path))
    rows = r["testResults"].flat_map do |suite|
      puts "suite name #{suite["name"]}" unless suite["name"] == mode
      suite["assertionResults"]
    end
    passed = rows.count { |row| row["status"] == "passed" }
    rows.each do |row|
      puts "row without a name" if row["fullName"].to_s.empty?
      next if row["status"] == "passed"
      puts "bad row #{row["fullName"]}" unless row["status"] == "failed" && !row["failureMessages"].empty?
    end
    puts "counts #{passed}/#{rows.size}, want #{want_passed}/#{want_total}" unless passed == want_passed && rows.size == want_total
    ok = r["numTotalTests"] == rows.size && r["numPassedTests"] == passed &&
         r["numFailedTests"] == rows.size - passed && r["numPendingTests"] == 0 && r["success"] == (passed == rows.size)
    puts "summary mismatch" unless ok
  ' "$@"
}

result() { # label problems
  if [[ -z "$2" ]]; then echo "ok    $1"; else echo "FAIL  $1: $2"; fail=1; fi
}

workspace() { # name patch-or-empty
  cp -R "$ROOT_DIR/repo" "$temp/$1"
  if [[ -n "$2" ]]; then
    local touched
    touched=$(grep -E '^(\+\+\+|---) ' "$2" | awk '{print $2}' | grep -v '^/dev/null$' | sed 's#^[ab]/##' | grep -v '^src/' || true)
    if [[ -n "$touched" ]]; then result "$1 patch" "touches files outside src/: $touched"; fi
    (cd "$temp/$1" && patch -s -p1 --fuzz=0 --batch <"$2")
  fi
}

run_label() { # label patch-or-empty
  local label=$1 want_public want_grade line=""
  read -r want_public want_grade <<<"$(want_for "$label")"
  workspace "$label" "$2"
  for mode in public grade; do
    local want=$want_public total=$PUBLIC_TOTAL status=0
    if [[ $mode == grade ]]; then want=$want_grade total=$GRADE_TOTAL; fi
    VITEST_JSON_OUTPUT="$temp/$label-$mode.json" bash "$ROOT_DIR/scripts/run-tests.sh" "$mode" "$temp/$label" \
      >"$temp/$label-$mode.log" 2>&1 || status=$?
    local want_exit=1
    if [[ $want == "$total" ]]; then want_exit=0; fi
    if [[ $status != "$want_exit" ]]; then
      result "$label $mode" "wrapper exit $status, want $want_exit"; sed -n '1,20p' "$temp/$label-$mode.log"; continue
    fi
    result "$label $mode $want/$total" "$(check_report "$temp/$label-$mode.json" "$mode" "$want" "$total")"
  done
}

# Parallel arrays: LABELS[i] is checked with PATCHES[i] ("" for the stub).
LABELS=(stub solution)
PATCHES=("" "$ROOT_DIR/secret/solution.patch")
for patch in "$ROOT_DIR"/secret/alt-fixes/*.patch; do
  LABELS+=("alt-$(basename "$patch" .patch)"); PATCHES+=("$patch")
done
for patch in "$ROOT_DIR"/secret/invalid-fixes/*.patch; do
  LABELS+=("invalid-$(basename "$patch" .patch)"); PATCHES+=("$patch")
done
alts=0 invalids=0
for i in "${!LABELS[@]}"; do
  label=${LABELS[$i]}
  if [[ -z "$(want_for "$label")" ]]; then result "$label" "no expected counts declared"; continue; fi
  case $label in alt-*) alts=$((alts + 1)) ;; invalid-*) invalids=$((invalids + 1)) ;; esac
  run_label "$label" "${PATCHES[$i]}"
done
if (( ${#LABELS[@]} != DECLARED )); then result "patch set" "${#LABELS[@]} patches found, $DECLARED declared"; fi
if (( alts < 2 || invalids < 3 )); then result "patch set" "need 2 alt fixes and 3 invalid fixes"; fi

# The grading script, exactly as embedded in the server, with /work moved to a temp copy.
script=$(sed -n '/^const rubyGradingScript = `/,/`$/p' "$GRADER" | sed '1s/^const [A-Za-z]* = `//; $s/`$//')
if [[ -z "$script" ]]; then result "grading script" "not found in $GRADER"; script=false; fi
for i in "${!LABELS[@]}"; do
  label=${LABELS[$i]}
  [[ $label == stub || -z "$(want_for "$label")" ]] && continue
  read -r want_public want_grade <<<"$(want_for "$label")"
  work="$temp/grade-$label/work" input="$temp/grade-$label/input"
  mkdir -p "$work" "$input/public" "$input/grade"
  (cd "$ROOT_DIR" && tar -cf - challenge.yaml description.md scripts/run-tests.sh repo tests/public) | tar -C "$work" -xf -
  cp -R "$ROOT_DIR/tests/public/." "$input/public/"
  cp -R "$ROOT_DIR/secret/tests/grade/." "$input/grade/"
  cp "${PATCHES[$i]}" "$input/final.patch"
  status=0
  (cd "$work/repo" && sh -c "${script//\/work/$work}" grader "$input") >"$temp/grade-$label.json" 2>"$temp/grade-$label.log" || status=$?
  if (( status != 0 )); then result "grading $label" "exit $status"; tail -20 "$temp/grade-$label.log"; continue; fi
  ruby -rjson -e 'r = JSON.parse(File.read(ARGV[0])); File.write(ARGV[1], JSON.generate(r["public"])); File.write(ARGV[2], JSON.generate(r["hidden"]))' \
    "$temp/grade-$label.json" "$temp/grade-$label-public.json" "$temp/grade-$label-hidden.json"
  result "grading $label public $want_public/$PUBLIC_TOTAL" "$(check_report "$temp/grade-$label-public.json" public "$want_public" "$PUBLIC_TOTAL")"
  result "grading $label hidden $want_grade/$GRADE_TOTAL" "$(check_report "$temp/grade-$label-hidden.json" grade "$want_grade" "$GRADE_TOTAL")"
done

if (( fail )); then echo "ruby-001: FAILED"; exit 1; fi
echo "ruby-001: all checks passed"
