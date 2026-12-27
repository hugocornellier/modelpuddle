#!/bin/bash
# Real headless Chrome (throwaway profile) + real `puddle login` + a LOCAL dev server on :8080.
# usage: E2E=<scratch dir> ops/review/browser_login.sh <puddle-binary>
# The dev server must be running with PUDDLE_ENV=dev and PUDDLE_BASE_URL=http://localhost:8080.
# A fake `open` captures the connect URL; cdp_connect.mjs dev-logs-in as alice and clicks Connect.
# Leaves a dev token in the Keychain: remove it with `puddle logout --server http://localhost:8080`.
set -u
BIN=$1; E2E=${E2E:?set E2E to a scratch directory}
HERE=$(cd "$(dirname "$0")" && pwd)
NODE=/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin/node
mkdir -p "$E2E/openshim"
printf '#!/bin/sh\nprintf "%%s\\n" "$1" >> "%s/opened_urls.txt"\n' "$E2E" > "$E2E/openshim/open"; chmod +x "$E2E/openshim/open"
PROFILE=$(mktemp -d "$E2E/chrome-profile.XXXXXX")
"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new --remote-debugging-port=9333 --user-data-dir="$PROFILE" --no-first-run --no-default-browser-check about:blank > "$E2E/chrome.log" 2>&1 &
chrome=$!
for i in $(seq 1 50); do curl -s http://127.0.0.1:9333/json/version >/dev/null 2>&1 && break; sleep 0.2; done
: > "$E2E/opened_urls.txt"
env -i HOME="$HOME" PATH="$E2E/openshim:/usr/bin:/bin:/usr/sbin:/sbin" "$BIN" login --server http://localhost:8080 > "$E2E/login_out.txt" 2>&1 &
cli=$!
for i in $(seq 1 100); do [ -s "$E2E/opened_urls.txt" ] && break; sleep 0.2; done
"$NODE" "$HERE/cdp_connect.mjs" "$(head -1 "$E2E/opened_urls.txt")" "http://localhost:8080/dev/login?as=alice"
for i in $(seq 1 25); do kill -0 $cli 2>/dev/null || break; sleep 0.2; done
if kill -0 $cli 2>/dev/null; then kill $cli; echo "CLI          : still waiting for a callback after 5 s (killed)"; else echo "CLI          : $(grep -E 'Signed in|rror' "$E2E/login_out.txt")"; fi
kill $chrome 2>/dev/null; wait $chrome 2>/dev/null
