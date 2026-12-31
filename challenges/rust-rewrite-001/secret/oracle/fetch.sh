#!/usr/bin/env bash
# Maintainer only. Fetches the pinned SimulationCraft files the oracle needs (never the whole
# repository) into a new folder. Usage: fetch.sh <new-empty-folder>. Needs gh and network.
set -euo pipefail
sha=b456fe1573fba7f6bed6eeaf079013d539c21462
[[ $# == 1 && ! -e "$1" ]] || { echo "Usage: $0 <new-folder>" >&2; exit 2; }
for path in COPYING engine/config.hpp engine/util/format.hpp engine/util/timespan.hpp engine/util/timespan.cpp \
  engine/lib/fmt/base.h engine/lib/fmt/format.h engine/lib/fmt/format-inl.h engine/lib/fmt/format.cpp; do
  mkdir -p "$1/$(dirname "$path")"
  gh api -H 'Accept: application/vnd.github.raw+json' \
    "repos/simulationcraft/simc/contents/$path?ref=$sha" > "$1/$path"
done
(cd "$1" && find . -type f -print0 | sort -z | xargs -0 shasum -a 256)
