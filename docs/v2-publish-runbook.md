# Bench v2 publish runbook

Publishes branch `feat/bench-v2-launch`: the 8 new challenges, the qualifying and v2 boards,
`/api/rounds`, harness 0.2.4-dev uploads and the rename-challenge fix. Run from the Mac, from a
checkout of this branch, by someone allowed to deploy. Host: `deploy@146.190.218.146`.

What changes for visitors:
- The 7 live challenges become the qualifying round. Its board is the board everyone sees today.
- The top 20 of the qualifying round (ties at place 20 included) run the 8 new challenges.
- `/` and `/leaderboard` keep showing the qualifying board, with a note, until a model has
  complete v2 results. From then on they rank v2 over all 15 challenges and list only the models
  with complete v2 results; a line under the board links `/leaderboard/v2` and
  `/leaderboard/qualifying` for the rest. (`PUDDLE_V2_MIN_MODELS` is no longer read.)
- `/leaderboard/qualifying` and `/leaderboard/v2` always show their own round.
- Every model keeps its results. Models below the cut are labeled "did not qualify for v2".

## Order matters

Set the v2 settings BEFORE the 8 challenges are published. With the rounds off, the overall
board ranks a model only when it has runs on every published challenge. Publishing the new
challenges first would turn every model on the home page provisional until it ran all 15.

With the settings on and the new challenges not yet published, every board is the board shown
today: the qualifying round is the 7 live challenges, and v2 does not start until all 15 are
published.

## 0. Before you start

