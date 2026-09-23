#!/bin/sh
# Source this file, then call run_in_unit UNIT COMMAND [ARGS...].
run_in_unit() {
    unit_file="/etc/systemd/system/$1"
    shift
    if [ ! -r "$unit_file" ]; then
        echo "installed unit file missing: $unit_file" >&2
        return 1
    fi
    set -- -- "$@"
    in_service=no
    properties=0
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
        set -- -p "$line" "$@"
        properties=$((properties + 1))
    done < "$unit_file"
    if [ "$properties" -eq 0 ]; then
        echo "no service properties found in $unit_file" >&2
        return 1
    fi
    systemd-run --wait --pipe --quiet --collect "$@"
}
