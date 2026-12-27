# Brief P3-13b: board cleanup (owner's calls) and P3-13 review fixes

Continue in `server/` on top of your P3-13 edits. The manager reviewed P3-13 on a local copy with real runs
(migration 007, assign-generated-names, rename flow, All models boards, profiles, phone and desktop). All of
that works. These changes remain.

## Owner's calls on the leaderboard (2026-09-23), in their words where it matters

1. **"change 'Turns' to 'Prompts'"**. Board column header `Prompts`. For consistency, the run page summary
   label `Human turns` becomes `Prompts` and its value is the bare count (`1`, not `1 turn`). Do not rename
   the database column, API fields or trace fields.
2. **"remove the 'progress bar' underneath the numeric token count ... replace the progress bar with the tokens
   IN tokens OUT and make it more clear that IN/OUT is just that"**. Remove the depth bars from every board
   (both sorts), with their CSS and any code that only computes them. Remove the unlabelled `(6,353/826)`
   beside the total. The Fewest tokens cell becomes: the total (large, as now), then one small line
   `6,353 tokens in · 826 tokens out`, then the inference time line as today. The Fastest cell becomes: the
   time (large, as now), then `9,151 tokens` as today, with no bar. The run page summary uses the same
   `8,193 tokens in · 958 tokens out` wording instead of `8,193 in / 958 out`.
3. **"remove the ENTIRE row that just says 'x more run' ... it should go from row with rank 1, divider, row
   with rank 2 ... dont move the '1 more run' elsewhere just remove it"**. Boards show exactly one row per
   player and nothing between rows. Remove the collapsed history rows, their query, template, CSS and tests
   (P3-09's board history). A player's full list of runs lives on their profile (Recent runs); do not add it
   anywhere else. Record history (the section under the board) stays.

## Review fixes

4. **Challenge facts:** the `Tests` label wraps mid-word (`Test` / `s`) at 1280 px because the long value
   squeezes the label column. Labels never wrap; values wrap.
5. **Heatmap month labels overlap** at the start of the window (`Sep` and `Oct` drawn on top of each other).
   Like GitHub, omit a month label when the next label starts fewer than 3 week columns later.
6. **Heatmap alignment on desktop:** when the chart fits, it sits pushed to the right with empty space on the
   left (the `direction: rtl` scroll box is wider than its content). When it fits, it must sit at the left edge
   of the section; when it overflows (phones), it must still open on the most recent weeks. For example, make
   the scroll box shrink to its content (`width: max-content; max-width: 100%`).
7. **Name lists:** remove the verbs `Tickle`, `Dangle`, `Puff` and the nouns `Beaver`, `Cherry` (they make
   suggestive or drug-adjacent pairings, e.g. `TickleBeaver`, `PuffLeaf`, which the review's test renames
   actually produced). Add the verbs `Bake`, `Hatch`, `Sprint` so the verb list stays at 150 or more. Keep
   the list-size test at 150 minimum and add a test that none of the removed words is present.

## Tests

Update and add tests for all of the above: the `Prompts` header and run page label; no depth bar markup or
CSS class in rendered boards; the in/out line on the tokens board and run page; exactly one row per player
with no history rows (a player with three passing runs renders one row); the facts label; the month-label
rule (a window starting in the last week of a month omits that month's label); the removed and added words.

## Rules

Same as P3-13: no commits, never touch the server or `cli/build/puddle`, no new dependencies, no em dashes,
no inline styles or scripts. Finish with clean-environment `go vet ./...` and `go test -count=1 ./...`
(`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`),
and report changes per file with the test output.
