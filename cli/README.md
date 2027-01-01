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

On first interactive launch, Puddle reuses a working local Ollama installation and its models automatically. If Ollama is installed but stopped, Puddle starts it. If its model folder points to a disconnected drive, Puddle names the missing folder so you can reconnect it. If no working installation is available, Puddle offers to download its own engine and a tool-capable model. Managed models default to `PUDDLE_HOME/models` (normally `~/.puddle/models`); you can choose an existing folder on an external drive instead. Puddle checks the folder marker and mount before every managed launch, so a disconnected drive cannot silently redirect downloads to the internal disk. The managed engine runs only while Puddle is open, on its own loopback port, and does not change or stop a standalone Ollama installation. To change sources later, run `puddle setup`; use `puddle setup --ollama-url <url>` for an existing Ollama server on another address. To download or list models through Puddle, run `puddle models pull <name>` or `puddle models list`. `puddle models params [<name>]` prints JSON rows with the model name, digest, quantization, exact Ollama download size in `size_bytes` (including the vision projector, excluding the context cache), and the parameter counts Puddle records in a run (total, and active per token for mixture-of-experts models), which the leaderboard's Least compute category uses as nominal compute = 2 × active parameters × tokens. The first managed engine download is separate from the small Puddle installer and is pinned and checksum-verified. If you use a standalone Ollama server, its model location remains controlled by that installation.

`puddle start` opens the challenge browser; plain `puddle` does the same. Run puddle whoami to check the signed-in account, and puddle logout to remove this server's macOS Keychain token. Every submission must declare a board: use --blind when your prompts used no knowledge of the challenge code or other solutions, or --informed when they did. For a specific completed run, use puddle submit <run-id> --blind or puddle submit <run-id> --informed. On the TUI results screen, press s, then b for Blind or i for Informed; Esc cancels. The verdict shows the chosen mode, one full-suite test result, and the permalink. A second s after a completed submission does not upload it again. If signed out, the results screen points to puddle login.

For a development server, append --server http://localhost:8080 to each command, including play, or set PUDDLE_SERVER=http://localhost:8080. A DEV tag identifies nonproduction sessions. The default server is https://modelpuddle.com. Login stores one token per server origin in the macOS Keychain.

The challenge list supports arrows or j/k, / filtering, m for the Ollama model picker, and Enter to open a challenge. The play screen streams replies and tool summaries. Enter sends, Ctrl-J inserts a newline, Esc or Ctrl-C interrupts generation, and Page Up/Down scrolls. You can type while the model works: Enter queues the next message, while /done interrupts the reply and finishes the run. /quit abandons the run. While idle, Ctrl-C requires a second press to quit.

Press `w` on the home screen, or run `puddle work`, to open the same full-screen chat used for challenges in a general work session. Puddle creates a session ID immediately and saves the conversation under `PUDDLE_HOME/work/sessions/`. Type a task and the model can inspect files, change directories, create or rewrite whole files, make targeted edits to existing files, and run shell commands anywhere your account can access. A targeted edit (`edit_file`) replaces one exact piece of text that must occur exactly once in the file; if it is missing or occurs more than once, the model is told so and nothing changes. Puddle shows the proposed file content, the edit's removed and added lines, or the command, and asks before each write, edit or shell command; `n` or Enter declines it. `/resume` opens the saved-session picker, `/resume <id>` opens one directly, `/new` starts a fresh session, and `/exit` returns to the challenge browser. Mouse-wheel and Page Up/Down scroll within the chat history in both work and challenge mode. Puddle starts loading the model as soon as work mode opens (you can type while it loads) and keeps it loaded for 30 minutes after the last message. Each message you send ends with your local date and time, so the model can answer date and time questions directly. A model chosen with m applies from the next message. Replies are shown and saved without emoji. Work mode gives the model a 64K-token context window (65,536 tokens) and caps each reply at 8,192 tokens, with thinking off. Ollama is never allowed to drop old messages silently (every request sends `truncate:false` and `shift:false`): when the conversation reaches 85% of the window (so that one full reply still fits), Puddle compacts it to about half, first by replacing older tool output with a short stub and, if that is not enough, by asking the model (with no tools) for a summary of the older messages, keeping the system prompt, your latest message and the last two replies; if the summary fails, it stubs all earlier tool output. There is no limit on how often a session compacts. A line such as `Context compacted: older tool results trimmed (now about 30.1K of 64K).` marks each compaction, and the status line shows how full the window is (`context 15.4K / 64K`). If Ollama still refuses the prompt as too long, or a reply fills the window, Puddle compacts once and asks again (a reply that filled the window is dropped and its tool calls are not run); when that is not enough it says so and suggests `/new`. The session file keeps the whole conversation (`history`) next to the compacted one the model sees (`messages`), so `/resume` shows everything, with a marker where it was compacted, and continues from the compacted form. Sessions saved before compaction existed still load. Work sessions do not create challenge runs or leaderboard submissions. The model is local and its ability to complete open-ended tasks depends on the selected model.

