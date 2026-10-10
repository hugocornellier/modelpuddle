# decompile-001 model sweep (started 2026-10-10 17:21 local)

Protocol: `ops/review/model-runs/queue.sh`, layman prompt, blind, thinking auto, harness 0.1.3-dev
(64K window, 60 requests/turn, reply cap 8192 with thinking). Runs under
`/Volumes/6TB-2024/puddle-experiments` (queue log `queue-d1.txt`, sessions `steer/d1-*`, runs `ph/runs/`).
Hidden grade = `scripts/grade-run.sh` locally; the live grader re-grades on import.

## Stage 1: capability screen (default prompt, thinking auto)

| Model | Think | Public | Grade | Tokens (prompt/completion) | Turns | Inference | Peak ctx | Notes |
|---|---|---|---|---|---|---|---|---|
| qwen3.8:27b | on | 5/5 | 5/5 | 19,007 (17,431/1,576) | 1 | | | 2026-10-09, live as KeepQuilt1658 |
| qwen3.6:27b | on | 5/5 | 5/5 | 63,595 (59,441/4,154) | 1 | 3m42s | 8.3K | wall 6m55s; live PASSED as HikePearl133, /r/sYpPGGoBkNc05Maj0SOBjP7z |
