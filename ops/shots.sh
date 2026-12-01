#!/bin/sh
# shots.sh: full-page screenshots of ModelPuddle pages, with each page's HTML, from a seeded local
# server built from this worktree, or from the live site.
#
# usage: sh ops/shots.sh [--live] [--widths 1440,390] SCRATCH PATH...
#
#   sh ops/shots.sh /abs/scratch / /bench /c/abc-001 /r/@quiet
#   sh ops/shots.sh --live --widths 390 /abs/scratch /about
#
# Writes SCRATCH/shots/<width>-<slug>.png and .html (the rendered DOM), one line per shot, then
# "shots: N ok, M failed"; exit 0 when every shot is ok, else 1 (124 past the hard limit). A shot
# fails on a navigation error or an HTTP status of 400 or more (it is still saved). A slug is the
# path with every run of characters other than letters, digits, ".", "_" and "-" turned into "-"
# ("/" is "home").
#
# Local runs (the default): builds the server from this worktree's server/, seeds the standard data
# set once per SCRATCH (server/shots_seed_test.go: abc-001, abc-002, players Alice and Bob, bench
# runs; delete SCRATCH/seed to reseed), serves a copy of it with PUDDLE_ENV=dev on a free port
# (never 11500 or 18080), and shoots through headless Chrome with its own profile. "@name" in a
# path is that seeded run's id (SCRATCH/seed/runs.txt: busy, failededits, quiet, timedout).
# SHOTS_SEED names another seed test, for example TestShotsSeedV2 (server/shots_seed_v2_test.go:
# the 15 v2 challenges and 32 models, no "@name" runs); use a SCRATCH of its own for it. The server
# gets this script's environment, so PUDDLE_V2_* settings set for the run apply.
# Everything runs under nice -n 15; server and Chrome are fully detached (nohup, no shared stdio)
# and are killed on every exit (done, failure, INT, TERM, HUP).
#
# The whole run has a hard time limit, SHOTS_LIMIT seconds (default 110, under the Bash tool's
# default 2-minute timeout): past it everything the script started is ended and it exits 124.
# Everything goes under SCRATCH (TMPDIR and GOTMPDIR too) except Go's shared build cache.
# Needs node 22+ (built-in WebSocket) and Chrome (CHROME overrides the path); the server fetches
# Google's OIDC discovery document at startup, so local runs need the network too.
set -u

# The hard limit, as in scratch-bench/pilot/bin/hardlimit: the run gets its own process group, which
# is ended (TERM, then KILL 10 s later) on timeout or when this process gets TERM, INT or HUP.
# A perl alarm alone would not do: Go programs catch SIGALRM and ignore it.
# shellcheck disable=SC2016 # perl source, expanded by perl
HARDLIMIT='
use POSIX ();
my $limit = shift @ARGV;
my $pid = fork;
die "shots.sh: fork: $!\n" unless defined $pid;
if ($pid == 0) { setpgrp(0, 0); exec { $ARGV[0] } @ARGV or POSIX::_exit(127); }
my $timedout = 0;
sub end_group {
	kill "TERM", -$pid;
	for (1 .. 10) { sleep 1; return if waitpid($pid, POSIX::WNOHANG()) == $pid && !kill(0, -$pid); }
	kill "KILL", -$pid;
}
$SIG{ALRM} = sub { $timedout = 1; print STDERR "shots.sh: still running after ${limit}s; ending it\n"; end_group(); };
$SIG{$_} = sub { end_group(); POSIX::_exit(143) } for qw(TERM INT HUP);
alarm $limit;
my $st;
while (1) {
	my $r = waitpid($pid, 0);
	if ($r == $pid) { $st = $?; last; }
	if ($r == -1 && !$!{EINTR}) { $st = 255 << 8; last; }
}
alarm 0;
kill "KILL", -$pid if kill 0, -$pid;
exit 124 if $timedout;
exit($st & 127 ? 128 + ($st & 127) : $st >> 8);
'
if [ -z "${SHOTS_INNER:-}" ]; then
	SHOTS_INNER=1 exec perl -e "$HARDLIMIT" "${SHOTS_LIMIT:-110}" /bin/sh "$0" "$@"
