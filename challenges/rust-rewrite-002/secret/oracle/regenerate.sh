#!/usr/bin/env bash
# Maintainer only (macOS or Linux, clang++ and python3).
# Usage: regenerate.sh <simc-dir> <scratch-dir> [--write]
# <simc-dir> holds the unmodified SimulationCraft files engine/config.hpp and
# engine/util/{rng.hpp,rng.cpp,timespan.hpp} of the commit in NOTICE.md.
# 1. Builds the oracle on the ORIGINAL files and on the cut down copy in
#    repo/cpp, and checks that both print the same values.
# 2. On a Mac with Rosetta, does the same for x86-64.
# 3. Moves every log and exp result by +4 and -4 ulp and checks that integers
#    stay the same and floats stay within the tests' tolerance.
# 4. Checks that the values in the test files are the oracle's values, or
#    writes them there with --write.
# -ffp-contract=off matters: clang on arm64 otherwise joins a * b + c into one
# fused operation, which x86-64 builds and Rust do not do.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
root=$(cd "$here/../.." && pwd)
simc=$(cd "$1" && pwd) out=$2 mode=${3:-check}
mkdir -p "$out"
(cd "$simc" && shasum -a 256 -c "$here/SHA256SUMS")
flags=(-std=c++17 -O2 -DNDEBUG -ffp-contract=off)
original() { # output extra-flags...
  local o=$1; shift
  nice -n 19 clang++ "${flags[@]}" "$@" -I"$here/shim" -I"$simc/engine" '-DRNG_HEADER="util/rng.hpp"' \
    "$here/oracle.cpp" "$simc/engine/util/rng.cpp" -o "$out/$o"
}
trimmed() {
  local o=$1; shift
  nice -n 19 clang++ "${flags[@]}" "$@" -I"$root/repo/cpp" '-DRNG_HEADER="rng.hpp"' \
    "$here/oracle.cpp" "$root/repo/cpp/rng.cpp" -o "$out/$o"
}
values() { for s in engine uniform normal timespan public; do echo "// $s"; "$out/$1" "$s"; done >"$out/$1.txt"; }
same() { cmp "$out/$1.txt" "$out/$2.txt"; echo "ok    $1 = $2"; }
original original; values original
trimmed trimmed; values trimmed; same original trimmed
if [[ $(uname -sm) == "Darwin arm64" ]] && arch -x86_64 /usr/bin/true 2>/dev/null; then
  original original-x86 -arch x86_64; values original-x86
  trimmed trimmed-x86 -arch x86_64; values trimmed-x86; same original-x86 trimmed-x86
  python3 -I "$here/compare.py" "$out/original.txt" "$out/original-x86.txt"
fi
for ulps in 4 -4; do
  original "moved$ulps" "-DULPS=$ulps" -include "$here/perturb.hpp"; values "moved$ulps"
  python3 -I "$here/compare.py" "$out/original.txt" "$out/moved$ulps.txt"
done
python3 -I "$here/splice.py" "$out/original.txt" "$root" "$mode"
