#!/bin/bash
# Run the layman protocol on each model in turn, waiting for its download first.
#   CHALLENGE=<dir> PUDDLE_BIN=<puddle> [NAME_PREFIX=x] queue.sh <model> [<model> ...]
# Each model is warmed (loaded once, retried after a load timeout) so a cold load from the
# USB drive cannot fail turn 1, then run with layman.sh, then unloaded.
set -uo pipefail
SP=${PUDDLE_EXP:-$HOME/.puddle-experiments}
HERE=$(CDPATH= cd "$(dirname "$0")" && pwd)
API=http://127.0.0.1:11434

have() { curl -s "$API/api/tags" | python3 -c "import json,sys; n=sys.argv[1]; m=json.load(sys.stdin)['models']; sys.exit(0 if any(x['name']==n or x['name']==n+':latest' for x in m) else 1)" "$1"; }

mkdir -p "$SP/logs"
for model in "$@"; do
  name="${NAME_PREFIX:-l}-$(echo "$model" | tr ':./' '---')"
  echo "== $model: waiting for download $(date +%H:%M:%S)"
  until have "$model"; do sleep 30; done
  for attempt in 1 2 3; do
    out=$(curl -s --max-time 900 "$API/api/generate" -d "{\"model\":\"$model\",\"prompt\":\"\",\"keep_alive\":\"10m\"}")
    echo "$out" | grep -q '"error"' || break
    echo "   warm attempt $attempt: $(echo "$out" | head -c 200)"
  done
  echo "== $model: running layman protocol $(date +%H:%M:%S)"
  "$HERE/layman.sh" "$name" "$model" > "$SP/logs/$name.txt" 2>&1

  echo "   exit $?"
  grep -E "^turn|^follow-up|ABORTED|functions match|^(done|cap_hit|abandoned) \|" "$SP/logs/$name.txt" | sed 's/^/   /'
  curl -s "$API/api/generate" -d "{\"model\":\"$model\",\"keep_alive\":0}" > /dev/null
done
echo "== queue finished $(date +%H:%M:%S)"
