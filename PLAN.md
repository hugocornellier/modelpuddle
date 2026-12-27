# ModelPuddle: Build Plan (v2)

**Status:** pre-code. Nothing built yet.
**Last updated:** 2026-09-22 (leaderboard mechanics added)
**Previous version:** `research/PLAN-v1-2026-09-22.md` (superseded, kept for history)
**Why things changed:** `research/2026-09-22-merged-analysis.md` (Claude + Codex review)

---

## 0. What this is

**LeetCode for agent operators.** You pick a challenge (a small repo with a real bug and a
plain-English problem description), fix it by prompting a local model through the `puddle`
CLI, and stop when the tests pass. Correctness is a pass/fail gate. Ranking is by tokens used,
then human turns. Every run, profile and solution is public.

**The main value is learning.** The replay of how someone got a small model to fix something
is the product. The leaderboard is what makes people want to watch and try.

---

## 1. Core rules (decided)

1. **A challenge never changes after release.** `abc-123` means one exact codebase, one
   problem description, one set of tests, and one pinned harness config. If a challenge turns
   out to be broken, the fix ships as a **new challenge ID**. The old board is frozen and
   marked retired. It is never edited.
2. **Everything is public immediately.** Solutions, traces and profiles are all visible, and
   players may view other solutions before submitting their own.
3. **Copy-and-improve is legitimate.** If you take someone's run, tweak it, and use fewer
   tokens, you take the record.
4. **Exact ties go to the earliest submission.** Official decoding is greedy and tool output
   is normalized (see §5), so a word-for-word copy on the same setup reproduces the same score
   and loses the tie. Only a genuine improvement dethrones the holder. (Runs with interrupts,
   and runs on different hardware, may not reproduce exactly: see §6.)
