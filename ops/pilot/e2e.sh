#!/bin/zsh
# e2e.sh: end-to-end test of the pilot pipeline without a real model. A fake Ollama
# (fake-ollama.py) on 127.0.0.1:18434 plays a canned tool-call conversation for sql-002: seeds 1
# and 3 apply the reference fix (secret/solution.patch), seed 2 a wrong one that passes the public
# tests (secret/invalid-fixes/01-distinct-total.patch). scripts/pilot.sh runs the 3 seeds against
# the local pilot server, which grades them with the hidden suite. Expected: 2/3 passed.
#
# It then checks that nothing reached production: the fake's request log has only loopback
# requests, the production PUDDLE_HOME (~/.puddle/bench) is unchanged, and puddle under the same
# sandbox profile cannot reach a server off the machine.
#
#   e2e.sh   (needs pilot-server.sh setup and sql-002 loaded; all state under $PILOT/e2e)
set -u
PILOT=${PILOT:-/Users/hugocornellier/modelpuddle-local/scratch-bench/pilot}
M=/Users/hugocornellier/modelpuddle-local/scratch-bench/models
HL=$PILOT/bin/hardlimit
SELF=${0:A:h}
E=$PILOT/e2e/$(date +%Y%m%dT%H%M%S)
PORT=18434
MODEL=pilotfake-${E:t:l}:latest
mkdir -p $E
SRC=$(ls -d $PILOT/src/sql-002-* | tail -1)
F=src/tillroll/queries/daily_sales.sql

# The canned conversation: read the query, edit it, run the tests, then a final answer (end
# reason "done").
for name in solution invalid; do
	mkdir -p $E/$name/${F:h}; cp $SRC/repo/$F $E/$name/$F
done
(cd $E/solution && /usr/bin/patch -s -p1 < $SRC/secret/solution.patch) || exit 1
(cd $E/invalid && /usr/bin/patch -s -p1 < $SRC/secret/invalid-fixes/01-distinct-total.patch) || exit 1
/usr/bin/python3 -I - $SRC/repo/$F $E/solution/$F $E/invalid/$F $MODEL $F > $E/script.json <<'EOF'
import json, sys
orig, good, bad, model, path = sys.argv[1:]
o = open(orig).read()
def turns(new):
    return [{"tool_calls": [{"name": "read_file", "arguments": {"path": path}}]},
            {"tool_calls": [{"name": "edit_file", "arguments": {"path": path, "old_text": o, "new_text": open(new).read()}}]},
            {"tool_calls": [{"name": "run_tests", "arguments": {}}]},
            {"content": "Fixed the daily sales query."}]
print(json.dumps({"model": model, "seeds": {"2": turns(bad), "default": turns(good)}}))
EOF

prod() { cat /Users/hugocornellier/.puddle/bench/summary.jsonl /Users/hugocornellier/.puddle/bench/submitted.jsonl | shasum -a 256 | cut -c1-16; }
before=$(prod)
$HL 1800 /usr/bin/python3 -I $SELF/fake-ollama.py $PORT $E/script.json $E/fake-ollama.log 2>> $E/fake-ollama.err &
FAKE=$!
for _ in $(seq 1 20); do curl -m 2 -fsS -o /dev/null http://127.0.0.1:$PORT/api/version 2>/dev/null && break; sleep 0.5; done

PILOT_OLLAMA_URL=http://127.0.0.1:$PORT PILOT_HOME=$E/home PILOT_RESULTS=$E/RESULTS.md PILOT_LIMIT=1200 PILOT_GRADE_WAIT=900 PILOT_MAX_WAIT=0s \
	$HL 2400 /bin/zsh $M/scripts/pilot.sh sql-002 $MODEL
rc=$?

echo "== pilot.sh exit $rc; results line:"
tail -1 $E/RESULTS.md
echo "== pilot server rows (id, user, model, seed, status, hidden, end reason, machine quiet):"
/usr/bin/sqlite3 -separator ' ' $PILOT/data/modelpuddle.sqlite "SELECT r.id, u.email, r.model_name, r.seed, r.status, r.hidden_passed||'/'||r.hidden_total, r.end_reason, ifnull(r.machine_quiet,'-') FROM runs r JOIN users u ON u.id=r.user_id WHERE r.challenge_id='sql-002' AND r.model_name='$MODEL' ORDER BY r.seed"
echo "== submitted.jsonl servers in the e2e home:"
/usr/bin/python3 -I -c 'import json,sys; print(sorted({json.loads(l)["server"] for l in open(sys.argv[1])}))' $E/home/bench/submitted.jsonl
after=$(prod)
echo "== production ~/.puddle/bench: before $before, after $after (a change here would be the sweep's own runs)"
grep -c "$MODEL" /Users/hugocornellier/.puddle/bench/summary.jsonl /Users/hugocornellier/.puddle/bench/submitted.jsonl

# The probe asks example.com (not production, and harmless if it ever got through) for its catalog.
echo "== sandbox check: puddle bench under the pilot profile with --server https://example.com (must fail to connect):"
PUDDLE_HOME=$E/home $HL 60 /usr/bin/sandbox-exec -f $PILOT/run/puddle.sb $PILOT/bin/puddle-pilot bench --preset minimal \
	--challenges sql-001 --runs 1 --no-download --max-wait 0s --models $MODEL --ollama-url http://127.0.0.1:$PORT --server https://example.com 2>&1 | tail -2
echo "(exit ${pipestatus[1]})"
echo "== sandbox check: curl https://example.com under the pilot profile (must fail, rc 6 = no DNS):"
$HL 30 /usr/bin/sandbox-exec -f $PILOT/run/puddle.sb /usr/bin/curl -m 10 -sS -o /dev/null https://example.com 2>&1
echo "(curl exit $?)"
kill $FAKE 2>/dev/null; wait $FAKE 2>/dev/null
echo "== fake Ollama requests (path: count), Host headers:"
/usr/bin/python3 -I -c 'import json,sys,collections; L=[json.loads(l) for l in open(sys.argv[1])]; print(dict(collections.Counter(l["path"] for l in L))); print(sorted({l["host"] for l in L}))' $E/fake-ollama.log
exit $rc