Work mode can use the web with any model that supports tools, with no account or setup. `web_search` returns titles, URLs and short snippets. `web_fetch` reads one page and answers a question about it: Puddle downloads the page on your computer (public addresses only, at most 10 MB, cached for 15 minutes), converts it to markdown, and the selected model reads it in a separate request, so only its answer enters the conversation. Redirects to another site are reported back instead of followed. Searches run without asking. Before reading a new site, Puddle shows the full URL and asks: `y` allows it once and `a` always allows that site. Common documentation sites are read without asking. Choices are saved in `PUDDLE_HOME/work/web.json`. Search uses DuckDuckGo, which needs no account. If your own Ollama is signed in to an Ollama account, or you save an Ollama API key with `puddle setup --search-key` (macOS Keychain) or set `OLLAMA_API_KEY`, Puddle uses Ollama's web search instead and falls back to DuckDuckGo if it fails. Search queries go to DuckDuckGo or ollama.com. Challenges never get web access.

### Edit jobs: `puddle work --brief`

`puddle work --brief <file or -> --check "<command>"` gives one coding task to a local model, without a screen. It is meant to be called by a stronger agent or a script: the caller writes the task (the brief) and the tests that say when it is done, and the local model finds the code, changes it and runs those tests until they pass. Run it in the top folder of a git repository.

```
puddle work --brief task.md --check "go test ./internal/parse" --protect "internal/parse/*_test.go"
```

- **Your files are never changed.** The model works in a copy of the repository under `PUDDLE_HOME/work/edit/<id>/`, with your uncommitted changes, dependencies and build output. The copy is a copy-on-write clone where the disk supports it (APFS on a Mac, Btrfs or XFS on Linux) and a plain copy otherwise. The result is a patch file in that folder, new and deleted files included, for you to read and apply with `git apply <patch>`. The copy is removed afterwards unless you pass `--keep`.
- **The check** runs with `sh -c` in the copy, once before the model starts and then whenever the model runs the tests. One run may take 5 minutes (`--check-limit`). Tracked files that the check itself changes are put back and are not in the patch.
- **Protect the tests.** `--protect <path or glob>` (repeatable; `*` stays within one folder, `**` crosses folders, and a folder covers everything in it) names files the model can read but not change, create or delete. **Protect every test file the check uses, and the settings of the test runner**: otherwise a model can make the check pass by changing the test. Nothing is protected by default, because Puddle cannot know which files the check uses; `"protected": 0` in the result says so. The finished patch is checked again: one that touches a protected file gives the status `error` and is not offered. A pattern that matches no file is an error.
- **Hold tests back.** `--verify "<command>"` is a second check that the model never sees and cannot run. It runs in the copy after the model has stopped with the check passing. If it fails, the model gets one repair round in the same conversation, as in the benchmark: it reads the end of what failed (at most 2 KB), fixes the code, and the command runs once more. `--hide <path or glob>` (repeatable, same patterns) names the files only that command may see: they are kept out of the copy except while it runs, so the model cannot list, read or search them, and they are never in the patch. Hidden files need no `--protect`. Committed hidden files are still in the copy's git history, where a command that the check runs could find them.
- **The time limit** for the whole job is 20 minutes (`--limit`). A model that stops while the check fails is told to go on, as in the benchmark, and gets one more round with the failing output when there is time. The job ends as soon as the check, which failed before, passes on the model's change.
- **Reminders.** A model that only reads and plans is told to write a first version: after 30 requests (`--draft-requests`) or 30,000 tokens written (`--draft-tokens`) since the start or its last change, and again after as many more. A first version is 10 new lines of code (comments, imports and blank lines do not count), or a smaller change that the check has run on. Once said, it is also repeated after each compaction until there is a first version or, later, the next change. A model that changed code and then makes 3 requests (`--stale-requests`) without running the check is told once that its last result is out of date, and again after a compaction. No reminder is given while the check passes, and none holds up the end of the job. 0 turns one off.
- **A long conversation** that nears the context window is compacted: the model writes a summary of at most 400 words before anything is dropped, and then gets the task, Puddle's own record (the files it changed with their lines, and how often the check ran and how it ended, which outranks the summary), the current contents of the files it most likely needs and the last output of the check again. Files come back in this order, as far as they fit: those it changed, the visible tests (the files the check command names, and test files its output names), those the brief or `--files` names (protected ones after the others), those the check's output names, and then those it read most. The rest are named. A test file that is too large comes back shortened: its start and the places where tests fail. When the model wrote a reply of 4,000 tokens or more and has not changed a file since, the end of that reply is carried over, and the compaction right after it waits while 8,192 tokens are free. A summary that was cut at its limit is used up to its last full line.
- **Four settings are off by default.** `--first-reply-tokens <n>` stops a reply at n tokens as long as there is no first version, and tells the model to write one. `--steps small` tells the model at the start to keep each reply under about 4,000 tokens (or under n, when that is lower), to write a skeleton first and to fill it in with small edits. `--claims` asks at the end for the list of `claims` below, which takes about a minute. `--no-summary` compacts without asking for a summary.
- **The tools**: list files, search, read, edit, create, delete, and run the check. There is no shell and no web access. A new file is an edit with an empty old text; git-ignored paths, links and nested repositories are refused.
- `--files <path>` (repeatable) names files for the model to start with. `--model` and `--ollama-url` work as they do for `puddle play`.
- The model sees the files git would add: not `.git`, git-ignored files or symbolic links. A long list is cut, and the model is told how to see more.

