# Blind layman sweep, five new challenges (2026-11-22/23)

Protocol: `ops/review/model-runs` (layman.sh: one task prompt, "Fix the bug so that every test passes.",
up to 5 follow-ups, then grade-run.sh with the hidden tests). Raw logs and runs:
`/Volumes/6TB-2024/puddle-experiments/new5` (`logs/`, `ph/runs/`). Cells: hidden tests passed, total tokens.
"live" means the run is uploaded and passed the live grader.

| Model | go-001 | sql-001 | python-001 |
|---|---|---|---|
| llama3.2:3b | 5/8, 4,359 | 2/5, 3,946 | 3/7, 18,191 |
| qwen3:4b-instruct | **8/8, 10,429 live** | 2/5, 155,827 | 1/7, 173,854 |
| qwen3:8b | **8/8, 40,199 live** | **5/5, 14,813 live** | 6/7, 35,478 (startswith trap) |
| qwen3:14b | **8/8, 15,518 live** | 3/5, 9,975 | 6/7, 209,466 (startswith trap) |
| gpt-oss:20b | **8/8, 5,130 live** | **5/5, 5,009 live** | 7/7, 7,692 |
| devstral:24b | 5/8, 5,685 | 2/5, 5,033 | 3/7, 3,374 |
| devstral-small-2:24b | **8/8, 5,540 live** | 3/5, 5,736 | 7/7, 6,227 |
| qwen3.8:27b | **8/8, 6,140 live** | **5/5, 4,688 live** | 7/7, 8,299 |
| qwen3.8:27b-mlx | **8/8, 14,227 live** (rerun) | **5/5, 13,780 live** (rerun) | 7/7, 8,037 |
| qwen3.6:27b | **8/8, 8,412 live** | **5/5, 6,563 live** | 7/7, 15,185 |
| north-mini-code-1.0 | 5/8, 488,279 | **5/5, 24,316 live** | 7/7, 30,600 |
| qwen3-coder:30b | **8/8, 15,405 live** | 3/5, 17,875 | 7/7, 470,521 |
| laguna-xs-2.1:q4_K_M | **8/8, 12,145 live** | **5/5, 12,570 live** | 3/7, 156,748 |
| nemotron-3.5-lightning:30b | **8/8, 10,799 live** | **5/5, 19,450 live** | 7/7, 17,072 |
| gemma4:31b | 8/8, 237,364 (cap_hit) | 5/5, 168,528 (cap_hit) | 7/7, 231,299 |
| qwen3.6:35b | **8/8, 10,943 live** | 3/5, 8,245 | 7/7, 11,702 |
| flint | **8/8, 19,677 live** (rerun) | no result (mlx runner, twice) | no result (mlx runner, twice) |

Flutter sweep (2026-11-22 23:16 to 2026-11-23 04:17 CST, Flutter 3.47.9):

| Model | dart-001 | flutter-001 |
|---|---|---|
| llama3.2:3b | 5/10, 4,246 | 2/6, 508,603 (cap_hit) |
| qwen3:4b-instruct | 5/10, 233,995 | 2/6, 186,747 |
| qwen3:8b | **10/10, 27,602 live** | **6/6, 53,025 live** |
| qwen3:14b | **10/10, 37,119 live** | **6/6, 12,768 live** |
| gpt-oss:20b | **10/10, 5,849 live** | **6/6, 5,440 live** |
| devstral:24b | 0/1, 11,471 (compile error) | 2/6, 4,650 |
| devstral-small-2:24b | **10/10, 8,187 live** | **6/6, 4,508 live** |
| qwen3.8:27b | **10/10, 6,024 live** | **6/6, 5,613 live** |
| qwen3.8:27b-mlx | **10/10, 5,769 live** | **6/6, 5,537 live** |
| qwen3.6:27b | **10/10, 17,158 live** | **6/6, 6,460 live** |
| north-mini-code-1.0 | **10/10, 25,371 live** | 2/6, 532,829 (cap_hit) |
| qwen3-coder:30b | **10/10, 12,797 live** | **6/6, 22,852 live** |
| laguna-xs-2.1:q4_K_M | **10/10, 14,561 live** | **6/6, 9,286 live** |
| nemotron-3.5-lightning:30b | **10/10, 44,465 live** | **6/6, 8,995 live** |
| gemma4:31b | 10/10, 272,755 (cap_hit) | 6/6, 192,794 (cap_hit) |
| qwen3.6:35b | **10/10, 16,574 live** | **6/6, 14,639 live** |
| flint | aborted (mlx runner) | aborted (mlx runner) |

dart-001 solved by 13 of 16 finished models (12 live), flutter-001 by 12 of 16 (11 live).

Totals after the reruns: go-001 solved by 14 of 17 models (13 live), sql-001 by 9 of 16 (8 live), python-001 by
10 of 16 (not published, so nothing uploaded).

Notes:
- "aborted (mlx runner)": Ollama's "timeout waiting for mlx runner to start", an infrastructure error, not the
  model's. Rerun once (`new5/mlx-rerun.sh`): qwen3.8:27b-mlx then worked; flint worked only on go-001. On its
  python-001 and sql-001 reruns every request timed out after about 264 s with no response (0 tokens, empty patch),
  which the harness did not flag as an abort; those are runner failures too, not model results. flint on dart-001
  and flutter-001 also aborted and was not rerun.
- cap_hit: gemma4 fixed the bug but kept going until the request cap. The server accepts only run.end reason
  `done`, so these runs cannot be submitted (same rule as any player).
- python-001: qwen3:8b and qwen3:14b both added `if not path.startswith(root)`, which lets a sibling directory
  such as `/srv/files2` through when the root is `/srv/files`. The hidden test catches it as designed. No model of
  14B or less solves it, so it fails the "small model solves it" calibration; it would be a fair medium
  challenge (smallest solver gpt-oss:20b).
- Two empty demo players exist from the two rejected gemma4 uploads (`import-demo-runs.sh` creates the user
  before the submit).
