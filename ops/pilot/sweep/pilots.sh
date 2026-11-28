#!/bin/zsh
# pilots.sh: the sweep driver's pilot slot (Bench v2 PLAN gate 6). Called by driver.sh at a model
# boundary: after a model's bench and uploads, before `ollama rm`. Runs every line of
# bench-v2/pilots/PENDING.txt ("<challenge-id> <model-tag>") whose model is installed in the
# sweep's engine, one at a time, through scripts/pilot.sh (local pilot server, own PUDDLE_HOME,
# never production). A done line is removed from PENDING.txt; a failed one is commented out with
# the reason, for the lead to look at. Both are noted in STATUS.txt. The STOP file ends the slot
# before the next line.
set -u
M=/Users/hugocornellier/modelpuddle-local/scratch-bench/models
PENDING=/Users/hugocornellier/modelpuddle-local/bench-v2/pilots/PENDING.txt
PILOT=${PILOT:-/Users/hugocornellier/modelpuddle-local/scratch-bench/pilot}
URL=${PILOT_OLLAMA_URL:-http://127.0.0.1:11500}
export PATH="/usr/bin:/bin:/usr/sbin:/sbin"
note() { echo "[pilots $(date '+%Y-%m-%d %H:%M:%S')] $*"; echo "$(date '+%Y-%m-%d %H:%M:%S') $*" >> $M/STATUS.txt; }
pending() { grep -v '^ *#' $PENDING 2>/dev/null | awk 'NF == 2 {print $1, $2}'; }
# Rewrite PENDING.txt without the line "$1 $2", or with it commented out as "# $3".
settle() {
	/usr/bin/python3 -I - $PENDING "$1 $2" "${3:-}" <<'EOF'
import os, sys
path, line, comment = sys.argv[1:]
out, done = [], False
for l in open(path):
    if not done and " ".join(l.split()) == line:
        done = True
        if comment:
            out.append("# " + comment + "\n")
        continue
    out.append(l)
open(path + ".tmp", "w").writelines(out)
os.replace(path + ".tmp", path)
EOF
}

[[ -n $(pending) ]] || exit 0
tags=$($PILOT/bin/hardlimit 20 curl -m 10 -fsS $URL/api/tags | /usr/bin/python3 -I -c 'import json,sys; print("\n".join(m["name"] for m in json.load(sys.stdin)["models"]))') || { note "pilots: engine at $URL not answering; slot skipped"; exit 0; }
pending | while read id tag; do
	[[ -f $M/STOP ]] && { note "pilots: STOP file present; slot ended"; break; }
	lt=$tag; [[ $lt != *:* ]] && lt=$lt:latest
	grep -qx -- "$lt" <<< "$tags" || continue
	note "pilot $id $tag: start"
	# pilot.sh has its own limits (bench 2 h, grading 15 min); this one is the backstop.
	$PILOT/bin/hardlimit ${PILOT_LINE_LIMIT:-9600} /bin/zsh $M/scripts/pilot.sh $id $tag < /dev/null
	rc=$?
	res=$(grep -o "results: .*" $PILOT/logs/pilot-$id-${tag//[:\/]/_}.log 2>/dev/null | tail -1)
	if (( rc == 0 )); then
		settle $id $tag
		note "pilot $id $tag: done, ${res#results: } (bench-v2/pilots/RESULTS.md); removed from PENDING.txt"
	else
		settle $id $tag "FAILED $(date '+%Y-%m-%d %H:%M') exit $rc: $id $tag (${res:-no results}; log scratch-bench/pilot/logs/pilot-$id-${tag//[:\/]/_}.log)"
		note "pilot $id $tag: FAILED exit $rc (${res:-no results}); commented out in PENDING.txt"
	fi
done
exit 0
