# Codex work log

Codex (`codex2`, gpt-5.6-sol, reasoning xhigh) is the implementer. Claude writes briefs,
reviews every result independently, sends corrections, and does all commits. Codex never
commits.

Standard invocation:
```
codex2 exec -C <workdir> -s workspace-write \
  -c sandbox_workspace_write.network_access=true -c approval_policy=never -c 'notify=[]' \
  --add-dir ~/.npm -o <report.md> "$(cat ops/codex-briefs/<brief>.md)"
```
Follow-ups go to the same session: `codex2 exec resume <session-id> "<feedback>"`.

| Date | Brief | Session | Branch | Outcome |
|---|---|---|---|---|
| 2026-09-22 | P1-01-challenge | 01a0ca5e-c009-7933-afc9-8a47628d2bf5 | p1-challenge | Delivered; review found 4 issues (2 blockers): valid cache fix failed, regression check vacuous (0 tests ran), Node pin unenforced, temp dir in package |
| 2026-09-22 | P1-02-review-fixes | same session (resume) | p1-challenge | 4 findings fixed and independently verified; new blocker: verify.sh depends on ripgrep bundled only in Codex's sandbox (fails everywhere else) |
| 2026-09-22 | P1-03-portability | same session (resume) | p1-challenge | **Accepted.** 21/21 independent checks pass in a clean env. Noted deviation: unrequested `VERIFY_TEST_ROOT` override (can only cause false failures, never a false pass; accepted) |
| 2026-09-23 | P1-04-challenge-abc-002 | 01a0ca5e (resume) | p2-harness | running |
| 2026-09-22 | P2-01-harness-v0 | 01a0ca86-0a82-7840-8115-1b3951e87afb (model now reports gpt-6-sol) | p2-harness | Delivered; review: Ctrl-C mid-reply ends the run (blocker), no cache reset (determinism), no reply cap, thinking-model trap, narrow malformed detection, stale Ollama client |
| 2026-09-22 | P2-02-review-fixes | same session (resume) | p2-harness | Fixes verified. Reviewer then found why the model loops: assistant turns sent with empty role (dropped by the template); plus suite-error miscount, random tool-call ids |
| 2026-09-22 | P2-03-history-bug | same session (resume) | p2-harness | **Accepted.** Reviewer's own runs: qwen3:4b-instruct solves abc-001 (public 3/3, hidden 6/6), 9,636 tokens, identical texts and request hashes across runs, suite errors fixed |
| 2026-09-22 | P2-04-tui | 01a0ca86 (resume) | p2-harness | Delivered; live run in a terminal emulator: play screen garbles while streaming, bottom cut off, input dropped while working; results banner broken |
| 2026-09-22 | P2-05-tui-fixes | 01a0ca86 (resume) | p2-harness | **Accepted.** Reviewer's live pyte run at 100x30: no garble, fits the window, Claude-style input, model label, /done mid-reply works |
| 2026-09-22 | P2-06b-wire-account | 01a0ca86 (resume) | p2-harness | **Accepted.** Clean-env tests green; script mode 9,636 tokens; drive_tui fits at 100x30 and 80x24. Reviewer E2E against a local dev server (grader via a docker shim): login via curl-as-browser, whoami, `submit --last` PASSED 3/3 + 6/6, TUI `s` verdict + permalink, second `s` did not resubmit, logout clears Keychain. Follow-ups (P2-06c): streaming reply sits at 2 spaces then jumps to 4 on completion; `1 turns` and ungrouped digits in `submit` output; em dashes in help/results text; runs with an interrupted reply submit with that reply's tokens uncounted (should be refused) |
| 2026-09-22 | P2-06c-cli-polish | 01a0ca86 (resume) | p2-harness | Reviewed live: script mode 9,636; streaming indent fixed; interrupted run refused by `submit` and results screen with no upload; honest run still submits (CLI + TUI, one upload, no resubmit); no em dashes left. Missed: TUI verdict still `1 turns` |
| 2026-09-22 | P2-06c2-cli-polish-fixes | 01a0ca86 (resume) | p2-harness | **Accepted (P2-06c + c2).** Live: script mode 9,636 with `1 turn`; interrupted run shows only the refusal; honest TUI submit uploads once, `1 turn`; View no longer reads the trace. Owner binary rebuilt |
| 2026-09-23 | P2-07-blind-informed | 01a0ca86 (resume) | p2-harness | **Accepted.** Clean-env vet/tests green. `submit` with no mode, both, or on a non-submit command fails before upload. Live TUI with qwen3:4b-instruct against the P3-08 dev rig: 100x30 `s`, esc (nothing sent), `s` `b` -> `PASSED · Blind`, second `s` no-op; 80x24 short prompt fits, `s` `i` -> `PASSED · Informed`; exactly 2 runs created. `puddle submit --last --informed` -> `PASSED · Informed`. Note: the CLI errors if the verdict has no matching `mode`, so deploy the server first |
| 2026-09-23 | P2-08-forgiving-edit | 01a0ca86 (resume) | p2-harness | **Works, with gaps (P2-08b).** Clean-env tests green. Replay of 144 real failed edits from 26 old runs: 44 now apply via the one-space fallback, all correctly indented; 28 near-misses get the region hint. Live blind round 2 (qwen3:4b-instruct, 10 prompts): 6 pass hidden (round 1 on 0.1.0: 1 of 7); 4 runs rescued mid-run. Still looping: extra space on the first line only; and a model writing its intended code into old_text past the 12-line hint |
| 2026-09-23 | P2-08b-edit-first-line-and-pinpoint | 01a0ca86 (resume) | p2-harness | **Accepted after two corrections.** First-line fallback rescued a live run (r3 b8: 4,856 tokens, best blind so far). P2-08c: the first-line fallback matched mid-line (reviewer counterexample: `count++` inside `total_count++`); now only matches at line start after whitespace, edited at the validated position. P2-08d: the pinpoint error pointed at the stray space instead of the real difference when the model's last line lacked the extra space (live r3 b5: model repeated the same old_text 8 times); now aligns per line and reports file line 27 (fixture from the live trace). Remaining loops are the model's own (qwen3:8b resends an old_text that matches nothing, 13 times). **Round 4 on the final build** (qwen3:4b-instruct, 13 blind prompts): 9 pass hidden 6/6, no loops (max 16,617 tokens; the 147,016-token run now stops); best 4,856 reproduced exactly |
| 2026-09-23 | P2-09-inference-time | 01a0ca86 (resume) | p2-harness | **Accepted (with P2-09c).** First attempt killed at 07:32 when the managing session ended; resumed with the partial edits and finished. Harness 0.1.2-dev (config differs from 0.1.1 only in the version). Reviewer: clean-env vet and tests green with -count=1. Live run on real Ollama, qwen3:4b-instruct with the record prompt b8: 4,856 tokens (4,171/685), identical to 0.1.1; inference 9.0 s (8,989 ms) although the first reply waited 89 s on a cold model load (excluded, as intended; wall clock would have said ~99 s); per-reply values re-sum exactly; hardware `Apple M4 Max, 48 GB`. Submitted through the real CLI (browser login) to the P3-12 dev rig: verdict `Score: 4,856 tokens (4,171 in / 685 out), 1 turn, 9.0 s`, stored `measured` 8,989. The CLI refuses a 0.1.2 trace with one reply's durations stripped |
| 2026-09-23 | P2-09c-footer-and-legacy-verdict | 01a0ca86 (resume) | p2-harness | **Accepted.** At 100 columns the play footer had lost its key hints (the long status left no room, so `esc stop` vanished; the goldens hid it). Now the long status is used only when it fits with a hint, otherwise a compact one; `esc stop` is the last hint kept. Legacy verdicts say `inference time unavailable` |
| 2026-09-23 | P2-10-agnostic-and-one-result | 01a0ca86 (resume) | p2-harness | **Accepted (with P2-10b).** No featured model: the picker starts on the last-used model (else first installed, alphabetical), no star; script/plain play reuse the last model and list installed models when none is set. One test result instead of public/hidden. Review: local runs only execute the included tests, so "All tests passed" locally would mislead (full suite can still fail on submit); P2-10b says "All 3 included tests passed" / "2 of 3 included tests passed", banner INCLUDED TESTS PASSED / DID NOT PASS, and styling now comes from counts, not the display string. Submit verdict keeps "All tests passed" / "N of M tests passed" (full suite). Re-verified by the fourth managing session: clean-env go vet + go test -count=1 green, golden screens rendered and viewed, model-facing tool output unchanged (token counts stay comparable). P2-10b resumed once after the 08:26 session kill; its run had finished (exit 0). |
| 2026-09-23 | P2-11-version-and-update | 01a0ca86 (resume) | p2-harness | **Accepted.** `puddle --version`, `puddle update` / `--update` (`--check`), daily notice, `cli/scripts/release.sh`. Re-verified: no model-facing package changed; clean-env tests uncached; end to end with two real release builds served locally: 0.0.1 found and installed 0.0.2 (atomic), then "up to date"; a tampered sha256 was refused and the binary stayed byte-identical. |
| 2026-09-23 | P2-12-challenges-from-server | 01a0ca86 (resume) | p2-harness | **Accepted (with P2-12b, P2-12c).** Owner ran installed 0.1.0: `open ../challenges`; no challenge download, no pinned Node, no deps). Killed 13:05 local mid-test when the managing session hit its limit (tree did not compile yet: duplicate import in tui/catalog.go); resumed ~13:25 from a plain `claude` session with P2-12b folded into the same round |
| 2026-09-23 | P2-12b-puddle-start | 01a0ca86 (same round as P2-12) | p2-harness | **Accepted.** `puddle start` == plain `puddle` (live: both forms ran the full new-player flow). Reviewer: clean-env gofmt/vet/go test -count=1 green; harness config, trace, go.mod unchanged (model-facing diff is only which `node` runs tests: runtime bin first on PATH). Security read of archive.go/node.go/store.go: path, size, type and parent-symlink checks sound; bundle entries allowlisted client-side too; Node verified against SHASUMS256.txt. Nit (not fixed): Node-archive symlink targets are checked lexically, so a chain like `d -> .` plus `x -> d/../y` could point outside the runtime dir (no write-through is possible and the archive is checksum-verified). Live review (fresh HOME on the 8TB drive, PATH without Node, local rig): first start downloaded the bundle, Node 22.20.0 (SHASUMS-verified) and ran `npm ci --ignore-scripts` (320 MB per player, mostly Node); blind prompt b8 on qwen3:4b-instruct gave **4,856 tokens (4,171/685), identical to the repo copy**; workspace tree identical to earlier runs. Offline (server unreachable): `play abc-001` used the ready copy, 4,856 again, tests 3/3. The run, submitted with `admin demo-submit` to the local grader: PASSED, all tests. Blocker found: bundled runner not executable (P3-17d) |
| 2026-09-23 | P2-12c-setup-screen-polish | 01a0ca86 (resume) | p2-harness | **Accepted.** While first-time setup runs, the challenge page shows the step and `First time only.` in the description area, `Included tests  -`, hint `Setting up…`. Live (fresh HOME, `puddle start`): screen as specified, then `INCLUDED TESTS PASSED`, 4,856 tokens. Presentation only; harness/trace/go.mod unchanged |
| 2026-09-23 | P2-12d-enter-while-connecting | 01a0ca86 (resume) | p2-harness | **Accepted, published as 0.2.1 by the owner.** Enter while connecting queues the first message; one loading line `◐ Loading <model> in Ollama… A first load can take a few minutes.`; esc/ctrl+c cancel the connection. Reviewer: clean-env tests green; agent.go diff only threads a cancel context into Identity/ResetCache (prompt, tools, messages unchanged). Live with a proxy delaying the cache reset 25 s (`POST /api/generate`): one loading line; Enter queued (`↳ queued: …`, input cleared); sent automatically once ready; 4,856 tokens, `INCLUDED TESTS PASSED`. Also seen: the reset unloads the model (keep_alive 0), so the first chat reloads it from the 8TB drive (~80 s). Before this: **0.2.0 published by the owner** (`sh ops/release.sh 0.2.0`; live manifest sha256 == local build). Reviewer: real `install.sh` into a fresh HOME installed 0.2.0 and added PATH to `.zshrc`; owner's 0.1.0 reports "puddle 0.2.0 is available". Plain `puddle` from `/` against modelpuddle.com: list, first-time setup from production (reached play in 23-38 s), but the model was cold on the 8TB USB drive and the play screen sat on `Connecting to Ollama…` (~7 min) with Enter ignored (`m.busy && m.cancel == nil` returns early; pre-dates 0.2.0) and the connecting text shown twice (new in P2-12). Driver fixed to wait for the reply before `/done` |
| 2026-09-22 | P3-01-server-auth | 01a0cb48-c380-78c2-bf9c-efe457a834c6 (server/) | p2-harness | **Accepted + deployed.** Security review passed; note: rate limiter keys on RemoteAddr (all 127.0.0.1 behind Caddy) |
| 2026-09-22 | P3-02-submit-grade-leaderboard | 01a0cb48 (resume) | p2-harness | Delivered, not deployed: sandbox + validation good, but grading runs inside the web process, which would need the docker group (root-equivalent). Codex flagged it itself |
| 2026-09-22 | P3-03-separate-grader | 01a0cb48 (resume) | p2-harness | **Accepted + deployed.** Two users, website has no docker, grader has no network. Droplet self-test then found grading runs zero tests |
| 2026-09-22 | P3-04-grader-layout | 01a0cb48 (resume) | p2-harness | **Accepted + deployed.** Reviewer ran the real script with real vitest: buggy 2/3 + 3/6, solution and 4 alt fixes 3/3 + 6/6, both invalid fixes 3/3 + 5/6. Droplet self-test: solution passes, but fixture `ref-guard.patch` does not apply with GNU patch (hunk header miscounted). Follow-ups: a patch that breaks module loading is labelled `rejected`/invalid_test_report instead of `failed` (never passes; label only); pin expected test counts per challenge before strangers |
| 2026-09-22 | P3-04b-selftest-fixture | 01a0cb48 (resume) | p2-harness | **Accepted + deployed.** Self-test uses `empty-dependencies.patch`; diagnostic lines cut to 500 bytes. Droplet self-test PASSED: solution public 3/3 hidden 6/6; invalid fix public 3/3 hidden 5/6 (~15 s per grade) |
| 2026-09-22 | P3-05-csrf-origin-null | 01a0cb48 (resume) | p2-harness | **Accepted.** Owner hit `invalid CSRF token` on Connect: `Referrer-Policy: no-referrer` makes browsers send `Origin: null` on form POSTs. Confirmed with real headless Chrome 153 (Origin "null" -> 403). Fix: `same-origin` plus a browser-style test. Real Chrome then showed a second blocker (P3-05b) |
| 2026-09-22 | P3-05b-form-action-loopback | 01a0cb48 (resume) | p2-harness | **Accepted + deployed (with P3-05).** Connect page alone gets `form-action 'self' http://127.0.0.1:<port>`. Real headless Chrome: Origin sent, 303 followed to the CLI callback, CLI signed in. Production now sends `Referrer-Policy: same-origin` |
| 2026-09-23 | P3-06-restrict-suid-sgid | 01a0cb48 (resume) | p2-harness | **Accepted + deployed.** No special mode bits requested (setgid inherited from the 2770 data dir); startup check for 2770; 500s and grading errors logged; `admin storage-probe` on the submit storage path; `grader-selftest.sh` runs every step under the installed units' own properties via systemd-run. Droplet: all steps pass inside the sandboxes; `runs/` created drwxrws--- modelpuddle |
| 2026-09-23 | P3-07-admin-delete-run | 01a0cb48 (resume) | p2-harness | **Accepted + deployed.** `admin delete-run` (dry run by default, row then directory, refuses grading, symlink-safe) and `deploy/admin.sh` sharing `unit-run.sh` with the self-test. Used on the reviewer's two informed runs (K23s37UP..., 2LfrU3g2...): both gone, boards back to the owner's 6,835. Nit: `unit-run.sh` reverses property order (harmless: no repeated keys) |
| 2026-09-23 | P3-08-blind-informed-boards | 01a0cb48 (resume) | p2-harness | **Accepted + deployed (with P3-08b) 2026-09-23 07:23 UTC.** DB backed up first (services stopped; `/var/backups/modelpuddle/2026-09-23-pre004/`, integrity ok). Droplet self-test passed after deploy. Owner said their 6,835 run was blind: relabelled, now Blind First Solve. First attempt was killed mid-turn when the managing session hit its limit; resumed with the partial edits and finished. Reviewer: migration 004 on a real pre-004 dev DB (8 runs, all became `informed`; CHECK rejects other values); raw API probes `expert`, `Blind`, empty, repeated and conflicting `mode` all 400 with no run created, missing -> `informed`; boards separate, First Solve per board; `set-run-mode` dry run, `--yes`, unknown/invalid/grading refused; relabelling the oldest run to Blind moved Blind's First Solve to it |
| 2026-09-23 | P3-08b-mode-polish | 01a0cb48 (resume) | p2-harness | **Accepted.** `run not found: <id>`; run page `Mode: Blind`, `1 turn`; thousands grouped on run page, board and home (`9,636 (8,433/1,203)`). Verified on the dev rig |
| 2026-09-23 | P3-09-run-history | 01a0cb48 (resume) | p2-harness | **Accepted (with P3-09b).** One board-wide query; collapsed `N more runs` under each ranked row, newest first, failed marked, rejected/queued excluded; `1 turn` fix. P3-09b: board table in an `overflow-x:auto` box, header wraps under 520px, `th` nowrap. Reviewer measured with CDP phone emulation (390px, mobile): board and run page lay out at exactly 390px; production before this laid out at 572px (overflow predates P3-09). Plain `--window-size` headless screenshots are misleading below about 500px; use `ops/review/phone_shot.mjs` |
| 2026-09-23 | P3-10-site-design | 01a0cb48 (resume) | p2-harness | **Accepted + deployed.** Owner's v0 design ported into the Go templates (no Node/Tailwind): self-hosted IBM Plex (OFL) with only `font-src 'self'` added to the CSP; real data only (mock runs, HOUSE row, brew install and the design's privacy text dropped). Failed run pages made public (privacy policy: everything submitted is public; P3-09 history already linked them). Reviewer, real headless Chrome with CDP emulation at 1280 and 390: every page fits, fonts load, no CSP violations; clicked Sign out (header flips to Sign in) and Revoke (7 -> 6 active CLIs); real `puddle login` through the new Connect page signed in; `/auth/google/start` 302s to Google. Polish round: Harness TBD hidden, description line breaks joined, favicon. Follow-up (P3-10c, deployed): leaderboard dates, View, rank, turns and tokens nowrap (production showed `Vie`/`w` with a real name); phone order is intro, board, facts. Verified with a long dev name at 1280 and 390 |
| 2026-09-23 | P3-11-demo-players | 01a0cb48 (resume) | p2-harness | **Accepted + deployed.** Migration 005 `users.demo`; `admin demo-user create`, `demo-submit` (same validation and storage path as POST /api/runs; only from `$DATA_DIR/import/`), `demo-list`, `demo-purge [--yes]`; `demo` tag on every surface. Correction: Codex had made Google sign-in REJECT names failing the demo-name rules (empty, >100 bytes, surrounding spaces); now normalized (trim, strip controls, 100-byte rune-safe cap, fallback `Player`). Reviewer on the dev rig: duplicate/bad names, real users and bad modes refused; two demo runs graded (passed/failed) and tagged; dry-run purge changed nothing; `--yes` removed user, 2 runs, 2 dirs, real runs intact |
| 2026-09-23 | P3-12-inference-time-fastest | 01a0cb48 (resume) | p2-harness | **Accepted (with P3-12c, P3-12d).** First attempt killed at 07:32; resumed with the partial edits and finished. Reviewer on a copy of the real pre-006 dev DB (13 runs, harness 0.1.0): migration 006 applied; `backfill-inference` dry run changed nothing, `--yes` filled 13 `wall` estimates (7.1 to 14.9 s), a second run found 0, bad flags refused. Live 0.1.2 run through the real CLI: stored `measured` 8,989 ms, re-summed exactly. Tampered traces: faked total and negative duration rejected over HTTP (`invalid_trace`); a reply with stripped durations sent straight to the server path rejected (`inconsistent inference total`), so the server does not rely on the CLI check. A hardware string with `<script>` and a control char: control stripped, rendered escaped everywhere. Pages: Fastest ranks measured runs only, one row per player, Hardware column and note; tokens board unchanged plus times; `~` with tooltip on wall estimates; home Fastest Blind; `?sort=bogus` 400. Real-browser screenshots at 1280 and 390 wide |
| 2026-09-23 | P3-12c-fastest-depth-bars | 01a0cb48 (resume) | p2-harness | **Accepted.** Depth bars on the Fastest board were still scaled by tokens; now by inference time there, tokens on the default board |
| 2026-09-23 | P3-12d-fastest-display-polish | 01a0cb48 (resume) | p2-harness | **Accepted.** Fastest cell rendered `5.1 s4,856 tokens`; now time, bar, then tokens below (mirrors the tokens board). Long hardware strings (Intel CPU names) wrap at spaces in a bounded cell. Space above Record history on phones. Leftover: the Run column's `View` can break mid-word when the table is squeezed (next brief) |
| 2026-09-23 | P3-13-agnostic-results-names-profiles | 01a0cb48 (resume) | p2-harness | **Accepted (with P3-13b, P3-13c).** Killed at 08:26 during its final checks (managing session hit its limit); tree built and vetted clean; resumed ~09:00 and finished. Review on a local copy built with the DEPLOYED server (11 demo players incl. a name with a space, dev user alice, a forced case-only duplicate, 10 real graded runs over 5 models), then upgraded: migration 007 renamed the duplicate to Legacy..., dry run changed nothing, --yes renamed all 13, a second --yes works; headless Chrome at 1280 and 390: no CSP/console errors, no sideways scroll, no public/hidden/featured, no style attributes, case redirect, 404, rename refuses reserved and case-duplicate names and lands on the new profile. Heatmap steps validated (1-run step 2.31:1 or better on every surface, ordered, both themes). Found: Tests fact label wraps mid-word; heatmap month labels overlap; heatmap right-aligned on desktop; word list makes TickleBeaver/PuffLeaf-type pairs. Production snapshot copy to the Mac was blocked by auto mode (contains emails), hence the rebuilt local copy. |
| 2026-09-23 | P3-13b-board-cleanup-and-review-fixes | 01a0cb48 (resume) | p2-harness | **Accepted (with P3-13c).** Owner's board calls: `Prompts` header (run page too), depth bars removed, labelled tokens in/out, `N more runs` rows removed (P3-09 board history gone; profile lists every run, 20-run cap removed). Review fixes: facts label whole, month labels spaced 3+ weeks, heatmap left-aligned when it fits, word list cleaned (Bake/Hatch/Sprint added). Re-verified in headless Chrome: it pushed the tokens board past its column at 1280 px (View cut off, model names split mid-word), hence P3-13c. |
| 2026-09-23 | P3-13c-tokens-cell-width | 01a0cb48 (resume) | p2-harness | **Accepted.** Tokens in and out on two lines, model names wrap only before the quant. Measured in headless Chrome (Codex's own Chrome aborted in its sandbox): every board's `.table-scroll` scrollWidth equals clientWidth at 1280 and 1024 px; phones keep the in-box table scroll with no page overflow. Clean-env go vet + go test -count=1 green. |
| 2026-09-23 | P3-14-favicon | 01a0cb48 (resume) | p2-harness | **Accepted (with P3-14b).** Owner's call: favicon from the logo's `p` and ripples. Manager made the assets (`brand/modelpuddle-mark.svg` -> `static/icon.svg`, `favicon.ico` 16/32/48, `apple-touch-icon.png` 180 on #12141d); Codex wired `/favicon.ico` (was 204) and `/apple-touch-icon.png`, three head links, `max-age=86400`. Verified: exact bytes, types, nosniff, links on every page, no console/CSP errors, Chrome renders the mark. The old placeholder (the v0 logo) was served `immutable` for a year, so visitors' browsers keep it at `/static/icon.svg`: P3-14b links `?v=2`. |
| 2026-09-23 | P3-14b-icon-cache-bust | 01a0cb48 (resume) | p2-harness | **Accepted.** Head links `/static/icon.svg?v=2`; verified the route serves the same bytes with the query, clean-env go vet + go test -count=1 green. |
| 2026-09-23 | P3-15-header-avatars | 01a0cb48 (resume) | p2-harness | **Accepted (with P3-15b..e).** Header without breadcrumb, avatar dropdown (name, Profile, Settings, Sign out), Connected CLIs in Settings, 12-colour default avatars (migration 008), custom upload (PNG/JPEG, 2 MB, 32..4096 px, 256 px PNG re-encode), admin remove-avatar. Review (headless Chrome + a real upload matrix): refusals correct incl. a 74-byte 60000 px PNG bomb, EXIF/GPS stripped. Found: phone photos sideways (EXIF orientation ignored), bare error page on refusal, every avatar grey (CSS order + profile passed no colour). |
| 2026-09-23 | P3-15b-avatar-fixes-and-no-flicker | 01a0cb48 (resume) | p2-harness | **Accepted.** EXIF orientation (all 8) before crop; refusals re-render Settings with sentences. Flicker (owner's brother, Firefox; the owner's HAR showed style.css fetched separately, uncached, arriving ~140 ms after the HTML): stylesheet inlined with a startup-computed CSP sha256 (verified independently: block == style.css, hash matches), font preloads. Firefox headless confirms the hash is accepted. Chrome frame capture shows no unstyled frame on old or new (Chrome blocks paint on CSS, so it cannot prove the Firefox case; the structural guarantee is that styles now precede content in the same response). |
| 2026-09-23 | P3-15c-avatar-colours | 01a0cb48 (resume) | p2-harness | **Accepted.** Colour classes out-specify the grey fallback, colour passed everywhere; 150 ms cross-document view transition (off for reduced motion). Verified visually in header and profile. |
| 2026-09-23 | P3-15d-footer-and-title-font | 01a0cb48 (resume) | p2-harness | **Accepted.** Footer pinned to the bottom on short pages (measured: footer bottom = viewport at 1280x1600 and 390x1200; long pages unchanged); semibold preloaded too. |
| 2026-09-23 | P3-15e-privacy-list-rendering | 01a0cb48 (resume) | p2-harness | **Accepted.** Live bug: bullets broke after their first line. Now one `<li>` per bullet with bold lead-ins (5 of 5), checked in Firefox. |
| 2026-09-23 | P3-16-install-and-downloads | 01a0cb48 (resume) | p2-harness | **Accepted (with P3-16b).** Patch scope removed from facts; `/install.sh`, `/download/latest.json`, `/download/latest-<os>-<arch>.txt`, `/download/<v>/puddle-<os>-<arch>.gz` from `<data>/releases`; home page shows the install command; `ops/release.sh` (run with `sh`; Codex could not chmod it). Reviewed both scripts line by line. Verified on the local site with the real 0.1.0 build: `curl ... | sh` under sh, bash and dash in fresh HOMEs installs 0.1.0, adds the zshrc PATH line once, a new zsh finds `puddle`; raw and encoded traversal 404; unknown platforms 404. |
| 2026-09-23 | P3-16b-installer-truncation | 01a0cb48 (resume) | p2-harness | **Accepted.** Installer body wrapped in `main` called on the last line; test runs every line prefix and asserts nothing happens. |
| 2026-09-23 | P3-17-public-challenge-bundles | 01a0cb48 (resume) | p2-harness | running. Killed 13:05 local during its final gofmt/test run (tree built, vetted and passed go test -count=1 at that point); resumed ~13:25 with P3-17b folded into the same round |
| 2026-09-23 | P3-17b-get-started-steps | 01a0cb48 (same round as P3-17) | p2-harness | Delivered with P3-17 (clean-env vet/tests green by its report). Review blocker: the bundle shipped the challenge `README.md`, which for abc-001 is the maintainer notes (solution, all alternative fixes, every hidden grade test), readable by any player in `~/.puddle`: it would break the Blind board. Also `scripts/verify.sh` (maintainer-only, needs secret/) |
| 2026-09-23 | P3-17c-bundle-allowlist | 01a0cb48 (resume) | p2-harness | **Accepted.** Reviewer published abc-001 on a local rig (8TB drive, port 8091): bundle has exactly 21 entries (challenge.yaml, description.md, repo files, scripts/run-tests.sh, 3 public tests); no README, verify.sh, secret/, patches; bundled repo byte-identical to source; dry-run rebuild gives the same sha256. Route: bad digest, `..`, upper case, wrong suffix all 404; list and headers match the contract; home Get started shows install, `puddle login`, `puddle start`. |
| 2026-09-23 | P3-17d-runner-executable | 01a0cb48 (resume) | p2-harness | **Accepted + deployed (P3-17..17d, 1c56e92, 16:44 UTC).** Found by the fresh-HOME live test (P2-12 review): the CLI set up and played abc-001 from the bundle, then `scripts/run-tests.sh: Permission denied` (bundle wrote it 0644; publish also stores files 0640), shown as `unexpected end of JSON input` / `tests not run`. With the bit restored by hand: 3/3 on the downloaded Node. My brief's "modes 0644/0755" caused it. Fix: runner always 0755, everything else 0644 (independent of source modes). Reviewer: rebuilt local bundle `5e7dd29a...` (served hash matches), `run-tests.sh` -rwxr-xr-x, old digest name 404. Then the full new-player TUI run (fresh HOME, plain `puddle`, no Node on PATH, `ops/review/drive_stranger.py`): listed abc-001 from the server, setup ~25 s, blind b8 on qwen3:4b-instruct, results `INCLUDED TESTS PASSED`, 4,856 tokens (4,171/685). |
| 2026-09-22 | P2-06a-account-package | 01a0cb5f-4ebf-7342-ae8f-bac7c131a603 (cli/internal/account only) | p2-harness | Approved except: token passed to `security` as an argv (visible in ps). Fix via `security -i` stdin (reviewer verified with a dummy entry) |
| 2026-09-22 | P2-06a2-keychain-stdin | 01a0cb5f (resume) | p2-harness | **Accepted.** Token via `security -i` stdin, never argv; unsafe values rejected |
| 2026-10-10 | board-model-first-and-dots (manager, no Codex: auto mode cannot launch codex2 from this session) | n/a | p2-harness | **Done + deployed.** Owner's call: board shows Model + quant before Player, each model gets a colour dot (12-colour palette, per challenge in order of first submission; the model filter tags carry the same dot), First Solve removed everywhere (board badge, record history, run page, profile stat, API.md). `modelColors` in leaderboard.go; test `model_colors_test.go`; whole suite passes in the clean env; dark and light renders checked with headless Chrome. Follow-up the same day: quant moved to its own `Quant` column after the token score (header `Model`), thinking badge at .56rem |
| 2026-10-11 | least-compute-category (manager, no Codex; implemented directly) | n/a | p2-harness | **Done + deployed (525d157), CLI 0.3.6 released, live backfill 43/43 (second deploy 3160258 added devstral:24b to the table).** New Least compute ranking (2 × active params × tokens, TFLOP), category order Fastest, Least compute, Fewest tokens with Fastest default; home columns reordered; run page compute datapoint + per-category ranks; migration 013; `admin backfill-compute`; `puddle models params`. |

| 2026-11-22 | P3-18-model-size-classes | local Codex | feat/model-size-classes | **Implemented locally, awaiting owner review; not committed or deployed.** Cumulative size filter across all three rankings, boards, record history and model tags; size column and run summary/JSON; migration 014; exact sizes for all 13 known models. `admin backfill-model-size [--yes]` follows `admin backfill-compute` safety: preview by default, fill NULLs only with `--yes`. CLI identity and `puddle models params` carry `size_bytes`; versions unchanged. Clean-env vet and full tests pass in server and CLI. Original 67e4609 server accepts the extra identity key, verified with its original parser in an isolated local copy. |

| 2026-11-22 | P4-02-challenge-tags | local Codex | feat/challenge-tags | **Implemented locally; not committed or deployed.** Database-only tags (015), Go vocabulary, preview/apply/clear/list admin commands, linked chips and list filter, ordered catalog arrays. Rename and republish preserve tags. Unchanged CLI 0.3.6 accepts the extra key through `Store.List`'s `json.Unmarshal`, verified with its parser. Clean-env vet and full tests pass in both modules, including CSP tests for the scoped card-chip width rule. Firefox at 390px: no page overflow, all 19 filter choices wrap. No CLI, model-facing, dependency, or version changes. |
P4-03 implementation (2026-11-22, branch `feat/kind-python`, no commit): added
the stdlib-only `python` kind and draft easy challenges `python-001` and `sql-001`.
Server and CLI registry entries append the new kind; existing bundles, grading
scripts, tests, decompile runtime, harness code, and version numbers are unchanged.
`server/python_grader.go` selects the embedded unittest reporter in each image's
`scripts/run-tests.sh`; no extra bundle directories or bundle-builder edits.
The reporter maps skipped, expected-failure, errored, and empty runs to failures.
Both wrappers are identical and use the fixed public/workspace protocol, -I -B,
the grading environment, and Vitest-compatible assertion JSON.

Pins: CPython 3.12.12 (released 2025-10-09), standalone build 20251014.
`server/deploy/python-base.Dockerfile` pins the Docker Hub linux/amd64 manifest
`sha256:42f1689d6d6b906c7e829f9d9ec38491550344ac9adc01e464ff9a08df1ffb48`
for `python:3.12.12-slim`. The Dockerfile records the bearer-token registry API
lookup and raw manifest SHA-256 verification. Only apt's patch is unpinned;
grading fetches nothing. `server/deploy/python.Dockerfile` uses local
`modelpuddle-python-base:1`, without pulling. `cli/internal/challenge/pythonstd.go`
downloads install_only archives into staging under Store.Home/runtimes, verifies
compiled checksums, safely extracts, checks executable python3, and renames.
Checksums came from the asset digest fields returned by
`gh api --method GET repos/astral-sh/python-build-standalone/releases/tags/20251014`:

| Archive platform | SHA-256 |
|---|---|
| aarch64-apple-darwin | `6ceba34fe78802853a30bde6f303a0a54f71f6ab07a673da34e90c0aa06c786e` |
| x86_64-apple-darwin | `9b8589eefb153cbe7cb652993d0ecc94aeb2fa13c1a2e8bc240f5f74f23bb21b` |
| x86_64-unknown-linux-gnu | `1ab2b6594d1c3d76cbebea09d6bc3e6ba68d8eb3b6322080375c4cc3dd188f34` |
| aarch64-unknown-linux-gnu | `d32487b853d6f5709019a471770be5e5d3e6bd2ac507e5629e2d6825565d3e71` |

`server/python_test.go` covers both real challenge bundle allowlists, metadata,
image inputs, script selection, pinned Dockerfile rendering, reporter failures,
and a populated catalog showing 0.3.6's `?kinds=webdev,decompile` excludes both
new IDs. `cli/internal/challenge/pythonstd_test.go` covers the four pins,
unsupported platforms, checksum refusal, safe extraction, executable checks,
staging cleanup, setup, runtime reuse across challenges, and offline behavior.
Runtime downloads are faked in Go tests. The real darwin/arm64 archive was also
downloaded, verified, and installed through Store.Ensure for challenge verification.

Each challenge adds metadata, description, source stub, public and inclusive
full tests, solution, two alternative fixes, two public-passing invalid fixes,
executable run-tests.sh and verify.sh, and a maintainer README. SQL additionally
adds locked schema.sql and seed.sql. Metadata uses decompile-001's current
0.1.3-dev harness, 65536 context, and 60 requests per turn to avoid abc-001's TBD
caps. README files document PYTHON_BIN and all local/deployment limitations.

Local verification: clean-environment `go vet ./...` and `go test -count=1 ./...`
passed in server/ and cli/. The missing abc-001 node_modules was copied with the
brief's `cp -Rc` command. Pinned-runtime verifiers passed with final lines
`python-001: all checks passed` and `sql-001: all checks passed`.
Python scores: stub 2/3, 3/7; solution and both alts 3/3, 7/7; invalids 3/3, 5/7
and 3/3, 6/7. SQL scores: stub 0/1, 2/5; solution and both alts 1/1, 5/5;
both invalids 1/1, 3/5. Mac plain python3 is 3.10.11 (system Python is 3.9.6),
so plain-3.12 verification was unavailable. Docker is not installed: real GNU
patch, base/challenge image builds, solution/invalid grading runs, and droplet
service self-tests remain owner deployment checks. No server or SSH access.

The required clean command prefix was
`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`.
Verification used the same prefix plus
`PYTHON_BIN="$PWD/node_modules/.codex-p4/home/runtimes/python-3.12.12-20251014-aarch64-apple-darwin/bin"`
before each challenge's `scripts/verify.sh`. Python -I ignores PYTHON* environment
variables, so -B explicitly disables bytecode and tests avoid hash-order reliance.

P4-04 implementation (2026-11-22, branch `feat/kind-go`, no commit): added
the fourth kind, `go`, after `python`, and draft easy `go-001`, "Page 2 repeats
the last item". The module file is locked at `repo/go.mod` outside editable
`src/`. Existing kinds, tests, harness, dependencies, and version numbers are
unchanged. New server tests check registry order, shared completeness/name
checks, metadata, exact bundle/image allowlists, grading-script selection,
base rendering, failure-report conversion, and 0.3.6 catalog exclusion.
New CLI tests fake every download and cover four platform pins, checksum
refusal, safe extraction, executable checks, cleanup, reuse, and offline setup.

Pinned Go 1.27.3 (released 2026-10-19), the latest eligible patch on the newest
supported line: 1.27.4 (2026-11-10) is under two weeks old. The four official
archive sums from go.dev/dl/?mode=json&include=all are compiled into gostd.go.
The local base tag is modelpuddle-go-base:1, PullBase false, with the
golang:1.27.3-bookworm linux/amd64 manifest pinned to
sha256:025eefc1e8dbe63201734a72aaa0a55d7a077f2d8410432f8ae2f3e939f32871.
The Dockerfile records the registry bearer-token lookup, platform selection,
and raw manifest SHA-256 verification. Conditional installation of Debian
patch 2.7.6-7 also pins its package checksum from bookworm's Packages index.
The base warms the standard-library cache; runs copy it into private temp
caches with network/toolchain downloads disabled and the specified environment.

The wrapper embeds a stdlib Go converter to preserve the bundle allowlist.
It deletes all submitted *_test.go files before copying trusted suites into
the package, runs go test -json -count=1 -timeout=10s, and converts skipped,
incomplete, build-failing, and empty runs into failed Vitest assertions.
The verifier checks exact public 2 and grade 8 totals on fresh patch copies.
Observed: stub 1/2 and 5/8; solution and both alts 2/2 and 8/8; both invalids
2/2 and 6/8; injected passing test plus exit-zero TestMain still 1/2 and 5/8.
Final verifier line: `go-001: all checks passed`.

Clean-environment vet and uncached tests passed in server/ and cli/.
abc-001's missing node_modules was copied with the brief's exact cp command.
The real official darwin/arm64 archive was downloaded, checked, and extracted
under `/Users/hugocornellier/.claude-home/jobs/ce942df4/tmp/p404-scratch/home/runtimes/`;
that runtime ran the verifier. Scratch retains the verified archive, Go download
JSON, Docker index/manifest/config lookup evidence, and the runtime with its
warmed cache. Docker is unavailable. Real linux/amd64 builds, GNU patch and
container grading, deployment, publication, sandbox self-test, and catalog/bundle
checks remain owner actions. No commits, remote server access, or SSH.
Per-file changes, full pins/sources, commands, and output are recorded in
`ops/codex-briefs/P4-04-kind-go-report.md` and `challenges/go-001/README.md`.

P4-05 implementation (2026-11-22, branch `feat/kind-flutter`, no commit): added
the appended `flutter` server/CLI kind and draft easy challenges flutter-001
(shopping-list repaint) and dart-001 (duration formatting). Both use exactly
`allowed_paths: [lib/]`. Metadata and patch validation now permit that root only
for Flutter, including submission, admin self-test and queued grading. Existing
kinds retain src/. The existing Go registry test now checks its unchanged first
four entries; the new Flutter test checks the full five-entry order.

Flutter 3.47.9, released 2026-10-29, with Dart 3.13.7 is the latest stable at
least two weeks old. Official releases_macos.json/releases_linux.json pins are
compiled into `cli/internal/challenge/flutterstd.go`. macOS arm64 SHA-256:
`6545b85938745dc5070e9faf2adf70233c1811009d87fe6d27bfcda5a04b7698`;
macOS x64: `0dc38b4038a0b002a6258696a5b327a58473c175c9e334b9f329ef7d79a4fdcd`;
Linux x64: `25ed8c3c29d51a7353f2a944310b478af8214920639524b19c50a19e6c044c5a`.
Both downloaded archives matched their pins. Linux arm64 has no official archive
and is explicitly unsupported. ZIP extraction uses archive/zip; tar.xz uses
system xz and archive/tar, with confined paths/links, size limits, and bounded
draining through the xz checksum after tar end markers. Flutter alone gets a
3 GiB download bound; other runtime/bundle download limits remain unchanged.

Both archives contain Dart, flutter_tester, ICU and cached host SDK artifacts.
The arm64 Mac tester is native arm64 despite its darwin-x64 cache directory name.
Each challenge has a committed-input pubspec.lock; their 24 package versions
(21 hosted) and content hashes match. Prepare uses flutter pub get
--enforce-lockfile. Changing PUB_HOSTED_URL changes Pub's cache namespace even
with --offline, as the real dead-URL run demonstrated. The implemented offline
equivalent saves the enforced package_config.json and package_graph.json with
both manifests. Every run compares the manifests byte for byte, checks cached
package directories, copies that configuration privately, and uses --no-pub.
Both download URLs stay at http://127.0.0.1:9 throughout every grading run.

The shared embedded Dart reporter handles skips, load/compile errors, zero tests,
runner failures, Flutter's non-JSON storage notice, and bounded assertion logs.
Wrappers remove submitted test/ trees, *_test.dart and flutter_test_config.dart
anywhere, isolate HOME, disable analytics, and set CI/TZ/locale/timeouts. Both
challenge verifiers passed all stub/solution/two-alternative/invalid cases, dummy
and config injections, plus real compile-error, zero-test and skipped-test probes:

```text
flutter stub 0/2 + 2/6; solution and both alternatives 2/2 + 6/6;
invalid latest-only 2/2 + 4/6; all four injections preserve the stub counts.
flutter-001: all checks passed
dart stub 1/2 + 5/10; solution and both alternatives 2/2 + 10/10;
invalid example-only 2/2 + 6/10; all four injections preserve the stub counts.
dart-001: all checks passed
```

The Duration alternative was subsequently bounded to the sub-hour remainder and
rechecked at 2/2 + 10/10, plus maximum-int arithmetic. The actual CLI provider
prepared both challenges and reused each without repeating setup. Go fake-only
runtime tests cover pins, checksum refusal, unsupported platforms, safe ZIP and
tar.xz extraction (including relative links and tar padding), complete executable
checks, ready reuse, manifest changes and offline catalog behavior. Server tests
cover bundle/image allowlists, rendering/scripts, lib patch submission/grading,
registry names/order, old kind filters, and rejection of editable locks/manifests.
Clean-environment go vet ./... and go test -count=1 ./... passed in server/ and
cli/. abc-001 node_modules already existed. No Go dependencies or versions changed.

The base is modelpuddle-flutter-base:1, PullBase false. It pins the Docker Hub
Debian bookworm-slim linux/amd64 manifest
`sha256:c67e92c8099ba22853ab4cfda7cfb494d253d6012ca82dee98ba8976772af018`, verified
against raw registry response bytes. The Dockerfile records the registry API
procedure and the exact versions/SHA-256 sums of 59 Debian packages from the
bookworm Packages.xz index. Mounted download stages avoid retaining compressed
archives. Only universal host-test artifacts are precached; desktop/mobile/web
are disabled. Both public suites warm pub/build caches with dead download URLs,
and a build helper asserts their exact baseline counts. Caches are readable or
copied per run for UID 10001. Expected uncompressed size: 3.0 to 3.5 GB; the owner
must check at least 10 GB free before a BuildKit build. Docker is unavailable
locally. Real Linux builds, GNU patch, UID/resource-cap grading, deployment,
publication and both service sandbox self-tests remain owner actions.

All real Flutter downloads, SDK, homes, pub cache and local runtime state stayed
under `/Volumes/6TB-2024/puddle-experiments/p405-scratch`. It retains the verified
Mac/Linux archives, extracted Mac SDK/shared pub cache, runtime symlink and both
prepared challenges, manifests/registry/index evidence, diagnostic reports and
the updated alternative's verification workspace. Per-run temporary directories
were removed. Small orchestration files remain ignored in cli/.puddle/codex-tmp/.
Both challenge READMEs contain full pins, commands, verifier output and droplet
handoff. No commits, production server access or SSH.

P4-05 review and droplet check (2026-11-23, lead): committed as 5bc0164. The editable
root moved into the kind registry (`EditRoot`, empty means src/) instead of
`kind == "flutter"` checks in publish.go and patch.go. The first real droplet build
failed twice: root tar kept the archive uid (git: dubious ownership in /opt/flutter)
and `precache --universal` fetched iOS USB artifacts from the dead URL. Fixed in
7e5025f and b7a8c9b (extract with `--no-same-owner`, `safe.directory` first, no
precache). Image 60d49fb62f2c, 4.98 GB on disk. Graded in that image under the
grader's exact limits (no network, uid 10001, 768 MB, 1 CPU, 128 pids, cap-drop
ALL): stub, solution, both alternatives and the invalid fix give the verifier
counts for both challenges, 46 to 56 s per grade (limit 120 s). Not yet published:
waiting for a small model to solve each blind.

## Lessons (put these in every future brief)

16. **Test inside the real service sandbox.** `grader-selftest.sh` ran the binary with `sudo -u`,
    outside the units' systemd hardening, so `RestrictSUIDSGID=true` (EPERM on setgid mkdir/chmod)
    was invisible until the owner's first submission. Self-tests must run under the units'
    own properties (systemd-run parsed from the installed unit files).
15. **A cold model load from the external 8TB drive can exceed Ollama's 5-minute load limit**
    (`timed out waiting for llama-server to start`; seen 2026-08-16, 08-27, 09-22). The retry
    loads in about a second from the file cache. Warm the model before timing-sensitive checks.
14. **curl is not a browser.** It sends no `Origin` and ignores CSP, so a curl-driven login passed
    while every real browser failed twice (Origin null from `no-referrer`; CSP `form-action`
    blocking the loopback redirect). Browser flows need a real browser: headless Chrome over
    CDP with a throwaway profile (`ops/review/browser_login.sh`).
13. **pyte 0.8.2 ignores CSI S/T (scroll up/down)**, which the TUI renderer uses for partial
    redraws, so frames looked garbled in the driver but were fine in real terminals.
    `drive_tui.py` now emulates them. Before calling a pyte frame a bug, check the raw bytes.
12. **macOS BSD patch is more lenient than GNU patch.** A hand-written hunk with a miscounted
    header applied on the Mac and failed in the Linux grader. Check patch fixtures with GNU
    patch (`--fuzz=0`) in the real image, never only with macOS `patch`.
10. **A fake Docker proves the arguments, not the outcome.** Anything that runs in a container
    needs a real run on the real host (the droplet self-test caught the test-layout bug).
11. **macOS tar adds `._*` AppleDouble junk.** Always `COPYFILE_DISABLE=1 tar --no-mac-metadata
    --no-xattrs` when shipping files from the Mac.

9. **Golden snapshots of View() can't catch terminal redraw bugs.** Test TUIs in a real
   terminal emulator (`ops/review/drive_tui.py`, pyte) at several sizes.

7. **A fake server that ignores its input can't catch history bugs.** Fakes must validate
   what they receive (roles, call/result pairing), not just replay a script.
8. **When a small model misbehaves, check what it was actually sent** before blaming the model:
   dump the exact serialized request. (The "looping model" was an empty `role` field.)

1. **Vitest exits 0 when every test is skipped.** Any filtered run can pass vacuously. Every
   test invocation must assert how many tests actually executed, and zero is always a failure.
2. **Tests share module state within a file.** Valid fixes that keep module-level state
   (e.g. a per-user cache) fail if tests reuse ids. One test per file, distinct ids per test.
3. **Codex's sandbox has tools the real world doesn't** (it bundles ripgrep). Scripts may use
   only stock macOS + Ubuntu tools, bash 3.2 syntax, and the pinned node. Require proof in a
   clean environment: `env -i HOME="$HOME" PATH="<nvm node>:/usr/bin:/bin:/usr/sbin:/sbin"`.
4. **This machine has two Nodes** (nvm 22.20.0 and Homebrew 20.19.2). Anything that runs tests
   must enforce the pinned version.
5. **"Confirmed" in a report means nothing without the command and its output.** Require
   evidence for every claim, and re-run it independently anyway.
15. **Test the installed artifact the way a new player uses it.** Release 0.1.0 passed install, `--version`, `update` and `whoami` checks, yet plain `puddle` failed for the owner (`open ../challenges`): it only ever worked from the repo, with nvm Node on PATH and challenges on disk. Release review must launch the installed binary in a fresh HOME with no Node on PATH and play a challenge end to end.
6. **Test the hidden tests with fixes Codex has never seen**, both valid (must pass) and
   plausible-but-wrong (must fail). That is how finding 1 surfaced.
