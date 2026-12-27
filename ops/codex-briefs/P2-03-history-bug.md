# Brief P2-03: the model loops because its own turns vanish from the history

Round 2 is verified and good: Ctrl-C now cancels mid-reply (reviewer confirmed with a real
`expect` session: `[interrupted]`, back at the prompt, `/done` completes), the cache reset makes
identical runs identical, `num_predict` is in, the client is v0.32.13, and model identity is
recorded. Keep all of it. Same boundaries and clean-environment rule as before.

## 1. BLOCKER: assistant messages are sent with an EMPTY role

This is why `qwen3:4b-instruct` called `list_files {"path":"src"}` 25 times and never read a
file. The reviewer dumped the exact serialized request #2 from a build of your code:

```
request 2 message roles: ['system', 'user', '', 'tool']
```

The model's own reply (its text + its `list_files` call) goes out with `role: ""`. The chat
template renders messages by role, so that message is silently dropped. The model then sees a
tool result it never asked for and asks again, forever. Consistent evidence: each request grew
by only 34 tokens (the tool result alone); the same history sent with `role: "assistant"` is 65
tokens larger and the model moves on.

The reviewer verified the fix in a throwaway copy: set `Role = "assistant"` on the reply before
appending it to `a.Messages`. Result with `qwen3:4b-instruct`: list_files, search, read_file,
edit_file, run_tests; public 3/3; 9,636 tokens; 17 s; the final patch also passes all 6 hidden
grade tests; two runs identical.

Required:
- Fix it at the source (wherever the streamed reply is accumulated), not with a patch-up.
- Your fake-Ollama tests passed with this bug because the fake replies from a script no matter
  what history it receives. Make the fake VALIDATE every request it gets, in every test: every
  message has a role in {system, user, assistant, tool}; every `tool` message is preceded by an
  `assistant` message whose tool calls include it. A request that violates this fails the test.
  Show that your new validation would have caught this bug (e.g. temporarily revert the fix and
  show the failure, then restore).

## 2. "Suite errors" are miscounted

`run_tests` reports `SuiteErrors = numFailedTestSuites`, but vitest counts any file containing a
failing test as a failed suite. On the unmodified buggy repo the model is told
`2 passed, 1 failed, 3 total, 1 suite error(s)`, i.e. that a file is broken when it is not. Real
vitest JSON for the buggy repo: the failing file has `status: failed`, 1 assertion, empty
`message`. A genuine suite error (e.g. your earlier `Transform failed` case) has zero assertions
and a message. Count only those. Add a fixture from the real buggy-repo JSON asserting zero
suite errors, next to your existing suite-load-error fixture.

## 3. Deterministic tool-call ids

Ollama gives every tool call a random `id`. It flows into the next request, so two identical
runs have different request hashes (reviewer: 1 of 25 matched) and different traces, even
though the model sees the same thing and token totals match. Replace each id with a
deterministic one (e.g. `call_<request>_<index>`) before it is traced or sent back. Acceptance:
two identical runs have identical `llm.request` hashes, all of them.

## 4. Record the rendered system prompt

`run.start` should include the exact rendered system prompt text and its SHA-256.

## 5. No "codex" in product paths

`cli/README.md` tells the owner to build into `build/codex-tmp/`. Use `build/` (keep it
git-ignored). Nothing user-facing should mention codex.

## Report (every claim with its evidence)

1. What changed, per file.
2. `go vet` + `go test ./...` in the clean environment.
3. The revert-and-fail demonstration for the fake's new validation.
4. With `qwen3:4b-instruct`, the one-line script from before, run twice: tool-call sequence,
   public result, totals, and a comparison showing identical reply texts AND identical request
   hashes across the two runs. Then run the HIDDEN grade tests on the final workspace
   (`../challenges/abc-001/scripts/run-tests.sh grade <workspace>`) and show the result.
5. The public-test summary your tool now returns for the unmodified buggy repo.
