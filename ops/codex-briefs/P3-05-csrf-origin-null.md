# Brief P3-05: every browser form on production fails with "invalid CSRF token"

The owner clicked **Connect** on https://modelpuddle.com/cli/connect and got
`403 invalid CSRF token`. The owner is blocked on this; keep the change minimal.

## Root cause (reproduced by the reviewer)

`main.go:148` sends `Referrer-Policy: no-referrer` on every page. Under that policy, browsers
send `Origin: null` on form POSTs (Fetch spec, "append a request Origin header": for a
non-GET/HEAD request whose mode is not "cors", policy "no-referrer" serializes the origin as
`null`). `checkCSRF` rejects any `Origin` that is not exactly `PUDDLE_BASE_URL`, so every browser
form fails in production: Connect, Revoke, Sign out. Tests and curl never send `Origin`, so
nothing caught it.

Reproduced on a local dev server with a valid cookie and token (`decision=cancel`):

```
Origin: null                   -> HTTP 403  invalid CSRF token
Origin: http://localhost:8080  -> HTTP 303 http://127.0.0.1:65001/callback?error=access_denied&state=..
```

## Required

1. Change the header to `Referrer-Policy: same-origin`. Same-origin form POSTs then carry the
   real `Origin`, and other sites still receive no referrer. Keep the strict `Origin` check and
   the cookie token exactly as they are; do not start accepting `null`.
2. Add a regression test that behaves like a browser: fetch the connect page, read its
   `Referrer-Policy` header, derive the `Origin` a browser would send for a same-origin POST
   under that policy (`no-referrer` gives `null`; `same-origin` gives the base URL origin), then
   submit the form with that `Origin` plus the cookie and token, and assert it succeeds. It must
   fail against the old header. Also assert that a POST with `Origin: null` is still refused.
3. Nothing else changes.

## Rules

No commits, never touch the server, no new dependencies. Clean-environment evidence:
`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`
`go vet ./...` and `go test ./...`. Show the new test failing with the old header, then passing.

## Report

The diff and the test output.
