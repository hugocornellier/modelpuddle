#!/bin/sh
main() {
set -eu

fail() {
    printf '%s\n' "$1" >&2
    exit 1
}

case "$(uname -s)" in
    Darwin) os=darwin ;;
    Linux) os=linux ;;
    *) fail 'This operating system is not supported by puddle.' ;;
esac
case "$(uname -m)" in
    arm64|aarch64) arch=arm64 ;;
    x86_64|amd64) arch=amd64 ;;
    *) fail 'This processor is not supported by puddle.' ;;
esac

base_url=${PUDDLE_BASE_URL:-https://modelpuddle.com}
base_url=${base_url%/}
manifest=$(curl -fsSL "$base_url/download/latest-$os-$arch.txt") || fail 'Could not fetch the latest puddle release.'
set -f
set -- $manifest
[ "$#" -eq 4 ] || fail 'The release manifest is invalid.'
version=$1
file=$2
expected_sha=$3
expected_size=$4
printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$' || fail 'The release manifest has an invalid version.'
[ "$file" = "$version/puddle-$os-$arch.gz" ] || fail 'The release manifest has an invalid filename.'
printf '%s\n' "$expected_sha" | grep -Eq '^[0-9a-f]{64}$' || fail 'The release manifest has an invalid checksum.'
printf '%s\n' "$expected_size" | grep -Eq '^[0-9]+$' || fail 'The release manifest has an invalid size.'

temp_dir=$(mktemp -d) || fail 'Could not make a temporary directory.'
install_temp=
trap 'rm -rf "$temp_dir"; if [ -n "$install_temp" ]; then rm -f "$install_temp"; fi' 0
trap 'exit 1' 1 2 3 15
archive=$temp_dir/puddle.gz
curl -fsSL "$base_url/download/$file" -o "$archive" || fail 'Could not download puddle.'
actual_size=$(wc -c < "$archive" | tr -d '[:space:]')
[ "$actual_size" = "$expected_size" ] || fail 'The puddle download size does not match the manifest.'
if [ "$os" = darwin ] && command -v shasum >/dev/null 2>&1; then
    actual_sha=$(shasum -a 256 "$archive" | cut -d ' ' -f 1)
elif command -v sha256sum >/dev/null 2>&1; then
    actual_sha=$(sha256sum "$archive" | cut -d ' ' -f 1)
elif command -v shasum >/dev/null 2>&1; then
    actual_sha=$(shasum -a 256 "$archive" | cut -d ' ' -f 1)
else
    fail 'A SHA-256 checksum tool is required (shasum or sha256sum).'
fi
[ "$actual_sha" = "$expected_sha" ] || fail 'The puddle download checksum does not match the manifest.'
gunzip -c "$archive" > "$temp_dir/puddle" || fail 'The puddle download could not be unpacked.'
[ -s "$temp_dir/puddle" ] || fail 'The puddle download is empty.'
chmod 755 "$temp_dir/puddle"

install_dir=${PUDDLE_INSTALL_DIR:-$HOME/.local/bin}
mkdir -p "$install_dir" || fail 'Could not create the install directory.'
install_dir=$(cd "$install_dir" && pwd -P)
install_temp=$(mktemp "$install_dir/.puddle.XXXXXX") || fail 'Could not stage puddle in the install directory.'
cp "$temp_dir/puddle" "$install_temp"
chmod 755 "$install_temp"
mv "$install_temp" "$install_dir/puddle"
install_temp=

case ":$PATH:" in
    *:"$install_dir":*) ;;
    *)
        marker='# modelpuddle CLI PATH'
        escaped_dir=$(printf '%s' "$install_dir" | sed 's/[\$"`\\]/\\&/g')
        add_profile() {
            profile=$1
            if [ -f "$profile" ] && grep -Fq "$marker" "$profile"; then
                return
            fi
            printf '\n%s\nexport PATH="%s:$PATH"\n' "$marker" "$escaped_dir" >> "$profile"
            printf 'Added puddle to PATH in %s. Open a new terminal or run: exec %s\n' "$profile" "${SHELL:-/bin/sh}"
        }
        case "${SHELL:-}" in
            */zsh|zsh) add_profile "$HOME/.zshrc" ;;
            */bash|bash)
                add_profile "$HOME/.bashrc"
                if [ "$os" = darwin ]; then
                    add_profile "$HOME/.bash_profile"
                fi
                ;;
            *) add_profile "$HOME/.profile" ;;
        esac
        ;;
esac

printf 'puddle %s installed to %s/puddle.\n' "$version" "$install_dir"
printf 'Run: puddle\n'
}
main "$@"
