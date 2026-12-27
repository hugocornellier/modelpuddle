# Brief P3-13c: the Fewest tokens board overflows at 1280 px

Continue in `server/` on top of P3-13b. Review of P3-13b in headless Chrome at 1280 x 900: everything asked for is
right, but on the Fewest tokens board (All models) the one-line `6,353 tokens in · 826 tokens out` makes the table
wider than its column. The table scrolls sideways, the Run column's `View` is cut off at the right edge, and model
names break mid-word (`qwen3-` / `coder:30b`, `qwen3:4b-` / `instruct Q4_K_M`). The Fastest board fits.

1. In the Fewest tokens cell, put the split on two short lines under the total: `6,353 tokens in` then
   `826 tokens out` (same small style as now), then the time line as now. Same wording on the run page is fine as
   one line (it has room); keep it.
2. A model name never breaks inside itself: it may wrap only between the model name and the quant (the name on one
   line, `Q4_K_M` on the next).
3. At 1280 px (and 1024 px) both sorts of the board must fit without horizontal scrolling. On phones the table keeps
   scrolling inside its own box as today.

Update the tests that assert the token line wording. Same rules as before (no commits, never touch the server or
cli/build/puddle, no inline styles or scripts, no em dashes). Finish with clean-environment `go vet ./...` and
`go test -count=1 ./...` and report changes per file.
