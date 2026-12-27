#!/bin/sh
set -eu

if [ "$#" -ne 1 ]; then
    echo "usage: grader-selftest.sh /absolute/path/to/<challenge-id>" >&2
    exit 2
fi

case "$1" in
    /*) challenge_dir=$1 ;;
    *) echo "challenge directory must be absolute" >&2; exit 2 ;;
esac

if [ "$(id -u)" -ne 0 ]; then
    echo "run grader-selftest.sh with sudo" >&2
    exit 2
fi

script_dir=$(CDPATH= cd "$(dirname "$0")" && pwd)
. "$script_dir/unit-run.sh"

nonce="walprobe-$(date +%s)-$$"
run_in_unit modelpuddle.service /usr/local/bin/modelpuddle-server admin wal-probe write "$nonce"
run_in_unit modelpuddle-grader.service /usr/local/bin/modelpuddle-server admin wal-probe verify "$nonce"
echo "SQLite WAL cross-user write/read/write probe passed"

run_in_unit modelpuddle-grader.service /usr/local/bin/modelpuddle-server admin publish "$challenge_dir"
run_in_unit modelpuddle.service /usr/local/bin/modelpuddle-server admin storage-probe
run_in_unit modelpuddle-grader.service /usr/local/bin/modelpuddle-server admin selftest "$(basename "$challenge_dir")"
