# Brief P3-12: inference time on every run, and a Fastest category

Owner: every run on the website and in the DB shows its inference time, and there is a separate
category for the fastest solution. The CLI side (P2-09, harness 0.1.2-dev) is being built in
parallel: each `llm.response` gains `prompt_eval_duration_ms`, `eval_duration_ms`,
`load_duration_ms`, `total_duration_ms`; `run.end.totals.inference_ms` = sum of prompt_eval +
eval over counted replies (excludes model load, typing, tool time); `run.start.hardware` =
`{chip, memory_gb}`.

## Required

1. Migration `006`: `runs.inference_ms` INTEGER NULL, `runs.inference_source` TEXT NULL
   (`measured` or `wall`), `runs.hardware` TEXT NULL (short display string such as
   `Apple M4 Max, 48 GB`).
2. `parseTrace`: if every counted reply has both durations, compute `inference_ms` from them
   (`measured`); if `run.end.totals.inference_ms` is present it must equal that sum, otherwise the
   submission is rejected like a token mismatch. Older traces without durations get `wall`: the
   sum of `latency_ms` (this includes model load, so it is only an estimate). Store hardware from
   `run.start` when present, length-capped and escaped like every other trace string.
3. `admin backfill-inference [--yes]`: computes the columns for existing runs from their stored
   traces (dry run by default), so current production runs get `wall` estimates.
4. Display everywhere a run's score appears (board rows, history, record history, run page summary
   and the per-reply ledger, home): inference time as `12.4 s` (one decimal under 60 s, then
   `1 m 05 s`). `wall` estimates show a leading `~` with a title/tooltip text `estimated from
   wall-clock latency; includes model load`. Unknown shows `·`.
5. **Fastest category** on `/c/<id>`: next to the existing board and model selectors, a
   `Fewest tokens | Fastest` switch (`?sort=tokens|time`, default tokens), keeping board and model.
   Fastest ranks passing runs with `measured` inference time only, one row per player (their
   fastest run), ties broken by tokens, then submission time; it shows a Hardware column
   (inference time depends on the machine; say so in one short line under the switch). Record
   history follows the selected category. The home page gains a Fastest Blind value next to Best
   Blind. `GET /api/runs/<id>` includes `inference_ms` and `inference_source`.
6. Tests: measured vs wall computation; totals mismatch rejected; backfill dry run and apply;
   Fastest ordering, one row per player, wall runs excluded, ties; display formats including
   `~` and `·`; hardware string escaped and capped; demo tags still shown in Fastest.
7. Document in `server/API.md`.

## Rules

No commits, never touch the server, no new dependencies, no em dashes. Clean-environment
`go vet ./...` and `go test ./...`
(`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`).

## Report

Changes per file and the test output.
