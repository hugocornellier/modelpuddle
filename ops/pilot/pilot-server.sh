#!/bin/bash
# pilot-server.sh: a throwaway local ModelPuddle server for Bench v2 pilots (PLAN gate 6).
# Draft challenges are published to it from their feat/challenge-* branches, local models run
# them with `puddle bench --server http://127.0.0.1:18080`, and its own grader grades every
# upload with the hidden suite, using the server code of this checkout and the docker shim
# (ops/pilot/docker-shim.py) in place of Docker. Nothing here talks to modelpuddle.com: the
# server runs PUDDLE_ENV=dev on loopback, the CLI token for it is stored in the keychain under
# its own origin, and pilot runs live in their own PUDDLE_HOME (see scripts/pilot.sh).
#
#   pilot-server.sh setup            build the server from this checkout, install it, the shim
#                                    and this script into $PILOT/bin, clone the CLI runtimes
#   pilot-server.sh start | stop | status
#   pilot-server.sh load BRANCH ID   publish challenges/ID from origin/BRANCH (git archive of
#                                    that one folder), then grade its solution and one wrong
#                                    fix (admin selftest). A changed draft keeps the same id:
#                                    the old revision is renamed ID-r<hash8> first. A flutter
#                                    challenge's locked packages are prepared offline first.
#   pilot-server.sh hash ID          the published content hash of ID
#   pilot-server.sh env              the server environment, for running admin commands
#
# All state is under $PILOT (default ~/modelpuddle-local/scratch-bench/pilot).
set -euo pipefail
PILOT=${PILOT:-/Users/hugocornellier/modelpuddle-local/scratch-bench/pilot}
PORT=${PILOT_PORT:-18080}
BASE=http://127.0.0.1:$PORT
REPO=${PILOT_REPO:-/Users/hugocornellier/modelpuddle}
SELF_DIR=$(cd "$(dirname "$0")" && pwd)

SENV=(HOME="$HOME" USER="${USER:-}" TMPDIR="$PILOT/tmp/"
	PATH="$PILOT/bin:/usr/bin:/bin:/usr/sbin:/sbin"
	PUDDLE_ENV=dev PUDDLE_ADDR=127.0.0.1:$PORT PUDDLE_BASE_URL=$BASE
	PUDDLE_DATA_DIR="$PILOT/data" PUDDLE_GOOGLE_OAUTH_FILE="$PILOT/oauth.json"
	PILOT_DOCKER_STORE="$PILOT/docker" PILOT_RUNTIMES="$PILOT/runtimes" GOMAXPROCS=4)
server_env() { env -i "${SENV[@]}" "$@"; }
# Every admin command, fetch and probe runs under a hard timeout (seconds; the default covers a
# publish that builds an image, or a selftest's two grading runs at the shim's 150 s limit each).
# hardlimit ends the whole process group; a plain perl alarm would not stop a Go program.
limit() { "$SELF_DIR/hardlimit" "$@"; }
admin() { server_env "$SELF_DIR/hardlimit" "${PILOT_ADMIN_LIMIT:-900}" nice -n 10 "$PILOT/bin/modelpuddle-server" admin "$@"; }
alive() { [[ -f $PILOT/run/$1.pid ]] && kill -0 "$(cat "$PILOT/run/$1.pid")" 2>/dev/null; }

setup() {
	mkdir -p "$PILOT"/{bin,docker,logs,run,src,tmp,home}
	if [[ ! -d $PILOT/data ]]; then mkdir "$PILOT/data"; fi
	chmod 2770 "$PILOT/data"
	# serve needs an OAuth client file; dev login never uses it, so the values are dummies.
	printf '{"web":{"client_id":"pilot","client_secret":"pilot","redirect_uris":["%s/auth/google/callback"]}}\n' "$BASE" > "$PILOT/oauth.json"
	(cd "$SELF_DIR/../../server" && GOMAXPROCS=4 limit 900 nice -n 10 go build -p 4 -o "$PILOT/bin/modelpuddle-server" .)
	git -C "$SELF_DIR" rev-parse HEAD > "$PILOT/bin/server.rev"
	install -m 755 "$SELF_DIR/docker-shim.py" "$PILOT/bin/docker"
	[[ $SELF_DIR == "$PILOT/bin" ]] || install -m 755 "$SELF_DIR/flutter-prepare.py" "$PILOT/bin/flutter-prepare.py"
	[[ $SELF_DIR == "$PILOT/bin" ]] || install -m 755 "$SELF_DIR/hardlimit" "$PILOT/bin/hardlimit"
	[[ $SELF_DIR == "$PILOT/bin" ]] || install -m 755 "$0" "$PILOT/bin/pilot-server.sh"
	# APFS clones: the grader's toolchains, same versions the CLI pins (no extra disk).
	[[ -d $PILOT/runtimes ]] || cp -cR /Users/hugocornellier/.puddle/runtimes "$PILOT/runtimes"
	echo "pilot server installed from $(cat "$PILOT/bin/server.rev") into $PILOT/bin"
}