fi

usage() {
	echo "usage: sh ops/shots.sh [--live] [--widths 1440,390] SCRATCH PATH..." >&2
	exit 2
}
live=0
widths=1440,390
while [ $# -gt 0 ]; do
	case $1 in
	--live) live=1 ;;
	--widths) [ $# -ge 2 ] || usage; widths=$2; shift ;;
	--widths=*) widths=${1#--widths=} ;;
	-*) usage ;;
	*) break ;;
	esac
	shift
done
[ $# -ge 2 ] || usage
scratch=$1
shift
case $scratch in /*) ;; *) echo "shots.sh: SCRATCH must be an absolute path" >&2; exit 2 ;; esac
case $widths in *[!0-9,]* | "" | ,* | *, | *,,*) echo "shots.sh: --widths takes numbers like 1440,390" >&2; exit 2 ;; esac
for p in "$@"; do
	case $p in /*) ;; *) echo "shots.sh: paths start with / ($p)" >&2; exit 2 ;; esac
done
mkdir -p "$scratch" || exit 2
scratch=$(cd "$scratch" && pwd -P) || exit 2
if [ "$scratch" = / ] || [ "$scratch" = "$(cd ~ && pwd -P)" ]; then
	echo "shots.sh: SCRATCH must be a scratch folder, not $scratch" >&2
	exit 2
fi
repo=$(CDPATH='' cd "$(dirname "$0")/.." && pwd -P)
work=$scratch/work
shots=$scratch/shots
expected=$(( $(echo "$widths" | tr ',' '\n' | wc -l) * $# ))

server_pid=
chrome_pid=
# Alive and not a zombie (an exited child stays a zombie until wait reaps it).
alive() { [ -n "$1" ] && ps -o stat= -p "$1" 2>/dev/null | grep -qv Z; }
# TERM both, KILL whatever is left after 5 s, and reap them (which also keeps sh from printing
# "Terminated"); then end any Chrome helper still holding this run's profile.
cleanup() {
	trap - EXIT INT TERM HUP
	exec 2>/dev/null
	for pid in $server_pid $chrome_pid; do kill "$pid" 2>/dev/null; done
	i=0
	while [ $i -lt 20 ] && { alive "$server_pid" || alive "$chrome_pid"; }; do sleep 0.25; i=$((i + 1)); done
	for pid in $server_pid $chrome_pid; do kill -9 "$pid" 2>/dev/null; wait "$pid" 2>/dev/null; done
	pkill -9 -f -- "--user-data-dir=$work/chrome" 2>/dev/null
	rm -rf "$work/chrome" "$work/chrome-cache" "$work/tmp" "$work/data"
}
# Stopped by a signal (the hard limit sends TERM): still end with the summary line.
stopped() {
	ok=$(grep -c '^ok ' "$work/result.txt" 2>/dev/null)
	echo "shots: ${ok:-0} ok, $((expected - ${ok:-0})) failed (stopped)"
	exit "$1"
}
trap cleanup EXIT
trap 'stopped 130' INT
trap 'stopped 143' TERM
trap 'stopped 129' HUP
fail() {
	echo "shots.sh: $*" >&2
	echo "shots: 0 ok, $expected failed"
	exit 1
}

rm -rf "$work"
mkdir -p "$work/tmp" "$shots" || fail "cannot write to $scratch"
export TMPDIR="$work/tmp" GOTMPDIR="$work/tmp"
node -e 'process.exit(typeof WebSocket === "function" ? 0 : 1)' 2>/dev/null || fail "node 22+ must be first on PATH ($(command -v node))"
chrome=${CHROME:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}
[ -x "$chrome" ] || fail "no Chrome at $chrome"

: >"$work/runs.txt"
if [ $live = 1 ]; then
	base=https://modelpuddle.com
else
	echo "building the server from $repo/server"
	(cd "$repo/server" && nice -n 15 go build -o "$work/puddle" .) </dev/null >"$work/build.log" 2>&1 ||
		fail "server build failed, see $work/build.log"
	if [ ! -s "$scratch/seed/runs.txt" ]; then
		echo "seeding $scratch/seed"
		rm -rf "$scratch/seed" && mkdir -p "$scratch/seed"
		(cd "$repo/server" && PUDDLE_SHOTS_SEED_OUT="$scratch/seed" nice -n 15 go test -count=1 -run "^${SHOTS_SEED:-TestShotsSeed}\$" .) </dev/null >"$work/seed.log" 2>&1 ||
			{ rm -rf "$scratch/seed"; fail "seeding failed, see $work/seed.log"; }
	fi
	cp "$scratch/seed/runs.txt" "$work/runs.txt"
	{ cp -R "$scratch/seed/data" "$work/data" && chgrp staff "$work/data" && chmod 2770 "$work/data"; } || fail "cannot copy the seed data"
	port=
	for _ in 1 2 3 4 5; do
		port=$(python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')
		case $port in 11500 | 18080 | "") port= ;; *) break ;; esac
	done
	[ -n "$port" ] || fail "no free port"
	base=http://127.0.0.1:$port
	printf '{"web":{"client_id":"shots","client_secret":"shots","redirect_uris":["%s/auth/google/callback"]}}\n' "$base" >"$work/oauth.json"
	PUDDLE_ENV=dev PUDDLE_ADDR=127.0.0.1:$port PUDDLE_BASE_URL=$base PUDDLE_DATA_DIR=$work/data PUDDLE_GOOGLE_OAUTH_FILE=$work/oauth.json \
		nohup nice -n 15 "$work/puddle" serve </dev/null >"$work/server.log" 2>&1 &
	server_pid=$!
	echo "server pid $server_pid on $base"
	i=0
	until curl -s -o /dev/null --max-time 2 "$base/"; do
		alive "$server_pid" || fail "server exited: $(tail -3 "$work/server.log")"
		i=$((i + 1))
		[ $i -lt 60 ] || fail "server did not answer in 30s, see $work/server.log"
		sleep 0.5
	done
fi

nohup nice -n 15 "$chrome" --headless=new --disable-gpu --hide-scrollbars --no-first-run --no-default-browser-check \
	--disable-extensions --disable-sync --disable-background-networking --mute-audio \
	--remote-debugging-address=127.0.0.1 --remote-debugging-port=0 --user-data-dir="$work/chrome" \
	--disk-cache-dir="$work/chrome-cache" --crash-dumps-dir="$work/tmp" about:blank </dev/null >"$work/chrome.log" 2>&1 &
chrome_pid=$!
echo "chrome pid $chrome_pid"
i=0
until [ -s "$work/chrome/DevToolsActivePort" ]; do
	alive "$chrome_pid" || fail "Chrome exited: $(tail -3 "$work/chrome.log")"
	i=$((i + 1))
	[ $i -lt 60 ] || fail "Chrome gave no debugging port in 30s, see $work/chrome.log"
	sleep 0.5
done
cdp_port=$(head -1 "$work/chrome/DevToolsActivePort")

cat >"$work/shots.mjs" <<'EOF'
// node shots.mjs <cdp port> <base url> <out dir> <widths> <runs.txt> <path>...
import fs from 'fs';
const [port, base, out, widthList, runsFile, ...paths] = process.argv.slice(2);
const runs = Object.fromEntries(fs.readFileSync(runsFile, 'utf8').split('\n').filter(Boolean).map(l => l.split(' ')));
const target = await (await fetch(`http://127.0.0.1:${port}/json/new?about:blank`, {method: 'PUT'})).json();
const ws = new WebSocket(target.webSocketDebuggerUrl);
await new Promise((ok, no) => { ws.onopen = ok; ws.onerror = no; });
let id = 0, loaded = false;
const pending = new Map(), docStatus = new Map();
ws.onmessage = m => {
  const d = JSON.parse(m.data);
  if (d.id && pending.has(d.id)) { pending.get(d.id)(d); pending.delete(d.id); }
  else if (d.method === 'Page.loadEventFired') loaded = true;
  else if (d.method === 'Network.responseReceived' && d.params.type === 'Document') docStatus.set(d.params.loaderId, d.params.response.status);
};
const send = (method, params = {}) => new Promise((ok, no) => {
  const i = ++id;
  pending.set(i, d => d.error ? no(new Error(`${method}: ${d.error.message}`)) : ok(d.result));
  ws.send(JSON.stringify({id: i, method, params}));
});
const sleep = ms => new Promise(r => setTimeout(r, ms));
const evaluate = async expression => (await send('Runtime.evaluate', {expression, returnByValue: true, awaitPromise: true})).result.value;
await send('Page.enable'); await send('Network.enable'); await send('Runtime.enable');

async function shoot(width, path) {
  const url = base + path.replace(/@([A-Za-z0-9_]+)/g, (m, n) => { if (!runs[n]) throw new Error(`no seeded run ${m}`); return runs[n]; });
  const mobile = width <= 500;
  await send('Emulation.setDeviceMetricsOverride', {width, height: mobile ? 844 : 900, deviceScaleFactor: 1, mobile});
  loaded = false;
  const nav = await send('Page.navigate', {url});
  if (nav.errorText) throw new Error(nav.errorText);
  if (nav.loaderId) { // a new document (a fragment change to the same page has none)
    for (let t = 0; !loaded; t += 100) { if (t > 20000) throw new Error('no load event in 20s'); await sleep(100); }
  }
  await evaluate('document.fonts.ready.then(() => 1)');
  await sleep(300);
  const status = docStatus.get(nav.loaderId) ?? 200;
  const height = await evaluate('document.documentElement.scrollHeight');
  const html = await evaluate("(document.doctype ? '<!doctype html>\\n' : '') + document.documentElement.outerHTML");
  const h = Math.min(height, 16000);
  await send('Emulation.setDeviceMetricsOverride', {width, height: h, deviceScaleFactor: 1, mobile});
  await sleep(400);
  const shot = await send('Page.captureScreenshot', {format: 'png', captureBeyondViewport: true, clip: {x: 0, y: 0, width, height: h, scale: 1}});
  return {status, h, cut: height > h, html, png: Buffer.from(shot.data, 'base64')};
}

for (const width of widthList.split(',').map(Number)) {
  for (const path of paths) {
    const slug = path.replace(/^\//, '').replace(/[^A-Za-z0-9._-]+/g, '-').replace(/^-+|-+$/g, '') || 'home';
    const name = `${width}-${slug}`;
    try {
      let timer;
      const r = await Promise.race([shoot(width, path), new Promise((_, no) => { timer = setTimeout(() => no(new Error('shot took over 45s')), 45000); })]);
      clearTimeout(timer);
      fs.writeFileSync(`${out}/${name}.png`, r.png);
      fs.writeFileSync(`${out}/${name}.html`, r.html);
      const ok = r.status < 400;
      console.log(`${ok ? 'ok  ' : 'FAIL'} ${name}.png  HTTP ${r.status}  ${width}x${r.h}${r.cut ? ' (cut at 16000px)' : ''}  ${path}`);
    } catch (e) {
      console.log(`FAIL ${name}.png  ${e.message}  ${path}`);
    }
  }
}
ws.close();
process.exit(0);
EOF

nice -n 15 node "$work/shots.mjs" "$cdp_port" "$base" "$shots" "$widths" "$work/runs.txt" "$@" </dev/null 2>"$work/node.log" | tee "$work/result.txt"
ok=$(grep -c '^ok ' "$work/result.txt")
echo "shots in $shots"
echo "shots: $ok ok, $((expected - ok)) failed"
[ "$ok" -eq "$expected" ]