5. **Pioneers are credited permanently:**
   - a **First Solve** badge on the first passing run of every challenge, forever;
   - a **record history** per board: every record holder in order, with dates and margins
     (like speedrun.com's world-record progression);
   - optionally, a "**built on** @alice's run" link when a record-setter viewed that run
     before submitting (needs a website login, so post-M0).
6. **Mode 1 "Agentic" is the main mode.** No file viewer: you only see code the model reads
   and shows in the chat. Seeing is allowed but costs tokens. Mode 2 "Assisted" (file viewer)
   may come later as a separate board.
7. **Local runs are labelled honestly:** "server-graded, self-reported." The server checks
   the patch; token counts and model identity come from the player's machine and cannot be
   proven. A hosted, verified track can come later.

---

## 2. Milestone M0: the walking skeleton

> One challenge. Several accounts. Several models. One leaderboard that compares them.

**What M0 proves:** the whole pipeline works end to end: play, submit, grade, rank, replay.

**What M0 does not prove:** that operator skill is real. All accounts are played by one person
who knows the answer after the first run. That question is answered in P5 by getting a handful
of other people to play.

---

## 3. Architecture

| Component | Choice | Notes |
|---|---|---|
| CLI (`puddle`) | **Go** | Single static binary, easy cross-compilation. A good fit, not a forced one: TypeScript or Dart would also work now that no PTY or TUI is needed in M0 |
| Harness engine | **Written in Go, no fork, no agent framework** | Reuse instead: Ollama's Go client package (MIT; exact token counts), Aider's edit formats as a reference (Apache 2.0, port with attribution), Codex's macOS Seatbelt approach as a reference (Apache 2.0). Forks rejected: general agents (Kilo, Codex, Crush) are built for the opposite goals, and Crush's FSL-1.1 licence restricts competing commercial use. Frameworks hide serialization and token counting. As a Go package, the same engine can later run server-side for a hosted track. Realistic size: 3-5k lines |
| CLI interface | **Line-oriented REPL** for M0 | Easier to test and log while the protocol is unstable. Bubble Tea TUI later |
| Running commands | `os/exec` subprocesses | **No PTY.** Separate stdout/stderr, deadlines, process-group kill, byte caps. (`creack/pty` is unsupported on Windows anyway) |
| Harness config | **Pure data**, versioned | System prompt, tools, edit format, sampler, output normalization. Challenges pin a version forever, so every future CLI must still run old versions. Old versions must never depend on old code paths. The config **ships inside each challenge download** (hash-verified), so a new harness version doesn't need a CLI update. It is **published openly** as part of the rules: players should know exactly what the model sees, and anything on players' machines can be extracted anyway |
| Challenge environment | **Per-challenge, venv-style.** `puddle` downloads the challenge's pinned Node version (official builds, checksum-verified) into `$PUDDLE_HOME/runtimes/`, then installs dependencies from the lockfile into that challenge's own folder | Challenges on different pins never collide, and **players don't need Node installed**. Downloads go through one shared cache so repeated dependencies aren't fetched twice. `$PUDDLE_HOME` (default `~/.puddle`) is relocatable, since runtimes and dependencies add up |
| Test sandbox | **OS-level sandbox around `run_tests`**: macOS Seatbelt, Linux bubblewrap or Landlock (the approach Claude Code and Codex use) | Tests run model-written code. The sandbox allows writes only inside the challenge folder, no network, no home-directory access. A venv alone doesn't do this: it pins versions, not permissions. Windows later |
| Server / API | **Go** | |
| Hosting | **The owner's DigitalOcean droplet** | One droplet for M0: site, API and grader. Caddy in front for automatic HTTPS. DNS at Cloudflare |
| Grader isolation | **Docker in M0, then gVisor** | gVisor plugs into Docker as a runtime (`--runtime=runsc`), so the switch is a flag. It needs no hardware virtualization, which droplets generally don't expose (Firecracker would) |
| Database | **SQLite** (server-side only) | Postgres later if needed |
| Traces | Files on disk | Write to temp file, hash, fsync, atomic rename, then insert the hash in the same DB transaction |
| Public site | **Go + templ + HTMX** | Server-rendered HTML so every run page is indexable and unfurls in Discord/X |
| Replay viewer | TypeScript island | Post-M0 |
| Desktop GUI | Flutter, optional, much later | |

**Not Flutter Web for the site:** Flutter's own guidance says text-rich, document-like content
suits the document-centric web, and the site is thousands of shareable text pages.

### Environments

Same code everywhere; only configuration differs.

| | Local dev (your Mac) | Production (modelpuddle.com) |
|---|---|---|
| Server | Go with hot reload (`air` + `templ generate --watch`) | Built Go binary under systemd, Caddy in front |
| Database | Its own SQLite file, deletable any time | Its own SQLite file, backed up nightly |
| Accounts | Seeded fakes (alice, bob, carol) plus a dev-only login shortcut | Real accounts only, via Sign in with Google |
| Challenges | Drafts, overwritable | Publishing **is** the release: immutable, hash-checked |
| Grader | Runs tests directly (only you submit) | Docker, then gVisor |

Rules:
- **One binary, configured by environment variables** (`PUDDLE_ENV`, `PUDDLE_DB_PATH`,
  `PUDDLE_TRACES_DIR`, `PUDDLE_BASE_URL`). No dev/prod branches scattered through the code.
- **Schema changes only through versioned migration files** in the repo, applied at server
  start in both environments. Never hand-edit the production database.
- **Accounts never cross environments.** Dev tokens only exist in the dev database, so they
  are useless against production. Tokens are stored hashed on the server.
- **The CLI picks its server with `--server` or `PUDDLE_SERVER`,** defaulting to
  `https://modelpuddle.com`. The login token is stored in the keychain **per server**, so dev
  and production logins never overwrite each other. When not pointed at production, the CLI
  shows a banner (e.g. `[DEV localhost:8080]`) so a test run is never mistaken for a real one.
- **Challenges reach production only through a publish command.** Production refuses to
  publish an existing ID with different content. That hash check is what enforces
  immutability.
- **Databases are never copied between environments.** Code, migrations and published
  challenges flow dev to production; nothing flows back except, when debugging, a single trace.
- **Before launch, production is disposable.** Your own multi-account M0 testing happens on
  the live site, then production (database and traces) is **wiped once**, before the first
  outside player. Otherwise a test account keeps the First Solve badge forever. After that,
  every rule applies, and a staging copy (e.g. `staging.modelpuddle.com`, own database) gets
  added for testing deploys.

---

## 4. The seven parts

1. **The challenge.** An immutable package: repo snapshot (single commit, no git history),
   problem description, public tests (visible, run by the agent), grade tests (server only),
   reference fix (private), pinned harness config, pinned Node version and lockfile.
   Challenges are model-agnostic (no featured model since 2026-09-23; see section 15).
2. **The CLI (`puddle`).** The chat loop: you type, the model responds and calls tools, the
   CLI executes them, repeat.
3. **The model.** Any OpenAI-compatible local runtime. Ollama is supported first.
4. **The trace.** Everything that happened, as a versioned event log. It is the score, the
   replay, and the dataset.
5. **The server.** Receives the trace and final patch, grades the patch in a sandbox, stores
   the result.
6. **The leaderboard.** One per challenge, split by model.
7. **Accounts.** Sign in with Google on the website; the CLI connects to your account with
   `puddle login` (browser flow, like Claude Code or GitHub's `gh`).

```
you type -> model responds -> tools run -> public tests -> repeat
   -> /submit -> server grades patch on pristine repo -> PASS -> row on the board
```

---

## 5. What is frozen and what is free

**Rule: settings fixed before the run are frozen. Actions taken during the run are free, and
the trace records them.**

### Frozen (pinned per challenge via its harness config)

| Frozen | Why |
|---|---|
| System prompt, tool definitions, edit format | Otherwise the board ranks prompt-template luck, and it's where hints would be smuggled |
| **Greedy decoding:** temperature 0, top_k 1, fixed seed | Makes a run repeatable, so copies tie and the dice-roll problem goes away |
| Thinking default and reasoning params (`think`, `reasoning_effort`, `preserve_thinking`) | Qwen3 thinks by default; this swings token counts by multiples |
| `num_ctx`, **set on every request** | Ollama's default silently depends on the player's VRAM (4k / 32k / 256k) |
| Automatic context-overflow policy | Needed when the player does nothing; harness context policy alone can swing results massively (43 vs 72 of 169 tasks in one study) |
| Caps: max turns, max tokens, wall clock, per-command timeout | Stops runaway loops |
| **Tool output normalization:** test results as a clean pass/fail summary with assertion messages; no timings; repo-relative paths only | Raw test output changes on every run (durations, temp-folder paths). That changes token counts and breaks the copies-tie rule |

### Free (this is the game)

- The opening prompt, every steering message, and when to interrupt.
- Context commands (see §6).
- Typing `/think` or `/no_think` in a message. Legal, recorded in the trace.
- When to run tests. When to submit.
- Model, quantization, runtime, hardware.

---

## 6. Definitions (fixed before the first submission)

- **Turn:** any human input, including an interrupt.
- **Interrupts:** every token the runtime reports as generated before the cancel counts. When
  you interrupt depends on generation speed, so runs with interrupts won't reproduce exactly
  on other hardware. Accepted limitation.
- **Tokens:** record **uncached prompt, cached prompt, completion, and reasoning** tokens
  separately. The board sorts by the total. Call it "tokens used", never "efficiency".
- **Malformed tool calls:** retry up to N times. Retry tokens count. Retries are not turns.
- **Context commands in M0:**
  - `/forget <ids>` removes messages or tool results from context from now on. Tokens already
    spent still count.
  - `/reset-to-turn N` resets **both** the conversation and the files to their state at turn N.
  - `/compact` is **deferred**: it needs a precise spec first (which model summarizes, whether
    those tokens count, determinism).
- **What the patch may touch:** files under `src/` only. The grader applies it to a pristine
  copy of the repo. Anything touching tests, configs, `package.json` or other paths is
  rejected. (Blocking only test-file edits isn't enough: configs and scripts can fake a pass.)
  Enforced **twice**: `apply_patch` refuses other paths on the player's machine, and the
  grader rejects them again on the server.
- **Network:** the agent has no network tools.
- **Model identity:** name, quant, digest, as reported by the local runtime. Displayed as
  self-reported.
- **Ties:** earliest submission wins.
- **Failed and abandoned runs:** uploaded, but private by default (the player can choose to
  publish them). They power each challenge's acceptance rate.
- **Hidden-test feedback:** the server returns pass/fail and a count ("4 of 6 hidden tests
  passed"), never which test failed. Challenges never change, so a leaked hidden test stays
  leaked forever.
- **Determinism:** greedy decoding with a single request at a time. Same hardware and build
  should reproduce a run exactly. Across different hardware, small differences are possible
  (known limitation of local runs; a hosted track would remove it).

---

## 7. Leaderboard

- One board per challenge, **filtered by model** (different models count tokens differently).
- **No featured model** (owner's call, 2026-09-23): challenges are model-agnostic and nothing
  suggests a preferred model. The board defaults to **All models** (each player's best run
  across models, with the model on each row) and can be filtered to one model. The
  `featured_model` key stays in the frozen challenge format but is ignored.
- **One row per player:** their best run. All their other runs stay viewable on their profile.
- Sort: tokens used, then human turns, then submission time.
- Each row: player, model + quant + digest (self-reported), tokens (with breakdown), turns,
  date, link to the replay.
- **First Solve** badge. **Record history** view. Optional "built on" link.
- **Acceptance rate** per challenge (passing runs / all submitted runs), like LeetCode's.
- **House baseline:** a simple one-shot run posted by ModelPuddle at release, so the first
  visitor has something to beat. Marked as the house run; not eligible for First Solve or
  records.
- Shows the harness version the challenge is pinned to.

---

## 8. Trace schema v1

Newline-delimited JSON, one file per run, schema version on the first line. Over-record
technical fields (they cost nothing and can't be recovered later). Keep personal data minimal.

```
run.start      schema_version, run_id, server_nonce, challenge_id, harness_version,
               model {name, digest, quant, num_ctx, runtime, runtime_version, chat_template_hash},
               sampler {temperature, top_k, seed, think, reasoning_effort},
               hardware {os, arch, cpu, gpu, vram_total},
               env {node_version, lockfile_hash}, started_at
user.msg       turn, text, ts
user.command   turn, command (/forget | /reset-to-turn | /tests | /submit), args, ts
user.interrupt turn, request_id, generated_before_cancel, ts
llm.request    request_id, serialized_prompt_hash, ts
llm.response   request_id, text, reasoning_text, tool_calls[],
               usage {prompt_uncached, prompt_cached, completion, reasoning},
               latency_ms, finish_reason, ts
llm.retry      request_id, reason, attempt, usage, ts
tool.call      call_id, request_id, name, args, ts
tool.result    call_id, bytes, truncated, exit_code, duration_ms, output, ts
context.change reason (overflow_policy | forget | reset), removed_ids, ts
fs.diff        unified_diff, files_touched, tree_hash, ts
test.run       passed, failed, normalized_output, ts
run.end        reason (submitted | abandoned | cap_hit), totals, final_patch_hash, ts
```

Before anything goes public (see §12): keep the full trace private for scoring, and publish a
redacted copy that the player previews first.

---

## 9. The M0 challenge

**Problem description (what the player sees):**
> The settings page keeps re-requesting the user's profile from the server. It should request
> it once per user.

**The bug (hidden):** the data hook builds an options object inline on every render and lists
it as an effect dependency. The object is new every render, so the effect re-runs, re-fetches,
sets state, re-renders, and loops.

**Why this and not v1's "missing dependency array fetches twice":** that was technically wrong.
A missing array re-runs the effect after every commit, and "twice on mount" is React Strict
Mode's development double-invoke, which `[]` does not fix.

**Tests:**
- Test behaviour, not implementation, so every valid fix passes (depend on the id,
  `useMemo`, moving the object inside the effect, and so on).
- Core assertion: after the component settles, `fetch` was called exactly once. Bound the wait
  so the buggy loop fails fast instead of hanging.
- Render **without** Strict Mode.
- Public: 3 assertions. Grade: 6 (adds user-change and loading-state edge cases).

```
challenges/abc-001/        (placeholder ID)
  repo/                    ~6 files + lockfile, vite + react + vitest, single commit, no history
  description.md           the problem text above
  tests/public/            shipped to the player
  challenge.yaml           id, harness_version, featured_model, node_version, caps,
                           allowed_paths: [src/]
  secret/                  NEVER leaves the server; never bundled or served to players
    tests/grade/           hidden grade tests
    solution.patch         reference fix
```

**Difficulty check:** a few manual runs per model to confirm it's neither trivial nor
impossible. (Measuring an actual solve rate honestly takes ~100 runs; not needed for M0.)

---

## 10. Build phases

### P0. Pre-flight (before any code)
- [x] `modelpuddle.com` is owned by the project (registered 2026-09-20; DNS at Cloudflare).
      Point it at the DigitalOcean droplet when P3 deploys
- [x] Production droplet provisioned and hardened (2026-09-22). See `ops/SERVER.md`
- [ ] Claim the `modelpuddle` GitHub name (free as of 2026-09-22); consider `modelpuddle.ai`
      (unregistered as of 2026-09-22)
- [x] Local git repo initialized (2026-09-22). All source repos stay **private**; a public
      issues-only repo may come later
- [ ] Create the private remote once the `modelpuddle` GitHub name is claimed
- [ ] Check existing employment and contract terms for IP-assignment or outside-activity
      clauses
- [x] Google Cloud: OAuth client for Sign in with Google (2026-09-22; secret on the server,
      see `ops/SERVER.md` Secrets)
- [x] Ollama's model folder moved to a large drive (2026-09-22: `~/.ollama/models` symlinks
      to `/Volumes/8TB/ollama/models`). Models not pulled yet; only needed for P1's final
      difficulty check

### P1. The challenge (no Go yet)

P1 produces a **draft**. Nothing is immutable until release, which can't happen before P2
freezes `harness@1.0.0`. So nothing in P1 is a one-way door.

- [x] Build the broken repo (2026-09-22, `challenges/abc-001/`; built by Codex, reviewed over 3 rounds)
- [x] Write public (3) and grade (6) tests, one test per file
- [x] Confirm: buggy repo fails both sets; reference fix and 4 alternative valid fixes pass
      both; 2 plausible wrong fixes fail grade (`scripts/verify.sh`, clean environment)
- [x] Write `challenge.yaml` (Node 22.20.0 pinned; featured model and caps still TBD)
- [ ] A few model runs as a difficulty sanity check. **Moved to P2:** a model can't read or edit
      the repo without the harness, so this needs P2's agent loop

### P2. The harness (`puddle`)
- [ ] `SPEC.md`: §5, §6 and §8 of this plan, frozen as `harness@1.0.0`
- [ ] **Harness config as pure data** (prompt, tools, edit format, sampler, normalization),
      loaded by version, so every future CLI can still run `harness@1.0.0` challenges
- [ ] Challenge download into its own folder under `$PUDDLE_HOME`
- [ ] Managed runtime: fetch the pinned Node version, verify its checksum, install
      dependencies from the lockfile (dependency install is the CLI's job, never the agent's)
- [ ] OS sandbox for `run_tests`, macOS first: writes only in the challenge folder, no
      network, no home directory
- [ ] Agent loop with 5 tools: `list_files`, `search`, `read_range`, `apply_patch`,
      `run_tests`. No `bash`. File tree given to the model up front
- [ ] `run_tests` returns the normalized summary; `apply_patch` refuses paths outside `src/`
- [ ] Determinism check: the same scripted session run twice on one machine gives identical
      token counts
- [ ] **Edit-format bakeoff** before freezing: whole-file vs search/replace vs native tool
      calls, on the M0 models. Measure parse success, application success, tokens. (Older data
      favoured whole-file for small models, but whole-file costs more tokens, which is the
      scored metric)
- [ ] Ollama client: greedy sampler, `num_ctx` and `think` set per request, exact usage
      accounting
- [ ] Line-oriented REPL: streaming output, interrupt, status line, commands
- [ ] Trace writer (schema v1). Failed and abandoned runs upload too
- [ ] `puddle login`: opens the browser to modelpuddle.com, the signed-in user approves
      "Connect this CLI", and the code comes back to the CLI via a short-lived local listener
      (loopback redirect). Fallback for machines without a browser: a device code typed on the
      website. The CLI receives a long-lived, revocable ModelPuddle token (never a Google token)
      and stores it in the OS keychain (macOS Keychain, Windows Credential Manager, Linux Secret
      Service) **per server**, never a plaintext file
- [ ] `--server` / `PUDDLE_SERVER` (default `https://modelpuddle.com`), with a visible banner
      when not on production

### P3. Server and site
- [ ] `POST /runs`: receive trace + patch, grade in Docker with `--network none`, pristine
      repo, `src/`-only patch, CPU/memory/time limits. Returns pass/fail and the
      hidden-test count only
- [ ] Challenge page: featured-model board with model tabs, best run per player, record
      history, First Solve badge, acceptance rate, house baseline row
- [ ] Run permalink with the full replay as plain HTML. **Escape everything and strip ANSI
      codes**: model output is untrusted
- [ ] SQLite schema as versioned migrations: users, challenges, runs
- [ ] Sign in with Google (OpenID Connect, scopes `openid email profile`, state + PKCE),
      session cookie, account created on first sign-in
- [ ] CLI authorization page ("Connect this CLI to your account?"), token issuance, a page
      listing connected CLIs with revoke; tokens stored hashed
- [ ] Privacy policy page (Google requires one for its sign-in consent screen)
- [ ] Admin command: publish a challenge (hash-checked, refuses changed content under an
      existing ID)
- [ ] Dev seed script: fake accounts, draft challenges, and a dev-only login shortcut that is
      compiled out of / refused by production
- [ ] Local dev loop: `air` + `templ generate --watch`, dev grader running tests directly
- [ ] Deploy: cross-compile `linux/amd64`, copy to the droplet, restart the systemd service;
      Caddy for HTTPS; firewall open on 22/80/443 only; SSH keys only
- [ ] Nightly production backup (SQLite `.backup` plus the traces folder), off the droplet

### P4. Play it
- [ ] Several accounts x 3 models (e.g. 4B / 8B / 14B from one family, same tokenizer)
- [ ] Confirm the whole loop, and that a verbatim copy ties and loses to the original
- [ ] Record what was learned in this file
- [ ] **Wipe production once** (database and traces) before P5's first outside player

### P5. First real signal
- [ ] Get 3-5 other people to play the challenge (and ideally a second one)
- [ ] The question: do different people get meaningfully different token counts on the same
      model? That is the evidence the leaderboard measures something

---

## 11. Out of scope for M0

GitHub sign-in (Google comes first), Postgres, hosted inference and hosted workspaces, the Bubble Tea TUI, brew,
full profile pages, Mode 2, the system-prompt track, comments and votes, `/compact`, weekly
contests. The gVisor sandbox is also deferred, but see §12.

---

## 12. Required before strangers can submit

- **Grader sandbox:** gVisor (runs on ordinary VPSs without KVM) instead of plain Docker. A
  public grader runs untrusted code.
- **Cloudflare proxy on** (DDoS protection): SSL/TLS mode Full (strict) first, then Caddy
  trusted proxies, then limit 80/443 to Cloudflare's IP ranges. See `ops/SERVER.md`.
- **Grader on its own machine:** move grading off the droplet that holds the database and the
  site, so a sandbox escape can't reach either.
- **Privacy:** private canonical trace for scoring, redacted public copy previewed by the
  player before publishing, and a way to delete a run (right-to-erasure requests will happen).
- **Terms:** a licence to publish players' prompts and traces, and licences for challenge
  repos and dependencies.
- **Site safety:** escaping, Content Security Policy, a way to report abusive content.
- **Identity:** Sign in with Google is built in M0. GitHub as a second provider is a small
  addition, and developers will want it.
- **Local safety for copied prompts, on every supported OS:** tests run model-written code
  on the player's own machine. A malicious "record" whose prompt makes the model write code
  that, say, uploads `~/.ssh` during the test run would hit everyone who copies it. The
  `src/`-only rule doesn't stop this (the malicious code lives in `src/`). The test sandbox
  (§3) closes it; P2 builds it for macOS, and Linux must be covered before strangers submit.
  Windows is the hard one.
- **Release signing and safe updates:** the CLI runs code and holds a login token.
- **A disputes policy:** what happens to existing records when a grader bug is found (the
  new-ID rule fixes the challenge, not the old board's records), and how cheating reports
  are handled.

---

## 13. One-way doors

Most things here are versionable (new harness version, new challenge ID). These are not:

1. **Calling local runs "verified."** Once said, it can't be walked back without losing trust.
2. **Publishing traces before privacy and deletion exist.** Published traces get scraped.
3. **Editing a released challenge.** It silently invalidates every row. Always ship a new ID.
4. **Branding raw token counts as "efficiency."** Say "tokens used."

---

## 14. Verified context (checked 2026-09-22)

- **Kilo League** judges on "creativity, technical quality, and how well the entry fits the
  challenge theme", with final say by the Kilo team. No metric leaderboards. Kilo supports
  local models and has an MIT-licensed CLI. Anaconda acquired Kilo on 2026-07-15 (~3M users,
  ~10T tokens/month).
- **Terminal-Bench 4.0** removed 8 tasks, 2 of them for having **public solutions**.
- **Adjacent model leaderboards** exist (`localmodel.run`, `modelfit.io`). They rank models,
  not people.
- **Parameter Golf** drew 1,000+ participants and 2,000+ submissions, backed by $1M of
  sponsored compute.
- **Hosted GPU** is cheap: RTX 4090 ~$0.14-0.74/hr, L40S ~$0.39-1.09/hr.
- **r/LocalLLaMA:** ~690k-826k members mid-2026.
- `puddle` is free as a Homebrew core formula (not reservable).

---

## 15. Decisions log

**2026-09-22: Game modes.** Mode 1 "Agentic" (no file viewer) is primary. Chosen as more
interesting and closer to where agentic work is heading. Seeing code is a toll, not a
blindfold: the model can show any file, at a token cost. Expertise ("check the effect's
dependencies") is legitimate. Local Mode 1 is honour system.

**2026-09-22: Open solutions, copy-and-improve.** Everything public immediately; viewing
before submitting is allowed; a copy that saves tokens takes the record; first solvers are
credited permanently. Reason: the main value is learning, and few players will copy. The
review recommended sealed contests instead; that was considered and **not adopted**.

**2026-09-22: Immutable challenges, no variants.** A leaderboard is for one exact challenge.
Variants would put different codebases on one board, which makes scores incomparable. The
review's seeded-variant recommendation was **not adopted**.

**2026-09-22: Adopted from the review:** no `bash`, no PTY; greedy decoding; `num_ctx` and
thinking pinned; separate token counts; `src/`-only patches on a pristine repo; corrected M0
task; line-oriented REPL for M0; M0 reframed as a pipeline test, with P5 as the first real
signal.

**2026-09-22: Leaderboard mechanics (Claude's recommendations, applied; override freely).**
Best run per player; a featured model per challenge as the headline board; failed runs
uploaded but private by default, giving an acceptance rate; hidden-test feedback limited to
pass/fail and a count. Also added from a cold re-read of v2: normalized tool output and
interrupt accounting (both needed for the copies-tie rule), harness config as pure data, local
`src/` enforcement, a pinned Node version and lockfile per challenge, house baseline runs, and
three §12 items (local sandboxing for copied prompts, release signing, disputes policy).

**2026-09-22: Per-challenge environments (owner's idea) plus a test sandbox.** Each
challenge gets its own venv-style environment: pinned Node downloaded by `puddle`,
dependencies installed into the challenge's own folder. Different pins never collide and
players don't need Node installed. Because a venv pins versions but not permissions,
`run_tests` also runs inside an OS sandbox (no network, writes only in the challenge folder).

**2026-09-22: Private repos.** All source stays in private repos; maybe a public
issues-only repo later. Repo privacy does not protect anything that ships to players (CLI
binary, harness configs including the system prompt, challenge code, public tests): treat all
of that as public. Only `secret/` (grade tests, reference fixes) is actually private, and only
because it never leaves the server.

**2026-09-22: Harness is built, not forked.** Go engine written for this purpose, reusing
Ollama's Go client and taking Aider's edit formats and Codex's sandbox approach as
references. See §3.

**2026-09-22: Hosting and environments.** The live site runs on the owner's DigitalOcean
droplet at `modelpuddle.com`. Two environments (local dev and production) share one codebase,
with separate databases and accounts. Production is disposable until the first outside player,
then wiped once; staging is added after that. See §3 "Environments".

**2026-09-22: Determinism is real on this Mac, if the cache is reset per run.** Measured with
`qwen3:4b` (temperature 0, top_k 1, seed 42, 400-token replies): cold vs cold identical, warm vs
warm identical, cold vs warm diverge (same byte both times). So greedy decoding is deterministic,
and only prompt-cache state changes the output. Rule: the harness unloads the model at the start
of every run, so identical runs replay identically and the copies-tie rule holds. Ollama's
`prompt_eval_count` does NOT shrink with cache reuse (8,014 both times), so prompt counts are
stable.

**2026-09-22: Featured-model candidate is `qwen3:4b-instruct`, not `qwen3:4b`.** Plain
`qwen3:4b` is the thinking-only 2507 model: its template always opens `<think>`, `think:false`
has no effect, and it spends thousands of tokens reasoning in the reply (6,149 in one reply;
wrong diagnosis). `qwen3:4b-instruct` answered the same question directly in 263 tokens with
the right fix. `qwen3:8b` is the older hybrid model and honours `think:false`. Both share the
Qwen3 tokenizer.

**2026-09-22: Real sign-in from M0, not hand-issued tokens.** Owner's call. The website offers
Sign in with Google; the CLI connects with `puddle login` (browser loopback flow, device-code
fallback) and receives a revocable ModelPuddle token stored in the keychain. Google never talks
to the CLI. Costs roughly a day more than the token shortcut; in return the owner signs in to
their own leaderboard the real way from the first day. Owner's part: a Google Cloud OAuth
client (about 15 minutes) and a privacy policy page.

**2026-09-22: First real solve.** With the harness history bug fixed (in a reviewer's
throwaway build), `qwen3:4b-instruct` solved abc-001 from a one-line prompt: list_files, search,
read_file, edit_file, run_tests; 9,636 tokens, 17 s, public 3/3 and hidden 6/6 (it chose the
ideal `[userId]` dependency). Two runs were identical. Also measured: seeded sampling
(temperature 0.7, top_p 0.8, top_k 20, seed 42) is just as reproducible as greedy, so the
sampler can be chosen on solve-rate evidence later without giving up the tie rule.

**2026-09-23: Blind and Informed boards (owner's call).** Using knowledge of the code or of
past solutions is a different game from solving blind: a prompt that names the exact edit
scored 1,143 to 1,362 tokens against 6,835 to 9,636 for blind one-liners, and informed play
turned into chaotic prompt golf (one model swung 1,362 to 88,870 tokens on tiny wording
changes). So every challenge has two boards: **Blind** (the headline: the player's prompts
used no knowledge of the code or of other solutions) and **Informed** (copy-and-improve
allowed, as before). The player declares the mode at every submit; retries are allowed on
both boards. Honor system, backed by public prompts (anyone can see a "Blind" run that
names the fix); the admin can relabel a run. Runs submitted before this existed count as
Informed unless relabelled.

**2026-09-23: boards keep every run (owner's call).** The board still ranks one row per player
(their best passing run on that board and model), but older runs are no longer hidden: under each
player's row, a collapsed "N more runs" lists their other runs on the same board and model, newest
first, so players can compare their own attempts. Failed runs are included, marked failed, and never
ranked.

**2026-09-23: edit_file forgives the harness's own formatting (owner's call).** Small models copied
read_file's `N: ` separator space into edit_file's old_text (one extra space on every line), got an
unexplained 0-match error, and looped until they gave up: the benchmark was measuring a display-format
trap, not guiding skill. Fix in the harness (harness 0.1.1-dev): exact match first; on 0 matches, retry
with line-number prefixes or one leading space per line removed, only if that gives exactly one match,
and say so in the tool result; otherwise an error that explains and shows the closest lines. Not a
prompt-side workaround, which would reward knowing a harness bug.

**2026-09-23: direction on depth and trust (owner's call; not yet specced).** (1) Expand to
complicated multi-prompt challenges, so diagnosis and steering over several turns matter, not only
one-shot prompt tricks. (2) Blind integrity: a Report button on runs, plus local LLMs that review
runs for rule breaches. Reviewer's notes for the spec: a deterministic first check needs no LLM: a
Blind prompt that names repo identifiers (files, functions, exact code) before any tool result in
its own trace revealed them shows outside knowledge; a prompt identical or near-identical to an
earlier public run's is a copy. The LLM judges the fuzzy cases; both flag for admin review (then
`set-run-mode` to Informed) rather than removing runs automatically. Ties into the disputes policy
already required before outside players.

**2026-09-23: demo players to fill the boards for now (owner's call).** Until real players arrive, the admin
seeds the boards with demo players: synthetic accounts, but real runs (real local models, real traces, graded
by the real grader). Every demo name carries a visible `demo` tag, and `admin demo-purge --yes` removes them all;
that purge is on the pre-launch checklist. Also: a second, medium challenge (abc-002) designed to need a few
prompts back and forth.

**2026-09-23: inference time on every run, plus a Fastest category (owner's call).** Inference time is the sum
of Ollama's prompt-processing and generation durations over the run's replies: it excludes model load, the
player's typing and idle time, and tool execution. Recorded from harness 0.1.2-dev; older runs show a `~` wall-clock
estimate and are not eligible for Fastest. Fastest ranks measured runs within the same board and model and shows
the player's hardware (chip and RAM), because speed depends on the machine.

**2026-09-23: model-agnostic challenges, one test result, generated usernames, profile pages (owner's calls).**
No featured or recommended model anywhere ("every challenge needs to be model agnostic"); boards default to All
models, filterable by model. Players see one test result, never "public" or "hidden": `All tests passed` or
`N of M tests passed`, counted from the server suite, which by convention contains every public test (challenge
authors must keep it that way; true for abc-001 and abc-002). Every account gets a generated `VerbNoun123` name
(e.g. `JuggleOtter512`) at sign-up and may change it; the Google name is never stored or shown. Profile pages at
`/u/<name>` with a GitHub-style year heatmap of runs. Fastest counts model time only (prompt processing and
generation); tool runs such as tests do not count (owner: "okay great").

**2026-09-23: leaderboard rows stay minimal (owner's calls).** The board column is `Prompts`, not `Turns` (the
run page says `Prompts` too). No depth bars; under the token total the board shows `N tokens in · M tokens out`,
labelled so it is clear what the two numbers are. Boards show exactly one row per player with nothing between
rows: the `N more runs` history rows are removed, not moved ("it doesnt belong there"). A player's full activity
belongs on their profile page.

**2026-09-23: blind runs are the point of the site (owner's call).** "i dont want to think about informed runs at all in any way, the main point of the site is the blind runs and the models that can do that are the ones i care about and wanna compare." All experiments, model comparisons, demo runs and reports are blind only. Do not run, submit or report informed runs.

**2026-09-23: header and avatars (owner's calls).** No `/ <section>` breadcrumb in the header (it read "challenge" next to "Challenges"). Signed in, the header shows a round avatar; clicking it opens a dropdown: name, Profile, Settings, Sign out. Connected CLIs moves into Settings. Default avatar: the favicon mark (only the p and ripples) in white on a colour picked at random per account from 12 validated colours, stable across renames. Players may upload a custom picture (PNG or JPEG, re-encoded to 256 px, original never kept). Before outside players: a way to report pictures (admin removal exists from P3-15).

**2026-09-23: install script and self-update (owner's calls).** Players install with `curl -fsSL https://modelpuddle.com/install.sh | sh` (macOS and Linux, arm64 and amd64) into `~/.local/bin` without sudo; the installer adds that directory to the shell profile if it is not on PATH. `puddle update` (also `puddle --update`) fetches the latest release from modelpuddle.com, verifies size and SHA-256, and replaces itself atomically; a notice at most once a day, never auto-install. Releases are published to the data dir separately from site deploys. Challenge facts no longer show Patch scope. Signed releases stay on the before-outside-players list; an update must never change how existing challenges score.

**2026-09-23: players never manage challenge files (owner's call).** The flow is install, `puddle login`, `puddle start` (plain `puddle` is the same), pick a challenge. Challenges, the pinned Node runtime and dependencies are downloaded automatically into `~/.puddle` on first play; players never see or choose a location. `--challenges` is a development override only.

**2026-10-09: context window per challenge, shown to the player (owner's call; not built yet).** Harness 0.1.2-dev pins `num_ctx` 16384 for every challenge, sized for abc-001's small React repo. On the private TPW decompile challenge (tpw-001), qwen3.8:27b reached 5/6 functions and then ran out of window: by its 23rd request the prompt was 15,755 tokens, and Ollama cut its last replies at the window edge (`done_reason: length`). Decision: the context size is part of each challenge's frozen harness config (set by the challenge, never one global default, so abc-001's scores stay comparable), and players see it: on the challenge page facts and in the CLI, with how much of the window the run is using. Memory cost per 64K window, measured from the model metadata: qwen3.8:27b about 4 GB (only every 4th layer keeps a KV cache), devstral-small-2:24b about 10 GB; so 64K fits a 48 GB Mac, and larger windows depend on the model.

**2026-10-09: thinking is the player's choice per run, on every challenge (owner's call).** Not a per-challenge pin and no new challenge ID: the player picks auto (on when the model reports the thinking capability; the default), on, or off (`t` on the challenge screen, `--think`/`--no-think`), the run records it (`run.start.think`), and the board tags runs that used it; the run page shows thinking tokens per reply. With thinking on the reply cap is 8,192 tokens (thinking tokens count toward it); off keeps the harness cap, so existing abc-001 scores stay comparable among non-thinking runs. Evidence: with thinking on, qwen3.8:27b went from 5/6 to 6/6 on the private decompile challenge and solved every private challenge; thinking runs are slower, which the Fastest board will show.

**2026-10-09: challenge IDs are `<type>-<number>` (owner's call).** `webdev-001`, `decompile-001`: lowercase, the type word says what kind of task it is, three digits, a number never reused within a type; the stack or architecture belongs in the title and facts, not the ID. abc-001 is renamed to `webdev-001` in place with its runs (`admin rename-challenge`, old URL redirects).

**2026-10-09: decompile challenges, standalone and our own (owner's call).** A second challenge kind: a small C module we write (MIT), compiled to 32-bit big-endian PowerPC with Homebrew LLVM (tools/ppc), shipped with Ghidra's pseudo-C, a Capstone listing and the machine image, graded by differential tests under Unicorn (the original function and the player's C++ on the same inputs, compared result by result). Nothing from any third-party binary: the TPW experiments that motivated this stay private. The first, `decompile-001` ("Meter": five tiny functions over a 12-byte struct, field reads and writes, flags and comparisons, no loops), is rung 1 of a ladder that gets harder one step at a time: loops and bit tricks next, then the 32-bit sentinel-address idiom, then fixed-point math. A six-function "Ledger" module (ring buffer, counted loops, an FNV-style hash) was built first and dropped as too steep for rung 1 (in git history). Players need python3 and a C++ compiler (puddle sets up the emulator venv itself); the server grades in an image with Python, Unicorn and g++.

**2026-11-27: bench harness 0.2.1-dev enforces the context window the same way for every model (owner's call, Bench v2 Phase 0).** Ollama 0.40.18 did not: MLX models treat `num_ctx` as a soft hint (one MLX run read 23,282 prompt tokens in a 16,384 window and solved), and GGUF models silently dropped old messages or shifted the window mid-reply, because the CLI never sent `truncate` or `shift`. From 0.2.1-dev (the harness flag `enforce_context_window`), every request sends top-level `truncate:false` and `shift:false`, and the window is full when a reply's prompt plus reply tokens reach `num_ctx`, or when the engine refuses the prompt as longer than the context. The run then ends `cap_hit` with cap `"context window full"`: the reply is recorded (marked `context_full`), its tool calls are not run, and the patch is whatever was applied before. The server checks, for 0.2.1-dev and later, that prompt plus reply is at most `num_ctx` on every reply except the last reply of a run that ended that way, with no tool result after it; 0.2.0-dev runs keep the old check (`prompt_eval_count` at most `num_ctx`). Every other 0.2.1-dev setting, the presets and their prompt SHA-256 equal 0.2.0-dev's, so boards are unaffected. No uploaded solve flips. Bench v2 runs on 0.2.1-dev from the start.

---

## 16. Deferred ideas (not rejected, just not now)

- **Weekly timed contests** with solutions hidden until the round ends (LeetCode's contest
  model), as an extra mode alongside the open library.
- **A hosted, verified track:** workspace and model on the server, which makes Mode 1
  enforceable and scores provable.
- **System-prompt track:** one general system prompt scored across hidden challenges.
- **Mode 2 "Assisted"** (file viewer).
- **A controlled experiment** on whether operator skill is real (independent players, several
  challenges, pre-registered success criterion). See the analysis §H.
