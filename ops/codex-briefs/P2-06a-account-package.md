# Brief P2-06a: the account package (login, keychain, API client), built in parallel

Another Codex worker is editing the CLI's TUI and `cmd/puddle/main.go` RIGHT NOW. To work in
parallel without collisions, this task has one extra hard rule:

**Create files ONLY under `cli/internal/account/`. Do not modify ANY existing file** (not
`main.go`, not the TUI, not `go.mod`/`go.sum`): standard library only. Wiring the commands into
`main.go` and the TUI is a separate, later step; design your package so that wiring is trivial:
expose `Login(ctx, opts) (Identity, error)`, `Logout(server)`, `WhoAmI(ctx, server)`,
`Submit(ctx, server, runDir) (Verdict, error)` and a `Keychain` interface, all documented in
`cli/internal/account/README.md` with the exact calls the wiring step should make.

Everything below describes the full feature; build all of it inside the package, except the
parts that say "In the TUI" or that need `main.go` (describe those in the package README instead).


The TUI is accepted. Now connect the CLI to modelpuddle.com. The contract is
`../server/API.md`: read it FIRST, at the start of this task, because the server's submission
API was being finalised in parallel. Where this brief and API.md disagree on an endpoint's shape,
API.md wins; tell the reviewer. Same boundaries (only `cli/`), same evidence rules.

## Server selection

`--server <url>` or `PUDDLE_SERVER`, default `https://modelpuddle.com`. When it is anything else,
show a visible banner (plain mode: a line; TUI: a header tag like `DEV localhost:8080`) so a test
run is never mistaken for a real one.

## `puddle login`

Exactly the loopback flow in API.md:
1. Listen on `127.0.0.1:0` (random free port). Generate `state` (32 random bytes, base64url) and a
   PKCE verifier (43 to 128 chars) with its S256 challenge. Label = the machine's hostname,
   sanitised and at most 100 chars.
2. Open the browser (`open` on macOS, `xdg-open` on Linux) AND always print the URL, in case the
   browser does not open.
3. Wait up to 5 minutes for `/callback`. Check `state` (constant-time). Handle
   `error=access_denied` with a clear "cancelled" message. Serve the browser a small "You can
   close this tab" page either way, then stop listening.
4. `POST /api/cli/token` with the code and verifier. Store the token in the macOS Keychain via
   `/usr/bin/security` (generic password; service `modelpuddle`; account = the server URL), so
   tokens for different servers never collide. NEVER print the token, log it, or write it to a
   file. On Linux, fail clearly for now ("keychain support on Linux coming later").
5. `GET /api/me` and print `Signed in to <server> as <name> (<email>)`.

Also: `puddle whoami` (calls `/api/me`), `puddle logout` (removes the Keychain entry for that
server; tell the user they can revoke the connection on `/settings/cli`).

## `puddle submit`

`puddle submit [--last | <run-id>]`: find the run under `$PUDDLE_HOME/runs/`, refuse unless it
ended `done`, upload `trace.jsonl` + `final.patch` + the challenge id per API.md, wait for the
verdict (poll if the API says queued), then print: public result, hidden result (counts only),
score (tokens with in/out, turns), and the permalink. Clear errors for: not signed in, token
revoked (401), run rejected (show the server's reason), network failure.

## In the TUI

- Header: next to the model badge, show the signed-in name (from a cached `/api/me`), or
  `not signed in` with a hint to run `puddle login`.
- Results screen: `s` submits the run and shows the server's verdict in place: hidden tests
  `x of y passed`, pass/fail banner, and the permalink. If not signed in, say how to sign in.

## Tests (clean environment)

- A fake server implementing the API.md endpoints that VALIDATES what it receives (PKCE
  verifier against the challenge, state echoed, Bearer token present, multipart fields and file
  hashes match the run).
- The full login flow end to end against the fake: a test "browser" follows the connect URL to
  the loopback callback; the token lands in a Keychain abstraction (in-memory implementation in
  tests; the real one shells out to `/usr/bin/security`).
- Submit: success, 401, rejected, and the "run not finished" refusal.
- Prove the token never appears in stdout, stderr, the trace, or any file under `$PUDDLE_HOME`.
- `go vet` and `go test ./...` pass; script mode still gives exactly 9,636 tokens.

## Report

1. What changed, per file.
2. Test output in the clean environment.
3. Any mismatch you found between this brief and API.md, and what you did.
4. The exact commands the owner will type: login, play, submit.
