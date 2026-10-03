# puddle CLI (harness v0)

Install a release on macOS or Linux:

    curl -fsSL https://modelpuddle.com/install.sh | sh

Run `puddle update` to install a newer release, or `puddle update --check` to check without changing the binary. `puddle --update` is an alias. Use `puddle version` or `puddle --version` to see both the CLI and harness versions. Development builds cannot update themselves.

Build with Go 1.27 from cli/:

    mkdir -p build
    go build -o build/puddle ./cmd/puddle

Put build/ on PATH, then use the owner's flow:

    puddle login
    puddle start
    puddle submit --last --blind

On first interactive launch, Puddle reuses a working local Ollama installation and its models automatically. If Ollama is installed but stopped, Puddle starts it. If its model folder points to a disconnected drive, Puddle names the missing folder so you can reconnect it. If no working installation is available, Puddle offers to download its own engine and a tool-capable model. Managed models default to `PUDDLE_HOME/models` (normally `~/.puddle/models`); you can choose an existing folder on an external drive instead. Puddle checks the folder marker and mount before every managed launch, so a disconnected drive cannot silently redirect downloads to the internal disk. The managed engine runs only while Puddle is open, on its own loopback port, and does not change or stop a standalone Ollama installation. To change sources later, run `puddle setup`; use `puddle setup --ollama-url <url>` for an existing Ollama server on another address. To download or list models through Puddle, run `puddle models pull <name>` or `puddle models list`. The first managed engine download is separate from the small Puddle installer and is pinned and checksum-verified. If you use a standalone Ollama server, its model location remains controlled by that installation.

`puddle start` opens the challenge browser; plain `puddle` does the same. Run puddle whoami to check the signed-in account, and puddle logout to remove this server's macOS Keychain token. Every submission must declare a board: use --blind when your prompts used no knowledge of the challenge code or other solutions, or --informed when they did. For a specific completed run, use puddle submit <run-id> --blind or puddle submit <run-id> --informed. On the TUI results screen, press s, then b for Blind or i for Informed; Esc cancels. The verdict shows the chosen mode, one full-suite test result, and the permalink. A second s after a completed submission does not upload it again. If signed out, the results screen points to puddle login.

For a development server, append --server http://localhost:8080 to each command, including play, or set PUDDLE_SERVER=http://localhost:8080. A DEV tag identifies nonproduction sessions. The default server is https://modelpuddle.com. Login stores one token per server origin in the macOS Keychain.

The challenge list supports arrows or j/k, / filtering, m for the Ollama model picker, and Enter to open a challenge. The play screen streams replies and tool summaries. Enter sends, Ctrl-J inserts a newline, Esc or Ctrl-C interrupts generation, and Page Up/Down scrolls. You can type while the model works: Enter queues the next message, while /done interrupts the reply and finishes the run. /quit abandons the run. While idle, Ctrl-C requires a second press to quit.

Press `w` on the home screen, or run `puddle work`, to open the same full-screen chat used for challenges in a general work session. Puddle creates a session ID immediately and saves the conversation under `PUDDLE_HOME/work/sessions/`. Type a task and the model can inspect files, change directories, write files, and run shell commands anywhere your account can access. Puddle shows the proposed file content or command and asks before each write or shell command; `n` or Enter declines it. `/resume` opens the saved-session picker, `/resume <id>` opens one directly, `/new` starts a fresh session, and `/exit` returns to the challenge browser. Mouse-wheel and Page Up/Down scroll within the chat history in both work and challenge mode. Work sessions do not create challenge runs or leaderboard submissions. The model is local and its ability to complete open-ended tasks depends on the selected model.

--plain retains the line REPL. --script <file> always uses that plain path (each nonempty line is one human turn, then automatic /done). --model <name> overrides the saved model. Without a saved model, the TUI picks the first installed model with tool support; script mode asks you to choose one and lists installed models. --ollama-url <url> explicitly selects an Ollama server for that play command. Without it, Puddle uses the saved provider, or `http://127.0.0.1:11434` in noninteractive scripts that have not run setup. By default, puddle lists server challenges and uses ready local copies when offline. `--challenges <dir>` or `PUDDLE_CHALLENGES` instead selects a local development catalog. On first setup, puddle downloads the challenge and its pinned Node runtime under PUDDLE_HOME, then installs dependencies with npm lifecycle scripts disabled. Later starts reuse the ready copy. puddle --help lists commands and flags. Runs go under PUDDLE_HOME/runs/ (default ~/.puddle), each with workspace/, trace.jsonl, and final.patch. The chosen model is saved in PUDDLE_HOME/settings.json and the provider in PUDDLE_HOME/provider.json.

Interactive starts check for a newer CLI release at most once per day. The check is silent on errors and does not run in script mode. Set `PUDDLE_SERVER` or use `--server` to point update checks at a development server. Release builders run `scripts/release.sh MAJOR.MINOR.PATCH`; it produces four compressed binaries, a manifest, and installer metadata under the ignored `dist/` directory.

For a local `--challenges` development directory, its runner still expects the pinned Node version and installed `repo/node_modules`. Server challenges use the Node and dependencies that puddle sets up under PUDDLE_HOME. Each run workspace links to its challenge's dependencies.

Each run unloads the selected model before its first chat request to reset Ollama's prompt cache. The embedded harness caps each model reply at 2,048 generated tokens and marks replies stopped by that cap.

Known limits: included tests execute model-edited code without an OS sandbox; this is suitable only while the owner is the sole player. Ollama does not report token usage for a cancelled in-flight response, so the trace records its streamed chunk count and leaves its token counts null. CLI and TUI submission refuse runs with incomplete reply usage; let the model finish before /done. The harness config is currently unfrozen (0.1.2-dev). Its prompt and tools match 0.1.1-dev; earlier runs have no inference-time score. Linux Keychain support is pending.