start() {
	[[ -x $PILOT/bin/modelpuddle-server ]] || { echo "run setup first" >&2; exit 1; }
	# serve first: it migrates the DB, and the grader started alongside would find it locked.
	for role in serve grader; do
		if ! alive $role; then
			# a plain command (no function) so that $! is the server itself (perl, env and nice
			# exec), in its own session so that a timeout wrapper around this script spares it.
			/usr/bin/perl -MPOSIX -e 'POSIX::setsid(); exec @ARGV' env -i "${SENV[@]}" nice -n 10 "$PILOT/bin/modelpuddle-server" $role >> "$PILOT/logs/$role.log" 2>&1 < /dev/null &
			echo $! > "$PILOT/run/$role.pid"
		fi
		if [[ $role == serve ]]; then
			for _ in $(seq 1 30); do curl -m 5 -fsS -o /dev/null "$BASE/api/challenges" 2>/dev/null && break; sleep 1; done
			curl -m 5 -fsS -o /dev/null "$BASE/api/challenges" || { echo "pilot server did not come up; see $PILOT/logs/serve.log" >&2; exit 1; }
		fi
	done
	sleep 2
	alive grader || { echo "pilot grader did not start; see $PILOT/logs/grader.log" >&2; exit 1; }
	token
	echo "pilot server up at $BASE (serve $(cat "$PILOT/run/serve.pid"), grader $(cat "$PILOT/run/grader.pid"))"
}

# A CLI token for the dev user alice, in the pilot DB and in the keychain under the pilot origin.
token() {
	if /usr/bin/security find-generic-password -s modelpuddle -a "$BASE" -w >/dev/null 2>&1 && [[ -f $PILOT/run/token.ok ]]; then return 0; fi
	curl -m 10 -fsS -o /dev/null "$BASE/dev/login?as=alice"
	uid=$(/usr/bin/sqlite3 "$PILOT/data/modelpuddle.sqlite" "SELECT id FROM users WHERE email='alice@localhost'")
	[[ -n $uid ]] || { echo "dev user missing" >&2; exit 1; }
	tok=pud_$(/usr/bin/python3 -I -c 'import secrets; print(secrets.token_urlsafe(32))')
	h=$(printf %s "$tok" | shasum -a 256 | cut -d' ' -f1)
	/usr/bin/sqlite3 "$PILOT/data/modelpuddle.sqlite" "INSERT INTO cli_tokens(token_hash,user_id,label,created_at) VALUES('$h','$uid','pilot',$(date +%s)000000000)"
	/usr/bin/security add-generic-password -U -s modelpuddle -a "$BASE" -w "$tok"
	touch "$PILOT/run/token.ok"
}

stop() {
	for role in grader serve; do
		if alive $role; then kill "$(cat "$PILOT/run/$role.pid")"; fi
		rm -f "$PILOT/run/$role.pid"
	done
}

status() {
	for role in serve grader; do alive $role && echo "$role up (pid $(cat "$PILOT/run/$role.pid"))" || echo "$role down"; done
	[[ -f $PILOT/data/modelpuddle.sqlite ]] && /usr/bin/sqlite3 -separator ' ' "$PILOT/data/modelpuddle.sqlite" \
		"SELECT '  '||id, kind, substr(content_hash,1,12), (SELECT count(*) FROM runs WHERE challenge_id=challenges.id) || ' runs' FROM challenges ORDER BY id"
}

hash_of() { /usr/bin/sqlite3 "$PILOT/data/modelpuddle.sqlite" "SELECT content_hash FROM challenges WHERE id='$1'"; }

load() {
	local branch=$1 id=$2
	limit 120 git -C "$REPO" fetch -q origin "$branch"
	local sha; sha=$(git -C "$REPO" rev-parse "origin/$branch")
	local src=$PILOT/src/$id-${sha:0:12}
	if [[ ! -d $src ]]; then
		mkdir -p "$src.tmp"
		git -C "$REPO" archive "$sha" "challenges/$id" | tar -x -C "$src.tmp"
		mv "$src.tmp/challenges/$id" "$src" && rm -rf "$src.tmp"
	fi
	# The grader's flutter runtime is a one-time clone: a flutter challenge needs its own locked
	# package preparation there (the CLI's .pub-ready marker), or no test runs.
	if grep -q '^kind: flutter$' "$src/challenge.yaml"; then
		limit 600 /usr/bin/python3 -I "$SELF_DIR/flutter-prepare.py" "$src/repo" "$PILOT/runtimes/flutter-3.47.9-darwin-arm64"
	fi
	local old; old=$(hash_of "$id")
	if ! out=$(admin publish "$src" 2>&1); then
		if [[ -n $old ]] && grep -q "different content" <<<"$out"; then
			echo "$id changed on $branch; keeping the old revision as $id-r${old:0:8}"
			admin rename-challenge "$id" "$id-r${old:0:8}" --yes
			admin publish "$src"
		else
			echo "$out" >&2; exit 1
		fi
	else
		echo "$out"
	fi
	admin selftest "$id"
	echo "$id from $branch at ${sha:0:12}: content $(hash_of "$id")"
}

case "${1:-}" in
	setup) setup ;;
	start) start ;;
	stop) stop ;;
	status) status ;;
	load) [[ $# == 3 ]] || { echo "usage: $0 load BRANCH ID" >&2; exit 2; }; load "$2" "$3" ;;
	hash) hash_of "$2" ;;
	env) shift; server_env "$@" ;;
	*) sed -n '2,22p' "$0" >&2; exit 2 ;;
esac
