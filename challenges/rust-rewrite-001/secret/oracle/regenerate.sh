#!/usr/bin/env bash
# Maintainer only. Rebuilds the expected values at the end of secret/tests/grade/grade.rs from the original
# C++. Usage: regenerate.sh <simc-files> <build-folder> [--check]
#   <simc-files>    a folder made by fetch.sh
#   <build-folder>  an existing scratch folder for the program and its output
#   --check         only compare with grade.rs; exits 1 when they differ
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
[[ $# -ge 2 && -f "$1/engine/util/timespan.hpp" && -d "$2" && ( $# == 2 || "$3" == --check ) ]] || { sed -n '2,7p' "$0" >&2; exit 2; }
src=$1 out=$2 grade="$here/../tests/grade/grade.rs"
for f in timespan.hpp timespan.cpp; do cmp "$src/engine/util/$f" "$here/../../repo/cpp/$f"; done
# The asserts of timespan_t stay on, and signed overflow or an out-of-range cast stops the program.
"${CXX:-clang++}" -std=c++17 -O0 -ffp-contract=off -fsanitize=undefined,float-cast-overflow \
  -fno-sanitize=float-divide-by-zero -fno-sanitize-recover=all \
  -I "$src/engine" -isystem "$src/engine/lib" -o "$out/oracle" \
  "$here/oracle.cpp" "$src/engine/util/timespan.cpp" "$src/engine/lib/fmt/format.cpp"
"$out/oracle" >"$out/tables.rs"
mark='// ---- Expected values printed by secret/oracle/oracle.cpp. Do not edit: run secret/oracle/regenerate.sh. ----'
grep -qxF "$mark" "$grade"
{ sed "/^\/\/ ---- Expected values/q" "$grade"; cat "$out/tables.rs"; } >"$out/grade.rs"
if [[ "${3:-}" == --check ]]; then cmp "$out/grade.rs" "$grade"; echo "grade.rs matches the original C++"; else cp "$out/grade.rs" "$grade"; echo "grade.rs written"; fi
