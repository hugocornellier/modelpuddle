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
| qwen3.6:35b | on | 5/5 | 5/5 | 184,139 (141,009/43,130) | 5 | 8m31s | 14.9K | wall 9m4s; no test run in prompts 1-2, 0/5 at 3-4, 5/5 at 5; live as PluckMoon3277, /r/tHxeNa4anTY7gyLai_vWuKVx |
| gpt-oss:20b | on | 5/5 | 5/5 | 120,835 (117,532/3,303) | 1 | 49.9s | 7.7K | wall 1m2s; live as TiltCedar6543, /r/nX4EMbbrlt376Vf5FCTLe9bE |
| north-mini-code-1.0 (30b) | on | 5/5 | 5/5 | 112,102 (96,739/15,363) | 1 | 3m57s | 19.2K | wall 4m13s; live as RestJade7528, /r/TP672ok9JQdEJOcYxsjMKzHV |
| qwen3-coder:30b | off (no thinking) | 5/5 | 5/5 | 460,966 (452,198/8,768) | 1 | 2m20s | 12.7K | **cap_hit**: 60 requests in one turn; tests passed but the run ended on the request cap, so `run.end` is not `done` and it cannot be submitted; retry in stage 2 |
| devstral-small-2:24b | off (no thinking) | 5/5 | 5/5 | 32,146 (31,337/809) | 1 | 45.0s | 3.7K | wall 53s; live as ShapeThistle4673, /r/mB6WNUcyRbCxH8boFapDhosv |

Queue incident 18:04-18:21: nemotron-3.5-lightning:30b's first load died in Ollama after 6m52s
(`llama-server process has terminated: signal: bus error`, a bad read from the USB drive); `/api/tags`
returned 500 for a minute, the queue's log writes stopped landing, and qwen3-coder and devstral were
warmed without sessions. Restarted 18:24 as `queue-d1b.txt` (qwen3-coder, devstral-small-2, nemotron last).
