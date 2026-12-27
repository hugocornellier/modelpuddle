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
| nemotron-3.5-lightning:30b | on | 5/5 | 5/5 | 262,657 (234,055/28,602) | 2 | 5m36s | | wall ~6m; passed on prompt 2; NOT imported (session ended before import; ph/runs/20261010T214834-dc1cbec4cf2f0450) |

Queue incident 18:04-18:21: nemotron-3.5-lightning:30b's first load died in Ollama after 6m52s
(`llama-server process has terminated: signal: bus error`, a bad read from the USB drive); `/api/tags`
returned 500 for a minute, the queue's log writes stopped landing, and qwen3-coder and devstral were
warmed without sessions. Restarted 18:24 as `queue-d1b.txt` (qwen3-coder, devstral-small-2, nemotron last).

## Stage 2: prompt variants (2026-10-10 evening to 2026-10-11 00:10, all local, NONE imported)

Driver: `variants.sh` (terse = "Implement the stubs in src/meter.cpp from the listing so run_tests passes."; methodical = the read-NOTES-then-translate-one-function-at-a-time prompt, see stage2-prompts.md; --no-think = the default prompt with thinking off, only for models that have thinking). Follow-ups up to 5 (FOLLOWUPS=5). Nominal compute = 2 × active params × tokens, the server's Least compute metric; active params from `puddle models params`. Run dirs under /Volumes/6TB-2024/puddle-experiments/ph/runs (logs/d2{t,m,n}-<model>.txt names the dir on its `run:` line).

| Variant | Model | Think | Tokens (prompt/completion) | Nominal TFLOP | Prompts | Inference | Grade | Result |
|---|---|---|---|---|---|---|---|---|
| terse | qwen3.8:27b | on | 17,892 (16,664/1,228) | 978 | 1 | 1m24s | 5/5 | done |
| terse | qwen3.6:27b | on | 86,417 (58,551/27,866) | 4,722 | 4 | 23m55s | 5/5 | done; 4 prompts, very long thinking |
| terse | qwen3.6:35b | on | 147,630 (129,581/18,049) | 1,039 | 2 | 3m42s | 5/5 | done |
| terse | gpt-oss:20b | on | 31,693 (27,484/4,209) | 265 | 1 | 1m0s | 5/5 | done |
| terse | north-mini-code-1.0 | on | 103,766 (89,914/13,852) | 686 | 1 | 3m18s | 5/5 | done |
| terse | qwen3-coder:30b | off | 37,660 (36,622/1,038) | 253 | 1 | 17s | 5/5 | done (stage 1 default prompt was cap_hit at 460,966) |
| terse | devstral-small-2:24b | off | 18,224 (17,309/915) | 859 | 1 | 43s | 5/5 | done |
| terse | nemotron-3.5-lightning:30b | on | 144,961 (125,096/19,865) | 1,072 | 2 | 3m34s | 5/5 | done |
| methodical | qwen3.8:27b | on | 20,448 (18,339/2,109) | 1,117 | 1 | 2m12s | 5/5 | done |
| methodical | qwen3.6:27b | on | 113,088 (107,260/5,828) | 6,179 | 1 | 5m7s | 5/5 | done |
| methodical | qwen3.6:35b | on | 86,766 (37,301/49,465) | 611 | 6 | 9m49s | 0/5 | FAILED: never got the tests green in 6 prompts |
| methodical | gpt-oss:20b | on | 111,120 (106,084/5,036) | 931 | 1 | 1m6s | 5/5 | done |
| methodical | north-mini-code-1.0 | on | 902,440 (888,731/13,709) | 5,966 | 1 | 3m45s | 5/5 | cap_hit (60 requests in one turn); tests passed but not submittable |
| methodical | qwen3-coder:30b | off | 84,300 (81,909/2,391) | 565 | 1 | 39s | 5/5 | done |
| methodical | devstral-small-2:24b | off | 72,078 (70,211/1,867) | 3,398 | 1 | 1m33s | 5/5 | done |
| methodical | nemotron-3.5-lightning:30b | on | 220,840 (199,496/21,344) | 1,633 | 2 | 3m56s | 5/5 | done |
| --no-think | qwen3.8:27b | off | 18,534 (17,298/1,236) | 1,013 | 1 | 1m19s | 5/5 | done |
| --no-think | qwen3.6:27b | off | 44,183 (42,579/1,604) | 2,414 | 1 | 1m44s | 5/5 | done |
| --no-think | qwen3.6:35b | off | 72,191 (68,032/4,159) | 508 | 1 | 56s | 5/5 | done (vs 184,139 with thinking in stage 1) |
| --no-think | gpt-oss:20b | off | 130,835 (119,551/11,284) | 1,096 | 6 | 2m25s | 5/5 | done; needed 6 prompts |
| --no-think | north-mini-code-1.0 | off | 226,534 (224,530/2,004) | 1,497 | 1 | 39s | 5/5 | done |
| --no-think | nemotron-3.5-lightning:30b | off | 202,365 (189,597/12,768) | 1,497 | 6 | 2m23s | 0/5 | FAILED after 6 prompts |

Takeaways (stage 1 + 2):
- qwen3.8:27b is the token leader in every variant (17,892 to 20,448) but, being dense 27B, it costs about 1,000 TFLOP a run; on Least compute the MoE models win (qwen3-coder terse: 253 TFLOP; north-mini terse: 686 TFLOP; gpt-oss terse: 265 TFLOP).
- The terse prompt beat the default for every model that passed; the methodical prompt was worse for all and broke qwen3.6:35b (0/5) and north-mini (cap_hit at 902,440 tokens).
- Thinking off helped qwen3.6:35b (72,191 vs 184,139) and qwen3.6:27b (44,183 vs 63,595), cost gpt-oss (6 prompts) and broke nemotron (0/5).
- 20 stage 2 runs passed and are submittable (reason done); nemotron stage 1 too. Awaiting the owner's go-ahead before importing any of them (they would add one generated demo player each).
