#!/usr/bin/env bash
# Maintainer only. Builds the oracle programs into <out-dir>.
#   build.sh <out-dir>                 slice only
#   build.sh <out-dir> <original-dir>  also "original", from SimulationCraft's unedited
#                                      expressions.cpp and expressions.hpp in <original-dir>
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
cpp="$here/../../repo/cpp" out=$1
flags=(-std=c++17 -O1 -ffp-contract=off -Wall)
mkdir -p "$out"
nice -n 19 "${CXX:-clang++}" "${flags[@]}" -I"$cpp" "$here/driver.cpp" "$cpp/expressions.cpp" "$cpp/tokens.cpp" -o "$out/slice"
if [[ -n "${2:-}" ]]; then
  mkdir -p "$out/original-src/sim"
  cp "$2/expressions.cpp" "$2/expressions.hpp" "$out/original-src/sim/"
  nice -n 19 "${CXX:-clang++}" "${flags[@]}" -DORIGINAL -I"$out/original-src" -I"$here/original-stubs" \
    "$here/driver.cpp" "$out/original-src/sim/expressions.cpp" -o "$out/original"
fi
