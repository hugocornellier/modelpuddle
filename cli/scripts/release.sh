#!/bin/bash
set -eu

version="${1:-}"
if [[ ! "$version" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
  printf '%s\n' 'Usage: scripts/release.sh MAJOR.MINOR.PATCH' >&2
  exit 1
fi

root="$(cd "$(dirname "$0")/.." && pwd)"
target="$root/dist/$version"
if [ -e "$target" ]; then
  printf 'Release directory already exists: %s\n' "$target" >&2
  exit 1
fi
mkdir -p "$target"

manifest="{\"version\":\"$version\",\"builds\":{"
first=1
for platform in darwin-arm64 darwin-amd64 linux-amd64 linux-arm64; do
  os_name="${platform%-*}"
  arch="${platform#*-}"
  binary="$target/puddle-$platform"
  archive="$binary.gz"
  (
    cd "$root"
    CGO_ENABLED=0 GOOS="$os_name" GOARCH="$arch" go build -trimpath -ldflags "-X main.version=$version" -o "$binary" ./cmd/puddle
  )
  gzip -9 -n -c "$binary" > "$archive"
  rm "$binary"
  hash="$(shasum -a 256 "$archive" | awk '{print $1}')"
  size="$(wc -c < "$archive" | tr -d ' ')"
  file="$version/puddle-$platform.gz"
  printf '%s %s %s %s\n' "$version" "$file" "$hash" "$size" > "$target/latest-$platform.txt"
  if [ "$first" -eq 0 ]; then
    manifest="$manifest,"
  fi
  first=0
  manifest="$manifest\"$platform\":{\"file\":\"$file\",\"sha256\":\"$hash\",\"size\":$size}"
done
manifest="$manifest}}"
printf '%s\n' "$manifest" > "$target/latest.json"
