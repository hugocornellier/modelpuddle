#!/bin/sh
set -eu

if [ "$#" -ne 1 ]; then
    echo "usage: grader-selftest.sh /absolute/path/to/abc-001" >&2
    exit 2
fi

case "$1" in
    /*) challenge_dir=$1 ;;
    *) echo "challenge directory must be absolute" >&2; exit 2 ;;
esac

if ! sudo -u modelpuddle-grader docker info >/dev/null 2>&1; then
    echo "Docker is unavailable to modelpuddle-grader" >&2
    exit 1
fi

nonce="walprobe-$(date +%s)-$$"
sudo -u modelpuddle sh -c 'set -a; . /etc/modelpuddle/env; set +a; exec /usr/local/bin/modelpuddle-server admin wal-probe write "$1"' sh "$nonce"
sudo -u modelpuddle-grader sh -c 'set -a; . /etc/modelpuddle/env; set +a; exec /usr/local/bin/modelpuddle-server admin wal-probe verify "$1"' sh "$nonce"
echo "SQLite WAL cross-user write/read/write probe passed"

sudo -u modelpuddle-grader sh -c 'set -a; . /etc/modelpuddle/env; set +a; exec /usr/local/bin/modelpuddle-server admin publish "$1"' sh "$challenge_dir"
sudo -u modelpuddle-grader sh -c 'set -a; . /etc/modelpuddle/env; set +a; exec /usr/local/bin/modelpuddle-server admin selftest abc-001'
