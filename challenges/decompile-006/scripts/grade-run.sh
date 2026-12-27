#!/usr/bin/env bash
# Grade a finished puddle run: apply its final.patch to a fresh copy of repo/ and run both sets.
set -euo pipefail
SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
ROOT_DIR=$(cd "$SCRIPT_DIR/.." && pwd)
RUN_DIR=${1:?usage: grade-run.sh <puddle run dir>}
TEMP_DIR=$(mktemp -d); trap 'rm -rf "$TEMP_DIR"' EXIT
cp -R "$ROOT_DIR/repo/." "$TEMP_DIR/"
if [[ -s "$RUN_DIR/final.patch" ]]; then (cd "$TEMP_DIR" && patch -p1 -s --fuzz=0 < "$RUN_DIR/final.patch"); else echo "empty or missing final.patch: grading the untouched stub"; fi
"$SCRIPT_DIR/run-tests.sh" public "$TEMP_DIR" || true
"$SCRIPT_DIR/run-tests.sh" grade "$TEMP_DIR" || true
