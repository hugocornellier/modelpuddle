#!/bin/bash
# Live session driver for puddle --plain (runs and logs under $PUDDLE_EXP, default
# ~/.puddle-experiments; CHALLENGE and PUDDLE_BIN pick the challenge and binary): messages are appended to an outbox file; a
# background `tail -f` feeds it to puddle's stdin through a FIFO, one line per message.
#   steer.sh run <name> <model>      (foreground until the session ends: use run_in_background)
#   steer.sh send <name> <message>   (one line; records the log size first)
#   steer.sh wait <name> [max_s]     (until the reply is complete or the session ended)
#   steer.sh new <name>              (log output since the last send)
#   steer.sh rundir <name>           (the run directory of this session)
#   steer.sh finish <name>           (send /done unless the session already ended)
set -euo pipefail
SP=${PUDDLE_EXP:-$HOME/.puddle-experiments}
HERE=$(CDPATH= cd "$(dirname "$0")" && pwd)
C=${CHALLENGE:?set CHALLENGE to the challenge directory}
D=$SP/steer/$2
size() { stat -f %z "$D/log"; }
ended() { grep -qE '^trace: |\[session exited\]' "$D/log"; }
case $1 in
  run)
    mkdir -p "$D" "$SP/ph"
    : > "$D/outbox"
    : > "$D/log"
    echo 0 > "$D/mark"
    rm -f "$D/in"
    mkfifo "$D/in"
    ls -d "$SP"/ph/runs/* 2>/dev/null | sort > "$D/runs-before" || true
    tail -n +1 -f "$D/outbox" > "$D/in" &
    tailpid=$!
    PUDDLE_HOME=$SP/ph "${PUDDLE_BIN:-$HOME/.local/bin/puddle}" play "$C" --plain \
      --model "$3" --ollama-url http://127.0.0.1:11434 ${PUDDLE_EXTRA_ARGS:-} < "$D/in" > "$D/log" 2>&1 || true
    kill "$tailpid" 2>/dev/null || true
    echo "[session exited]" >> "$D/log"
    ;;
  send)
    size > "$D/mark"
    printf '%s\n' "$3" >> "$D/outbox"
    ;;
  wait)
    max=${3:-1500}
    mark=$(cat "$D/mark")
    for ((i = 0; i < max; i++)); do
      if ended; then
        echo "session ended after ${i}s"
        exit 0
      fi
      s=$(size)
      if (( s > mark )) && tail -c 9 "$D/log" | grep -q 'puddle> $'; then
        sleep 1
        if [[ $(size) == "$s" ]]; then
          echo "reply complete after ${i}s"
          exit 0
        fi
      fi
      sleep 1
    done
    echo "still running after ${max}s"
    ;;
  new)
    tail -c +$(( $(cat "$D/mark") + 1 )) "$D/log"
    ;;
  rundir)
    comm -13 "$D/runs-before" <(ls -d "$SP"/ph/runs/* | sort) | tail -1
    ;;
  finish)
    if ! ended; then
      size > "$D/mark"
      printf '%s\n' "/done" >> "$D/outbox"
      for ((i = 0; i < 900; i++)); do
        ended && break
        sleep 1
      done
    fi
    tail -5 "$D/log"
    ;;
esac
