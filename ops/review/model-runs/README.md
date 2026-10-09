# Model runs for challenge boards

Drivers that play a challenge with local Ollama models the way a layman would: one task
prompt, then only "The tests are still failing. Please keep working until they all pass."
while tests fail (at most `FOLLOWUPS`, default 5), then `/done` and grading with the
challenge's own `scripts/grade-run.sh`. Runs, logs and session folders go under
`$PUDDLE_EXP` (default `~/.puddle-experiments`).

    CHALLENGE=~/modelpuddle/challenges/decompile-001 PUDDLE_BIN=~/.local/bin/puddle \
      NAME_PREFIX=d1 sh ops/review/model-runs/queue.sh qwen3.8:27b gpt-oss:20b

- `queue.sh` waits for each model's download, warms it (a cold load from a USB drive can
  exceed Ollama's 5-minute limit; it retries), runs `layman.sh`, then unloads it.
- `layman.sh <name> <model>` runs one session; `TASK` sets the first prompt,
  `PUDDLE_EXTRA_ARGS=--no-think` (or `--think`) the thinking choice, `FOLLOWUPS` and `WAIT`
  the follow-up count and per-reply wait.
- `steer.sh run|send|wait|new|rundir|finish <name>` drives one `puddle play --plain`
  session through an outbox file, for manual steering.

To put finished runs on the live board under generated demo names (graded by the live
grader): `sh ops/import-demo-runs.sh <challenge-id> <run dir>...` (run dirs are under
`$PUDDLE_EXP/ph/runs/`; the log of each session names its run dir).
For decompile challenges, set `PPC_PYTHON` to a Python with unicorn when the challenge is a
local directory (puddle sets one up itself for challenges from the server).
