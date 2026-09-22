# Brief P2-01: `puddle` harness v0. Play a challenge locally.

You are the implementer; a reviewer independently re-runs and inspects everything. Read
`../PLAN.md` sections 3, 5, 6 and 8 and `../challenges/abc-001/README.md` for context. This
brief wins where they differ: the plan describes the eventual product, this is the first slice.

## Goal of this slice

The owner can run

```
puddle play ../challenges/abc-001 --model qwen3:4b
```

and get an interactive chat in which a local Ollama model reads and edits the challenge's code
through tools, runs the public tests, and the whole run is saved as a trace. No login, no
server, no submit: those are the next briefs.

## Hard boundaries

1. Write only inside your working directory (`cli/`). Never modify anything under
   `../challenges/` (read it and execute its scripts only).
2. No git writes, no nested `.git`.
3. Go 1.27 (installed via Homebrew). Module path: `modelpuddle.com/puddle`. Dependencies: the
   standard library plus ONLY `github.com/ollama/ollama/api` (official client) and
   `gopkg.in/yaml.v3`. Anything else needs a justification in your report.
4. The CLI stores runs under `$PUDDLE_HOME` (default `~/.puddle`). Your sandbox cannot write
   `~/.puddle`: whenever you run the CLI, set `PUDDLE_HOME` to a temp directory.
5. Lessons from the previous task, which are now rules:
   - Do not rely on tools bundled in your sandbox (it has `rg`; this machine does not). Prove
     things in the clean environment below.
   - This machine has two Nodes (nvm 22.20.0 and Homebrew 20.19.2 in `/opt/homebrew/bin`). The
     challenge runner enforces 22.20.0, so nvm's node must come first on PATH.
   - "Confirmed" means the exact command and its output. No evidence, no claim.

Clean environment (the reviewer uses exactly this):

```
env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin" <command>
```

## Architecture

