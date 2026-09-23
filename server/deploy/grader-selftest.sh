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

if [ "$(id -u)" -ne 0 ]; then
    echo "run grader-selftest.sh with sudo" >&2
    exit 2
fi

run_in_unit() {
    unit_file="/etc/systemd/system/$1"
    action=$2
    action_arg=${3-}
    if [ ! -r "$unit_file" ]; then
        echo "installed unit file missing: $unit_file" >&2
        return 1
    fi
    in_service=no
    properties=0
    set --
    while IFS= read -r line || [ -n "$line" ]; do
        case "$line" in
            '[Service]') in_service=yes; continue ;;
            '['*']') in_service=no; continue ;;
        esac
        [ "$in_service" = yes ] || continue
        case "$line" in
            ''|'#'*|';'*) continue ;;
            *=*) ;;
            *) echo "invalid service property in $unit_file: $line" >&2; return 1 ;;
        esac
        case "${line%%=*}" in
            Type|ExecStart|Restart|RestartSec) continue ;;
        esac
        set -- "$@" -p "$line"
        properties=$((properties + 1))
    done < "$unit_file"
    if [ "$properties" -eq 0 ]; then
        echo "no service properties found in $unit_file" >&2
        return 1
    fi
    case "$action" in
        wal-write) set -- "$@" -- /usr/local/bin/modelpuddle-server admin wal-probe write "$action_arg" ;;
        wal-verify) set -- "$@" -- /usr/local/bin/modelpuddle-server admin wal-probe verify "$action_arg" ;;
        publish) set -- "$@" -- /usr/local/bin/modelpuddle-server admin publish "$action_arg" ;;
        storage-probe) set -- "$@" -- /usr/local/bin/modelpuddle-server admin storage-probe ;;
        selftest) set -- "$@" -- /usr/local/bin/modelpuddle-server admin selftest abc-001 ;;
        *) echo "unknown self-test action: $action" >&2; return 2 ;;
    esac
    systemd-run --wait --pipe --quiet --collect "$@"
}

nonce="walprobe-$(date +%s)-$$"
run_in_unit modelpuddle.service wal-write "$nonce"
run_in_unit modelpuddle-grader.service wal-verify "$nonce"
echo "SQLite WAL cross-user write/read/write probe passed"

run_in_unit modelpuddle-grader.service publish "$challenge_dir"
run_in_unit modelpuddle.service storage-probe
run_in_unit modelpuddle-grader.service selftest
