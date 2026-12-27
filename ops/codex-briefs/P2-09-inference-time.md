# Brief P2-09: record inference time (harness 0.1.2-dev)

Owner: "inference time needs to be logged for every run and should only count when the LLM is
running inference or processing; it should not grow while the user types." There will be a
separate Fastest category on the site (server brief P3-12).

## Definition

**Inference time = sum over every counted model reply of Ollama's `prompt_eval_duration` +
`eval_duration`** (the final streamed chunk's metrics, `api.ChatResponse` Metrics). It excludes:
model load (`load_duration`; a cold load from an external drive can take over a minute), the
player's typing and idle time, tool execution (tests, file reads), and network overhead.

## Required

1. Every `llm.response` event records, from the final chunk: `prompt_eval_duration_ms`,
   `eval_duration_ms`, `load_duration_ms`, `total_duration_ms` (integers, rounded from ns;
   `null` when absent or the reply was cancelled). Keep `latency_ms` as is.
2. `run.end` `totals` gains `inference_ms` (the definition above, summed from the recorded
   per-reply values so a verifier can recompute it exactly).
3. `run.start` gains `hardware`: `{ "chip": "<sysctl -n machdep.cpu.brand_string on macOS>",
   "memory_gb": <hw.memsize rounded> }` (best effort; `null` fields if unavailable; no serial
   numbers, hostnames or user names).
4. Show inference time wherever the score is shown: the TUI status line during play (grows only
   while the model works), the results screen RUN SUMMARY (`Inference   12.4 s`), the script-mode
   `done |` line, and the verdict (`Score: 4,856 tokens (4,171 in / 685 out), 1 turn, 12.4 s`).
   Format: one decimal under 60 s, then `1 m 05 s`.
5. `trace.CheckSubmission`: a run whose harness version records durations (0.1.2-dev and later)
   is refused, like missing token counts, if any counted reply lacks `prompt_eval_duration_ms`
   or `eval_duration_ms`. Runs from 0.1.1-dev stay submittable.
6. Harness version `0.1.2-dev` (new config file following the 0.1.1 pattern; nothing else about
   prompts or tools changes, so token scores stay identical for the same inputs).
7. Tests: durations recorded and summed; load time and tool time excluded (fake client with a
   big load_duration and a slow tool); typing time excluded (the TUI clock does not advance
   between turns); formatting; CheckSubmission refuses a 0.1.2 trace missing a duration and still
   accepts a 0.1.1 trace; hardware field present and free of hostnames.

## Rules

**Never write, rebuild or delete `cli/build/puddle`** (build to `build/p2-09/puddle`). **Do not
run anything that talks to Ollama.** No commits, never touch the server, no new dependencies, no
em dashes. Clean-environment `go vet ./...` and `go test ./...`
(`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`).

## Report

Changes per file and the test output.