- Confirm prod runs 6455713, the rollback target (the last deploy's record in the bench-v2 PLAN.md).
- The sweep driver must be stopped (STOP file, driver.pid gone). Driver v5.1 must never run after this publish.
- `git status` clean, branch pushed, `git log -1` is the commit you mean to ship.
- In `server/`: `go test -p 2 ./...`, `go vet ./...` and `gofmt -l .` are clean.

## 1. Settings on the droplet (before the deploy)

Add to `/etc/modelpuddle/env` (read by both `modelpuddle` and `modelpuddle-grader`):

```
PUDDLE_V2_QUALIFYING=dart-001,decompile-001,flutter-001,go-001,python-001,sql-001,webdev-001
PUDDLE_V2_CHALLENGES=dart-001,dart-002,decompile-001,decompile-002,flutter-001,flutter-002,go-001,go-002,go-003,python-001,python-002,sql-001,sql-002,webdev-001,webdev-002
PUDDLE_V2_CUT=20
```

```
ssh deploy@146.190.218.146 'sudo cp -p /etc/modelpuddle/env /etc/modelpuddle/env.pre-v2'
ssh deploy@146.190.218.146 'sudo sh -c "cat >> /etc/modelpuddle/env"' <<'EOF'
PUDDLE_V2_QUALIFYING=dart-001,decompile-001,flutter-001,go-001,python-001,sql-001,webdev-001
PUDDLE_V2_CHALLENGES=dart-001,dart-002,decompile-001,decompile-002,flutter-001,flutter-002,go-001,go-002,go-003,python-001,python-002,sql-001,sql-002,webdev-001,webdev-002
PUDDLE_V2_CUT=20
EOF
ssh deploy@146.190.218.146 'grep -E "^PUDDLE_(V2|BENCH)" /etc/modelpuddle/env'
```

Notes:
- Set `PUDDLE_V2_CHALLENGES` explicitly. Unset, it means every published challenge, so a
  challenge published later would join v2 by accident.
- Leave `PUDDLE_BENCH_MIN_HARNESS=0.2.3-dev` and its mode (strict) as they are. The server
  takes 0.2.4-dev uploads without any setting, and the floor counts them.
- The running 6455713 server ignores these lines, so writing them before the deploy is safe.
- A bad value (unknown format, a qualifying id missing from the v2 list, a number below 1)
  stops the new server at startup, and `deploy.sh`'s `systemctl is-active` check fails. Fix the
  line and restart.

## 2. Back up and deploy

```
sh ops/deploy-server.sh
```

It does three steps:
1. Stops both services, copies the database to `/var/backups/modelpuddle/<UTC>-pre-deploy`,
   restarts them, and runs `pragma integrity_check` on the copy. Write down the `BACKUP=` line.
2. Deploys HEAD's server (`server/deploy/deploy.sh`).
3. Runs the droplet self-test on webdev-001.

Check right after:

```
curl -s https://modelpuddle.com/api/rounds | python3 -m json.tool | head -20
```

Expect `"enabled": true`, `"bench_harnesses"` ending in `"0.2.4-dev"`, `"harness_floor": "0.2.3-dev"`,
`"v2_started": false`, `"home_board": "qualifying"`, and the models in today's board order. The
home page board should be today's board, with the note "Ranked on the qualifying round: 7
challenges. The top 20 go on to v2."

## 3. Publish the 8 challenges

For each id in `sql-002 python-002 webdev-002 go-002 go-003 dart-002 decompile-002 flutter-002`,
the same steps as `ops/publish-decompile-001.sh`:

```
ID=sql-002
COPYFILE_DISABLE=1 tar -C challenges --no-mac-metadata --no-xattrs \
  --exclude='.DS_Store' --exclude='._*' --exclude='__pycache__' --exclude='*.pyc' \
  --exclude='node_modules' --exclude='.dart_tool' --exclude='build' \
  -czf - "$ID" | ssh deploy@146.190.218.146 "set -e
rm -rf /tmp/$ID && tar -C /tmp -xzf -
sudo rm -rf /var/lib/modelpuddle/import/$ID
sudo mv /tmp/$ID /var/lib/modelpuddle/import/
sudo chown -R modelpuddle:modelpuddle /var/lib/modelpuddle/import/$ID
sudo chmod -R g+rwX /var/lib/modelpuddle/import/$ID"
ssh deploy@146.190.218.146 "sudo /usr/local/lib/modelpuddle/admin.sh grader publish /var/lib/modelpuddle/import/$ID"
ssh deploy@146.190.218.146 "sudo /usr/local/lib/modelpuddle/grader-selftest.sh /var/lib/modelpuddle/import/$ID" 2>&1 | tail -3
```

- Each publish should print `challenge <id> ready`, and each self-test should pass: the
  reference solution passes every hidden test, and the invalid fix fails at least one.
  Publishing an id again with unchanged content also prints `ready` and changes nothing, so a
  loop stopped halfway can be rerun from the start. go-003's self-test took about 8 minutes in
  the Mac rehearsal.
- The repo has no `challenges/webdev-001`: prod's webdev-001 is the repo's `abc-001`, renamed.
  It is already published, so this step never touches it.
- Base images: the kinds are the ones already live (go, python, flutter, decompile and webdev).
  `modelpuddle-go-base:1`, `modelpuddle-python-base:1`, `modelpuddle-flutter-base:1` and
  `modelpuddle-decompile-base:1` are already on the droplet. webdev-002 needs `node:22.20.0-slim` on the droplet first (`sudo docker pull node:22.20.0-slim`): the grader unit has no network, so publish no longer pulls it (it failed with "failed to fetch anonymous token" on Dec 1). It is
  the same image as webdev-001.
- dart-002 is kind `flutter`, and sql-002 is kind `python`, like their -001 siblings.
- dart-002 also needs a pub-ready marker for its pubspec (package `daybook`), which
  `modelpuddle-flutter-base:1` lacks: its self-test failed with "Vitest JSON report missing or
  malformed" (run-tests: "prepare these exact locked manifests first"). On Dec 1 the marker was
  added offline on top of the published image with `server/deploy/dart-002-pub-ready.Dockerfile`
  (the old image kept as `<tag>-orig`). flutter-002 shares flutter-001's manifests exactly.
- If a self-test fails, stop. Do not publish the rest. A published challenge never changes, so
  a fix means a new id (a fix to `scripts/run-tests.sh` alone can use `admin update-runner`, see
  Notes). While any v2 challenge is missing, the boards stay as they were in step 2.

Tags: give each new challenge its -001 sibling's set. Read the sibling's set first, then set it:

```
ssh deploy@146.190.218.146 'sudo /usr/local/lib/modelpuddle/admin.sh web tags'
ssh deploy@146.190.218.146 'sudo /usr/local/lib/modelpuddle/admin.sh web set-tags go-002 <tags of go-001> --yes'
```

Siblings: sql-002 and sql-001, python-002 and python-001, webdev-002 and webdev-001, go-002 and
go-003 with go-001, dart-002 and dart-001, decompile-002 and decompile-001, flutter-002 and
flutter-001. Change a tag only where the new ticket clearly differs (for example
`task-feature`).

## 4. Self-tests after the publish

```
curl -s 'https://modelpuddle.com/api/challenges?kinds=all' | python3 -c 'import json,sys; print(sorted(c["id"] for c in json.load(sys.stdin)["challenges"]))'
curl -s https://modelpuddle.com/api/rounds | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d["v2_started"], d["home_board"], d["v2_complete_models"], len(d["models"]))'
curl -s 'https://modelpuddle.com/api/rounds?model=qwen3:8b'
```

- All 15 ids are listed. `v2_started` is now `true`, `home_board` is `qualifying` and
  `v2_complete_models` is 0.
- The top 20 show `"stage": "v2 in progress"` with `"v2_challenges_done": 7`. The rest show
  `"did not qualify for v2"`.
- Pages, on a phone and on a desktop, as a visitor:
  - `/`: today's board with the qualifying note and the "v2 in progress" stage under each top 20 name.
  - `/leaderboard`, `/leaderboard/qualifying`: the divider "Below the top 20: did not qualify for v2".
  - `/leaderboard/v2`: no placed rows yet. The top 20 sit under "v2 in progress".
  - A model page in the top 20 and one below the cut.
  - `/about#rounds`.
  - `/c/sql-002` and the other new challenge pages.
- The driver's self-check (`DRIVER_SELFCHECK_ONLY=1`) now passes. Driver v6's
  `scripts/server.py` already reads `/api/rounds` with its field names (see "Driver endpoint"
  below). Check it before resuming the sweep: `python3 -I scripts/server.py accepts 0.2.4-dev`
  says yes (exit 0), `qualifies <a top 20 model>` says yes, and `board 20` lists the top 20.

## Driver endpoint

The sweep driver (v6, `scripts/server.py`) was written against a proposed
`/api/bench/v2/cut`. The server ships `/api/rounds` instead (see `server/API.md`, "Qualifying and
v2 rounds"). `server.py` now defaults to `/api/rounds` (`MP_CUT_PATH`) with these constants, so
nothing needs setting. The table is kept for reference:

| server.py constant | proposed | `/api/rounds` |
| --- | --- | --- |
| `CUT_PATH` | `/api/bench/v2/cut` | `/api/rounds` |
| `F_HARNESSES` | `bench_harnesses` | `bench_harnesses` (same) |
| `F_MODELS`, `F_MODEL`, `F_CUT` | `models`, `model`, `cut` | same |
| `F_PLACE` | `place` | `qualifying_place` (0 when not placed) |
| `F_SCORE` | `score` | `qualifying_score` |
| `F_QUAL_DONE` | `qualifying_complete` | same |
| `F_QUALIFIES` | `qualifies` | `in_top_n` |
| `F_V2_DONE` | `v2_complete` | same |

`/api/rounds` also has `harness_floor`, the qualifying and v2 id lists, and
`v2_challenges_done` per model. `?model=<name>` returns one model, or 404 `model_not_found`.

## 5. Rollback

From the least to the most drastic:

1. Boards only: delete the four `PUDDLE_V2_*` lines (or `sudo cp -p /etc/modelpuddle/env.pre-v2 /etc/modelpuddle/env`),
   then `sudo systemctl restart modelpuddle modelpuddle-grader`. The rounds turn off.
   Every page, board and JSON output is then as before. `/leaderboard/qualifying` and
   `/leaderboard/v2` redirect to `/leaderboard`, and `/api/rounds` says `"enabled": false`.
   Careful: with the 8 challenges published and the rounds off, the overall board needs runs on all 15.
   So after this step, also unpublish them (option 2) or redeploy 6455713 (option 3).
2. Hide the new challenges: there is no unpublish command. Restore the pre-publish backup
   (option 3), or rename the challenges away. Prefer option 3.
3. Full rollback: redeploy 6455713 and restore the backup from step 2.
   ```
   git worktree add --detach /path/to/scratch/rollback 6455713
   (cd /path/to/scratch/rollback/server && sh deploy/deploy.sh)
   ssh deploy@146.190.218.146 'set -e
   sudo systemctl stop modelpuddle modelpuddle-grader
   sudo cp -p /var/backups/modelpuddle/<UTC>-pre-deploy/modelpuddle.sqlite* /var/lib/modelpuddle/
   sudo cp -p /etc/modelpuddle/env.pre-v2 /etc/modelpuddle/env
   sudo systemctl start modelpuddle modelpuddle-grader'
   ```
   The restore loses runs uploaded after the backup, so stop the driver first.
   Run the webdev-001 self-test after a restore.

## Notes

- No finished run is rerun. A model's v2 Score is its existing qualifying runs (harness
  0.2.3-dev or newer, the floor) plus its runs on the 8 new challenges. Same formula,
  `100 x S x (0.90 + 0.10 x E)`, with at least 3 graded runs per challenge.
- A model that completes all 15 but is below the cut is still ranked on v2. The site does not
  stop such runs.
- `admin rename-challenge` is fixed on this branch: a second rename of the same id works, a
  stale alias is replaced, aliases follow a renamed target, and a rename that fails in the
  database leaves no folder, bundle or image tag behind. Nothing in this runbook renames.
- decompile-001 stays as published. The runner isolation fix (`fix/decompile-runner-isolation`)
  changes a model-visible file, so it would need a new revision and would drop every model's
  decompile-001 runs. It is not on this branch.
- `admin update-runner <id> <challenge-dir> [--yes]` swaps only `scripts/run-tests.sh` of a
  published challenge and keeps its id and runs. It refuses a source that differs anywhere
  else, and refuses while a run of that id is grading. It rebuilds the image under the new
  content hash and the bundle, and CLIs fetch the new bundle by its sha. Use it only for a
  runner change that cannot change any grade, such as how a failure is worded. Stop the grader
  first, run it through `admin.sh grader` (it needs docker), dry run first, then run the
  self-test. It rebuilds the image from the kind's Dockerfile, so dart-002 would lose the
  pub-ready layer added on Dec 1: re-add it after, or do not use it on dart-002.
