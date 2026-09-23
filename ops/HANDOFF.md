# ModelPuddle handoff

**Written:** 2026-09-22, about 20:45 local (Halifax), by the Claude session that has managed the
project so far. **Read this whole file before doing anything.** Then read, in order:
`PLAN.md` (v2; its section 15 "Decisions log" holds every owner decision), `ops/SERVER.md`,
`ops/codex-briefs/LOG.md` (every brief, its session and outcome, plus the **Lessons** list),
`server/API.md`, `cli/README.md`.

## 1. What this is

ModelPuddle is "LeetCode for agent operators": a player picks a challenge (a small broken repo),
fixes it by prompting a LOCAL Ollama model through the `puddle` CLI/TUI, and when the public
tests pass, submits the run. The server replays the patch, runs HIDDEN tests in a sandboxed
Docker container, and ranks passing runs by tokens used (then human turns, then time). Every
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

### Live on https://modelpuddle.com (droplet `modelpuddle-prod-1`)
- Google sign-in (consent screen in **Testing** mode; only listed test users can sign in). The
  owner signed in successfully: user #1, "Hugo Cornellier".
- CLI connection endpoints (`/cli/connect`, `/api/cli/token`, `/api/me`, `/settings/cli`).
- Submissions API, leaderboard page `/c/abc-001`, run pages `/r/<id>`, privacy page (owner
  approved; contact hugo.cornellier@gmail.com).
- Two services: `modelpuddle` (website, user `modelpuddle`, NO docker access) and
  `modelpuddle-grader` (user `modelpuddle-grader`, in `docker` + `modelpuddle`, no network).
- Challenge `abc-001` is PUBLISHED (with hidden tests) and its grading image is built.
- **Known bug: grading currently runs ZERO tests.** Cause found: the grader copies tests into
  `tests/public/` and `tests/grade/`, but the tests import `../src/...`, which only resolves from
  directly inside `tests/`. Fix in progress (P3-04 below). Zero runs have been submitted.

### In progress: two Codex workers may still be running
Check with `pgrep -fl "codex exec"`.
1. **P2-06b wiring** (session `01a0ca86-0a82-7840-8115-1b3951e87afb`, in `cli/`): adds
   `puddle login|logout|whoami|submit`, the signed-in name in the TUI header, and `s` on the
   results screen to submit. Uses the already-reviewed `cli/internal/account/` package.
2. **P3-04 grader layout fix** (session `01a0cb48-c380-78c2-bf9c-efe457a834c6`, in `server/`).

Their stdout logs (may be cleaned up; the sessions themselves persist in `~/.codex2`):
`/private/tmp/claude-501/-Users-hugocornellier/07ac954a-a312-41ae-b236-69a4529aa262/scratchpad/p26b_log.txt`
and `.../scratchpad/p3d_log.txt`. A file `p26b_done.txt` / `p3d_done.txt` appears there when
each finishes.

### Git
Branch `p2-harness`. Commits: `654be2b` initial, `4b20ca0` P1 challenge (also on `main`),
`c724ab8` P2 harness, `fe7f117` P3-01 server (deployed). **Uncommitted but accepted:** the TUI
(P2-04/P2-05), `cli/internal/account/`, server slices P3-02 + P3-03 (**deployed but not
committed**), challenge.yaml fields, ops notes. Do not commit `cli/` or `server/` while a worker
is editing them; commit each area once its worker is reviewed. Never add Co-Authored-By.

## 4. Next steps, in order

1. **When P2-06b finishes: review it**, then get the owner connected (they are WAITING for this):
   - clean-env `go vet` + `go test ./...` in `cli/`; script mode must still give exactly
     **9,636 tokens**: `puddle play ../challenges/abc-001 --model qwen3:4b-instruct --script <file>`
     with the one line `The settings page keeps re-requesting the profile. Please fix it and run the tests.`
   - `drive_tui.py` at 100x30 and 80x24.
   - End-to-end login against a LOCAL dev server: in `server/`, run with `PUDDLE_ENV=dev`,
     `PUDDLE_BASE_URL=http://localhost:8080`, `PUDDLE_DATA_DIR=<tmp>`,
     `PUDDLE_GOOGLE_OAUTH_FILE=~/.config/modelpuddle/google-oauth.json`; get a session via
     `/dev/login?as=alice` (curl cookie jar), then drive `puddle login --server http://localhost:8080`
     with curl playing the browser (GET the connect URL, POST the form with its CSRF token,
     follow the redirect to the loopback callback).
   - Rebuild the owner's binary: `cd cli && go build -o build/puddle ./cmd/puddle`.
   - Tell the owner: `cd ~/modelpuddle/cli && ./build/puddle login` (browser opens, click
     Connect), then `./build/puddle` to play.
2. **When P3-04 finishes: review it**, then `cd server && sh deploy/deploy.sh`, then on the
   droplet `sudo /usr/local/lib/modelpuddle/grader-selftest.sh /var/lib/modelpuddle/import/abc-001`.
   Expect: the reference solution passes public 3/3 and hidden 6/6; the invalid fix passes public
   and FAILS hidden. Only then tell the owner to submit.
3. **Owner's first submission:** play in the TUI, `/done`, press `s`. Check the run on
   `https://modelpuddle.com/c/abc-001`. Their first passing run gets the permanent First Solve.
4. Commit the accepted work (selectively, per area).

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
- The startup disk is tight (about 13 GB free). Keep big files on the external drives.
- `ripgrep` (`rg`) exists only inside Codex's sandbox and as a shell function in Claude's shell;
  scripts must not use it.

## 7. The owner

- Prefers short, plain explanations; wants updates at milestones, not play-by-play.
- **Never use em dashes in any output.** Never add Co-Authored-By to commits. Never run
  `dart pub publish --force` or `flutter pub publish --force`.
- Is a prop trader, technical, quick; makes product calls fast. Decisions already made are in
  PLAN.md section 15: do not re-litigate them (e.g. open solutions with copy-and-improve,
  immutable challenges, Mode 1 "Agentic", real Google sign-in from day one).
- Is currently WAITING for `puddle login` so they can connect and submit a run.

## 8. Open items for later (not blocking the first submission)

Before outside players (PLAN.md section 12): switch the Google consent screen to Production,
Cloudflare proxy (Full strict first), gVisor for the grader, trace redaction with player preview,
local test sandbox for copied prompts, release signing, disputes policy, GitHub sign-in,
device-code login flow. Also: the harness sampler choice (greedy vs seeded sampling, both
deterministic) should be decided on solve-rate evidence.
