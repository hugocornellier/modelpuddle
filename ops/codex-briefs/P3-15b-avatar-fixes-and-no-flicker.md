# Brief P3-15b: avatar review fixes, and no unstyled flash

Review of P3-15 in headless Chrome at 1280 and 390 px: the header, the menu (name, Profile, Settings, Sign out), its
position, Connected CLIs in Settings, `aria-current`, the palette, migration 008 on an upgraded copy, and the refusals
(non-image, GIF, 16 px, a 74-byte PNG declaring 60000 x 60000, 3.6 MB) all work; output is a 256 x 256 PNG without EXIF or
GPS; the avatar route headers are right. Fix these:

1. **Phone photos come out rotated.** A JPEG stored sideways with EXIF Orientation 6 (as phones write them) came out
   still sideways. Read the Orientation tag (0x0112) from the JPEG's APP1 Exif segment (small parser, stdlib only,
   both byte orders, tolerate missing or malformed EXIF by treating it as 1) and apply all 8 orientations before the
   crop. Tests: one JPEG per orientation 1 to 8 built from the same asymmetric source, all must come out identical to
   orientation 1; a malformed Exif segment still uploads.
2. **Refused uploads land on a bare text page** at `/settings/avatar` (e.g. `profile picture must be a PNG or JPEG`).
   Re-render the Settings page instead, with the message shown in the Profile picture section in the existing
   `.form-error` style and a proper sentence (`Profile pictures must be PNG or JPEG.`, `... at most 2 MB.`,
   `... between 32 and 4096 pixels on each side.`), keeping the 400/413 status. Same for the rate limit and a missing
   file.

## No unstyled flash (a player saw one frame of raw HTML in Firefox)

Cause: `/static/style.css` is served with no `Cache-Control`, ETag or Last-Modified, so every navigation downloads it
again, and Firefox can paint a script-less page before a pending stylesheet arrives.

3. Inline the stylesheet into every page's `<head>` as one `<style>` element (the embedded `static/style.css` bytes,
   unchanged) and add its hash to the CSP: `style-src 'self' 'sha256-<base64 of the exact bytes>'`, computed once at
   startup. Remove the `<link rel="stylesheet">`. Keep `GET /static/style.css` working (old cached pages may still ask
   for it) but give it `Cache-Control: public, max-age=86400`. No other inline styles and no `style=` attributes; the
   hash allows only that exact block.
4. Preload the two body fonts in `<head>`: `<link rel="preload" href="/static/plex-sans-regular.woff2" as="font"
   type="font/woff2" crossorigin>` and the same for `plex-mono-regular.woff2` (keep `font-display: swap`).

Tests: the CSP header contains the hash of the exact inline block on every page type; the page has no stylesheet link;
changing one byte of the CSS changes the hash (compute from the embedded bytes, not a constant); preload links present;
`/static/style.css` still 200 with the cache header.

Same rules: no commits, never touch the server or `cli/build/puddle`, no new dependencies, no em dashes. Finish with
clean-environment `go vet ./...` and `go test -count=1 ./...` and report changes per file.
