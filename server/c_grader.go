package main

// The image supplies gcc, make and the wrapper. Only suites from the read-only input
// are compiled; the wrapper replaces every workspace test before building.
const cGradingScript = `set -eu
input=$1
export TZ=UTC LC_ALL=C
if [ -s "$input/final.patch" ]; then patch -p1 --fuzz=0 --batch < "$input/final.patch" >/dev/null || exit 42; fi
cd /work
rm -rf tests/public secret/tests/grade
mkdir -p tests/public secret/tests/grade
cp -R "$input/public/." tests/public/
cp -R "$input/grade/." secret/tests/grade/
VITEST_JSON_OUTPUT=/work/public-report.json bash scripts/run-tests.sh public /work/repo >public-tests.log 2>&1 || true
VITEST_JSON_OUTPUT=/work/grade-report.json bash scripts/run-tests.sh grade /work/repo >grade-tests.log 2>&1 || true
printf '{"public":'
if [ -s public-report.json ]; then cat public-report.json; else printf 'null'; fi
printf ',"hidden":'
if [ -s grade-report.json ]; then cat grade-report.json; else printf 'null'; fi
printf '}\n'
printf '%s\n' '=== public c make test (first 200 lines) ===' >&2
sed -n '1,200p' public-tests.log | cut -b 1-500 >&2
printf '%s\n' '=== hidden c make test (first 200 lines) ===' >&2
sed -n '1,200p' grade-tests.log | cut -b 1-500 >&2`
