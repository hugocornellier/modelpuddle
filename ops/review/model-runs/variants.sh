#!/bin/bash
# Prompt and thinking variants of the layman protocol: for each model, warm it once, then run
# layman.sh with the terse prompt (d2t), the methodical prompt (d2m) and, for models that report
# the thinking capability, the default prompt with --no-think (d2n); then unload it. Both prompts
# are blind: they describe process only, never a function's logic.
#   CHALLENGE=<dir> PUDDLE_BIN=<puddle> [PPC_PYTHON=...] variants.sh <model> [<model> ...]
set -uo pipefail
SP=${PUDDLE_EXP:-$HOME/.puddle-experiments}
HERE=$(CDPATH= cd "$(dirname "$0")" && pwd)
API=http://127.0.0.1:11434
DEFAULT="Decompile the PowerPC code into C++ so that every test passes."
TERSE="Implement the stubs in src/meter.cpp from the listing so run_tests passes."
METHODICAL="Read NOTES.md first, then reference/listing.asm and reference/decompiled.c. Translate the functions in src/meter.cpp one at a time into portable C++17, checking the assembly against the Ghidra draft because the draft can be wrong. Run the tests after each function and fix any mismatch before moving to the next one."

thinks() { curl -s "$API/api/show" -d "{\"model\":\"$1\"}" | python3 -c 'import json,sys; sys.exit(0 if "thinking" in (json.load(sys.stdin).get("capabilities") or []) else 1)'; }
warm() {
  for attempt in 1 2 3; do
    out=$(curl -s --max-time 900 "$API/api/generate" -d "{\"model\":\"$1\",\"prompt\":\"\",\"keep_alive\":\"10m\"}")
    echo "$out" | grep -q '"error"' || return 0
    echo "   warm attempt $attempt: $(echo "$out" | head -c 200)"
  done
  return 1
}
run() {   # run <session-name> <model> <task> [extra puddle args]
  local name=$1 model=$2 task=$3 extra=${4:-}
  echo "== $name ($model) $(date +%H:%M:%S)"
  TASK=$task PUDDLE_EXTRA_ARGS=$extra "$HERE/layman.sh" "$name" "$model" > "$SP/logs/$name.txt" 2>&1
  echo "   exit $?"
  grep -E "^turn|^follow-up|ABORTED|functions match|^(done|cap_hit|abandoned) \|" "$SP/logs/$name.txt" | sed 's/^/   /'
}
mkdir -p "$SP/logs"
for model in "$@"; do
  slug=$(echo "$model" | tr ':./' '---')
  echo "== $model: warming $(date +%H:%M:%S)"
  warm "$model"
  run "d2t-$slug" "$model" "$TERSE"
  run "d2m-$slug" "$model" "$METHODICAL"
  if thinks "$model"; then run "d2n-$slug" "$model" "$DEFAULT" "--no-think"; fi
  curl -s "$API/api/generate" -d "{\"model\":\"$model\",\"keep_alive\":0}" > /dev/null
done
echo "== variants finished $(date +%H:%M:%S)"
