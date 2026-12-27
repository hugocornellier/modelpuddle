# Brief P2-08: edit_file forgives our own read_file formatting

## The bug (reviewer's finding, 2026-09-23)

`read_file` shows lines as `N: <code>` (`fmt.Sprintf("%d: %s", ...)` in `internal/tools/tools.go`).
Small models drop `N:` but keep the separator space, so EVERY line of their `edit_file` `old_text`
(and of their `new_text`) has one extra leading space; empty lines come out as a single space.
`edit_file` needs an exact match, finds 0, and says only `old_text occurs 0 times; expected exactly
1`. With no hint, models re-read and repeat the same mistake until they give up. Real example from a
trace, first lines of `old_text` vs the file:

    model: '   useEffect(() => {'   '     let cancelled = false;'   ' '
    file:  '  useEffect(() => {'    '    let cancelled = false;'    ''

Removing one leading space from each line makes that `old_text` match exactly once. This happened
in every looping run we have (6 to 12 failed edits each, 33k to 95k tokens). Owner decision: fix it
in the harness with a forgiving match plus a helpful error.

## Required

1. **Exact match first, unchanged.** If `old_text` occurs exactly once, behave exactly as today.
2. **Forgiving match, only when the exact match finds 0.** Try, in this order, and stop at the
   first that gives exactly one match in the file:
   a. **Line-number prefixes:** every line of `old_text` starts with `<digits>:` followed by one
      space or end of line (the read_file format). Remove that prefix from every line.
   b. **One extra leading space:** every non-empty line of `old_text` starts with a space, and
      every whitespace-only line is exactly one space or empty. Remove exactly one leading space
      from each line (a lone space becomes an empty line).
   Apply the SAME transformation to `new_text` only when `new_text` has the same shape (every line
   prefixed for a; every non-empty line starting with a space for b); otherwise leave `new_text`
   as sent. If neither gives exactly one match, fall through to 4.
3. **Honest result.** A forgiving edit succeeds with a result that says what was done, for
   example `1 edit (matched after removing one leading space from each line)` or `1 edit
   (matched after removing read_file line numbers)`, so the trace shows it.
4. **Helpful errors.** 0 matches after the fallbacks: explain, in a few short lines, that
   old_text must be the file's exact text and that read_file's line numbers and the space after
   `:` are not part of the file. Then, if some file line equals the first non-empty line of
   `old_text` with surrounding whitespace trimmed, say which line number it is and show that
   region of the file verbatim (as many lines as old_text has, at most 12, no line-number
   prefixes) so the model can copy it; otherwise say no line matched and suggest reading the
   file again. More than 1 match: say how many and ask for more surrounding lines to make it
   unique. Stay within the existing `edit_file`/`error` output caps.
5. **Tool description.** `old_text`'s description becomes `Exact existing text, without the
   "N: " line numbers read_file shows.`
6. **Harness version bump** to `0.1.1-dev` (this changes scoring; runs on 0.1.0-dev are not
   comparable). Follow the existing config pattern; traces must record `0.1.1-dev`.
7. **Tests** in `internal/tools`: the real example above (extra space on every line, including
   the blank line) succeeds and writes the correctly indented `new_text`; line-number prefixes
   succeed; a fallback that would match twice is refused; `new_text` without the shape is left
   alone; an exact match still wins even when a fallback would also match; a near-miss (wrong
   indentation) gets the error with the line number and verbatim region; mixed lines (some with
   the extra space, some without) are NOT forgiven.

## Rules

**Never write, rebuild or delete `cli/build/puddle`** (the owner uses it); build to
`build/p2-08/puddle`. **Do not run anything that talks to Ollama**; the reviewer runs live checks.
No commits, never touch the server, no new dependencies, no em dashes anywhere. Clean-environment
`go vet ./...` and `go test ./...`
(`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`).

## Report

Changes per file and the test output.
