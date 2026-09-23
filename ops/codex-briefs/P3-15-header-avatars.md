# Brief P3-15: cleaner header, avatar menu, default and custom profile pictures

Owner's calls (2026-09-23), in their words where it matters:

- Header: `≋ modelpuddle / challenge  Challenges  Connected CLIs` is "odd, dont like how it says challenges twice".
- `Hugo Cornellier  Settings  Sign out`: "i want replaced with a circular div/button with the P logo (like whats used
  for the favicon ONLY the P with the puddle) but each user should be assigned a random colour in the default pfp ...
  then they can assign a custom pfp if wanted". "when the circle is clicked a little dropdown with settings, sign out"
  "and an option to go the profile".

The manager made the artwork: `server/static/avatar-mark.svg` is the favicon mark in white, padded so it sits centered
in a circle (the mark is 60% of the diameter). Do not edit it.

## Part A: header

1. Remove the `/ <section>` breadcrumb label from the header on every page. The nav keeps `Challenges`; the link for
   the section you are in gets `aria-current="page"` and an active style (same idea as the board tabs).
2. Signed out: the right side stays as today (sign in).
3. Signed in: the right side is only the avatar button (32 px circle). Clicking it opens a small dropdown under it,
   right-aligned, above the page content, CSS only (the CSP allows no scripts: use `<details class="account-menu">`
   with the avatar in `<summary>`; accessible name `Account menu`). Contents, in order: the player's name as a
   non-link heading line, `Profile` (`/u/<name>`), `Settings` (`/settings`), `Sign out` (the existing CSRF POST form,
   its button styled as a menu item). Clicking the avatar again closes it.
4. `Connected CLIs` leaves the header. The Settings page gets a `Connected CLIs` section linking to `/settings/cli`, and
   that page's back link returns to Settings.
5. Phone (390 px): wordmark, `Challenges` and the avatar fit on one row; the dropdown stays inside the viewport.

## Part B: default avatar

6. Migration 008: `users.avatar_color` INTEGER 0 to 11; every existing user gets a random value (`abs(random()) % 12`).
   New accounts (sign-in, dev login, `admin demo-user create`) get one from crypto/rand. Names can change, the colour
   does not.
7. The palette, as CSS classes `.avatar-c0` to `.avatar-c11` in this order, with a comment listing the hexes (the
   manager validated them: white mark at least 4.3:1 on each, each circle at least 3.1:1 against both page
   backgrounds): `#c93a3a #c2570c #a16207 #5f7d12 #2f8a4c #0f8177 #0e7490 #2f6fd0 #5155d6 #7a4fd6 #9d3fb8 #c0357a`.
8. Default avatar markup: a circle (`border-radius: 50%`) with the colour class and
   `<img src="/static/avatar-mark.svg" alt="">` filling it. Serve `avatar-mark.svg` like `icon.svg` (`image/svg+xml`,
   `max-age=86400`, nosniff). Sizes: 32 px in the header, 96 px beside the name on the profile page. No `style=`.

## Part C: custom picture

9. Settings page, `Profile picture` section: the current avatar at 96 px, a file input (`accept="image/png,image/jpeg"`)
   with `Upload`, and `Use default` when a custom picture is set. `POST /settings/avatar` (multipart) and
   `POST /settings/avatar/remove`, both with the existing CSRF check; success redirects back to Settings with a short
   confirmation; errors are plain sentences.
10. Processing (no new dependencies): cap the body at 2 MB (`http.MaxBytesReader`); `image.DecodeConfig` first and
    accept only PNG and JPEG, 32 to 4096 px per side (this refuses decompression bombs before decoding); decode;
    center-crop to a square; resize to 256 x 256 with area averaging (bilinear when upscaling); encode PNG. Store only
    the re-encoded PNG (never the upload: this drops EXIF such as GPS and any non-image content) in a new table
    `avatars(user_id PRIMARY KEY, png BLOB, sha256, updated_at)`. Rate limit uploads with the existing limiter (10 per
    hour per user).
11. Serve `GET /avatars/<sha256>.png` (content-addressed, so no user id in the URL): `image/png`, nosniff,
    `Cache-Control: public, max-age=31536000, immutable`, 404 for unknown hashes. The header and profile show the
    custom picture when set, otherwise the default.
12. `admin remove-avatar <name> [--yes]` (dry run by default) for moderation. Privacy page: pictures you upload are
    public; we keep only a resized copy, never the original file.

## Tests

Migration: existing users all get a colour in 0..11; new accounts get one. Header: no breadcrumb text, the avatar button,
the menu items and order, sign out still a CSRF POST, `aria-current` on the active link, Connected CLIs reachable from
Settings. Upload: PNG and JPEG accepted; GIF, non-image, over 2 MB, over 4096 px (a tiny file declaring huge
dimensions) and under 32 px refused; output is a 256 x 256 PNG; a JPEG with EXIF comes out without it; CSRF required;
remove works; rate limit. Route: content type, nosniff, immutable, 404. Admin command dry run and `--yes`. No `style=`
attribute anywhere.

## Rules

No commits, never touch the server or `cli/build/puddle`, no new dependencies, no inline styles or scripts, no em
dashes. Finish with clean-environment `go vet ./...` and `go test -count=1 ./...`
(`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`),
report changes per file, and list the checks that need a real browser.
