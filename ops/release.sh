#!/bin/sh
set -eu

die() {
    printf '%s\n' "$1" >&2
    exit 1
}

[ "$#" -eq 1 ] || die 'Usage: ops/release.sh MAJOR.MINOR.PATCH'
version=$1
printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$' || die 'Release version must be MAJOR.MINOR.PATCH.'
repo=$(CDPATH= cd "$(dirname "$0")/.." && pwd)
dist=$repo/cli/dist/$version
host=deploy@146.190.218.146
root=/var/lib/modelpuddle/releases

current_json=$(ssh "$host" "sudo sh -c 'if [ -f \"$root/latest.json\" ]; then cat \"$root/latest.json\"; fi'") || die 'Could not read the current remote release.'
current=
if [ -n "$current_json" ]; then
    current=$(printf '%s\n' "$current_json" | sed -n 's/.*"version"[[:space:]]*:[[:space:]]*"\([0-9][0-9.]*\)".*/\1/p')
    printf '%s\n' "$current" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$' || die 'The current remote release manifest is invalid.'
    awk -v incoming="$version" -v old="$current" 'BEGIN {
        split(incoming, n, "."); split(old, o, ".")
        for (i = 1; i <= 3; i++) {
            if (n[i] + 0 > o[i] + 0) exit 0
            if (n[i] + 0 < o[i] + 0) exit 1
        }
        exit 1
    }' || die 'The release version must be newer than the current latest.'
fi

if [ ! -d "$dist" ]; then
    bash "$repo/cli/scripts/release.sh" "$version"
fi
[ -d "$dist" ] || die 'The local release directory is missing.'
[ -f "$dist/latest.json" ] || die 'The local JSON manifest is missing.'
json=$(tr -d '[:space:]' < "$dist/latest.json")
case "$json" in
    *\"version\":\"$version\"*) ;;
    *) die 'The local JSON manifest has the wrong version.' ;;
esac

for platform in darwin-arm64 darwin-amd64 linux-arm64 linux-amd64; do
    manifest=$dist/latest-$platform.txt
    archive=$dist/puddle-$platform.gz
    [ -f "$manifest" ] && [ -f "$archive" ] || die "Missing release files for $platform."
    read -r got_version file sha size extra < "$manifest" || die "Invalid manifest for $platform."
    [ -z "${extra:-}" ] && [ "$got_version" = "$version" ] && [ "$file" = "$version/puddle-$platform.gz" ] || die "Invalid manifest fields for $platform."
    printf '%s\n' "$sha" | grep -Eq '^[0-9a-f]{64}$' || die "Invalid checksum for $platform."
    printf '%s\n' "$size" | grep -Eq '^[0-9]+$' || die "Invalid size for $platform."
    actual_sha=$(shasum -a 256 "$archive" | cut -d ' ' -f 1)
    actual_size=$(wc -c < "$archive" | tr -d '[:space:]')
    [ "$sha" = "$actual_sha" ] && [ "$size" = "$actual_size" ] || die "Archive hash or size mismatch for $platform."
    fragment=\"$platform\":{\"file\":\"$file\",\"sha256\":\"$sha\",\"size\":$size}
    case "$json" in
        *"$fragment"*) ;;
        *) die "JSON manifest mismatch for $platform." ;;
    esac
done

stage=$(ssh "$host" mktemp -d /tmp/modelpuddle-release.XXXXXX)
case "$stage" in
    /tmp/modelpuddle-release.*) ;;
    *) die 'The remote staging directory is invalid.' ;;
esac
cleanup() {
    ssh "$host" rm -rf "$stage" || true
}
trap cleanup 0
scp "$dist/latest.json" "$dist/latest-darwin-arm64.txt" "$dist/latest-darwin-amd64.txt" "$dist/latest-linux-arm64.txt" "$dist/latest-linux-amd64.txt" "$dist/puddle-darwin-arm64.gz" "$dist/puddle-darwin-amd64.gz" "$dist/puddle-linux-arm64.gz" "$dist/puddle-linux-amd64.gz" "$host:$stage/"

current_arg=${current:-none}
ssh "$host" sudo sh -s -- "$version" "$stage" "$current_arg" <<'REMOTE'
set -eu
version=$1
stage=$2
expected_current=$3
if [ "$expected_current" = none ]; then
    expected_current=
fi
root=/var/lib/modelpuddle/releases
install -d -o modelpuddle -g modelpuddle -m 2750 "$root"
if [ -e "$root/$version" ]; then
    printf '%s\n' 'This version already exists on the server.' >&2
    exit 1
fi
if [ -f "$root/latest.json" ]; then
    remote_json=$(tr -d '[:space:]' < "$root/latest.json")
    case "$remote_json" in
        *\"version\":\"$expected_current\"*) ;;
        *) printf '%s\n' 'The remote latest version changed during publication.' >&2; exit 1 ;;
    esac
elif [ -n "$expected_current" ]; then
    printf '%s\n' 'The remote latest version changed during publication.' >&2
    exit 1
fi
temp=$(mktemp -d "$root/.release.XXXXXX")
trap 'if [ -n "$temp" ]; then rm -rf "$temp"; fi' 0
chown modelpuddle:modelpuddle "$temp"
chmod 2750 "$temp"
for platform in darwin-arm64 darwin-amd64 linux-arm64 linux-amd64; do
    install -o modelpuddle -g modelpuddle -m 0640 "$stage/puddle-$platform.gz" "$temp/puddle-$platform.gz"
    install -o modelpuddle -g modelpuddle -m 0640 "$stage/latest-$platform.txt" "$temp/latest-$platform.txt"
done
install -o modelpuddle -g modelpuddle -m 0640 "$stage/latest.json" "$temp/latest.json"
mv "$temp" "$root/$version"
temp=
for platform in darwin-arm64 darwin-amd64 linux-arm64 linux-amd64; do
    name=latest-$platform.txt
    replacement=$root/.$name.$$
    install -o modelpuddle -g modelpuddle -m 0640 "$stage/$name" "$replacement"
    mv "$replacement" "$root/$name"
done
replacement=$root/.latest.json.$$
install -o modelpuddle -g modelpuddle -m 0640 "$stage/latest.json" "$replacement"
mv "$replacement" "$root/latest.json"
REMOTE

published=$(curl -fsSL https://modelpuddle.com/download/latest.json) || die 'Could not verify the published release.'
published=$(printf '%s' "$published" | tr -d '[:space:]')
case "$published" in
    *\"version\":\"$version\"*) ;;
    *) die 'The published latest.json has the wrong version.' ;;
esac
printf 'Published puddle %s.\n' "$version"
