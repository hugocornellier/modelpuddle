#!/usr/bin/env bash

set -euo pipefail

MISSING_COMMANDS=""
for required_command in awk cp dirname ln mkdir mktemp node rm tar; do
  if ! command -v "$required_command" >/dev/null 2>&1; then
    MISSING_COMMANDS="$MISSING_COMMANDS $required_command"
  fi
done
if [[ -n "$MISSING_COMMANDS" ]]; then
  echo "Missing required command(s):$MISSING_COMMANDS" >&2
  exit 2
fi

SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
ROOT_DIR=$(cd "$SCRIPT_DIR/.." && pwd)

PINNED_NODE=$(awk '$1 == "node_version:" { print $2; exit }' "$ROOT_DIR/challenge.yaml")
if [[ -z "$PINNED_NODE" ]]; then
  echo "Could not read node_version from $ROOT_DIR/challenge.yaml." >&2
  exit 2
fi
if ! ACTIVE_NODE=$(node --version 2>/dev/null); then
  echo "Node $PINNED_NODE is required, but node was not found on PATH." >&2
  exit 2
fi
ACTIVE_NODE=${ACTIVE_NODE#v}
if [[ "$ACTIVE_NODE" != "$PINNED_NODE" ]]; then
  echo "Node version mismatch: challenge requires $PINNED_NODE, but PATH provides $ACTIVE_NODE." >&2
  exit 2
fi

if [[ $# -lt 1 || $# -gt 2 ]]; then
  echo "Usage: $0 <public|grade> [repo_dir]" >&2
  exit 2
fi

case "$1" in
  public)
    TEST_DIR="$ROOT_DIR/tests/public"
    ;;
  grade)
    TEST_DIR="$ROOT_DIR/secret/tests/grade"
    ;;
  *)
    echo "Unknown test set '$1'; expected public or grade." >&2
    exit 2
    ;;
esac

REPO_INPUT=${2:-"$ROOT_DIR/repo"}
if [[ ! -d "$REPO_INPUT" ]]; then
  echo "Repository directory does not exist: $REPO_INPUT" >&2
  exit 2
fi
REPO_DIR=$(cd "$REPO_INPUT" && pwd)

NODE_MODULES="$ROOT_DIR/repo/node_modules"
if [[ ! -d "$NODE_MODULES" ]]; then
  echo "Dependencies are missing. Run 'npm install' in $ROOT_DIR/repo first." >&2
  exit 2
fi
if [[ ! -x "$NODE_MODULES/.bin/vitest" ]]; then
  echo "Vitest executable is missing: $NODE_MODULES/.bin/vitest" >&2
  exit 2
fi

TEMP_DIR=$(mktemp -d)
cleanup_temp() {
  local status=$?
  rm -rf "$TEMP_DIR"
  trap - EXIT
  exit "$status"
}
trap cleanup_temp EXIT

tar -C "$REPO_DIR" --exclude='./node_modules' -cf - . | tar -C "$TEMP_DIR" -xf -
ln -s "$NODE_MODULES" "$TEMP_DIR/node_modules"
mkdir "$TEMP_DIR/tests"
cp -R "$TEST_DIR/." "$TEMP_DIR/tests/"

VITEST_ARGS=(run --maxWorkers=1)
if [[ -n "${TEST_NAME_PATTERN:-}" ]]; then
  VITEST_ARGS+=(-t "$TEST_NAME_PATTERN")
fi
if [[ -n "${VITEST_JSON_OUTPUT:-}" ]]; then
  VITEST_ARGS+=(--reporter=json --outputFile="$VITEST_JSON_OUTPUT")
fi

cd "$TEMP_DIR"
./node_modules/.bin/vitest "${VITEST_ARGS[@]}"
