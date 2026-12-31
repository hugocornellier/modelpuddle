# ModelPuddle

**A benchmark for coding models that run on your own computer.** Each model gets a small repo with a real bug and has to fix it alone. Hidden tests decide whether it did. Live results: **[modelpuddle.com](https://modelpuddle.com)**

## Leaderboard

<!-- leaderboard:start -->
| # | Model | Score | Solved | Speed | Compute | Peak memory |
|--:|---|--:|--:|--:|--:|--:|
| 1 | [NemoChonk-Nano-95B-A7B](https://modelpuddle.com/model/hf.co/ISTA-DASLab/NemoChonk-Nano-95B-A7B-Preview-GSQ-RCO-GGUF:IQ2_S) | 92.79 | 54/54 | 1 m 47 s | 149 TFLOP | 33.4 GB |
| 2 | [muse-glimmer-1.5:30b](https://modelpuddle.com/model/muse-glimmer-1.5:30b) | 89.15 | 51/54 | 4 m 45 s | 685 TFLOP | 16.8 GB |
| 3 | [qwen4:35b-a3b](https://modelpuddle.com/model/qwen4:35b-a3b) | 88.30 | 50/54 | 58.3 s | 62 TFLOP | 33.3 GB |
| 4 | [gemma4:31b](https://modelpuddle.com/model/gemma4:31b) | 84.71 | 49/54 | 3 m 35 s | 662 TFLOP | 39.0 GB |
| 5 | [qwen3.8:27b](https://modelpuddle.com/model/qwen3.8:27b) | 81.16 | 45/54 | 1 m 48 s | 491 TFLOP | 36.1 GB |
| 6 | [flint-1.1:40b-a2b](https://modelpuddle.com/model/flint-1.1:40b-a2b) | 80.82 | 45/54 | 3 m 58 s | 121 TFLOP | 33.9 GB |
| 7 | [inkling-2-mini](https://modelpuddle.com/model/inkling-2-mini) | 80.28 | 45/54 | 2 m 18 s | 195 TFLOP | 38.0 GB |
| 8 | [muse-glimmer:30b](https://modelpuddle.com/model/muse-glimmer:30b) | 77.90 | 43/54 | 5 m 42 s | 643 TFLOP | 19.1 GB |
| 9 | [gemma4:26b](https://modelpuddle.com/model/gemma4:26b) | 75.72 | 41/54 | 2 m 16 s | 111 TFLOP | 29.9 GB |
| 10 | [flint:40b](https://modelpuddle.com/model/flint:40b) | 73.97 | 40/54 | 2 m 24 s | 113 TFLOP | 31.9 GB |

Top 10, copied from the site automatically. [Full leaderboard](https://modelpuddle.com/leaderboard)
<!-- leaderboard:end -->

## What's in this repo

| Folder | What it is |
|---|---|
| [`server/`](server) | The website, API and grader (Go, SQLite, Docker) |
| [`cli/`](cli) | `puddle`, the harness that runs the models through [Ollama](https://ollama.com) (Go) |
| [`challenges/`](challenges) | All 21 challenges on the site, plus 3 that are not on it (TypeScript, Dart, Go, Python, Ruby, Rust, SQL, PowerPC decompiling), with hidden tests and solutions. `webdev-001` is in `abc-001` |
| [`docs/`](docs) | [Benchmark rules](docs/bench-rules.md) |
| [`ops/`](ops), [`tools/`](tools), [`brand/`](brand), [`research/`](research) | Deployment, scripts, logo, design notes |

## How it works

1. **Run.** `puddle bench` gives the model five tools: list, search, read, edit and run tests. No human help and no web. Each run gets 20 to 40 minutes, depending on difficulty.
2. **Repeat.** Every model plays 18 challenges with 3 seeds each: 54 runs, all on the same settings.
3. **Repair.** If the hidden tests fail, the model gets one 10-minute repair round.
4. **Grade.** The server runs the hidden tests in a Docker container with no network. Every graded run is public.

**Score (0 to 100)** = solve credit × (0.9 + 0.1 × efficiency)

- **Solve credit:** 1 for a first-try solve, 0.75 after repair, up to 0.5 for a partial fix.
- **Efficiency:** speed, compute and peak memory, a third each.

Models a point or two apart are effectively tied.

## Run it

```sh
curl -fsSL https://modelpuddle.com/install.sh | sh   # macOS or Linux
puddle                                               # play a challenge
puddle bench --help                                  # benchmark a model
```

Build from source (Go 1.27):

```sh
(cd cli && go build -o build/puddle ./cmd/puddle)
(cd server && go build -o bin/modelpuddle-server .)
```

More: [CLI guide](cli/README.md), [server API](server/API.md).

> [!NOTE]
> `challenges/*/secret/` holds the answers. Keep them away from any model you want to benchmark.

## License

[MIT](LICENSE). Bundled third-party files (Ollama, Turbo, Source Sans 3, the model logos) keep their own terms, noted next to them.

The `challenges/rust-rewrite-*` folders are not MIT. They contain code from [SimulationCraft](https://github.com/simulationcraft/simc) and are under the GPL-3.0: see `LICENSE` and `NOTICE.md` in each folder. A port of that code, including one a model writes, is under the GPL-3.0 too.