**There is no sandbox.** The check command runs code that the local model edited, as you, on your computer. It starts in the copy, but nothing stops that code from reaching your other files or the network. Use it only where you would run the model's code yourself.

Standard output is exactly one line of JSON of at most 2,000 bytes; progress goes to standard error and to `log.txt` next to the patch. For example:

```
{"status":"pass","check_before":{"pass":false,"exit_code":1},"check_after":{"pass":true,"exit_code":0},"verify_after":null,"repaired":false,"retried":false,"files":[{"path":"internal/parse/parse.go","added":6,"removed":2}],"patch":"/home/me/.puddle/work/edit/20270104T101500-1a2b3c4d/change.patch","protected":4,"check_command_changed_files":false,"draft_nudges":0,"stale_reminders":0,"first_version_at":9,"stopped_reply":null,"largest_reply":3120,"long_replies":0,"draft_carried":0,"stale_carried":0,"tests_shortened":0,"conclusions_carried":0,"compactions_held":0,"summaries_cut":0,"summaries_partly_kept":0,"summary_seconds":0,"first_reply_stops":0,"compactions":[],"model":"qwen4:35b-a3b","seconds":214,"local_tokens":48211,"log":"/home/me/.puddle/work/edit/20270104T101500-1a2b3c4d/log.txt"}
```

| `status` | Exit code | Meaning |
|---|---|---|
| `pass` | 0 | The check passes on the change, and so does `--verify` when it is given |
| `fail` | 1 | The check still fails, or the model changed nothing |
| `error` | 2 | The job could not run, or its patch is not offered; `error` says why |
| `limit` | 3 | The time ran out first |
| `busy` | 4 | Another edit job, or another Puddle, is using the local model. This comes back at once; try again later |
| `partial` | 5 | The check passes, but `--verify` still fails after the repair round |

