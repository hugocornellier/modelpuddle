# Brief P4-01: one table of challenge kinds (refactor, no behaviour change)

The owner wants about five new challenges in new languages and categories (Flutter/Dart, Go, Python, SQL are the
candidates). Today the two kinds are hard-coded as `kind == "decompile"` branches spread over both programs:

- server: `publish.go` (validation, image build, bundle files), `bundles.go`, `grader.go` (grading script choice),
  `admin.go` (selftest and bundle commands), `challenge_api.go`, `deploy/` (the decompile base image)
- CLI: `internal/challenge/challenge.go` (meta validation), `internal/challenge/store.go` (catalog validation, the
  `?kinds=` list, runtime setup: Node for webdev, the Python venv with unicorn for decompile, test command)

Work in this worktree only: `/Users/hugocornellier/modelpuddle/.claude/worktrees/challenge-kinds` (branch
`feat/challenge-kinds`, from `p2-harness` at 67e4609). Read `ops/HANDOFF.md` sections 2 and 6 first.

## Goal

Replace the branches with one kind definition per kind, in each program, so that adding a kind is: one new entry
(plus its grading image Dockerfile and its runtime provider), with no edits spread across files. Each entry says, as
the code needs it:

- name (`webdev`, `decompile`)
- how a challenge of this kind is validated at publish and at load (e.g. webdev needs `node_version`, decompile must
  not have one; decompile bundles carry `runner/`)
- the files its public bundle carries beyond the common allowlist
- the grading image it builds and the base image it builds FROM (the grader sandbox has no network, so every
  challenge image builds from a local base image; see `server/deploy/decompile-base.Dockerfile` and
  `ops/publish-decompile-001.sh`)
- the grading script it runs
- on the CLI: the runtime it prepares under `~/.puddle/runtimes` and the command that runs the public tests

Keep the design plain Go (a struct and a map or slice, not an interface hierarchy, unless an interface is clearly
smaller). Unknown kinds keep being refused with the same errors as today.

## Hard constraints

- **No behaviour change** for webdev and decompile: bundles stay byte-identical (the existing bundle tests prove
  it; add one per kind if missing), grading scripts identical, the catalog JSON identical, the CLI's
  `?kinds=webdev,decompile` request identical. Released CLIs (0.3.6) only ask for those two kinds and refuse unknown
  ones, which is what keeps future kinds invisible to them; do not change that contract.
- Model-facing code (harness, agent, tools, requests, trace) untouched; harness version and CLI version unchanged.
- Another worker is changing `server/leaderboard.go`, `runs.go`, `storage.go`, `compute.go`, `run_page.go`, the
  migrations and `cli/internal/ollama/` on another branch right now. Do not touch those files; keep edits to
  `admin.go` minimal so the two branches merge cleanly.
- Also write `ops/NEW-KIND.md`: the checklist for adding a kind (entry in each program, base image Dockerfile,
  grading script, runtime provider, challenge folder layout with `secret/solution.patch`, `alt-fixes/`,
  `invalid-fixes/`, `scripts/verify.sh`, droplet self-test), based on what the code actually needs after your change.

## Tests

All existing tests pass unchanged (do not edit an existing test's expectations; if one must change, stop and say
why). Add: a table test that every registered kind on each side has every field set, and that the server's and the
CLI's kind lists name the same kinds.

## Rules

No commits, never touch the server or ssh, no new dependencies, no em dashes anywhere. Clean environment from
HANDOFF section 2: `env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`,
then `go vet ./...` and `go test -count=1 ./...` in both `server/` and `cli/`. Report per file what changed, the
exact commands and their final output lines, and anything kind-specific you could not move into the table.
