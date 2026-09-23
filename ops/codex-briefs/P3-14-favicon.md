# Brief P3-14: the real favicon

Owner's call (2026-09-23): "make a favicon using the 'P' with the puddle under it" from the logo. The manager made the
assets (from `brand/modelpuddle-logo.svg`: the teal `p` and the ripples under it, centered in a square, transparent):

- `server/static/icon.svg` now holds the new mark (it replaced a leftover placeholder). Do not edit it.
- `server/static/favicon.ico`: 16, 32 and 48 px PNG frames, transparent. Do not edit it.
- `server/static/apple-touch-icon.png`: 180 x 180, opaque on the site background `#12141d`. Do not edit it.

Wire them in, in `server/`:

1. `GET /favicon.ico` serves `static/favicon.ico` as `image/x-icon` (it returns 204 today).
2. `GET /apple-touch-icon.png` serves `static/apple-touch-icon.png` as `image/png` (browsers and iOS request this exact
   root path).
3. The page head links, in this order: `<link rel="icon" href="/favicon.ico" sizes="48x48">`,
   `<link rel="icon" type="image/svg+xml" href="/static/icon.svg">` (already there), and
   `<link rel="apple-touch-icon" href="/apple-touch-icon.png">`.
4. All three icon responses get `Cache-Control: public, max-age=86400` (not immutable: the URLs are not versioned).
   Keep `X-Content-Type-Options: nosniff` and the existing CSP (`img-src 'self'` already allows them).

Tests: each route returns 200 with the right content type and the exact embedded bytes; the head contains the three links
on every page (home, board, run, profile, settings); HEAD and unknown `/static/` names behave as today.

Rules as before: no commits, never touch the server or `cli/build/puddle`, no new dependencies, no inline styles or
scripts, no em dashes. Finish with clean-environment `go vet ./...` and `go test -count=1 ./...` and report changes per
file.
