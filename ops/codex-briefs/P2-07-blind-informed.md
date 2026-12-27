# Brief P2-07: every submission is labelled Blind or Informed

Owner decision (PLAN.md section 15, 2026-09-23): each challenge gets two boards. **Blind** (the
headline): the player's prompts used no knowledge of the challenge's code or of other players'
solutions. **Informed**: they did (copy-and-improve allowed). The player declares the mode at
EVERY submit; retries are allowed on both boards. Honor system.

## Contract with the server (being built in parallel)

- `POST /api/runs` multipart gets one more text field, `mode`, with value `blind` or `informed`.
  (The server treats a missing field as `informed`, so the CLI must always send it.)
- `GET /api/runs/<id>` includes `"mode": "blind" | "informed"`.

## Required

1. `puddle submit [--last | <run-id>] (--blind | --informed)`: exactly one of the two flags is
   required. With neither or both, fail before any upload with a short explanation of the
   difference. Keep every existing check (interrupted runs are still refused first).
2. TUI results screen: `s` first asks, on one line that fits 80 columns,
   `Submit as:  b Blind (no knowledge of the code or other solutions)  i Informed  esc cancel`.
   `b` or `i` submits with that mode; `esc` returns to the results screen without submitting.
   Double-submit prevention and the not-signed-in path stay as they are.
3. The verdict (TUI and `puddle submit`) shows the mode, for example `PASSED · Blind`.
4. `internal/account`: `Submit` takes the mode and sends the field; nothing else in the package
   changes. Update its README and `cli/README.md` (the owner's flow: `s`, then `b` or `i`).
5. Tests with the fake server: the field is sent with the chosen value; missing or conflicting
   flags are refused with no request; TUI `s` then `b`, `s` then `i`, and `s` then `esc`; the
   verdict shows the mode.

## Rules

**Never write, rebuild or delete `cli/build/puddle`** (the owner uses it); build to
`build/p2-07/puddle`. **Do not run anything that talks to Ollama**; the reviewer runs the live
checks. No commits, never touch the server, no new dependencies, no em dashes anywhere.
Clean-environment `go vet ./...` and `go test ./...`
(`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`).

## Report

Changes per file and the test output.
