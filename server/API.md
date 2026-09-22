# ModelPuddle server API

Slice 1 is implemented. Slice 2 endpoints below are **planned** and currently unavailable.

## Configuration and identity

The server reads `PUDDLE_ENV` (`dev` or `prod`), `PUDDLE_ADDR` (default `127.0.0.1:8080`), `PUDDLE_BASE_URL` (origin, no path), `PUDDLE_DATA_DIR` (absolute path), and `PUDDLE_GOOGLE_OAUTH_FILE` (Google Web application client JSON). Production requires HTTPS. The configured Google callback URI must appear in the client file. The server reads this file at startup and never serves it.

Users are keyed by the verified Google `sub`, not email. Browser sessions are HttpOnly, SameSite=Lax cookies, Secure in production, valid for 30 days. CLI tokens are independent of sessions and remain valid until revoked. Session IDs, CLI authorization codes, and CLI tokens are stored as SHA-256 hashes only.

## Website sign-in

`GET /auth/google/start?next=<relative-path>` starts Google OpenID Connect authorization with `openid email profile`, state, S256 PKCE, and nonce. `next` defaults to `/`; it must be a same-origin relative path beginning with `/` and cannot be a network-path reference. The callback is `GET /auth/google/callback`, which verifies the ID token and creates the session, then redirects to `next`. Invalid state, tokens, or unverified email fail with HTTP 400. `POST /signout` requires the `csrf` form field and clears the session. In dev only, `GET /dev/login?as=alice|bob|carol` is available from a loopback client.

## CLI browser connection

The CLI binds a local HTTP listener on `127.0.0.1:<port>`, generates a random URL-safe `state` (16–256 characters) and S256 PKCE verifier/challenge, then opens:

```
GET /cli/connect?port=<1..65535>&state=<base64url>&code_challenge=<S256-base64url>&label=<device-name>
```

The label is required and at most 100 characters. The challenge is the 43-character unpadded base64url encoding of the SHA-256 digest of the verifier. The server signs the browser in if needed, displays the account email and label, and requires a CSRF-protected Connect or Cancel form. Connect issues a one-time, 60-second code bound to the user, challenge, and label, and redirects the browser to:

```
http://127.0.0.1:<port>/callback?code=<code>&state=<state>
```

Cancel redirects to the same local callback with `error=access_denied&state=<state>`. The server constructs this URL from a validated numeric port; callers cannot supply a redirect host. The CLI must compare the returned state with its original state.

`POST /api/cli/token` consumes a code and returns a token once. The body is JSON, max 4 KiB:

```json
{"code":"<code>","code_verifier":"<original-verifier>"}
```

Success is HTTP 200 with `{"token":"pud_<random>","token_type":"Bearer"}` and `Cache-Control: no-store`. An invalid, expired, reused code or wrong verifier returns HTTP 400 `invalid_grant`. An invalid body returns HTTP 400 `invalid_request`; rate limiting returns HTTP 429. Wrong PKCE does not consume the code.

`GET /api/me` requires `Authorization: Bearer pud_...` and returns HTTP 200 `{"id":"<stable-id>","name":"<display-name>","email":"<email>"}`. It updates the token's last-used timestamp. Missing or revoked tokens return HTTP 401 `unauthorized`. API errors have shape `{"error":{"code":"<machine-code>","message":"<human-text>"}}`.

`GET /settings/cli` lists active CLI labels, creation times, and last-use times for the signed-in user. `POST /settings/cli/revoke` requires browser session, `csrf`, and the page's `token_hash` field. It revokes only that user's matching token and redirects back to settings. The page never reveals token plaintext.

The browserless device-code flow is deferred.

## Planned slice 2: submissions

**Planned, not implemented.** `POST /api/runs` will require a CLI Bearer token and `multipart/form-data` with exactly one `challenge_id` text field, one `trace.jsonl` file, and one `final.patch` file. The challenge ID is an immutable published ID. The trace must be UTF-8 JSON Lines in the pinned trace schema; the patch must be UTF-8 unified diff touching `src/` only. Limits: trace 10 MiB, patch 1 MiB, total request 12 MiB. Exceeding a limit will return HTTP 413 `too_large`; malformed input HTTP 400 `invalid_request`; unknown challenge HTTP 404 `challenge_not_found`; missing/invalid Bearer token HTTP 401 `unauthorized`; grading failure HTTP 422 `grading_failed`; internal failure HTTP 500 `server_error`.

The planned success response is HTTP 201:

```json
{
  "run_id": "<id>",
  "public_result": {"passed": true, "passed_tests": 8, "total_tests": 8},
  "hidden_result": {"passed": true, "passed_tests": 4, "total_tests": 4},
  "score": {"tokens_used": 12345, "human_turns": 7},
  "permalink": "https://modelpuddle.com/runs/<id>"
}
```

Hidden-test feedback contains counts only, never test names or assertions. A failed run uses the same response shape; it is private by default. Token counts and model identity are self-reported for local runs. The server will validate and grade the final patch before recording a run. This response and its limits are the contract to build against in slice 2; they may be revised together with the CLI before implementation.
