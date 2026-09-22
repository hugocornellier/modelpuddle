# puddle CLI (harness v0)

Build with Go 1.27:

```sh
mkdir -p build
go build -o build/puddle ./cmd/puddle
```

From `cli/`, start an interactive run with a local Ollama model:

```sh
PATH="$PWD/build:$PATH" puddle play ../challenges/abc-001 --model qwen3:4b-instruct
```

Type a message to steer the agent. `/done` reruns the public tests, writes `final.patch`, and closes the trace. `/quit`, Ctrl-D, or Ctrl-C at the prompt abandons the run. Ctrl-C during generation cancels that reply and returns to the prompt.

`puddle play <challenge-dir> --model <name>` also accepts `--script <file>` (each nonempty line is one human turn, then automatic `/done`) and `--ollama-url <url>` (default `http://localhost:11434`). `puddle version` prints the CLI version. Runs go under `$PUDDLE_HOME/runs/` (default `~/.puddle`), each with `workspace/`, `trace.jsonl`, and `final.patch`.

The abc-001 runner requires Node 22.20.0 first on `PATH`, and its `repo/node_modules` must already be installed. The workspace links to those dependencies. Use `qwen3:4b-instruct` for local testing; plain `qwen3:4b` emits lengthy thinking text even with `think:false`.

Each run unloads the selected model before its first chat request to reset Ollama's prompt cache. The embedded harness caps each model reply at 2,048 generated tokens and marks replies stopped by that cap.

Known limits: public tests execute model-edited code without an OS sandbox; this is suitable only while the owner is the sole player. There is no login, server, or submit command. Ollama does not report token usage for a cancelled in-flight response, so the trace records its streamed chunk count and leaves its token counts null. Interrupted replies are not ready for scored submission. The harness config is currently unfrozen (`0.1.0-dev`).
