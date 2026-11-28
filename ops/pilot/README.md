# Bench v2 pilot runner (PLAN gate 6)

Draft challenges run on a few local models, graded with their full hidden suite on a throwaway
local server. Nothing reaches modelpuddle.com.

## Pieces

| file | lives at | what |
|---|---|---|
| `pilot-server.sh` | `$PILOT/bin` (installed by `setup`) | local server: `setup`, `start`, `stop`, `status`, `load BRANCH ID`, `hash ID` |
| `docker-shim.py` | `$PILOT/bin/docker` | the `docker` commands the grader runs, done natively (see Fidelity) |
| `flutter-prepare.py` | `$PILOT/bin` | the CLI's locked Flutter package preparation (`.pub-ready-*` marker) for the grader's runtime clone, offline; `load` runs it for flutter-kind challenges |
| `hardlimit` | `$PILOT/bin/hardlimit` | `hardlimit SECONDS CMD...`: ends CMD's whole process group at the limit |
| `sweep/pilot.sh` | `scratch-bench/models/scripts/pilot.sh` (live copy) | one pilot: `pilot.sh CHALLENGE MODEL` |
| `sweep/pilots.sh` | `scratch-bench/models/scripts/pilots.sh` (live copy) | the driver's pilot slot: runs `bench-v2/pilots/PENDING.txt` |
| `sweep/driver-pilot-slot.patch` | (apply to `models/driver.sh` v2) | calls the slot at each model boundary |
| `fake-ollama.py`, `e2e.sh` | here | end-to-end test with a canned model |

`$PILOT` is `~/modelpuddle-local/scratch-bench/pilot`: server binary built from this checkout,
its own SQLite DB (`data/`), image store (`docker/`), runtimes (APFS clone of `~/.puddle/runtimes`),
pilot `PUDDLE_HOME` (`home/`), logs. Server: `PUDDLE_ENV=dev` on `127.0.0.1:18080`, dev user
alice, a CLI token stored in the keychain under the origin `http://127.0.0.1:18080`.

## Why nothing reaches production

- The CLI resolves the server as `--server`, then `PUDDLE_SERVER`, then modelpuddle.com, and
  sends every request (catalog, bundles, uploads, updater) to that one origin. `pilot.sh` passes
  `--server http://127.0.0.1:18080` and unsets `PUDDLE_SERVER` and `PUDDLE_CHALLENGES`.
- Tokens are kept per origin in the keychain (service `modelpuddle`, account = origin), so the
  production token is never sent to the pilot server, and vice versa.
- Pilot runs live in their own `PUDDLE_HOME`. `bench.Unsubmitted(home, server)` is per server, so
  a shared home would let the sweep's `submit --bench --all-unsubmitted` (production) upload
  pilot runs. With a separate home it cannot see them.
- puddle runs under `sandbox-exec` with outbound network to loopback only (no DNS either). The one
  exception is `/bin/ps`, which is setuid (a sandboxed process may not exec it) and is needed by
  the quiet-machine check; it is exec'd outside the sandbox.
- `--no-download`: a missing model is an error, never a pull. The Ollama URL must be loopback.

## Fidelity: the shim against the droplet grader

The droplet grades in Linux amd64 Docker containers (Debian base images, `--network none`,
`--user 10001`, `--memory 768m`, `--cpus 1`, `--pids-limit 128`, `--cap-drop ALL`). The Mac has
no Docker, and a Linux VM with amd64 emulation would cost GBs of RAM next to the sweep's Ollama,
so the shim runs the server's unchanged grading script natively:

| droplet | pilot | effect on a verdict |
|---|---|---|
| Debian, linux/amd64 | macOS, arm64 | float/locale/path differences are possible in principle; the shim sets the images' env (`LC_ALL=C.UTF-8`, `TZ=UTC`, Go's `GOPROXY=off` and so on) |
| base images' toolchains | the CLI's pinned darwin-arm64 builds of the same versions: Python 3.12.12, Go 1.27.3, Node 22.20.0, Flutter 3.47.9 | same language versions |
| Debian's libsqlite3 (python:3.12.12-slim) | python-build-standalone's SQLite 3.50.4 | a query using a function newer than Debian's SQLite (for example `concat`, `string_agg`, `timediff`, `unistr`) can pass here and fail on the droplet. Matters for sql-* pilots: read a passing transcript's query if in doubt |
| GNU patch 2.7.6 | BSD patch, same `--fuzz=0 --batch` | the CLI's diffs are plain `diff -u`; both apply them the same |
| container, user 10001, no capabilities | `sandbox-exec`: writes only in the run's temp dir, network loopback only | same reachability for a test (`--network none` keeps loopback too) |
| `--memory 768m`, `--pids-limit 128` | not enforced | a solution that needs more memory or processes passes here and fails there |
| `--cpus 1` | `GOMAXPROCS=1` for Go, `nice 10`; load from other work | timing only; the server's 120 s grading timeout is the same, and the shim's own watchdog ends a run at 150 s |
| Dockerfile `RUN` steps | only `npm ci` runs; `apt-get`, `chmod`, `chown` are no-ops | the images' setup is mirrored in the shim (writable flutter `bin/cache`) |
| flutter base warms flutter-001 and dart-001 pub caches | the grader's runtime clone; `load` writes each flutter challenge's `.pub-ready-*` marker there (`flutter-prepare.py`, offline, from the clone's pub cache) | dart-002 (and later flutter-002) resolve here; the droplet's flutter base may need their prepare step. Without the marker every test run fails as `invalid_test_report: public report: Vitest JSON report missing or malformed` |

Why that is enough for a pilot: the pilot answers "does this challenge separate a weak, a mid
and a strong model, and are the failures the model's fault". The verdicts above can only differ
for solutions that hit a resource limit or a platform edge, which a failed-transcript read
catches. Publishing still runs the droplet's own checks: the 20-run no-flake check and the grader
self-test (gate 4) against the real containers.

## Timeouts

Every server, grader, bench and network call runs under `hardlimit`. A plain
`perl -e 'alarm N; exec ...'` does not work for Go programs (puddle, modelpuddle-server, go): the
alarm survives exec but the Go runtime catches SIGALRM and ignores it. Verified with a Go
sleeper: the alarm wrapper let it run its full 20 s, `hardlimit 2` ended it at 2 s (exit 124).
The shim has its own watchdog: a forked process that kills the run's process group at 150 s or
as soon as the shim dies (the server's `exec.CommandContext` kills only the shim).

## Use

```sh
P=~/modelpuddle-local/scratch-bench/pilot
$P/bin/pilot-server.sh start                                   # idempotent
$P/bin/hardlimit 1200 $P/bin/pilot-server.sh load feat/challenge-go-002 go-002   # publish + selftest
~/modelpuddle-local/scratch-bench/models/scripts/pilot.sh sql-002 qwen3:8b       # one pilot by hand
```

Results: `bench-v2/pilots/RESULTS.md`, one line per pilot. Per-pilot log:
`$P/logs/pilot-<id>-<model>.log`. Runs: `http://127.0.0.1:18080/r/<id>`.