```
cli/
  go.mod                         module modelpuddle.com/puddle
  cmd/puddle/main.go             `puddle play <challenge-dir> --model <name> [--script <file>]
                                 [--ollama-url http://localhost:11434]`, `puddle version`
  internal/harness/              harness config as DATA
    configs/0.1.0-dev.json       embedded with go:embed
  internal/challenge/            load challenge.yaml + description.md; create the run workspace
  internal/ollama/               thin wrapper over the official client
  internal/tools/                the 5 tools
  internal/agent/                the loop
  internal/trace/                NDJSON trace writer
  internal/repl/                 interactive + scripted front ends
```

### Harness config is data (critical)

`configs/0.1.0-dev.json` holds everything that defines the game: version, system prompt
template (placeholders for the problem description and the file tree), tool names +
descriptions + JSON schemas, sampler `{temperature: 0, top_k: 1, top_p: 1, seed: 42}`,
`num_ctx: 16384`, `think: false`, caps `{max_turns: 30, max_model_requests_per_turn: 25,
max_total_tokens: 400000, command_timeout_seconds: 120}`, and tool-output byte caps. Go code
reads these; it must not hard-code any of them. A future `0.2.0.json` must be able to change
the prompt, tools' wording, sampler or caps with no Go change. `challenge.yaml` currently says
`harness_version: TBD`: use `0.1.0-dev` and print a one-line "unfrozen harness" notice.

### Workspace

Per run: `$PUDDLE_HOME/runs/<run-id>/workspace` = a copy of the challenge's `repo/` without
`node_modules`, plus a `node_modules` symlink to the challenge's installed `repo/node_modules`
(a temporary shortcut; managed environments come later). Also in the run dir: `trace.jsonl`
and, at the end, `final.patch` (unified diff of the allowed paths vs the original repo).

### Model calls (internal/ollama)

`/api/chat` via the official client, streaming, with the config's sampler and `num_ctx` set on
EVERY request, `think` from config, and native tool calling (`tools` param; Qwen3 uses
Hermes-style tool calls, which Ollama parses). Record per request: content, thinking text if
any, tool calls, `prompt_eval_count`, `eval_count`, `done_reason`, latency. Model identity at
run start from `/api/show` and `/api/tags`: name, digest, quantization level, parameter size,
family.

**Investigate and report (this decides our scoring design):** does `prompt_eval_count` shrink
when Ollama reuses its prompt cache? Send the identical request twice in a row and report both
values; then check whether Ollama 0.32.13 offers a way to count prompt tokens independent of
cache state (e.g. a tokenize endpoint, or an option that disables prompt caching). Record both
the raw fields and your findings; do not silently pick a definition.

### Tools (internal/tools): exactly these 5

- `list_files(path?)`: sorted paths relative to the workspace, excluding `node_modules`.
- `search(text, path?)`: fixed-string search, results `path:line: text`, sorted, capped.
- `read_file(path, start_line?, end_line?)`: numbered lines, capped.
- `edit_file(path, old_text, new_text)`: `old_text` must occur EXACTLY once in the file; on 0
  or >1 matches, change nothing and return an error that states the count. Existing files
  only (no creating files in v0). Only paths under the challenge's `allowed_paths` (`src/`).
- `run_tests()`: run `<challenge>/scripts/run-tests.sh public <workspace>` with
  `VITEST_JSON_OUTPUT=<temp file>`, and return a NORMALIZED summary built from that JSON:
  counts, then each failing test's title and the first line of its failure message. No
  durations, no absolute paths, deterministic order. If the runner exits 2 (environment
  problem), that is a harness error: show it to the player and do not blame the model.

All tools: reject absolute paths, `..` traversal and symlinks that escape the workspace;
every output byte-capped per config; identical input gives byte-identical output.

### The loop (internal/agent)

Messages = system prompt + turns. After each human message, keep calling the model while it
returns tool calls, executing each and appending its result, until it replies without tool
calls or a cap is hit. Unknown tools or bad arguments: return an error result to the model (its
tokens count; it is not a human turn). If the reply text contains a raw `<tool_call>` that
Ollama failed to parse, treat it as a malformed call the same way and record it.

### Front ends (internal/repl)

- **Interactive:** read a line as the human turn; stream the model's text; show each tool call
  on one line (`> read_file src/useProfile.ts`) with a one-line result summary (`38 lines`,
  `1 edit`, `2 passed, 1 failed`). Do NOT print full tool results or the workspace path during
  play: in Mode 1 the player sees code only when the model writes it into the chat. After every
  model reply print a status line: prompt/completion/total tokens, human turns, elapsed time,
  last public test result. **Ctrl-C during generation** cancels the in-flight request and
  returns to the prompt (recorded as `user.interrupt`); **Ctrl-C or Ctrl-D at the prompt**
  quits (run ends "abandoned"). Commands: `/done` (run the public tests once more for the
  player, end the run "done", print a summary with tokens, turns, test result and the
  final.patch path) and `/quit`. Nothing else in v0.
- **Scripted (`--script <file>`):** each non-empty line is a human turn; same code path, no
  interactivity; ends with `/done` behaviour. Required for automated tests and for the reviewer.

### Trace (internal/trace)

NDJSON per `PLAN.md` §8, schema version on the first line. Events: `run.start` (run id,
challenge id, harness version, model identity, sampler, num_ctx, think, os/arch, node
version), `user.msg`, `user.interrupt`, `llm.request` (index + SHA-256 of the serialized
request), `llm.response` (text, thinking, tool calls, raw `prompt_eval_count` and `eval_count`,
done_reason, latency), `llm.malformed`, `tool.call`, `tool.result` (full output as given to the
model, bytes, truncated flag), `fs.diff` (after each successful edit), `test.run` (normalized
summary), `run.end` (reason, totals, final.patch SHA-256). Fields a runtime does not provide
are `null`, never guessed. fsync on close.

## Tests (must pass in the clean environment)

- `go vet ./...` and `go test ./...`.
- Tool unit tests: path safety (absolute, `..`, symlink escape, edits outside `src/`),
  `edit_file` exactly-once semantics, deterministic list/search/read output, byte caps.
- Normalization unit test from a fixture vitest JSON.
- **Integration test with a fake Ollama** (`httptest` server) that plays a scripted sequence of
  tool calls solving abc-001 (read `src/useProfile.ts`, edit the dependency, run the tests)
  against the REAL `../challenges/abc-001` (read-only) and its real runner. Assert: public tests
  pass at the end, the trace has the expected events in order, and token totals equal the sum of
  the fake usage numbers.

## Real-model smoke test (data, not a pass/fail gate)

The owner is downloading `qwen3:4b` and `qwen3:8b` into the local Ollama. If `qwen3:4b` shows
in `/api/tags`, run a scripted session with the single line
`The settings page keeps re-requesting the profile. Please fix it and run the tests.` and
report honestly: tool calls made, malformed calls, tokens, whether the public tests passed,
the trace path. Then run the identical script a SECOND time and report whether the token
totals match exactly (this is our tie rule). If the model isn't downloaded yet, say so; don't
wait for it.

## Out of scope for v0

Login, submit, server, keychain, managed Node runtime, the macOS test sandbox (tests run
model-written code unsandboxed: acceptable only while the owner is the sole player), full-screen
TUI, context commands (`/forget` etc.), the edit-format bakeoff, challenge download, Windows.

## Report (every claim with its evidence)

1. File tree and the dependency list with exact versions (`go list -m all`, direct deps).
2. `go vet` and `go test ./...` output from the clean environment.
3. The fake-Ollama integration test output.
4. The prompt-cache investigation: requests sent, both `prompt_eval_count` values, what you
   found about cache-independent counting.
5. The real-model smoke test (or "model not available").
6. Deviations from this brief and why; open questions.
