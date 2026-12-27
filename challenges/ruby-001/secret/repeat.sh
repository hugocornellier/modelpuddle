#!/usr/bin/env bash
# Gate 4: both suites on the reference fix, N times in a row (default 20),
# through scripts/run-tests.sh. Stops at the first run that is not all green.
#   RUBY_BIN=/abs/ruby/bin bash secret/repeat.sh [N]
set -euo pipefail
if [[ -n "${RUBY_BIN:-}" ]]; then export PATH="$RUBY_BIN:$PATH"; fi
ROOT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
runs=${1:-20}
temp=$(mktemp -d)
trap 'rm -rf "$temp"' EXIT
cp -R "$ROOT_DIR/repo" "$temp/work"
(cd "$temp/work" && patch -s -p1 --fuzz=0 --batch <"$ROOT_DIR/secret/solution.patch")
for ((i = 1; i <= runs; i++)); do
  line="run $i:"
  for mode in public grade; do
    if ! VITEST_JSON_OUTPUT="$temp/$mode.json" bash "$ROOT_DIR/scripts/run-tests.sh" "$mode" "$temp/work" >"$temp/$mode.log" 2>&1; then
      echo "$line $mode FAILED"; cat "$temp/$mode.log"; exit 1
    fi
    line="$line $mode $(ruby -rjson -e 'r = JSON.parse(File.read(ARGV[0])); print "#{r["numPassedTests"]}/#{r["numTotalTests"]}"' "$temp/$mode.json")"
  done
  echo "$line"
done
echo "ruby-001: $runs of $runs runs green"
