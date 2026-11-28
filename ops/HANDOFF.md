# ModelPuddle handoff

**Written:** 2026-09-22, about 20:45 local (Halifax); **updated 23:10** by the second managing
Claude session. **Updated 2026-09-23 ~04:30 local** by the third (Blind/Informed boards shipped). **Read this whole file before doing anything.** Then read, in order:
`PLAN.md` (v2; its section 15 "Decisions log" holds every owner decision), `ops/SERVER.md`,
`ops/codex-briefs/LOG.md` (every brief, its session and outcome, plus the **Lessons** list),
`server/API.md`, `cli/README.md`.

## 1. What this is

ModelPuddle is "LeetCode for agent operators": a player picks a challenge (a small broken repo),
fixes it by prompting a LOCAL Ollama model through the `puddle` CLI/TUI, and when the public
tests pass, submits the run. The server replays the patch, runs HIDDEN tests in a sandboxed
Docker container, and ranks passing runs in three categories: Fastest (measured inference time), Least compute (nominal FLOPs) and Fewest tokens. Every
submitted run is public. The main value is learning from each other's runs.

## 2. How we work (the owner set this up; keep it)

- **Codex implements, Claude manages.** Codex runs as the `codex2` CLI (a second OpenAI account;
  plain `codex` may be out of quota). Claude writes a brief into `ops/codex-briefs/`, launches
  Codex, **independently re-verifies everything** (never trusts Codex's report), sends
  corrections into the same session, and does all commits and deploys. Codex never commits and
  never touches the server.
- **New task:**
  `codex2 exec -C <dir> -s workspace-write -c sandbox_workspace_write.network_access=true -c approval_policy=never -c 'notify=[]' --add-dir ~/go --add-dir ~/Library/Caches/go-build -o <report.md> "$(cat ops/codex-briefs/<brief>.md)"`
- **Follow-up in the same session** (keeps its context):
  `codex2 exec resume <session-id> -c 'sandbox_mode="workspace-write"' -c sandbox_workspace_write.network_access=true -c 'sandbox_workspace_write.writable_roots=["/Users/hugocornellier/go","/Users/hugocornellier/Library/Caches/go-build"]' -c approval_policy=never -c 'notify=[]' "<brief text>"`
  (resume takes no `-C`/`-o`; run it from the right directory; its final message is at the end
  of its stdout log, after the last line that is exactly `codex`).
- **Review standards** (see Lessons in LOG.md): run tests in the clean environment
  `env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`;
  test with inputs Codex never saw; live-test TUIs with `ops/review/drive_tui.py` (pyte:
  `python3 -m venv /tmp/tuivenv && /tmp/tuivenv/bin/pip install pyte`); render TUI golden
  `.ansi` files to images with `ops/review/ansi2png.py <in.ansi> <out.png>` and view them;
  anything that runs in Docker must be verified for real on the droplet.

## 3. State right now

### CLI 0.4.2 release (branch `feat/cli-0.4.2`, 2026-11-27): read this first
- Public CLI 0.4.2 = the sweep's `scratch-bench/bin/puddle-current` (0.4.2-dev, built from 462ca7c) in everything
  model-facing: bench harness 0.2.1-dev, agent, tools, trace, prompts, minimal preset `66f6db60c452...`. Players'
  runs land on the same boards as the sweep's (boards key on track, preset and prompt SHA, not on harness or CLI
  version). Added on top, display only: "No patch" in the CLI verdict (from 20a9b50) and the sweep log's
  "machine busy:" (from 93cdc0c). Left out on purpose: 92ced98's thinking-estimate change in `agent.go`, which
  changes the trace's `thinking_tokens_est`; the run page recomputes that from the trace, so nothing is lost.
- Why 0.4.2, not 0.4.1: production runs already record CLI "0.4.1" (the quiet-gate build `bin/puddle-0.4.1-h020`
  from 529c050, harness 0.2.0-dev), so 0.4.1 keeps meaning that build. 0.4.2 follows the sweep's 0.4.2-dev.
- The harness stays "0.2.1-dev": the server only accepts the bench harnesses it knows (`server/bench.go`:
  0.2.0-dev, 0.2.1-dev), so a "0.2.1" label would be refused on upload.
- Tests: `PatientChallenge` now installs abc-001's packages from its lockfile into a shared cache
  (`PUDDLE_TEST_NODE_CACHE`, default the user cache directory), so a fresh checkout passes the full CLI suite
  without a hand-run `npm install`; the first run needs the npm registry.
- Release: `sh ops/release.sh 0.4.2` from this branch (the version comes only from the build flag
  `-X main.version`).

### Bench harness 0.2.1-dev (branch `feat/bench-harness-021`, 2026-11-27): read this first
- The CLI's bench harness is 0.2.1-dev: the same settings and presets as 0.2.0-dev, plus an enforced context window
  (`truncate:false`, `shift:false`; a full window ends the run `cap_hit` "context window full", the full reply's tool
  calls are not run). Decision and reasons: PLAN.md decisions log, 2026-11-27. Upload rules: `server/API.md`.
- Order: deploy the server first. An older server refuses a 0.2.1-dev upload (`invalid_bench_run`, unknown harness),
  so a 0.2.1-dev sweep run would sit unsubmitted until it does. 0.2.0-dev uploads are checked exactly as before.
- The house sweep (`~/modelpuddle-local/scratch-bench/models/driver.sh`) copies `scratch-bench/bin/puddle-current`
  for each new model, so a CLI built from this branch (or main after merge) goes in there between two models; the
  model being benched keeps its own copy and its harness.