- `check_before` is the check before the model started, `check_after` and `verify_after` are the runs on the final change. They are `null` when there was no such run. An `exit_code` of -1 means that the command was stopped at its time limit.
- `retried` and `repaired` say that the extra round was used, not that it helped.
- `files` lists the changed files with the lines added and removed, read from the patch. `files_left_out` counts those that did not fit in the line. `patch` is missing when there is no change to offer. With `fail`, `partial` and `limit`, the patch is what the model had: read it as a start, not as a result.
- `check_command_changed_files` is true when running the check changed tracked files. New files that the check wrote stay in the copy and are not in the patch, so run the check again after you apply it.
- `claims` is there with `--claims` when the brief has numbered lines (`1.` or `1)`): for each, the model's own words on what it did. **They are claims. Nothing has verified them.**
- `draft_nudges` and `stale_reminders` count the two reminders. `draft_carried` and `stale_carried` count the compactions after which each was repeated. `first_version_at` is the number of the model request that gave a first version, 0 when there is none.
- `largest_reply` is the tokens of the longest reply, thinking included, and `long_replies` counts those over 4,000. Summaries and a reply the time limit stopped are not in them.
- `compactions` has four numbers for each compaction: the tokens before and after it (estimates), the files given again and the files left out. `tests_shortened` counts the test files that came back shortened. `compactions_left_out` counts the oldest ones that did not fit in the line. The names of the files are in `conversation.json` next to the log.
- `conclusions_carried` counts the compactions that carried over the end of a long reply, and `compactions_held` the long replies after which a compaction waited.
- `summaries_cut` counts the summaries that reached their limit, `summaries_partly_kept` those of them that were still used, and `summary_seconds` is the time all summaries took. `first_reply_stops` counts the replies that `--first-reply-tokens` stopped.
- `stopped_reply` is the reply that the time limit stopped, `{"tokens":5120,"seconds":362}`, or `null`. Its tokens are counted from the stream, so they are an estimate, and they are not in `local_tokens`. The text so far is in `conversation.json` next to the log.
- `local_tokens` counts what the local model read and wrote, each prompt token once.

`puddle work --fit` prints one line about the model an edit job would use here: `--model`, else your saved model, else the installed one that did best on the public board.

```
{"model":"gemma4:26b","level":"easy","tested":true,"easy":[31,33],"medium":[2,3],"board_date":"2026-12-31"}
```

`level` is the hardest work to give it: `none`, `easy` or `medium`. A model gets a level when it solved at least 85% of that level's runs on the public board on the first try, hidden tests included (`easy` and `medium` are runs solved and runs made). A model that the board does not have gets `none` and `"tested": false`. The results are a copy bundled with this version of Puddle (`internal/work/routing.json`). **`medium` rests on three runs of one challenge so far**: treat it as a hint. The exit code is 0 when there is a model, 4 when Puddle's own engine is in use, and 2 when there is no model or no engine.

#### Starting a job and waiting for it: `--detach` and `puddle wait`

A job takes minutes. An agent that starts it in the foreground and keeps looking at its output pays one turn for each look. **Waiting costs the calling agent one turn per call: use one long wait, not many short ones.**

```
puddle work --detach --brief task.md --check "go test ./internal/parse"
puddle wait --timeout 30
```

`puddle work --detach`, with any of the flags above, starts the job as a process of its own and returns within about a second:

```
{"job":"20270104T101500-1a2b3c4d","status":"started","log":"/home/me/.puddle/work/edit/20270104T101500-1a2b3c4d/log.txt"}
```

When the job cannot start, for example because an argument is wrong or another job runs, the line and the exit code are those of a job in the foreground, and nothing is started. What only shows later, such as a model that is not installed, is the job's result.

`puddle wait [<job> ...] [--timeout <minutes>]` prints nothing until the job has ended. Then it prints the job's result line and exits with the job's exit code, both as in the table above. Without a job it takes the newest one that was started from the current repository. Without `--timeout` it waits as long as the job runs; `--timeout 0` looks once. When the time has passed and the job still runs, the exit code is 3 and the line says how far the job is:

```
{"job":"20270104T101500-1a2b3c4d","status":"running","minutes":10,"files_changed":2,"checks_run":4,"last_check":"fail","limit_minutes":20}
```

