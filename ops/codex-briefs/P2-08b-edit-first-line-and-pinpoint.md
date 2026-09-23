# Brief P2-08b: two gaps the live runs found in P2-08

P2-08 works: on the reviewer's live blind runs with qwen3:4b-instruct, 6 of 10 prompts now pass
hidden tests (1 of 7 before), and 4 runs had an edit rescued mid-run. Two runs still looped
(123,815 and 30,056 tokens). Real `old_text` from those traces, against `src/useProfile.ts`:

1. **Extra space on the FIRST line only.** The model stripped `11:` but kept the separator space on
   the first line; every other line is exact:
   `'   useEffect(() => {\n    let cancelled = false;\n\n    setIsLoading(true);\n ...'`
   (file: `'  useEffect(() => {\n    let cancelled = false;\n\n ...'`). Neither fallback applies.
2. **The model's own mistake.** Every line has the extra space AND, from line 21 on, the model
   wrote its intended code instead of the file's (`}, [userId]);` where the file has lines it
   dropped and then `}, [options]);`). The P2-08 hint showed at most 12 lines, so the model never
   saw where it diverged. It repeated the same `old_text` 11 times.

## Required

1. **First-line fallback** (after the two P2-08 fallbacks, same rules: only on 0 exact matches,
   accept only exactly one match, say so in the result): remove leading whitespace from the FIRST
   line of `old_text` only; the rest must match exactly. Since the match now starts after the
   file's indentation on that line, remove the same leading whitespace from the first line of
   `new_text` too when `new_text`'s first line starts with it (so indentation is not doubled);
   otherwise leave `new_text` alone. Result text like `1 edit (matched after ignoring the first
   line's indentation)`.
2. **Pinpointed error**, replacing the P2-08 region hint when it applies: find where old_text
   best lines up with the file (first try the P2-08 anchor: the file line equal to old_text's
   first non-empty line after trimming; compare line by line, also trying old_text with one
   leading space removed per line and with read_file numbers removed, and use whichever version
   gets furthest). Then report the first line that differs, both sides verbatim and short, for
   example:
   `old_text matches file lines 11-30, then differs at file line 31.`
   `file:     "    return () => {"`
   `old_text: "  }, [userId]);"`
   `old_text must copy the file exactly; put your change only in new_text.`
   Mention the extra-space mismatch when that version was the one used (so the model learns it).
   Keep the no-anchor message from P2-08. Stay within the output caps.
3. Harness version stays `0.1.1-dev` (not released; no submitted runs use it).
4. **Tests**, using the two real examples above (build them from the challenge file content):
   example 1 now succeeds and the resulting file is correctly indented; example 2 gets an error
   naming file line 31 (or whichever line truly differs in `challenges/abc-001/repo/src/
   useProfile.ts`; compute it, do not guess) with both sides; the first-line fallback refuses
   when it would match twice; all P2-08 tests still pass.

## Rules

**Never write, rebuild or delete `cli/build/puddle`**; build to `build/p2-08b/puddle`. **Do not
run anything that talks to Ollama.** No commits, never touch the server, no new dependencies, no
em dashes. Clean-environment `go vet ./...` and `go test ./...`
(`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`).

## Report

Changes per file and the test output.
