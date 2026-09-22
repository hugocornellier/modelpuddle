# P2-01 harness v0 report

## Scope and files

The CLI implements `play` and `version`, the embedded `0.1.0-dev` harness, a run workspace, five tools, a streaming Ollama loop, scripted and interactive front ends, NDJSON traces, and unified patches. `challenge.yaml` is still `TBD`; `play` chooses `0.1.0-dev` and prints the unfrozen notice. Run artifacts went to `/private/tmp/puddle-smoke-home`, never the default home.

File tree (`find . -maxdepth 4 -type f | sort`):

```text
./cmd/puddle/main.go
./go.mod
./go.sum
./internal/agent/agent.go
./internal/agent/agent_test.go
./internal/challenge/challenge.go
./internal/harness/config.go
./internal/harness/configs/0.1.0-dev.json
./internal/ollama/ollama.go
./internal/repl/repl.go
./internal/repl/repl_test.go
./internal/tools/testdata/vitest-suite-error.json
./internal/tools/testdata/vitest.json
./internal/tools/tools.go
./internal/tools/tools_test.go
./internal/tools/vitest-loader.mjs
./internal/trace/trace.go
./dependencies.txt
./REPORT.md
```

`go.mod` has exactly two direct external dependencies: `github.com/ollama/ollama v0.12.3` (used through `github.com/ollama/ollama/api`) and `gopkg.in/yaml.v3 v3.0.1`. `dependencies.txt` is the exact output of this command, including the official client's transitive module graph:

```sh
env -i HOME=/Users/hugocornellier PATH=/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin go list -m all > dependencies.txt
```

The clean Go environment reports `go version go1.27.1 darwin/arm64`. `find . -name .git -print` returned no output.
`env -i HOME=/Users/hugocornellier PATH=/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin go run ./cmd/puddle version` printed `puddle 0.1.0-dev`.

## Clean-environment verification

All commands below ran from `cli/` with the exact reviewer `HOME` and `PATH`:

```sh
env -i HOME=/Users/hugocornellier PATH=/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin go vet ./...
```

Output: none; exit 0.

```sh
env -i HOME=/Users/hugocornellier PATH=/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin go test ./... -count=1
```

```text
?   modelpuddle.com/puddle/cmd/puddle          [no test files]
ok  modelpuddle.com/puddle/internal/agent      2.868s
?   modelpuddle.com/puddle/internal/challenge  [no test files]
?   modelpuddle.com/puddle/internal/harness    [no test files]
?   modelpuddle.com/puddle/internal/ollama     [no test files]
ok  modelpuddle.com/puddle/internal/repl       2.867s
ok  modelpuddle.com/puddle/internal/tools      0.108s
?   modelpuddle.com/puddle/internal/trace      [no test files]
```

The separate fake-Ollama integration command and output were:

```sh
env -i HOME=/Users/hugocornellier PATH=/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin go test ./internal/agent -run TestFakeOllamaSolvesABC001 -v -count=1
```

```text
=== RUN   TestFakeOllamaSolvesABC001
    agent_test.go:111: public tests: 3 passed, 0 failed, 3 total; token total: 110; events: 21
--- PASS: TestFakeOllamaSolvesABC001 (2.55s)
PASS
ok  modelpuddle.com/puddle/internal/agent  2.680s
```

That test uses an `httptest` Ollama server and the real `../challenges/abc-001` runner. It verifies the requested options on every chat call, reads `src/useProfile.ts`, edits `[options]` to `[userId]`, runs public tests, checks event order, and verifies 100 prompt plus 10 completion tokens. `TestScriptedFrontend` exercises the script file through the same loop and real runner. Tool tests cover traversal, absolute paths, symlink escape, allowed paths, exactly-once edits, deterministic output and caps. Vitest JSON fixtures cover assertion failures and suite-load errors.

## Prompt-cache investigation

The local version request returned `{"version":"0.32.13"}`. I generated `/private/tmp/puddle-cache-request.json` with a 36,194-byte JSON body: `qwen3:4b`, one user message (`"Cache probe: "` plus 800 copies of `"the quick brown fox jumps over the lazy dog. "`), `stream:false`, `think:false`, and options `temperature:0, top_k:1, top_p:1, seed:42, num_ctx:16384, num_predict:1`. Its SHA-256 was `ecced195595a0b8fcc4bbb259a151bcb800d13105ef4839f2ee57977ed8bc626`.

I sent this *same file* twice, sequentially, with this exact command each time:

```sh
curl -sS http://localhost:11434/api/chat -H 'Content-Type: application/json' --data-binary @/private/tmp/puddle-cache-request.json
```

First raw response:

```json
{"model":"qwen3:4b","created_at":"2026-09-22T19:35:06.655079Z","message":{"role":"assistant","content":"Okay"},"done":true,"done_reason":"length","total_duration":8679735375,"load_duration":158467000,"prompt_eval_count":8014,"prompt_eval_duration":8474737999,"eval_count":1,"eval_duration":1000}
```

Second raw response:

```json
{"model":"qwen3:4b","created_at":"2026-09-22T19:35:06.867304Z","message":{"role":"assistant","content":"Okay"},"done":true,"done_reason":"length","total_duration":146458417,"load_duration":111339000,"prompt_eval_count":8014,"prompt_eval_duration":15982000,"eval_count":1,"eval_duration":1000}
```