- **Exit code 3 has two meanings**: a job that ran out of time (`"status":"limit"`) and one that still runs (`"status":"running"`). Read `status`.
- `files_changed` counts the files the model has changed so far. `checks_run` and `last_check` include the check before the model started.
- With several jobs, it waits until all have ended or the time has passed and prints one line for each, in the order given. The exit code is 3 when one still runs, else that of the first job that did not pass, else 0.
- `puddle wait --stop [<job> ...]` ends the job as Ctrl+C does in the foreground, and prints its result: `"status":"error","error":"interrupted"`, with the patch so far. A job that has already ended is left as it is.
- Stopping or killing `puddle wait` does not stop the job (the exit code is 130 after Ctrl+C). Any number of them can wait for the same job, and one that comes after the end prints the same line again.
- A job whose process was killed gives `"status":"error"` with the reason. A wait never hangs on it.
- An unknown job, or a wrong argument, gives one line on standard error and exit code 2. Only jobs started with `--detach` can be waited for.
- The job has its own session and does not end with the shell, the terminal or the process group that started it. A container or a sandbox that kills every process in it when the command ends also ends the job.

##### Several pieces at once: `--queue`

One job runs at a time (see below), and a second `--detach` is refused with `"status":"busy"`. With `--queue` it waits for its turn instead, so several pieces can be handed over in one go:

```
a=$(puddle work --detach --queue --brief a.md --check "go test ./a" | sed 's/.*"job":"\([^"]*\)".*/\1/')
b=$(puddle work --detach --queue --brief b.md --check "go test ./b" | sed 's/.*"job":"\([^"]*\)".*/\1/')
puddle wait "$a" "$b"
```

When no other job runs, it starts at once and prints the line above. Otherwise it prints this one, also with exit code 0; `position` 1 is the next job to start:

```
{"job":"20270104T101502-5e6f7a8b","status":"queued","position":1,"log":"/home/me/.puddle/work/edit/20270104T101502-5e6f7a8b/log.txt"}
```

- The queue is one for each user of a computer, for all repositories. Queued jobs start in the order they were handed over, each with its full time limit from when it starts. A job without `--queue` is not in the queue: it can get in between two queued ones.
- For `puddle wait` a queued job has not ended. After the timeout it prints the line above with the job's position now, and the exit code is 3.
- `puddle wait --stop <job>` takes a queued job out: `"status":"error","error":"stopped before it started"`. When the running job is stopped, the next one starts.
- **Each job copies the repository when it starts, not when it is queued.** Jobs never change the repository, so a second job in the same repository does not see the patch of the first one unless you applied it before the second one started. Queue pieces that do not depend on each other, and leave the repository alone until they have ended.
- Every queued job is a process that waits by itself. When one is killed, or ends with an error because the engine is gone, those behind it move up. After a restart of the computer the queue is empty, and `puddle wait` reports the jobs that were in it with `"status":"error"`.

One edit job runs at a time for each user of a computer, because two would share one graphics card. A job that was killed does not block the next one, which also removes the copy it left behind. Edit jobs do not wait for `puddle bench`, `puddle play` or a work chat: do not start one while those run.

--plain retains the line REPL. --script <file> always uses that plain path (each nonempty line is one human turn, then automatic /done). --model <name> overrides the saved model. Without a saved model, the TUI picks the first installed model with tool support; script mode asks you to choose one and lists installed models. --ollama-url <url> explicitly selects an Ollama server for that play command. Without it, Puddle uses the saved provider, or `http://127.0.0.1:11434` in noninteractive scripts that have not run setup. By default, puddle lists server challenges and uses ready local copies when offline. `--challenges <dir>` or `PUDDLE_CHALLENGES` instead selects a local development catalog. On first setup, puddle downloads the challenge and its pinned Node runtime under PUDDLE_HOME, then installs dependencies with npm lifecycle scripts disabled. Later starts reuse the ready copy. puddle --help lists commands and flags. Runs go under PUDDLE_HOME/runs/ (default ~/.puddle), each with workspace/, trace.jsonl, and final.patch. The chosen model is saved in PUDDLE_HOME/settings.json and the provider in PUDDLE_HOME/provider.json.

Interactive starts check for a newer CLI release at most once per day. The check is silent on errors and does not run in script mode. Set `PUDDLE_SERVER` or use `--server` to point update checks at a development server. Release builders run `scripts/release.sh MAJOR.MINOR.PATCH`; it produces four compressed binaries, a manifest, and installer metadata under the ignored `dist/` directory.

