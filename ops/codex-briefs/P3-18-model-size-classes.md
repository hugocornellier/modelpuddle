# Brief P3-18: model size classes (a board filter, not a fourth ranking)

Owner's call (2026-11-22): boards get weight classes by model size, so a player can ask "what is the best run with a
model that fits my machine?". It is a filter that combines with every board, ranking and model tag. It is NOT a
fourth ranking: memory is set by the model and its quantization, not by how well the player plays, so every run of
one model would tie.

Work in this worktree only: `/Users/hugocornellier/modelpuddle/.claude/worktrees/model-size-classes`
(branch `feat/model-size-classes`, based on `p2-harness` at 67e4609). Read `ops/HANDOFF.md` sections 2 and 6 (review
standards and machine traps), `server/compute.go` (Least compute, the closest existing feature: copy its shape),
`server/leaderboard.go`, `server/API.md`, `cli/internal/ollama/ollama.go` and `params.go`.

## Definition

**Model size** = the bytes of the model as Ollama stores it: the `size` that Ollama's `/api/tags` (list) reports
for the model, i.e. its download size, vision projector included when the model has one. It is exact for the
digest, the same on every machine, and the number players already see in `ollama list` and on ollama.com. It does
not include the context (KV) cache. Shown in decimal GB with one decimal: `18.6 GB`, `2.5 GB` (1 GB = 10^9 bytes,
as Ollama shows it).

**Classes** are cumulative "up to" limits (a 2.5 GB run is in every class): Any size (default), 4 GB, 8 GB, 16 GB,
24 GB, 32 GB. Keep the limits in one slice in Go so the owner can change them. A run whose size is unknown appears
only under Any size.

## Server

1. Migration `014_run_model_bytes.sql`: `runs.model_bytes INTEGER NULL`.
2. At submit: take `size_bytes` from the trace's `model_identity` when it is a positive integer, else the
   known-model table (digest, then name, exactly like `fillParams`). Store it in `model_bytes`.
3. `server/model_params.json`: add `size_bytes` to each row. These are the exact values from this Mac's Ollama
   (digest prefix shown to match the rows):

   | name | digest | size_bytes |
   |---|---|---|
   | devstral-small-2:24b | 24277f07f62d | 15177374099 |
   | devstral:24b | 9bd74193e939 | 14333928046 |
   | gpt-oss:20b | 17052f91a42e | 13793441244 |
   | llama3.2:3b | a80c4f17acd5 | 2019393189 |
   | nemotron-3.5-lightning:30b | e7a64ff15fb1 | 25430749387 |
   | north-mini-code-1.0:latest | d8b269ad5c7c | 18593967008 |
   | qwen3-coder:30b | 06c1097efce0 | 18556700761 |
   | qwen3.6:27b | bcbdbd4bcf86 | 17769076933 |
   | qwen3.6:35b | a7eb95c53bcf | 22621314381 |
   | qwen3.8:27b | aaee06c39dcf | 17741872154 |
   | qwen3:14b | bdbd181c33f2 | 9276198565 |
   | qwen3:4b-instruct | 0edcdef34593 | 2497293803 |
   | qwen3:8b | 500a1f067a9f | 5225388164 |

4. `admin backfill-model-size [--yes]`: same shape and safety as `backfill-compute` (without `--yes` it lists what
   it would change and writes nothing). Fills only NULL `model_bytes`, from the stored trace's identity, else the
   table. Add it to the admin usage line and wherever `backfill-compute` is documented.
5. Challenge page `/c/<id>`: new query parameter `size=4|8|16|24|32` (absent, empty or anything else = Any size; an
   invalid value must not error). It filters the board (`model_bytes <= limit*1e9`), the record history and the model
   tags (only models that have a passing run in the class on the current board), and is kept in every board, sort
   and model tab URL, as `board`, `sort` and `model` are kept in each other's. A tab row labelled for screen readers
   "Model size" sits between the ranking tabs and the model tags, using the existing `tabs` markup: `Any size`,
   `≤ 4 GB`, `≤ 8 GB`, `≤ 16 GB`, `≤ 24 GB`, `≤ 32 GB`. When a class is selected, add one `board-explanation` line:
   `Models up to 16 GB, the model files as Ollama stores them. The context cache is not included.`
6. Board table: a `Size` column right after `Quant`, showing the model size (`·` when unknown), on every ranking.
   Fix the empty-row `colspan` counts.
7. Run page: a `Model size` cell in the summary grid (big value `18.6 GB`, small line with the quant), `·` when
   unknown. Run JSON gets `model_bytes` (null when unknown).
8. Prefer no CSS changes. If you must change `style.css` or any inlined CSS or script, follow the existing CSP hash
   mechanism and its tests exactly.
9. `server/API.md`: the `size` parameter, `model_bytes`, the new admin command.

## CLI

1. `cli/internal/ollama/ollama.go`: `model_identity.size_bytes` = the matched list entry's `Size` (the same entry
   that gives the digest), null when no entry matches.
2. `puddle models params [<name>]` also prints the size in bytes, so a new row for `model_params.json` can be made
   from its output.
3. Model-facing behaviour (harness, agent, tools, requests to the model, trace events other than the identity
   object) must not change, so the harness version stays as it is. Do not bump the CLI version.
4. Check and report: does the currently deployed server code (this branch's server before your changes) accept a
   trace whose `model_identity` has an extra `size_bytes` key? Answer with the code that decides it. This sets the
   rollout order.

## Tests (each must fail without the change)

- Size from the trace, from the table by digest, by name, and unknown (null).
- Board filter: with runs of 2.5 GB, 18.6 GB and unknown size, `size=4` shows only the first, `size=24` the first
  two, no `size` all three, `size=banana` all three with status 200. The filter also applies to the record history
  and the model tags, and every tab URL keeps `size`.
- Ranking is unchanged within a class (same order as the unfiltered board minus the excluded runs) for all three
  rankings.
- `backfill-model-size`: dry run writes nothing; `--yes` fills NULLs only and never overwrites a value.
- Migration 014 on a database at 013 with existing runs.
- CLI: identity carries `size_bytes` from the list entry; null when the model is not in the list.
- Formatting: 2,497,293,803 bytes is `2.5 GB`; 18,593,967,008 is `18.6 GB`.

## Rules

No commits, never touch the server or ssh, no new dependencies, no em dashes anywhere (code, comments, docs).
Run in the clean environment from HANDOFF section 2:
`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`
then `go vet ./...` and `go test -count=1 ./...` in both `server/` and `cli/`. The CLI TUI tests need
`challenges/abc-001/repo/node_modules`; if it is missing, copy it with
`cp -Rc /Users/hugocornellier/modelpuddle/challenges/abc-001/repo/node_modules challenges/abc-001/repo/` (it is
git-ignored). Report per file what changed, the exact test commands and their final output lines, and the answer to
CLI item 4.
