#!/bin/sh
# peak-memory-backfill.sh: measures the peak memory of models benched before the CLI recorded it
# (run.end engine_memory), as rows for `modelpuddle-server admin import-peak-memory`.
#
# usage: sh ops/peak-memory-backfill.sh [--url URL] [--num-ctx N] [--out FILE] [--pull]
#                                       [--min-free-gb N] (--tags FILE | TAG...)
#
#   sh ops/peak-memory-backfill.sh --pull --out /abs/scratch/peak.tsv gemma4:e2b ministral-3:14b
#   sh ops/peak-memory-backfill.sh --pull --tags /abs/scratch/models/QUEUE.txt
#
# For each model, one at a time: loads it on the engine at URL (default http://127.0.0.1:11500)
# with num_ctx N (default 65536, the bench context: the longest challenge context_window), asks
# it for a short reply so its buffers are in use, reads GET /api/ps, appends one tab-separated
# line to FILE (default ./peak.tsv): time, model, size, size_vram, context_length, quant and
# the requested num_ctx (the engine reports less for a model whose own context is shorter), then
# unloads it (keep_alive 0) and waits until it is gone. A model the engine does not have is
# skipped, or with --pull pulled first (only while at least --min-free-gb, default 30, GB stay
# free) and removed again afterwards. A skipped or failed model gets a "#" line, which the import
# ignores. A --tags file has one tag per line; blank lines, "#" lines and lines with "=" (the
# sweep's QUEUE.txt "pilots-only=TAG") are skipped.
#
# It refuses to start a model while the engine holds any other one, so it never shares the
# machine with a sweep, and it never runs a model the engine already has loaded. Run it after the
# sweep, then preview and import the file on the server (server/API.md, import-peak-memory).
# Time: about 1 min per installed model (load, a short reply, unload); a pull adds its download
# (the Nov 27 sweep pulls took 15 to 75 min each, mean 36). Needs curl and /usr/bin/python3.
set -u

url=http://127.0.0.1:11500
num_ctx=65536
out=./peak.tsv
pull=0
min_free=30
tags_file=
while [ $# -gt 0 ]; do
	case $1 in
	--url) url=${2:?--url needs a value}; shift 2 ;;
	--num-ctx) num_ctx=${2:?--num-ctx needs a value}; shift 2 ;;
	--out) out=${2:?--out needs a value}; shift 2 ;;
	--pull) pull=1; shift ;;
	--min-free-gb) min_free=${2:?--min-free-gb needs a value}; shift 2 ;;
	--tags) tags_file=${2:?--tags needs a file}; shift 2 ;;
	--) shift; break ;;
	-*) echo "unknown option $1" >&2; exit 2 ;;
	*) break ;;
	esac
done
case $num_ctx in '' | *[!0-9]*) echo "--num-ctx must be a positive integer" >&2; exit 2 ;; esac
case $min_free in '' | *[!0-9]*) echo "--min-free-gb must be an integer" >&2; exit 2 ;; esac
tags=$*
if [ -n "$tags_file" ]; then
	tags="$tags $(grep -v '^[[:space:]]*#' "$tags_file" | grep -v '=' | tr -s ' \t\r' '\n')" || exit 2
fi
tags=$(echo $tags)
for tag in $tags; do
	case $tag in *[!A-Za-z0-9._:/-]*) echo "not a model tag: $tag" >&2; exit 2 ;; esac
done
if [ -z "$tags" ]; then
	echo "usage: sh ops/peak-memory-backfill.sh [--url URL] [--num-ctx N] [--out FILE] [--pull] [--min-free-gb N] (--tags FILE | TAG...)" >&2
	exit 2
fi

