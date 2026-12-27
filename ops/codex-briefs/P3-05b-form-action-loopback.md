# Brief P3-05b: Connect's redirect to the CLI is blocked by CSP form-action

P3-05 is correct: the reviewer drove a REAL headless Chrome 153 through the real `puddle login`
against a dev server built from your change. Chrome now sends `Origin: http://localhost:8080`,
the CSRF check passes and the server issues the code (two rows appeared in `cli_auth_codes`).
But the browser never reaches the CLI. Chrome console:

```
Sending form data to 'http://localhost:8080/cli/connect' violates the following Content Security
Policy directive: "form-action 'self'". The request has been blocked.
load failed: net::ERR_ABORTED
```

Chrome enforces `form-action` on the redirect that follows a form submission (and reports the
pre-redirect URL). Connect and Cancel both answer with a 303 to
`http://127.0.0.1:<port>/callback?...`, which `form-action 'self'` forbids, so the CLI waits
forever. Before P3-05 this was hidden behind the CSRF failure.

## Required

1. On the `GET /cli/connect` response that renders the form (and only there), send a CSP whose
   `form-action` is `'self' http://127.0.0.1:<port>`, using the same validated numeric port the
   page already embeds. Every other directive stays exactly as today. All other pages keep
   `form-action 'self'`.
2. Tests: the connect page's CSP allows exactly that loopback origin and port in `form-action`
   and is otherwise identical to the global policy; another page (e.g. `/settings/cli`) still has
   `form-action 'self'`; an invalid connect request (bad port) never gets a loopback source.
3. Nothing else changes.

## Rules

No commits, never touch the server, no new dependencies. Clean-environment `go vet ./...` and
`go test ./...` (`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`).

## Report

The diff and the test output.
