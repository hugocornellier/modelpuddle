#!/usr/bin/env bash
# Checks a challenge's readable repo (the folder a model can read, usually challenges/<id>/repo)
# against the size rule of 2026-12-13: 54,000 bytes in all (15k tokens at 3.6 bytes per token)
# and 11,000 bytes per file. Every file is counted.
# Usage: size-check.sh <repo-dir> [max-total-bytes [max-file-bytes]]
# Prints every file's size (largest first), the total and the limits; exits 0 within the limits,
# 1 when the total or any single file is over, 2 on bad arguments.
set -euo pipefail
export LC_ALL=C
if [[ $# -lt 1 || $# -gt 3 || ! -d "$1" || ! "${2:-54000}" =~ ^[0-9]+$ || ! "${3:-11000}" =~ ^[0-9]+$ ]]; then
  echo "Usage: $0 <repo-dir> [max-total-bytes [max-file-bytes]]" >&2
  exit 2
fi
dir=$1 max_total=${2:-54000} max_file=${3:-11000}
total=0 files=0 over=0
while IFS=$'\t' read -r bytes path; do
  mark=""
  if (( bytes > max_file )); then mark="  OVER"; over=1; fi
  printf '%8d  %s%s\n' "$bytes" "$path" "$mark"
  total=$(( total + bytes ))
  files=$(( files + 1 ))
done < <(cd "$dir" && find . -type f ! -path './.git/*' -print0 |
  while IFS= read -r -d '' f; do printf '%d\t%s\n' "$(wc -c < "$f" | tr -d ' ')" "${f#./}"; done |
  sort -t $'\t' -k1,1nr -k2,2)
printf '%8d  total in %d files\n' "$total" "$files"
printf 'limits: total %d, per file %d\n' "$max_total" "$max_file"
if (( total > max_total )); then echo "FAIL: total $total is over $max_total"; over=1; fi
if (( over )); then
  if (( total <= max_total )); then echo "FAIL: a file is over $max_file"; fi
  exit 1
fi
echo "ok: within limits"