### Benchmark-only site (branch `feat/benchmark-only`, 2026-11-26/27): read this first
- Owner's decisions (2026-11-26 ~22:00 EST): the site is benchmark-only. The 87 old freestyle runs are DELETED with
  their files after a fresh backup, and so are the demo players that only held them (made by
  `ops/import-demo-runs.sh`, plus the two empty ones from the rejected gemma4 `cap_hit` uploads). The owner's account
  and every real account stay. This reverses the earlier "old runs archived, never deleted" rule.
- Site (owner's scope change, same night): the challenges UI stays as it was before tonight, wiped of the old runs and
  refilled with benchmark runs. The home table keeps its columns (Acceptance, Fastest, Least Compute, Fewest Tokens;
  the " Blind" suffix is gone) and `/c/<id>` keeps its classic board with Fastest, Least compute and Fewest tokens,
  record history and run-page ranks, but both now count benchmark runs on the minimal preset at its current prompt
  version (the runs `/c/<id>?preset=minimal` shows): acceptance is passed over graded, Fastest takes only quiet runs
  (`machine_quiet` 1) with measured inference time, compute and tokens as before. One difference: every benchmark run
  comes from the owner's account, so the board ranks ONE ROW PER MODEL (its best passing run, with the player shown)
  instead of one per player. No Track or Blind/Informed tabs and no archived note; `?track=` and `?board=` (any value)
  are ignored, so old links render the normal board with 200. `?preset=`/`?prompt=` open the per-preset Benchmark
  board, and `/bench` plus the Benchmark nav link are unchanged (the lead is asking the owner whether to drop them).
  Get started and Play it say `puddle bench --preset minimal ... --submit`. Profiles count all runs and list Best
  results from the challenge board.
- Freestyle uploads (`puddle start`, `puddle submit`) are REFUSED with HTTP 410 `freestyle_closed` and a message
  pointing to `puddle bench`, rather than stored and hidden: hidden runs would pile up unseen, and the grader claims
  freestyle runs before bench runs, so they would delay the sweep. Validation, the grader and `admin demo-submit`
  are unchanged.
- CAVEAT: `puddle bench` is in CLI 0.4.0, which is NOT released (`sh ops/release.sh 0.4.0` needs the owner). Until it
  ships, the released 0.3.6 can neither play the benchmark nor upload anything, and the site's commands do not work
  for a new player. Release 0.4.0 together with (or before) this deploy.
- The delete: `admin scrap-freestyle [--yes]` (`server/admin_scrap.go`, documented in `server/API.md` "Demo
  players"), run on production by `sh ops/scrap-freestyle.sh` (dry run: stops both services, backs up the database
  and every file the delete may remove into `/var/backups/modelpuddle/<UTC>-pre-scrap`, prints the plan, restarts),
  then `sh ops/scrap-freestyle.sh --yes` (the same, then deletes only if the plan has exactly 87 freestyle runs,
  checks integrity and foreign keys, restarts, self-tests). Restore steps are in the script's header; a restore
  loses any benchmark run uploaded after that backup. Order: `sh ops/deploy-server.sh` (record `BACKUP=`), the dry
  run, read it (the kept demo players and kept import directories are listed with the reason), then `--yes`.
- Rehearsed on a fixture data dir (no production copy was available to the worker): pages before and after, the
  redirects, the script with stubbed ssh/sudo/systemctl, the 87 guard and the restore.

### Deploy 2026-11-27 00:10 UTC (benchmark track): read this first
- Production runs `feat/bench-combined` at a38802f (binary `vcs.revision` checked on the droplet), deployed with
  `sh ops/deploy-server.sh`, run by the owner from the integrate worktree; `release/new-challenges` is fast-forwarded
  to match.
- DB backup (integrity ok, 87 runs): `/var/backups/modelpuddle/20261127T000944Z-pre-deploy`. Migrations 016 to 021
  applied (016_bench, 017_bench_unique, 018_bench_machine, 019_freestyle_card_indexes, 020_bench_sampler_sha,
  021_thinking_seen); all 87 existing runs are `track='freestyle'`, their old columns identical to the backup;
  integrity_check ok. webdev-001 self-test passed (solution 3/3 + 6/6, invalid fix 3/3 + 5/6).
- Startup race seen: both services migrate at start, and the grader lost the race on 019 (`index runs_freestyle_board
  already exists`), exited, and came back clean on systemd's restart 3 s later. Each migration is one transaction, so
  nothing was half applied; serialising the migration runner is an open follow-up.
- Live checks passed: `/`, `/bench`, `/bench/custom`, every `/c/<id>` (Benchmark tab default, no bench runs yet),
  `?track=freestyle` boards show exactly the passed freestyle runs (one per player, as before), old `?board=` links
  open Freestyle, `?track=x` is 400, `/c/abc-001` still 301s, `/api/challenges` code unchanged.
- Rollback: `server/API.md` "Rolling back the benchmark track" (move bench runs aside), then deploy c9574f2; or
  restore the backup above with both services stopped.

### Update 2026-11-22/23 (five new easy challenges, tags, model sizes): read this first
- Deployed from `release/new-challenges` (head e1cf681, pushed; not in main yet). It merges P3-18 model sizes,
  P4-02 tags, and the python, go and flutter kinds. Migrations 014 and 015 ran; `admin backfill-model-size --yes`
  filled 43 runs; tags are set on every published challenge.
- DB backups (integrity checked): `/var/backups/modelpuddle/20261123T004932Z-pre-new-challenges` and
  `20261123T005902Z-pre-flutter`.
- Base images on the droplet: `modelpuddle-python-base:1` 201969c245c4 (178 MB), `modelpuddle-go-base:1`
  e92dadc2d9f9 (1.49 GB), `modelpuddle-flutter-base:1` 60d49fb62f2c (4.98 GB on disk). Build Flutter's from a
  context tarball of only the files its Dockerfile copies, made with `COPYFILE_DISABLE=1 tar --no-xattrs`.
- Live: go-001 (page 2 repeats an item) and sql-001 (COUNT(*) in a LEFT JOIN), self-tests passed. Every passing
  blind sweep run that ended `done` is uploaded with `ops/import-demo-runs.sh` and passed the live grader: 13 on
  go-001 (smallest qwen3:4b-instruct), 8 on sql-001 (smallest qwen3:8b). Results per model:
  `ops/review/new-challenges-sweep-2026-11-23.md`. Two empty demo players were left behind by the two rejected
  gemma4 `cap_hit` uploads (the user is created before submit).
- Live since 2026-11-23 06:2x UTC: dart-001 (formatDuration) and flutter-001 (missing setState), self-tests passed,
  tags set. qwen3:8b solved both blind (dart 10/10 in 27,602 tokens, flutter 6/6 in 53,025); qwen3:4b-instruct and
  llama3.2:3b failed both. After the full Flutter sweep, 12 runs are live on dart-001 and 11 on flutter-001, all
  passed by the live grader.
- Live since 2026-11-26: python-001 as medium (owner's call), self-test passed, tags lang-python domain-web task-bugfix, no runs yet.
- Was not published until 2026-11-26: python-001. No model of 14B or less solves it; qwen3:8b and qwen3:14b both wrote
  `startswith(root)`, which lets a sibling directory through, and the hidden test catches it. The owner decides:
  publish as a medium challenge (smallest solver gpt-oss:20b) or leave it. Flutter grading works on the
  1 vCPU / 2 GB droplet under the real grader limits (768 MB, 128 pids, no network): 46 to 56 s per grade against
  the 120 s limit; stub, solution, both alt fixes and the invalid fix all give the README counts.
- CLI 0.4.0 (plays the new kinds) is NOT released yet: `sh ops/release.sh 0.4.0` needs the owner. Released
  0.3.6 still sees only webdev-001 and decompile-001 (it asks for `?kinds=webdev,decompile`).
- Model sweeps (blind layman protocol) live in `/Volumes/6TB-2024/puddle-experiments/new5`: `calib.log`,
  `overnight.log`, `flutter-sweep.log`, `mlx-rerun.log`, per run logs in `logs/`, runs in `ph/runs/`. The P4-05
  Flutter scratch (`p405-scratch`, 8 GB of re-downloadable SDK archives) is deleted; its small evidence files
  (release JSON, Debian manifest, bundles) are kept in `new5/p405-evidence/`.

### Worktree update 2026-11-22 (P3-18, deployed 2026-11-23, see above)
- Model size classes are a cumulative board filter, shared by all three rankings and model tags: Any size, 4, 8, 16, 24, 32 decimal GB. Migration 014 adds nullable `runs.model_bytes`. The CLI adds `model_identity.size_bytes` from the matched Ollama list entry; `puddle models params` also prints the exact byte count. No CLI or harness version change.
- Submit and `admin backfill-model-size [--yes]` use a positive trace size, else `server/model_params.json` by digest, then name. Unknown sizes appear only under Any size. Backfill previews changes by default and fills only NULL values with `--yes`, following `backfill-compute`.
- The pre-change server accepts extra identity keys, so the CLI can ship first. To populate existing boards after deploying migration 014, review `admin backfill-model-size` and then run it with `--yes`. No deployment or production access was performed in this worktree.


### Update 2026-10-11 (Least compute category, CLI 0.3.6): read this first
- **Three ranking categories, owner's order (deployed 2026-10-11, commit 525d157):** Fastest (default), Least compute, Fewest tokens. `?sort=time|compute|tokens`. Home page columns in the same order (Fastest Blind, Least Compute Blind, Fewest Tokens Blind). Owner said the order "might change later": it is the `rankings` slice in `server/leaderboard.go` plus `defaultRanking`.
- **Least compute = nominal FLOPs = 2 × active parameters × total tokens** (prompt tokens counted on every request, exactly like the token score; nothing cached; hardware independent; "nominal" because quantization and caching are invisible to it). Shown in TFLOP. Runs carry `total_params`/`active_params` (migration 013; `compute_flops` is a generated column). The CLI measures the counts from the Ollama tensor shapes (`cli/internal/ollama/params.go`: vision tensors skipped, `_exps` tensors scaled by experts used / expert count) and sends them in `model_identity`; `puddle models params [<name>]` prints them. Older traces are completed from `server/model_params.json` (digest, then name) at submit time and by `admin backfill-compute [--yes]`. The size counterpart is `admin backfill-model-size [--yes]` (see the worktree update above).
- **Live data:** backfill complete 2026-10-11 (deploy 3160258): all 43 runs have parameter counts and compute; `server/model_params.json` covers all 13 models with runs on the live board. A run of a model missing from that table gets null compute (no Least compute row) until the table is extended (`cli/build/puddle models params` sorted by name), committed, deployed and `admin backfill-compute --yes` is run. After deploying model size classes, `admin backfill-model-size --yes` fills missing model sizes from the same table.
- **CLI 0.3.6 released** (identity params, `models params`, digest match also accepts `<name>:latest`). The run page now shows "Compute · nominal" and the run's rank in each category; the run JSON has `total_params`, `active_params`, `compute_flops`.
- **Sweep status:** stage 2 (prompt variants) finished; table in `ops/review/model-runs/RESULTS-decompile-001.md`. 20 passing stage 2 runs and the nemotron stage 1 run are NOT imported; the owner has not said whether to import them.
- Implemented directly by the managing Claude (Codex was not launchable from the session); see LOG.md.

### Update 2026-10-10 (board layout, decompile-001 model sweep): read this first
- **Board layout (owner's call, deployed 2026-10-10):** Model column comes before Player, quant in its own column after the token score; every model has a
  colour dot (`modelColors` in `server/leaderboard.go`: 12-colour palette `.model-dot.c0..c11` in style.css, assigned
  per challenge in order of first submission; the model filter tags carry the same dot). **First Solve is gone**
  (board badge, record history, run page, profile stat, API.md). Implemented by the manager directly (auto mode in a
  `claude-home` session cannot launch `codex2`); test `server/model_colors_test.go`.
- **decompile-001 model sweep running** (started 17:21 local): `ops/review/model-runs/queue.sh` over the 7 untried
  local models, runs under `/Volumes/6TB-2024/puddle-experiments` (queue log `queue-d1.txt`), results table in
  `ops/review/model-runs/RESULTS-decompile-001.md`. Passing runs are imported to the live board as they land with
  `sh ops/import-demo-runs.sh decompile-001 <run dir>` (qwen3.6:27b -> HikePearl133). Stage 2 (prompt variants and
  `--no-think` for solvers; prompts in `/Volumes/6TB-2024/puddle-experiments/stage2-prompts.md`) and failed-run import
  follow. Blind only.

### Update 2026-10-09 (decompile challenges, IDs, thinking): read this first
- **Live:** server at `93b1491`+ (migrations 010 context_window, 011 runs.think, 012 challenge kinds and
  aliases), deployed with `sh ops/ship-decompile.sh` (backup `/var/backups/modelpuddle/20261009T195518Z-pre-decompile`).
  **abc-001 is now `webdev-001`** (`admin rename-challenge`, 37 runs moved, `/c/abc-001` redirects, import copy
  renamed; the self-test takes the id from its path: `grader-selftest.sh /var/lib/modelpuddle/import/webdev-001`).
  CLI **0.3.5** released and installed for the owner (0.3.4 earlier the same day): per-challenge
  `context_window`/`max_requests_per_turn`/`max_reply_tokens`, thinking as the player's per-run choice (`t`,
  `--think`/`--no-think`, tagged on the board), harness 0.1.3-dev (loop guard), decompile challenge kind.
- **IDs are `<type>-<number>`** (owner's call): `webdev-001`, `decompile-001`.
- **Decompile challenges** (`kind: decompile`): built from our own C with `tools/ppc` (Homebrew llvm + lld,
  Capstone listing, Ghidra pseudo-C through the TPW venv's pyghidra), tested under Unicorn by the challenge's own
  `runner/`. `challenges/decompile-001` ("Meter", 5 tiny functions, rung 1) passes `scripts/verify.sh`
  (`PPC_PYTHON=tools/ppc/venv/bin/python`). Server: Python/Unicorn/g++ grading image, `decompileGradingScript`,
  bundles include `runner/`, `/api/challenges` hides non-webdev kinds unless `?kinds=`. CLI: venv with unicorn
  under `~/.puddle/runtimes/python-decompile`, needs python3 and a C++ compiler.
- **decompile-001 is live** (published 2026-10-09 with `sh ops/publish-decompile-001.sh`, which first builds the
  local base image `modelpuddle-decompile-base:1` on the droplet from `server/deploy/decompile-base.Dockerfile`:
  the grader's sandbox has no network, so challenge images build FROM it without pulling). Droplet self-test passed
  (solution 5/5 + 5/5, a wrong translation fails both). Board: qwen3.8:27b with thinking, 5/5 in one prompt,
  19,007 tokens, imported as demo player KeepQuilt1658 (First Solve). Its first draft, a 6-function "Ledger", was
  too steep (qwen3.8 with thinking 4/6, then looped re-reading the listing until the 64K window filled) and was
  dropped by the owner; the next rung, a new decompile-002, sits between Meter and Ledger.
- **Filling boards:** `ops/review/model-runs/` (layman protocol drivers; README there), then
  `sh ops/import-demo-runs.sh <id> <run dirs>`. Plain server deploys: `sh ops/deploy-server.sh` (backup, deploy,
  webdev-001 self-test). Paused 2026-10-09 by the owner after decompile-001 went live.
- The TPW private challenges and results are in `~/Downloads/theme-park-world-mac/puddle-challenges` (never publish).

### Update 2026-10-03 (git caught up with what shipped): read this first
- **Git:** CLI releases 0.2.2 to 0.3.3 and the matching site changes had shipped from an uncommitted tree while
  this file still said everything was committed. Now committed on `p2-harness`: `6bc3722` CLI as released (building it
  with the release flags gives the released 0.3.3 darwin-arm64 binary byte for byte), `c35906b` Option+Backspace word
  delete (not released yet), `f8f55b4` server as deployed (the live CSP hashes match its `theme.js` and `style.css`),
  `3ffe48b` abc-002 draft. There is no git remote, so nothing is pushed. `server/server` (plain `go build` output) is ignored.
- **Live:** puddle 0.3.3 (installer and `puddle update`); the owner's `~/.local/bin/puddle` is 0.3.3. The next release
  (`sh ops/release.sh 0.3.4`, owner runs it) would ship Option+Backspace.
- **Work mode** (`w` on the home screen, or `puddle work`; `cli/internal/work`, `cli/internal/tui/work.go`) is separate
  from the scored harness. Known issues, not fixed yet:
  - in the work chat, `m` on an empty input opens the model picker, so a message cannot start with a lowercase m;
  - num_ctx 32768 (challenges stay at 16384, so switching modes reloads the model) with no history trimming of its
    own (Ollama drops the oldest messages) and no token display;
  - only whole-file `write_file` (no edit tool) under the 2,048-token reply cap, so larger files cannot be changed; no search tool;
  - every `w` saves a session file even if unused, so empty sessions show in `/resume`;
  - Ctrl+C is ignored while an approval prompt is open.
- **Web access (work mode only; challenge harness configs are tested to have no web tools):** `web_search` needs no
  account and never asks for approval. It tries the selected Ollama (`/api/experimental/web_search`, works only when
  signed in to an Ollama account), then ollama.com with an optional API key from `puddle setup --search-key` (Keychain)
  or `OLLAMA_API_KEY`, then DuckDuckGo's keyless HTML search (`html.duckduckgo.com/html/`, parsed from its result
  markup, so a markup change there breaks it; HTTP 202 means it is rate limiting). Puddle-managed engines run with
  `OLLAMA_NO_CLOUD=1`, so only the key reaches Ollama there. `web_fetch` (`cli/internal/web`) downloads locally: public
  addresses only (checked after DNS), 10 MB, 15-minute cache, same-site redirects only, `Puddle-User` User-Agent. The
  session model then answers from the page in a separate request without tools, fenced in a random
  `untrusted-content-…` tag; pages are cut to 100,000 characters and further when Ollama answers "request (N tokens)
  exceeds the available context size". It asks once per new site (full URL shown; `a` saves the site in
  `PUDDLE_HOME/work/web.json`); common docs sites never ask. Verified end to end with qwen3:4b-instruct on
  news.ycombinator.com and go.dev/dl (61k-token page cut to 27k; about 60 s to read on the 4B model). The owner's
  Ollama is not signed in (by choice), so search uses DuckDuckGo.
- **Work mode speed and time (2026-10-07, uncommitted with web access):** opening work mode (or resuming, or choosing a
  model) loads the model in the background with work mode's options (a chat request with no messages, num_ctx 32768) and
  shows "Loading <model>… you can type while it loads"; a message sent meanwhile shows "Loading" instead of "Thinking".
  Work requests use keep_alive 30m. Each user message is saved and sent with `[Current local date and time: …]`
  appended (stored, so earlier turns never change and Ollama's prompt cache holds); resume hides it. A model chosen
  mid-session applies from the next message. The system prompt says "Do not use emojis." and `work/emoji.go` strips
  emoji (Emoji_Presentation, U+1F000..1FAFF, symbol plus U+FE0F) from streamed replies, saved replies and page answers;
  challenge mode is untouched (model-facing). Measured: hello 0.85 s, date question 0.5 s, model ready 1.1 s after
  opening with the file cached. A cold load from the external drive (models now on `/Volumes/6TB-2024`, USB, not the
  8TB) took 32.9 s on 2026-10-07 and 16.7 s on 2026-10-03. web_fetch of go.dev/doc/devel/release took 80 s on
  qwen3:4b-instruct (29,396-token page at ~400 tokens/s).
- **The owner's `~/.local/bin/puddle` is a dev build (version `dev`) since 2026-10-07**, built from the uncommitted
  tree; the 0.3.3 release is kept as `~/.local/bin/puddle-0.3.3`. `puddle update` refuses on a dev build; after the
  next release, reinstall with the install script.
- **Clean-checkout tests:** the TUI tests drive the real abc-001, so `challenges/abc-001/repo/node_modules` must exist.
  A symlinked copy is refused; clone it with `cp -Rc` (APFS, no extra disk).

### Update 2026-09-23 ~09:45 local (fourth managing session): read this first
- **Live:** P3-12 (inference time, Fastest board), P3-13/13b/13c (All models default, no featured model, one test result,
  generated usernames with rename at `/settings`, profiles `/u/<name>` with heatmap, `Prompts` column, labelled tokens
  in/out, no depth bars, no `N more runs` rows) deployed from 5b35dc7 after a verified backup
  (`/var/backups/modelpuddle/20260923T123311Z-pre-p313`); P3-14 favicon deployed from f2e0d4f. P3-15..15e (header without breadcrumb, avatar dropdown, colour avatars and uploads, inline CSS + CSP hash, preloads, view transitions, footer, privacy list) deployed 15:09 UTC from 09e40b0 after backup `/var/backups/modelpuddle/20260923T150921Z-pre-p315` (migration 008 applied: all 12 users have a colour). Self-test passed each time.
- **P3-17/17b/17c/17d live (2026-09-23 16:44 UTC, commit 1c56e92)**, deployed by the owner with `ops/ship-p317.sh` (auto mode blocked the manager from production writes in a plain `claude` session): backup `/var/backups/modelpuddle/20260923T164439Z-pre-p317` (integrity ok, 35 runs, 12 users), migration 009, self-test passed, `admin.sh grader build-bundles --yes` built abc-001 `5e7dd29a...` (21,914 bytes, byte-identical to the reviewer's local build). Live: `/api/challenges`, bundle hash matches, 21 entries, runner 0755, no maintainer files, home Get started = install, `puddle login`, `puddle start`. **puddle 0.2.0** (P2-12/12b/12c, commit c456ac0) published by the owner with `sh ops/release.sh 0.2.0`; verified with the real installer in a fresh HOME. **0.2.1** (P2-12d: Enter while connecting queues the first message; commit 380e96e) was published by the owner with `sh ops/release.sh 0.2.1` (live manifest identical to the tested build for all 4 platforms; installer installs 0.2.1; the owner's copy was on 0.2.0 and offered the update). Follow-up idea (owner's call, harness behavior): the cache reset (`Generate`, empty prompt, keep_alive 0) unloads the model, so every run's first chat reloads it; from the 8TB USB drive that is ~80 s even right after a run. Skipping the reset when `/api/ps` shows the model not loaded, or resetting without unloading, would cut that; tokens are unaffected either way. Local review rig: `/Volumes/8TB/.mp-e2e-20260923/srv.sh` (listens on 8091, base URL 8080 because only that Google callback is registered); an orphan dev server from the morning still holds port 8080 (pid 72244, auto mode would not let the manager stop it).
- **Pending, owner runs them (auto mode blocked the manager even after the owner's OK):**
  `admin.sh web assign-generated-names --yes` (renames every account, owner included) and
  `admin.sh web backfill-inference --yes` (fills `~` times for pre-0.1.2 runs). Until then demo players keep their
  old names (brook, kelp, ...), which `demo_submit.sh` uses; after the rename, use the new names.
- **Blind only** (owner, PLAN section 15): experiments, comparisons, demo runs and reports are blind only.
- **Blind Fastest demo runs (harness 0.1.2, all passed, same Mac, M4 Max 48 GB):** ripple 7.6 s, wade 9.9 s, eddy 10.3 s,
  kelp 10.5 s, marsh 11.1 s (qwen3-coder:30b), tide 12.1 s, delta 12.2 s (qwen3-coder), brook 12.8 s, reef 15.7 s
  (qwen3-coder); the rest qwen3:4b-instruct. Only qwen3:4b-instruct and qwen3-coder:30b solve blind abc-001 so far.
- **CLI releases (P2-11/P3-16):** players install with `curl -fsSL https://modelpuddle.com/install.sh | sh`; `puddle update`. Release 0.1.0 (commit a8ec7a4) published 2026-09-23 with `sh ops/release.sh 0.1.0` (files in `/var/lib/modelpuddle/releases`). Verified: installer on Linux x86_64 (droplet, temp HOME) and on the owner's Mac, where `puddle` is now `~/.local/bin/puddle` 0.1.0, signed in. To ship a new CLI: bump the version, commit, `sh ops/release.sh X.Y.Z` (never re-use a version). Every release must leave model-facing code (harness, agent, tools, trace) unchanged unless the harness version is bumped. `cli/build/puddle` is now only a dev build.

### Live on https://modelpuddle.com (droplet `modelpuddle-prod-1`)
- Google sign-in (consent screen in **Testing** mode; only listed test users can sign in). The
  owner is user #1, "Hugo Cornellier".
- CLI connection, submissions API, leaderboard `/c/abc-001`, run pages `/r/<id>`, privacy page.
- Two services: `modelpuddle` (website, NO docker access) and `modelpuddle-grader` (docker, no
  network). Challenge `abc-001` is published with hidden tests; grading image built.
- **Grading works** (P3-04/P3-04b): droplet self-test passes, solution public 3/3 hidden 6/6,
  invalid fix public 3/3 hidden 5/6, about 15 s per grade.
- **Browser Connect works** (P3-05/P3-05b, deployed 2026-09-22 ~21:40): `Referrer-Policy:
  same-origin` (no-referrer made browsers send `Origin: null`, failing CSRF), and the Connect page
  allows its loopback port in CSP `form-action` (Chrome applies it to the redirect to the CLI).
  Verified with a real headless Chrome (`ops/review/browser_login.sh`).
- **First real submission done (2026-09-23 03:10):** the owner's run `cIZyIcjyr3gDOKLKAt_jbWaY`
  passed (public 3/3, hidden 6/6), 6,835 tokens, 1 turn, First Solve, rank 1 on `/c/abc-001`.
  Submissions work under the units' sandboxes since P3-06.
- **New site design live (P3-10/10c, 2026-09-23 ~09:40 UTC):** the owner's v0 design ported into the Go
  templates, real data only, self-hosted IBM Plex (`font-src 'self'`), failed run pages public, record history,
  per-response token ledger on run pages, run history under each player (P3-09). Review tools:
  `ops/review/phone_shot.mjs` (CDP phone emulation; plain `--window-size` screenshots lie below ~500px).
- **Harness 0.1.1-dev (P2-08..08d)** fixes the edit_file loop; `cli/build/puddle` rebuilt from commit 0b63011.
  Owner's best blind run: 4,856 tokens (qwen3:4b-instruct), rank 1 on Blind; blind experiments are in LOG.md.
- **Blind and Informed boards live (P3-08, 2026-09-23 07:23 UTC).** `/c/<id>` defaults to Blind;
  `?board=informed` for the other. First Solve is per board. The owner's 6,835 run was relabelled Blind
  (owner confirmed it was blind). Relabel: `sudo /usr/local/lib/modelpuddle/admin.sh web set-run-mode <id> blind|informed [--yes]`.
  **deploy.sh does not back up the DB and the droplet has no sqlite3:** before a migration, stop both
  services and copy `modelpuddle.sqlite*` (the data lives in the WAL file) to `/var/backups/modelpuddle/<date>/`;
  verify with `python3 -c 'import sqlite3...'` on a temp copy. Run deploy as `sh deploy/deploy.sh` (not executable).
  Self-test: `sudo /usr/local/lib/modelpuddle/grader-selftest.sh /var/lib/modelpuddle/import/abc-001`.

### CLI
- `cli/build/puddle` (rebuilt 2026-09-23 04:25 local, after the P3-08 deploy) has login/logout/whoami/submit;
  every submit declares a board (`puddle submit --last --blind|--informed`; TUI `s` then `b`/`i`, esc cancels). It
  errors if a verdict lacks `mode`, so never point it at a pre-P3-08 server. It
  refuses runs cut off mid-reply (their totals would omit that request). Script mode still gives
  exactly **9,636 tokens**.

### Git
Branch `p2-harness`. For the latest commits see the 2026-10-03 update at the top of this section.

### Local review rig (full pipeline on the Mac, no Docker needed)
From `server/`: `go build -o <tmp>/mpserver .`, then with `PUDDLE_ENV=dev`,
`PUDDLE_BASE_URL=http://localhost:8080`, `PUDDLE_DATA_DIR=<abs tmp dir made with mkdir -m 2770>`,
`PUDDLE_GOOGLE_OAUTH_FILE=~/.config/modelpuddle/google-oauth.json` and nvm Node first on PATH:
1. `PATH=~/modelpuddle/ops/review/fakedocker:$PATH <tmp>/mpserver admin publish ~/modelpuddle/challenges/abc-001`
2. `<tmp>/mpserver serve` (no shim on PATH) and `PATH=~/modelpuddle/ops/review/fakedocker:$PATH <tmp>/mpserver grader`
3. Log in with a real browser: `E2E=<tmp dir> ops/review/browser_login.sh <puddle binary>`
4. `puddle submit --last --server http://localhost:8080`; afterwards
   `puddle logout --server http://localhost:8080` so no dev token stays in the Keychain.

## 4. Next steps, in order

**Finding 2026-09-23 (harness bug, blocks fair scoring):** `read_file` prints lines as `N: <code>`.
Small models strip `N:` but keep the separator space, so every line of their `edit_file` `old_text`
has one extra leading space; the exact match finds 0 and the error (`old_text occurs 0 times`) gives
no hint, so they re-read and retry the same mistake until they give up. Seen in every looping run so
far (6 of last session's, 33k to 88k tokens; 4bi-b1 blind run: 94,853 tokens, right diagnosis, empty
patch). Removing one leading space per line makes those edits match exactly once. Last session's
'informed play is chaotic' evidence was mostly this bug. Owner approved the fix: P2-08, harness 0.1.1-dev.

**Finding 2026-09-23 (qwen3:4b):** the thinking-only `qwen3:4b` never calls a tool under this harness
(`think: false`): blind prompts get about 2,500 tokens of reasoning as plain text in 1 request, then it
stops with no edit. Either drop it from suggested models or decide how the harness should run
thinking-only models.

**Finding 2026-09-23 (qwen3:8b, blind):** 0 of 17 blind runs pass (7 on harness 0.1.0, 10 on 0.1.1). On 0.1.1 its
edits apply cleanly; the code is wrong (a `useRef` without import breaks compilation, a duplicated effect, a hook
called without its argument). It solves it when told the exact edit (informed 1,143), so it fails at diagnosis
with `think: false`, not at editing. Blind, qwen3:4b-instruct is the only model that currently solves abc-001.

**Finding 2026-09-23 (qwen2.5-coder:7b):** it writes tool calls as plain JSON text (`{"name": "edit_file",
"arguments": {...}}`) instead of Ollama's structured tool calls. The harness logs `llm.malformed`, adds "Malformed
tool call. Use the native tool-calling interface.", and the model repeats the same JSON until the 25-request cap
(31k to 38k tokens, no edits). It cannot play on harness 0.1.1-dev. Option (owner's call, harness version bump):
accept a single well-formed JSON tool call in the reply text as a tool call.

**Finding 2026-09-23 (devstral:24b):** 4 of 5 runs end with an empty patch. After a tool result, its next reply reports generated tokens (e.g. `eval_count` 47) but Ollama returns `text: null` and `tool_calls: null`, so the harness sees an empty final reply and the run ends. The model is not giving up: its output is dropped, most likely a Mistral tool-call format Ollama does not parse in follow-up replies (same class as qwen2.5-coder). It passes when the first reply is the edit (informed i1: 2,590 tokens, 10.8 s). Treat as a harness/Ollama compatibility gap, not a model score. Evidence: blind/homes/f-dev-*/ traces in the b4e02301 scratchpad.

1. **Done:** owner's first submission; Blind/Informed boards (P2-07, P3-08, P3-08b). The `1 turns`
   and ungrouped-number nits are fixed.
2. **Server follow-ups (before other players):** a patch that breaks module loading is labelled
   `rejected` (invalid_test_report) instead of `failed`; pin expected public/hidden test counts
   per challenge at publish so a patch cannot pass by making tests vanish; server-side refusal of
   traces with unknown reply usage (the CLI already refuses); fix `secret/invalid-fixes/
   ref-guard.patch` (hunk header miscounted, GNU patch rejects it) in the next challenge revision.
3. Proper interrupt accounting (count tokens generated before a cancel, PLAN section 6) so that
   interrupted runs can be submitted again.

## 5. Server access and secrets

- `ssh deploy@146.190.218.146` (key `~/.ssh/id_ed25519`, no passphrase). Root and password
  login are disabled; `deploy` has passwordless sudo. Web Console in DigitalOcean is the fallback.
- Secrets: never print, log, commit or paste them. Google OAuth client:
  `/etc/modelpuddle/google-oauth.json` on the droplet, `~/.config/modelpuddle/google-oauth.json`
  on the Mac. App config: `/etc/modelpuddle/env`. Data: `/var/lib/modelpuddle` (SQLite + runs +
  challenges; mode 2770, shared by both service users).
- Caddy serves HTTPS and proxies to 127.0.0.1:8080. Rollback to the static placeholder:
  `sudo cp /etc/caddy/Caddyfile.static /etc/caddy/Caddyfile && sudo systemctl reload caddy`.
- Cloudflare DNS is grey-cloud (not proxied) on purpose; see ops/SERVER.md before changing.

## 6. Traps on this machine and server

- Two Nodes: nvm 22.20.0 (must be first on PATH) and Homebrew 20.19.2. The challenge runner
  refuses the wrong one.
- macOS `tar` adds `._*` junk files: always `COPYFILE_DISABLE=1 tar --no-mac-metadata --no-xattrs`.
- No `timeout` command on macOS.
- `gpasswd -d` prints "Removing user ..." even when the user was not a member (it then fails).
- Ollama models live on the 8TB drive via a symlink (`~/.ollama/models -> /Volumes/8TB/ollama/models`).
  Use **`qwen3:4b-instruct`** (featured). Plain `qwen3:4b` is thinking-only and rambles.
  `qwen3:8b` also works. First load from the 8TB can take about 80 seconds.
- A cold model load from the 8TB USB drive can exceed Ollama's 5-minute limit (`timed out waiting
  for llama-server to start`); the retry loads in about a second. Ollama runs as a Homebrew
  service; its log is `/opt/homebrew/var/log/ollama.log`.
- pyte ignores CSI S/T; `ops/review/drive_tui.py` emulates them. curl is not a browser: use
  `ops/review/browser_login.sh` (headless Chrome) for anything a browser does.
- The startup disk is tight (about 13 GB free). Keep big files on the external drives.
- `ripgrep` (`rg`) exists only inside Codex's sandbox and as a shell function in Claude's shell;
  scripts must not use it.
- **Local rig data dir under /private/tmp:** `mkdir -m 2770` silently drops the setgid bit there (the dir
  inherits group `wheel`, which you are not in), and the server refuses to start. Use
  `mkdir D && chgrp staff D && chmod 2770 D`. `admin demo-submit` only accepts run dirs under `<data>/import/`.
- **Backup outage 2026-09-23 (~2 min, my fault):** `sudo cp /var/lib/modelpuddle/modelpuddle.sqlite* ...` fails
  because the glob is expanded by `deploy`'s shell, which cannot read that 2770 dir; with `set -e` the script exited
  after `systemctl stop` and never restarted. Always glob inside `sudo sh -c "..."`, and start the backup script with
  `trap "sudo systemctl start modelpuddle modelpuddle-grader" EXIT`.
- **Auto mode blocks copying production data to the Mac** (the DB holds account emails). To test a migration on
  realistic data, build the pre-deploy state locally with the deployed server version (git worktree of the
  deployed commit), demo users and real run traces, then upgrade it with the new build (done for P3-13).

- **python.org Python 3.10 on this Mac has no CA certificates:** `urllib` HTTPS fails with CERTIFICATE_VERIFY_FAILED (it broke the live-check step of `ops/ship-p317.sh` after a successful deploy). Use `curl` for HTTPS checks in scripts.
- **Auto mode and Codex (2026-09-23):** a fresh session's auto mode can refuse to launch or resume `codex2`
  (`Create Unsafe Agents`, because it runs with `approval_policy=never`) and refuses to let Claude add a permission rule
  itself (`Self-Modification`); never work around either. The owner added the allow rule `Bash(codex2 exec *)` to
  `~/.claude/settings.json` (plain `claude` sessions; `~/.claude-home/settings.json` does not have it). A blanket `Bash(*)`
  rule does not count in auto mode. Launch form that works with the rule: `cd <server|cli>` as its own call, then the bare
  `codex2 exec resume <id> -c ... - < <prompt file> > <log> 2>&1` (prompt read from stdin).
- **Flutter SDK in Docker (2026-11-23):** tar run as root keeps the archive's uid, and then git inside the SDK refuses
  `/opt/flutter` as "dubious ownership"; extract with `--no-same-owner` and set `safe.directory` before the first
  `flutter` call. `flutter precache --universal` tries to fetch iOS USB artifacts even on Linux, so it fails against the
  dead download URL; the release archive already holds everything `flutter test` needs. The Flutter tool writes stamp
  files into `bin/cache` on every start, so the SDK cache must stay writable for uid 10001 (never `--read-only`).
- **Ollama model sweeps:** never run two at once. Queue each sweep behind the last with a `pgrep -f` wait loop.

## 7. The owner

- Prefers short, plain explanations; wants updates at milestones, not play-by-play.
- **Never use em dashes in any output.** Never add Co-Authored-By to commits. Never run
  `dart pub publish --force` or `flutter pub publish --force`.
- Is a prop trader, technical, quick; makes product calls fast. Decisions already made are in
  PLAN.md section 15: do not re-litigate them (e.g. open solutions with copy-and-improve,
  immutable challenges, Mode 1 "Agentic", real Google sign-in from day one).
- Was told (2026-09-22 ~21:45) that login is fixed; their first submission is the next milestone.

## 8. Open items for later (not blocking the first submission)

Before outside players (PLAN.md section 12): switch the Google consent screen to Production,
Cloudflare proxy (Full strict first), gVisor for the grader, trace redaction with player preview,
local test sandbox for copied prompts, release signing, disputes policy, GitHub sign-in,
device-code login flow. Also: the harness sampler choice (greedy vs seeded sampling, both
deterministic) should be decided on solve-rate evidence.

**Website design (2026-09-23):** a v0 prompt for a full site redesign is at `ops/drafts/v0-design-prompt.md`
(attach `brand/modelpuddle-logo.svg` and `ops/drafts/v0-refs/tui-*.png`). It asks v0 for a no-JS, no-inline-style
mockup so it ports to the Go templates under the current CSP. When porting: self-hosted fonts need `font-src 'self'`
added to the CSP (today `default-src 'none'` blocks them), and the dark theme needs a light-on-dark logo variant.