`prompt_eval_count` did **not** shrink. The roughly 530-fold drop in `prompt_eval_duration` is strong evidence that the second call reused a cached prompt; that is an inference from timings because this server omitted a cached-token field. The installed client API's `Options` has no cache-disable field. A `POST /api/tokenize` probe with `{"model":"qwen3:4b","prompt":"hello"}` returned `HTTP/1.1 404 Not Found`. I found no separate cache-independent token-count endpoint or documented cache-disable request option in 0.32.13; in this experiment the existing `prompt_eval_count` stayed constant across cache reuse. Current [Ollama usage documentation](https://github.com/ollama/ollama/blob/main/docs/api/usage.mdx) describes `prompt_eval_count` as input tokens and a newer `prompt_eval_cached_count` field; the local 0.32.13 responses did not contain the latter.

## Real-model smoke data

`curl -sS http://localhost:11434/api/tags` listed `qwen3:4b` (digest `359d7dd4bcdab3d86b87d73ac27966f4dbb9f5efdfcc75d34a8764a09474fae7`, Q4_K_M). `/private/tmp/puddle-smoke-script.txt` contained exactly one line: `The settings page keeps re-requesting the profile. Please fix it and run the tests.` Both launches used this exact command, from `cli/`:

```sh
env -i HOME=/Users/hugocornellier PATH=/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin PUDDLE_HOME=/private/tmp/puddle-smoke-home go run ./cmd/puddle play ../challenges/abc-001 --model qwen3:4b --script /private/tmp/puddle-smoke-script.txt
```

The model generated very long speculation in both runs. I interrupted each during a later request, so the totals include only completed requests and **are not complete uninterrupted-run scores**. Neither generated a malformed raw `<tool_call>`.

| Run | Native tool calls before interrupt | Completed-request tokens (prompt + completion) | Final public tests | Trace |
| --- | --- | --- | --- | --- |
| 1 | `edit_file`, `edit_file`, `search` (both edits rejected: old text absent) | 1,090 + 17,333 = 18,423 | 2 passed, 1 failed; empty patch | `/private/tmp/puddle-smoke-home/runs/20260922T191832-a2726dbd6bfedd83/trace.jsonl` |
| 2 | `search`, `search`, four `edit_file` calls | 4,425 + 37,388 = 41,813 | no tests executed: model introduced duplicate declarations, causing 3 suite-load errors | `/private/tmp/puddle-smoke-home/runs/20260922T192247-bde6f437196564a3/trace.jsonl` |

The first `llm.request` SHA-256 in **both** traces is `155723d4e7b5225f0a5ea6913da239177c0712adcbf8805bc670313f7c946a20`. The first completed response reported `prompt_eval_count:523` in both but `eval_count:9181` versus `5281`. Thus even the first identical request did not yield identical token totals; interruptions do not explain that initial divergence. This is evidence against relying on an exact-copy tie rule on this local runtime/model combination. The first run's third request and second run's sixth request have `user.interrupt` events and no usage fields because Ollama did not finish those requests.

To inspect run 2's final test state, I reran the unmodified challenge script against its run workspace:

```sh
env -i HOME=/Users/hugocornellier PATH=/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin NODE_OPTIONS=--import=/Users/hugocornellier/modelpuddle/cli/internal/tools/vitest-loader.mjs VITEST_JSON_OUTPUT=/private/tmp/puddle-broken-vite.json ../challenges/abc-001/scripts/run-tests.sh public /private/tmp/puddle-smoke-home/runs/20260922T192247-bde6f437196564a3/workspace
```

It exited 1 and printed `JSON report written to /private/tmp/puddle-broken-vite.json`. Reading that JSON gave `numPassedTests:0`, `numFailedTests:0`, `numTotalTests:0`, `numFailedTestSuites:3`; each suite message began `Transform failed with 2 errors:` and included a duplicate `profileCache` declaration. The current normalizer has a fixture for this case and reports suite errors as a normal test result.

## Deviations and open questions

- The challenge runner's default Vite config loader tried to write into the source challenge's `repo/node_modules/.vite-temp` through its symlink and got `EPERM` in this sandbox. To keep `../challenges/` read-only, `run_tests` invokes the exact challenge script with `VITEST_JSON_OUTPUT` plus an embedded `NODE_OPTIONS` preload that adds Vitest's `--configLoader=runner`. The real-runner integration tests pass. This changes config loading, not test assertions.
- The official client exposes completed-response usage, but no partial usage on a canceled stream. Interrupts are recorded, and in-flight tokens are unscored. This must be resolved before leaderboard scoring of interrupted runs.
- Ollama 0.32.13 with `qwen3:4b` and `think:false` still emitted extensive reasoning-like text in `message.content`. It made poor edits and did not pass the public tests in the two interrupted smoke runs. The fake-Ollama integration establishes that the harness can execute a successful solve; the real-model smoke is data, not a gate.
- Prompt caching did not change the observed `prompt_eval_count`, but repeated identical requests produced different `eval_count` values. A scoring design should keep raw counts and should not assume exact token ties from identical prompts until this behavior is understood.