py() { /usr/bin/python3 -I -c "$@"; }
# api SECONDS PATH [JSON [METHOD]]: GET without JSON, else POST (or METHOD) with it.
api() {
	if [ $# -ge 3 ]; then
		curl -sS -f -m "$1" -X "${4:-POST}" -H 'Content-Type: application/json' -d "$3" "$url$2"
	else
		curl -sS -f -m "$1" "$url$2"
	fi
}
free_gb() { df -g / | awk 'NR==2 {print $4}'; }
note() { echo "[backfill $(date '+%F %T')] $*"; }
# loaded TAG: the /api/ps line of TAG (size, size_vram, context_length, quant), "" when not loaded.
loaded() {
	api 10 /api/ps | py '
import json,sys
want=sys.argv[1]; names={want, want+":latest"}
for m in json.load(sys.stdin).get("models", []):
    if m.get("name") in names or m.get("model") in names:
        print(m.get("size",0), m.get("size_vram",0), m.get("context_length",0), (m.get("details") or {}).get("quantization_level","") or "-")
' "$1"
}
busy() { api 10 /api/ps | py 'import json,sys; print(" ".join(m.get("name","?") for m in json.load(sys.stdin).get("models", [])))'; }
installed() {
	api 30 /api/tags | py '
import json,sys
want=sys.argv[1]; names={want, want+":latest"}
sys.exit(0 if any(m.get("name") in names or m.get("model") in names for m in json.load(sys.stdin).get("models", [])) else 1)
' "$1"
}
unload() {
	api 120 /api/generate "{\"model\": \"$1\", \"keep_alive\": 0}" >/dev/null
	i=0
	until [ -z "$(loaded "$1")" ] || [ $i -ge 120 ]; do sleep 1; i=$((i + 1)); done
	[ -z "$(loaded "$1")" ]
}
skip() { note "$1: $2"; printf '# %s\t%s\t%s\n' "$(date '+%F %T')" "$1" "$2" >>"$out"; }

if ! api 10 /api/version >/dev/null; then echo "no engine at $url" >&2; exit 1; fi
start=$(date +%s)
measured=0
for tag in $tags; do
	now=$(busy) || { skip "$tag" "engine stopped answering"; exit 1; }
	if [ -n "$now" ]; then
		echo "the engine holds $now: stop the sweep or unload it first" >&2
		exit 1
	fi
	t0=$(date +%s)
	pulled=0
	if ! installed "$tag"; then
		if [ $pull -eq 0 ]; then skip "$tag" "not installed (use --pull)"; continue; fi
		if [ "$(free_gb)" -lt "$min_free" ]; then skip "$tag" "not pulled: $(free_gb) GB free, needs $min_free"; continue; fi
		note "$tag: pulling ($(free_gb) GB free)"
		if ! api 14400 /api/pull "{\"model\": \"$tag\", \"stream\": false}" >/dev/null || ! installed "$tag"; then
			skip "$tag" "pull failed"; continue
		fi
		pulled=1
		note "$tag: pulled in $(($(date +%s) - t0)) s ($(free_gb) GB free)"
	fi
	note "$tag: loading at num_ctx $num_ctx"
	if api 1800 /api/generate "{\"model\": \"$tag\", \"prompt\": \"Reply with OK.\", \"stream\": false, \"keep_alive\": \"10m\", \"options\": {\"num_ctx\": $num_ctx, \"num_predict\": 16}}" >/dev/null; then
		set -- $(loaded "$tag")
		if [ $# -eq 4 ] && [ "$1" -gt 0 ]; then
			quant=$4
			[ "$quant" = - ] && quant=
			printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\n' "$(date '+%F %T')" "$tag" "$1" "$2" "$3" "$quant" "$num_ctx" >>"$out"
			note "$tag: $1 bytes ($(py "print(f'{$1/1e9:.1f}')") GB) at context $3, $quant"
			measured=$((measured + 1))
		else
			skip "$tag" "loaded but not in /api/ps"
		fi
	else
		skip "$tag" "load failed"
	fi
	unload "$tag" || { note "$tag: did not unload in 120 s; stopping"; exit 1; }
	if [ $pulled -eq 1 ]; then
		api 120 /api/delete "{\"model\": \"$tag\"}" DELETE >/dev/null && note "$tag: removed again ($(free_gb) GB free)" || note "$tag: remove FAILED, remove it by hand"
	fi
	note "$tag: done in $(($(date +%s) - t0)) s"
done
note "measured $measured of $(echo $tags | wc -w | tr -d ' ') models in $(($(date +%s) - start)) s; rows in $out"
