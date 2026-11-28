#!/bin/zsh
# pilot.sh CHALLENGE MODEL: one Bench v2 pilot (PLAN gate 6). Runs the draft CHALLENGE, as loaded
# on the local pilot server (ops/pilot/pilot-server.sh, http://127.0.0.1:18080), with MODEL:
#   puddle bench --preset minimal --challenges CHALLENGE --runs 3 --order runs-first --resume --submit
#     --no-download --max-wait 30m --server http://127.0.0.1:18080 --models MODEL --ollama-url URL
# using bin/puddle-current, waits for the pilot grader to grade the 3 uploads with the hidden suite,
# and appends one line to bench-v2/pilots/RESULTS.md (solved per seed, end reasons, run ids).
#
# Never production:
# - PUDDLE_HOME is the pilot's own ($PILOT/home), so the sweep's `submit --all-unsubmitted` (which
#   reads ~/.puddle/bench) never sees these runs, and this script never sees the sweep's.
# - --server is the pilot server; PUDDLE_SERVER and PUDDLE_CHALLENGES are unset. The CLI keeps one
#   keychain token per server origin, so only the pilot token (pilot-server.sh token) is sent.
# - puddle runs under sandbox-exec with outbound network allowed to loopback only: a request to
#   modelpuddle.com (or anywhere else) fails instead of leaving the machine.
# - --no-download: a missing model is an error, never a pull.
#
# Env: PILOT_OLLAMA_URL (default the sweep's engine, http://127.0.0.1:11500), PILOT_LIMIT (hard
# limit in seconds for the bench, default 7200), PILOT_GRADE_WAIT (seconds to wait for grading,
# default 900), PILOT_RESULTS (default bench-v2/pilots/RESULTS.md), PILOT (pilot state dir),
# PILOT_HOME (default $PILOT/home; the e2e test uses its own), PILOT_MAX_WAIT (quiet-machine gate,
# default 30m like the sweep).
# Exit 0 when the 3 runs are uploaded and graded; 1 otherwise (details in the log).
set -u
[[ $# == 2 ]] || { echo "usage: pilot.sh CHALLENGE MODEL" >&2; exit 2; }
ID=$1 TAG=$2
M=/Users/hugocornellier/modelpuddle-local/scratch-bench/models
PILOT=${PILOT:-/Users/hugocornellier/modelpuddle-local/scratch-bench/pilot}
SERVER=http://127.0.0.1:18080
URL=${PILOT_OLLAMA_URL:-http://127.0.0.1:11500}
OUT=${PILOT_RESULTS:-/Users/hugocornellier/modelpuddle-local/bench-v2/pilots/RESULTS.md}
HL=$PILOT/bin/hardlimit
DB=$PILOT/data/modelpuddle.sqlite
LOG=$PILOT/logs/pilot-$ID-${TAG//[:\/]/_}.log
export PATH="/usr/bin:/bin:/usr/sbin:/sbin"
unset PUDDLE_SERVER PUDDLE_CHALLENGES
for v in ${(k)parameters[(I)OLLAMA_*]}; do unset $v; done
export PUDDLE_HOME=${PILOT_HOME:-$PILOT/home} GOMAXPROCS=4
mkdir -p ${OUT:h} $PILOT/logs $PUDDLE_HOME
say() { echo "[pilot $(date '+%Y-%m-%d %H:%M:%S')] $*" | tee -a $LOG; }

case $URL in http://127.0.0.1:*|http://localhost:*) ;; *) echo "pilot.sh: the Ollama URL must be on loopback ($URL)" >&2; exit 2 ;; esac
$HL 180 $PILOT/bin/pilot-server.sh start >> $LOG 2>&1 || { say "pilot server did not start"; exit 1; }
HASH=$($PILOT/bin/pilot-server.sh hash $ID)
[[ -n $HASH ]] || { say "$ID is not loaded on the pilot server (pilot-server.sh load BRANCH $ID)"; exit 1; }
# The CLI's pinned runtimes, as APFS clones, so no run downloads a toolchain.
[[ -d $PUDDLE_HOME/runtimes ]] || cp -cR /Users/hugocornellier/.puddle/runtimes $PUDDLE_HOME/runtimes
cp $M/../bin/puddle-current $PILOT/bin/puddle-pilot
PSHA=$(shasum -a 256 $PILOT/bin/puddle-pilot | cut -c1-12)
# Outbound network: loopback only (no DNS either). /bin/ps is setuid, which a sandboxed process may
# not exec, and the CLI's quiet-machine check needs it: that one binary runs outside the sandbox.
cat > $PILOT/run/puddle.sb <<'EOF'
(version 1)
(allow default)
(deny network-outbound)
(allow network-outbound (remote ip "localhost:*"))
(allow process-exec (literal "/bin/ps") (with no-sandbox))
EOF

say "$ID ($HASH) with $TAG: bench start (puddle $PSHA, ollama $URL)"
$HL ${PILOT_LIMIT:-7200} nice -n 10 /usr/bin/sandbox-exec -f $PILOT/run/puddle.sb $PILOT/bin/puddle-pilot bench \
	--preset minimal --challenges $ID --runs 3 --order runs-first --resume --submit --no-download --max-wait ${PILOT_MAX_WAIT:-30m} \
	--server $SERVER --models $TAG --ollama-url $URL >> $LOG 2>&1
rc=$?
say "bench exit $rc"
# Uploads the bench could not make (server busy, queue full); still the pilot server only.
$HL 300 nice -n 10 /usr/bin/sandbox-exec -f $PILOT/run/puddle.sb $PILOT/bin/puddle-pilot submit --bench --all-unsubmitted --server $SERVER >> $LOG 2>&1

# This combination's latest run per seed, and its server run id.
rows() {
	/usr/bin/python3 -I - "$PUDDLE_HOME" "$ID" "$TAG" <<'EOF'
import json, os, sys
home, cid, tag = sys.argv[1:]
def read(p):
    try:
        return [json.loads(l) for l in open(p) if l.strip()]
    except FileNotFoundError:
        return []
latest = {}
for l in read(os.path.join(home, "bench", "summary.jsonl")):
    if l["challenge_id"] == cid and l["model"] == tag and l["preset"] == "minimal":
        latest[l["seed"]] = l
subs = {s["run_id"]: s for s in read(os.path.join(home, "bench", "submitted.jsonl")) if s["server"] == "http://127.0.0.1:18080"}
for seed in sorted(latest):
    l = latest[seed]
    s = subs.get(l["run_id"], {})
    print(seed, l["run_id"], s.get("remote_run_id", "-"), l["reason"], int(l["solved"]), l["passed"], l["total"], l.get("total_tokens", 0), sep="\t")
EOF
}
remote=($(rows | cut -f3 | grep -v '^-$'))
deadline=$(( $(date +%s) + ${PILOT_GRADE_WAIT:-900} ))
while (( ${#remote} )); do
	open=$(/usr/bin/sqlite3 $DB "SELECT count(*) FROM runs WHERE id IN ('${(j:',':)remote}') AND status IN ('queued','grading')")
	(( open == 0 )) && break
	(( $(date +%s) > deadline )) && { say "$open of ${#remote} uploads still not graded after ${PILOT_GRADE_WAIT:-900}s"; break; }
	sleep 10
done

# One results line: per seed the server's verdict (hidden suite), the end reason, the local public
# score, and the local and server run ids.
line=$(rows | while IFS=$'\t' read seed run rid reason solved passed total tokens; do
	v="not uploaded"
	if [[ $rid != - ]]; then
		v=$(/usr/bin/sqlite3 -separator ' ' $DB "SELECT status, 'hidden '||ifnull(hidden_passed,'?')||'/'||ifnull(hidden_total,'?'), ifnull(error_code,'') FROM runs WHERE id='$rid'")
	fi
	echo "s$seed **${v%% *}** (${${v#* }% }), $reason, public $passed/$total, ${tokens} tok, run $run = $rid"
done)
graded=$(/usr/bin/sqlite3 $DB "SELECT count(*) FROM runs WHERE id IN ('${(j:',':)remote}') AND status IN ('passed','failed')" 2>/dev/null)
solved=$(/usr/bin/sqlite3 $DB "SELECT count(*) FROM runs WHERE id IN ('${(j:',':)remote}') AND status='passed'" 2>/dev/null)
[[ -f $OUT ]] || cat > $OUT <<'EOF'
# Bench v2 pilots (auto-appended by scripts/pilot.sh)

Each line: a draft challenge on the local pilot server, 3 seeds of one model, graded there with
the full hidden suite. **passed** / **failed** is the pilot grader's verdict; the end reason and
the public score are the CLI's. Run ids: local (pilot PUDDLE_HOME) = pilot server.

| finished | challenge (content) | model | solved | seeds | bench |
|---|---|---|---|---|---|
EOF
echo "| $(date '+%Y-%m-%d %H:%M') | $ID ($HASH[1,12]) | $TAG | $solved/3 | ${(j: <br> :)${(f)line}} | exit $rc, puddle $PSHA, ollama $URL |" >> $OUT
say "results: $solved/3 passed, $graded/3 graded; appended to $OUT"
(( rc == 0 && graded == 3 ))
