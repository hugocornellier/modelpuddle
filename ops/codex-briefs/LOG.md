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
| 2026-09-22 | P2-01-harness-v0 | 01a0ca86-0a82-7840-8115-1b3951e87afb (model now reports gpt-6-sol) | p2-harness | Delivered; review: Ctrl-C mid-reply ends the run (blocker), no cache reset (determinism), no reply cap, thinking-model trap, narrow malformed detection, stale Ollama client |
| 2026-09-22 | P2-02-review-fixes | same session (resume) | p2-harness | Fixes verified. Reviewer then found why the model loops: assistant turns sent with empty role (dropped by the template); plus suite-error miscount, random tool-call ids |
| 2026-09-22 | P2-03-history-bug | same session (resume) | p2-harness | **Accepted.** Reviewer's own runs: qwen3:4b-instruct solves abc-001 (public 3/3, hidden 6/6), 9,636 tokens, identical texts and request hashes across runs, suite errors fixed |

## Lessons (put these in every future brief)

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
