# Account package and CLI wiring

This package implements the browser login flow, macOS Keychain storage, identity lookup, and run submission using the standard library. It does not edit `main.go` or the TUI. Import it as `modelpuddle.com/puddle/internal/account`.

## Exact calls for `cmd/puddle/main.go`

Parse `--server <url>` for `login`, `logout`, `whoami`, `submit`, and `play`. Then resolve it once:

```go
server, err := account.ResolveServer(serverFlag) // flag, PUDDLE_SERVER, https://modelpuddle.com
if err != nil { return err }
if banner := account.ServerBanner(server); banner != "" { fmt.Println(banner) }
```

For plain `play`, print that banner before the game. For TUI `play`, pass `server` to the TUI options and render the banner as a header tag. Login prints its own banner, so skip the separate banner call for that command.

```go
// puddle login [--server <url>]
_, err = account.Login(ctx, account.LoginOptions{Server: server})

// puddle whoami [--server <url>]
id, err := account.WhoAmI(ctx, server)
if err == nil { fmt.Printf("Signed in to %s as %s (%s)\n", server, id.Name, id.Email) }

// puddle logout [--server <url>]
err = account.Logout(server) // prints the revocation hint

// puddle submit [--server <url>] [--last | <run-id>] (--blind | --informed)
runDir, err := account.SelectRun(home, runID, last)
if err != nil { return err }
if err := trace.CheckSubmission(runDir); err != nil { return err }
v, err := account.Submit(ctx, server, runDir, account.ModeBlind) // or account.ModeInformed
if err != nil { return err }
fmt.Println(account.FormatVerdict(v))
```

`home` is the same `$PUDDLE_HOME` resolution already used by `play`. Reject `submit` when neither `--last` nor a run ID is given, and require exactly one mode flag. `Submit` sends a multipart `mode` field with `blind` or `informed`; the final verdict includes the server's `mode`. A queued submission polls until `passed`, `failed`, or `rejected`, or until `ctx` ends. For `rejected`, `Submit` returns both the verdict and an error with the server's code. `ErrNotSignedIn`, `ErrRevoked`, and `ErrCancelled` are available for tailored command messages. Only aggregate hidden-test counts are exposed. `Verdict.Score` comes from the local `run.end` trace; the grading API does not return score fields.

## Exact calls for the TUI

Pass `server` through the TUI options. Fetch `account.WhoAmI(ctx, server)` when loading the header and cache the returned `Identity` for the session. Show `id.Name` beside the model badge, or `not signed in · run puddle login` when `errors.Is(err, account.ErrNotSignedIn)` or `errors.Is(err, account.ErrRevoked)`. Use `account.ServerBanner(server)` as a visible header tag for nonproduction servers.

On the results screen, `s` asks for Blind (`b`) or Informed (`i`); Esc cancels. The choice starts a background call to `account.Submit(ctx, server, agent.RunDir, mode)`. Render `account.FormatVerdict(v)` after it completes, including the mode, pass/fail banner, hidden counts, score, and permalink. Keep the UI responsive while polling. If unsigned, show `Run puddle login to submit`.

## Owner commands after wiring

```sh
puddle login
puddle play ../challenges/abc-001 --model qwen3:4b-instruct
puddle submit --last --blind
```

For a development server, append `--server http://localhost:8080` to each command, or set `PUDDLE_SERVER=http://localhost:8080`. The package uses `/usr/bin/security` on macOS, with generic password service `modelpuddle` and account equal to the server origin. On Linux, the production keychain returns `keychain support on Linux coming later`; tests inject an in-memory implementation through `Client` or `LoginOptions`.

## Contract note

The brief asks the CLI to print a score from the server verdict. `server/API.md` defines no score fields in `GET /api/runs/<id>`. The package reads the self-reported token and turn totals from the local trace and combines them with the server's public and hidden test counts. The API also returns `202 queued`, so the package polls `GET /api/runs/<id>` before presenting a final verdict.
