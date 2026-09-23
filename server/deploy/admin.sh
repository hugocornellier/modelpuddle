#!/bin/sh
set -eu

if [ "$#" -lt 2 ]; then
    echo "usage: admin.sh <web|grader> <admin args...>" >&2
    exit 2
fi
case "$1" in
    web) unit=modelpuddle.service ;;
    grader) unit=modelpuddle-grader.service ;;
    *) echo "usage: admin.sh <web|grader> <admin args...>" >&2; exit 2 ;;
esac
shift
if [ "$(id -u)" -ne 0 ]; then
    echo "run admin.sh with sudo" >&2
    exit 2
fi

script_dir=$(CDPATH= cd "$(dirname "$0")" && pwd)
. "$script_dir/unit-run.sh"
run_in_unit "$unit" /usr/local/bin/modelpuddle-server admin "$@"
