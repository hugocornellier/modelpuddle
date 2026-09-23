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
| 2026-09-22 | P2-06a-account-package | 01a0cb5f-4ebf-7342-ae8f-bac7c131a603 (cli/internal/account only) | p2-harness | Approved except: token passed to `security` as an argv (visible in ps). Fix via `security -i` stdin (reviewer verified with a dummy entry) |
| 2026-09-22 | P2-06a2-keychain-stdin | 01a0cb5f (resume) | p2-harness | **Accepted.** Token via `security -i` stdin, never argv; unsafe values rejected |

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
6. **Test the hidden tests with fixes Codex has never seen**, both valid (must pass) and
   plausible-but-wrong (must fail). That is how finding 1 surfaced.
