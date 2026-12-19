#!/usr/bin/env bash
# size-check.sh <dir> <max total bytes> <max bytes per file>: prints every file under <dir>
# with its size in bytes, then the total, and exits 1 when the total or any single file is
# over its limit (or when <dir> holds macOS junk such as .DS_Store). Generic: any challenge's
# readable repo can be checked this way.
set -euo pipefail
if [[ $# -ne 3 || ! -d "$1" ]]; then
  echo "Usage: $0 <dir> <max total bytes> <max bytes per file>" >&2
  exit 2
fi
DIR=$1 MAX_TOTAL=$2 MAX_FILE=$3
total=0 bad=0
while IFS= read -r f; do
  size=$(wc -c < "$DIR/$f" | tr -d ' ')
  total=$((total + size))
  flag=""
  if (( size > MAX_FILE )); then flag="  OVER the $MAX_FILE-byte file limit"; bad=1; fi
  case "$(basename "$f")" in .DS_Store|._*) flag="  macOS junk file"; bad=1 ;; esac
  printf '%8d  %s%s\n' "$size" "$f" "$flag"
done < <(cd "$DIR" && find . -type f | sed 's|^\./||' | LC_ALL=C sort)
printf '%8d  total (limit %d)\n' "$total" "$MAX_TOTAL"
if (( total > MAX_TOTAL )); then echo "OVER the $MAX_TOTAL-byte total limit"; bad=1; fi
exit $bad
