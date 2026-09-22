# Brief P3-01: modelpuddle.com server, slice 1: Google sign-in + CLI connection

You are the implementer; a reviewer independently re-runs and inspects everything. Context:
`../PLAN.md` (sections 3 "Environments", 6, 12, 13, 15) and `../ops/SERVER.md` (the production
droplet; secret locations). This brief wins where they differ. Another Codex worker is editing
`../cli/` at the same time: do NOT touch `../cli/` or anything outside `server/`.

## Goal of this slice

The owner signs in with Google on modelpuddle.com, and connects the `puddle` CLI to their account
(browser flow, like Claude Code / GitHub's `gh`). Submissions and the leaderboard are the NEXT
slice; this slice defines their API contract in writing so both sides can build against it.
You do not deploy: the reviewer deploys over SSH after review.

## Hard boundaries

1. Only `server/`. No git writes, no nested `.git`.
2. Go 1.27, module `modelpuddle.com/server`. Dependencies: standard library plus ONLY
   `golang.org/x/oauth2`, `github.com/coreos/go-oidc/v3` (ID-token verification),
   `modernc.org/sqlite` (pure Go, so the Mac can cross-compile `linux/amd64`). Anything else
   needs justification. HTML via `html/template` (no codegen step).
3. Never print, log, or commit a secret. The Google client file is read at runtime from
   `PUDDLE_GOOGLE_OAUTH_FILE` (prod: `/etc/modelpuddle/google-oauth.json`; the owner's local copy:
   `~/.config/modelpuddle/google-oauth.json`). Your sandbox cannot read the owner's copy: use a
   fake provider in tests.
4. Lessons from earlier work, now rules: prove everything in the clean environment
   (`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`);
   fakes must VALIDATE what they receive, not just reply; "confirmed" needs command + output.

## Configuration (environment variables only)

`PUDDLE_ENV` (`dev` | `prod`), `PUDDLE_ADDR` (default `127.0.0.1:8080`), `PUDDLE_BASE_URL`
(`https://modelpuddle.com` or `http://localhost:8080`), `PUDDLE_DATA_DIR` (SQLite + future
traces; prod `/var/lib/modelpuddle`), `PUDDLE_GOOGLE_OAUTH_FILE`. Refuse to start in prod if
any are missing or the base URL is not https.

## Database

SQLite with versioned migration files embedded and applied at start. Tables for this slice:
`users` (id, google_sub UNIQUE, email, name, created_at), `sessions` (hashed id, user, expiry),
`cli_auth_codes` (one-time, 60 s expiry), `cli_tokens` (SHA-256 hash, user, label, created,
last_used, revoked). Users are keyed by Google `sub`, never by email.

## Sign in with Google (OpenID Connect)

- `GET /auth/google/start?next=<path>` then Google, with `state`, PKCE (S256) and `nonce`;
  scopes `openid email profile`.
- `GET /auth/google/callback`: check state, exchange the code, verify the ID token (issuer,
  audience, expiry, nonce, `email_verified`), upsert the user, create a session cookie
  (HttpOnly; Secure in prod; SameSite=Lax), redirect to `next`. `next` must be a same-site
  relative path (no open redirects).
- `POST /signout` (CSRF-protected).
- **Dev-only login shortcut** (`/dev/login?as=alice`) exists ONLY when `PUDDLE_ENV=dev` AND the
  request comes from localhost. In prod it must not exist. Test both.

## Connecting the CLI (loopback flow)

1. The CLI starts a listener on `127.0.0.1:<port>` and opens
   `https://modelpuddle.com/cli/connect?port=<port>&state=<s>&code_challenge=<c>&label=<device>`.
2. Not signed in: go through Google sign-in, then come back.
3. The page shows "Connect this CLI to <email>?" with Connect / Cancel (CSRF-protected form).
4. Connect: create a one-time code (60 s, bound to the user and `code_challenge`), redirect to
   `http://127.0.0.1:<port>/callback?code=<code>&state=<s>`. Only `127.0.0.1` loopback is
   allowed as a redirect target; validate the port.
5. `POST /api/cli/token {code, code_verifier}`: verify PKCE; single-use; issue a random token
   with prefix `pud_`, stored ONLY as a SHA-256 hash; return it once.
6. `GET /api/me` (Bearer token): `{id, name, email}`; updates last_used.
7. `GET /settings/cli`: list connected CLIs (label, created, last used), revoke button.
Device-code flow (no browser) is deferred: note it in API.md.

## Pages

`/` (logo from `../site/placeholder/logo.svg` copied into your static assets, "Sign in with
Google" or "Signed in as …", a line that challenges and the leaderboard are coming),
`/privacy` rendered from `server/content/privacy.md` (write a clearly marked DRAFT placeholder;
the reviewer will supply the real text), `/settings/cli`. Brand colours: navy `#2d3044`,
teal `#4da5c6`. Simple, clean, server-rendered.

Security on every page: escaping by default, a Content-Security-Policy header, no inline
scripts, CSRF tokens on every POST form, constant-time comparisons for secrets, and basic
in-memory rate limiting on `/api/cli/token` and the auth endpoints.

## Deploy artifacts (you write them; the reviewer runs them)

`server/deploy/modelpuddle.service` (systemd; runs as user `modelpuddle`; reads
`/etc/modelpuddle/env`; `ReadWritePaths=/var/lib/modelpuddle`; standard hardening options),
`server/deploy/Caddyfile.example` (`reverse_proxy 127.0.0.1:8080`, keeping the www redirect),
`server/deploy/deploy.sh` (cross-compile `linux/amd64` with `CGO_ENABLED=0`, copy, restart).
Read `../ops/SERVER.md` for the droplet's layout.

## API.md (the contract for the CLI and the next slice)

Write `server/API.md` documenting everything above precisely, PLUS the planned submission API
for slice 2: `POST /api/runs` (Bearer; multipart: `trace.jsonl` + `final.patch` + challenge id),
the response shape (run id, public/hidden result, score, permalink), limits (max sizes), and
errors. Mark slice-2 parts as "planned".

## Tests (clean environment)

`go vet ./...`, `go test ./...`. Must include an end-to-end test against a FAKE OIDC provider
(`httptest`: discovery, JWKS, token endpoint) that VALIDATES the requests it receives (PKCE
verifier, redirect URI, client id): sign in, connect a CLI via the loopback flow with a fake
local listener, call `/api/me` with the token, revoke, and see `/api/me` rejected. Plus: bad
state rejected; reused or expired CLI code rejected; wrong PKCE verifier rejected; open redirect
in `next` rejected; dev login absent in prod; tokens stored only as hashes (inspect the DB).

## Report (every claim with its evidence)

1. File tree; dependencies with exact versions.
2. `go vet` + `go test ./...` in the clean environment (show the e2e test's steps).
3. How to run it locally (`PUDDLE_ENV=dev`), and the exact env file the reviewer should put in
   `/etc/modelpuddle/env` for prod.
4. API.md summary. Anything you are unsure about.
