#!/usr/bin/env bash
# Decompile challenge test runner, puddle contract: run-tests.sh <public|grade> [repo_dir]
# With VITEST_JSON_OUTPUT set (puddle's run_tests), writes a Vitest-style JSON report there;
# otherwise prints a summary. Exit 2 means the environment is missing something.
# Needs python3 with the unicorn module (puddle sets one up) and a C++ compiler.
set -euo pipefail
SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
ROOT_DIR=$(cd "$SCRIPT_DIR/.." && pwd)
PY=${PPC_PYTHON:-python3}
if ! command -v c++ >/dev/null 2>&1 && ! command -v g++ >/dev/null 2>&1 && ! command -v clang++ >/dev/null 2>&1; then
  echo "A C++ compiler is required (c++, g++ or clang++)." >&2
  exit 2
fi
if ! "$PY" -I -c "import unicorn" >/dev/null 2>&1; then
  echo "python3 with the unicorn module is required (set PPC_PYTHON to one that has it)." >&2
  exit 2
fi
if [[ $# -lt 1 || $# -gt 2 ]]; then
  echo "Usage: $0 <public|grade> [repo_dir]" >&2
  exit 2
fi
case "$1" in
  public|grade) ;;
  *) echo "Unknown test set '$1'; expected public or grade." >&2; exit 2 ;;
esac
REPO_INPUT=${2:-"$ROOT_DIR/repo"}
[[ -d "$REPO_INPUT" ]] || { echo "Repository directory does not exist." >&2; exit 2; }
exec "$PY" -I "$ROOT_DIR/runner/puddle_report.py" "$1" "$REPO_INPUT" "${VITEST_JSON_OUTPUT:--}"
