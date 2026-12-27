# Brief P2-02: review findings on harness v0. Fix all of these.

The reviewer re-ran everything. Good work stays as is: boundaries clean, `go vet`/`go test`
pass in the clean environment, the fake-Ollama solve works, the config-as-data design holds,
Mode 1 is respected (no workspace path or raw tool output during play), and your prompt-cache
investigation was excellent. Your P2-01 report was saved to `ops/codex-briefs/reports/`.
Same boundaries and clean-environment rule as P2-01.

## 1. BLOCKER: Ctrl-C during generation does not interrupt

Reproduced interactively (under `expect`, real `qwen3:4b`): Ctrl-C sent ~12 s into a reply that
then ran 4m0s. Generation was NOT cancelled; the SIGINT was held until the reply finished, then
treated as Ctrl-C at the prompt, so the run ended "abandoned". Transcript tail:

```
prompt 1102 / completion 6149 / total 7251 tokens | 1 turns | 4m0s | tests: not run
puddle> ^Cabandoned | prompt 1102 / completion 6149 / total 7251 tokens | 1 turns | 6m12s
```

The trace has no `user.interrupt` event. Required: Ctrl-C while the model is generating cancels
the in-flight request within about 1 second, prints `[interrupted]`, records `user.interrupt`,
and returns to `puddle>` with the run still alive. Only Ctrl-C/Ctrl-D at the prompt quits. For
the cancelled request, record the number of streamed chunks as `streamed_chunks` (a fact) and
leave `eval_count` null (never estimate). Test it: make interrupts flow through something a
test can inject into, and add a test where a fake Ollama streams slowly and an injected
interrupt cancels it within 1 s. Also prove it for real: run
`expect` against the built binary (`/usr/bin/expect` exists) and include the transcript.

## 2. Determinism: reset the model's cache at the start of every run

The reviewer measured on this machine (`qwen3:4b`, temperature 0, top_k 1, seed 42,
`num_predict` 400, identical request):

- cold (model freshly loaded) vs cold: byte-identical
- warm (prompt cache hit) vs warm: byte-identical
- cold vs warm: diverge, at the same byte both times

So greedy decoding here is deterministic and only cache state changes the output. That explains
your two smoke runs (run 2's first request hit run 1's cache). Required: at run start, unload
the model (a request with `keep_alive: 0`), then proceed normally; record `cache_reset: true`
in `run.start`. Acceptance, with `qwen3:4b-instruct` (now downloaded; see 4): run the same
`--script` twice; the token totals AND every `llm.response` text must be identical. Show both.

## 3. Per-reply length cap

Nothing caps a single reply: one reply ran to 9,181 tokens. Add `num_predict` to the harness
config (2048), send it on every request, and when a reply stops with `done_reason: "length"`,
record it and show `[reply cut at 2048 tokens]` to the player.

## 4. Model identity and the thinking-model trap

Plain `qwen3:4b` is the thinking-only model: its template always opens `<think>`, so
`think:false` does nothing and reasoning floods the reply. Record in `run.start`, from
`/api/show`: capabilities, and the SHA-256 of the model's chat template. Use
`qwen3:4b-instruct` for all your real-model testing from now on.

## 5. Broader malformed-call detection

The model wrote a tool call as plain text: `<function-call>{"name": "run_tests", "arguments": {}}</function-call>`.
You only detect `<tool_call>`. Also detect `<function-call>`, `<function_call>`, and a fenced
or bare JSON object with both `"name"` and `"arguments"` keys, when Ollama returned no native
tool calls. Treat it as malformed: record `llm.malformed` and tell the model to use the native
tool-calling interface.

## 6. Ollama client version

You pinned `github.com/ollama/ollama v0.12.3`; the installed server is 0.32.13 and the proxy
has up to v0.34.3. Pin the module version that matches the server (v0.32.13) if it exists on
the proxy; otherwise explain your choice. Re-run everything after the upgrade.

## 7. Small fixes

- The CLI version and the harness version are two concepts. Take the harness version from the
  embedded config's own `version` field, not from the `main.go` constant.
- Remove `REPORT.md` and `dependencies.txt` from `cli/`. Put your report in your final message.
- Add tests for `internal/trace` (schema line first, event order, nulls written as null) and
  `internal/harness` (config loads; every required field present and non-zero).
- Add `cli/README.md` for the owner: how to build and play, flags and env vars, and known
  limitations (tests run unsandboxed, interrupted replies are not scored yet, and so on).

## Report (every claim with its evidence)

1. What changed, per file.
2. `go vet` + `go test ./...` in the clean environment.
3. Ctrl-C: the injected-interrupt test output AND the real `expect` transcript.
4. Determinism: two identical scripted runs with `qwen3:4b-instruct`, showing identical totals
   and a text comparison of every `llm.response`. Also say whether the model solved the
   challenge (data, not a gate).
5. The Ollama module version you ended up on, and why.