Decompile challenges (`kind: decompile` in challenge.yaml) ship a PowerPC machine image and their own test runner; the first play creates a Python virtual environment with the pinned `unicorn` emulator under `PUDDLE_HOME/runtimes/python-decompile` from the machine's `python3`, and the tests build the player's C++ with the machine's `c++`, `g++` or `clang++` (on a Mac, `xcode-select --install` provides both). The CLI asks the server for `?kinds=webdev,decompile`; older CLIs see only Node challenges.

For a local `--challenges` development directory, its runner still expects the pinned Node version and installed `repo/node_modules`. Server challenges use the Node and dependencies that puddle sets up under PUDDLE_HOME. Each run workspace links to its challenge's dependencies.

A challenge can set its own context window with `context_window: <tokens>` in `challenge.yaml` (otherwise the harness config's window applies: 16K, and 64K from bench harness 0.3.5-dev); the run's total-token cap scales with it. From bench harness 0.3.5-dev a challenge can also set `run_timeout_seconds: 1200`, `1800` or `2400` (any other value is refused when the challenge loads); a bench run's limit is that value, else the harness's entry for the challenge (`run_timeout_overrides`: 2400 for decompile-003, go-003, dart-002 and go-002, and from 0.3.6-dev also 1800 for ruby-001, the medium challenge, under the 20/30/40 minute rule), else 1200, and run.start's `bench_rules.run_timeout_seconds` is the limit applied. Older harnesses ignore the field. The repair round keeps 600 s. The challenge page shows the window, the play status shows how much of it the conversation uses (`context 15.4K / 64K`), a reply cut because the window is full is marked as such, and the results summary shows the peak. In `puddle bench` (harness 0.2.1-dev and later; bench runs use 0.2.5-dev (0.2.4-dev's settings on the managed engine Ollama v0.40.21), whose tool descriptions say every path is relative to the workspace root, whose nudge says the run's test state and, after a reply that wrote its tool call only inside its thinking, that such a call is not run, and which tells the model when the reply cap cut a reply before any tool call instead of ending its turn) the window is enforced: every request sends `truncate:false` and `shift:false`, and when a reply's prompt plus reply tokens reach the window, or Ollama refuses the prompt as too long, the run ends `cap_hit` ("context window full") without running that reply's tool calls. From harness 0.3.2-dev (0.3.3-dev: 0.3.2-dev's settings on the managed engine Ollama v0.40.22, except that a single model request has no time limit of its own, so only the 20-minute run limit and the repair round's end a run; `puddle bench` now uses 0.3.6-dev: 0.3.5-dev's settings, which are 0.3.4-dev's (0.3.3-dev's with the summary-first compaction described below) with a 64K base window and per-challenge run limits, plus ruby-001 at 1800 s in the run limit table) a thinking reply may be up to 32,768 tokens (8,192 before), and a bench run compacts the conversation instead of ending when it fills: at 90% of the window, or when a reply fills it (that reply is dropped and the model told so), the harness replaces older tool output with a short stub and, if that does not bring the conversation to half the window, asks the model with no tools for a summary (its own 8,192-token cap) and continues from the task, the summary and the last two replies; if the summary fails it stubs all tool output. From 0.3.4-dev the harness compacts at 80% of the window and asks for the summary first, to a fixed outline (task, code findings, changes made, test results, dead ends, current step, next steps), stubbing the oldest tool output before it only when the summary request would not fit; if the summary fails it stubs tool output as before; then it adds one message with the current contents of the files the run edited and read (most recent first, within 25% of the window and with the conversation within 65%; files that do not fit are named) and the last `run_tests` output, and stubs the older reads of those files. Each compaction is a `context.compact` trace event, a run compacts at most 4 times (attempt and repair round together), and `run.end` totals carry `compactions`; only when compaction cannot make room does the run end `cap_hit` as before. Interactive play never compacts. Each run unloads the selected model before its first chat request to reset Ollama's prompt cache. The embedded harness caps each model reply at 2,048 generated tokens and marks replies stopped by that cap.

Known limits: included tests execute model-edited code without an OS sandbox; this is suitable only while the owner is the sole player. Ollama does not report token usage for a cancelled in-flight response, so the trace records its streamed chunk count and leaves its token counts null. CLI and TUI submission refuse runs with incomplete reply usage; let the model finish before /done. The harness config is currently unfrozen (0.1.2-dev). Its prompt and tools match 0.1.1-dev; earlier runs have no inference-time score. Linux Keychain support is pending.
