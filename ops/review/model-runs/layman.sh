#!/bin/bash
# Layman protocol, generic: one task prompt, then the same plain follow-up while tests still
# fail (at most 5), then /done and grading with the challenge's own scripts.
#   CHALLENGE=<dir> PUDDLE_BIN=<puddle> [TASK=...] [PUDDLE_EXTRA_ARGS=--no-think] layman.sh <session-name> <model>
set -uo pipefail
SP=${PUDDLE_EXP:-$HOME/.puddle-experiments}
HERE=$(CDPATH= cd "$(dirname "$0")" && pwd)
S=$HERE/steer.sh
NAME=$1
MODEL=$2
D=$SP/steer/$NAME
TASK=${TASK:-"Decompile the PowerPC code into C++ so that every test passes."}
FOLLOW="The tests are still failing. Please keep working until they all pass."
FOLLOWUPS=${FOLLOWUPS:-5}
WAIT=${WAIT:-1800}
export CHALLENGE PUDDLE_BIN

"$S" run "$NAME" "$MODEL" &
for ((i = 0; i < 120; i++)); do grep -q 'puddle> ' "$D/log" 2>/dev/null && break; sleep 1; done
echo "== $NAME ($MODEL) started $(date +%H:%M:%S)"
grep -m1 "^Context window" "$D/log" || true

all_pass() {   # true when the last reported tests are all passing
  local t
  t=$(grep -o 'tests [0-9]*/[0-9]*' "$D/log" | tail -1)
  t=${t#tests }
  [[ -n "$t" && "${t%/*}" == "${t#*/}" && "${t#*/}" != 0 ]]
}
summary() { echo "tests $(grep -o 'tests [0-9]*/[0-9]*' "$D/log" | tail -1 | cut -c7-) $(grep -o 'total [0-9]* tokens' "$D/log" | tail -1) $(grep -o 'context [0-9.K]* / [0-9.K]*' "$D/log" | tail -1)"; }

"$S" send "$NAME" "$TASK"
"$S" wait "$NAME" "$WAIT"
echo "turn 1: $(summary)"
if grep -qE 'Internal Server Error|timed out waiting for llama-server' "$D/log"; then
  echo "ABORTED: Ollama infrastructure error in turn 1 (not the model's fault); rerun"
  "$S" finish "$NAME" >/dev/null
  exit 3
fi
for ((k = 1; k <= FOLLOWUPS; k++)); do
  grep -qE '^trace: |\[session exited\]' "$D/log" && break
  all_pass && break
  "$S" send "$NAME" "$FOLLOW"
  "$S" wait "$NAME" "$WAIT"
  echo "follow-up $k: $(summary)"
done
"$S" finish "$NAME" >/dev/null
for ((i = 0; i < 30; i++)); do grep -q '\[session exited\]' "$D/log" && break; sleep 1; done
grep -E '^(done|cap_hit|abandoned) \||^context peak' "$D/log" | tail -2
grep -c "context window is full" "$D/log" | sed 's/^/window-full cuts: /'
grep -c "already made earlier in this run" "$D/log" | sed 's/^/repeated edits refused: /'
grep -c "^> " "$D/log" | sed 's/^/tool calls: /'
RUN=$("$S" rundir "$NAME")
echo "run: $RUN"
"$CHALLENGE/scripts/grade-run.sh" "$RUN"
echo "== $NAME finished $(date +%H:%M:%S)"
