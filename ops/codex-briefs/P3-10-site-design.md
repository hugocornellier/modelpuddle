# Brief P3-10: implement the new website design on the live server

The owner commissioned a design (a v0 Next.js export with MOCK data), unpacked at
`/private/tmp/claude-501/-Users-hugocornellier/b4e02301-9844-4c51-bb62-201cb4a6bea0/scratchpad/design/`
(read `app/globals.css`, `components/site-shell.tsx`, `app/page.tsx`, `app/c/[id]/page.tsx`,
`app/r/[id]/page.tsx`, `app/cli/connect/page.tsx`, `app/settings/cli/page.tsx`,
`app/privacy/page.tsx`, `app/not-found.tsx`, `lib/mock.ts`). Owner: "you don't have to keep it
all identical, but take the design and implement it with the LIVE website and make it all work:
sign in and log out, real challenges, real data."

**Port it into the existing Go server** (html/template pages in `server/`, CSS in
`server/static/style.css`). Do NOT add Next.js, React, Tailwind, Node or any build step: the
architecture decision is a Go server (PLAN.md). Translate the Tailwind utility classes into
plain, well-named CSS in `style.css` (keep the design's tokens: colors, IBM Plex Sans/Mono, the
status-bar header, tags, badges, verdict boxes, token gauge, dark default with the light
`prefers-color-scheme` variant).

## Hard constraints (keep all of these)

- **Security headers stay.** CSP is `default-src 'none'; style-src 'self'; img-src 'self';
  form-action 'self'; ...`: no inline `<script>`, no `style=""` attributes, no external hosts.
  To use IBM Plex, self-host the woff2 files under `static/` (IBM Plex is OFL: include its
  license file) and add only `font-src 'self'` to the CSP. If you cannot fetch the fonts, fall
  back to system fonts; never load from Google Fonts or a CDN. Width bars use classes (the
  design's `depth-bar-N`), not inline styles.
- **html/template escaping everywhere**; no `template.HTML` for user or model content.
- **No email on any public page.** The Connect page may show the signed-in user their own email
  (as today).
- **Every auth and CLI flow keeps working exactly**: Google sign-in (`/auth/google/start`),
  sign out (POST with CSRF, as today), the CLI Connect page (its hidden fields, CSRF, `decision`
  buttons, and the per-request `form-action` loopback CSP in `cli.go`), `/settings/cli` listing
  and revoking real connected CLIs, `/privacy`. Existing routes and APIs unchanged.
- **Real data only, never mock.** Drop anything the design invents that we do not have (the
  HOUSE run, other challenges, `brew install puddle`, the mock numbers). Keep the design's copy
  only where it is TRUE for us:
  - Privacy page: keep OUR policy text (`content/privacy.md`), styled with the design. (The
    design's text says failed runs are private; ours are public.)
  - "This challenge never changes..." is true (immutable challenges). "Honor system. Every
    prompt is public, so anyone can check." is true. Mode is "Agentic" (no file viewer).
  - Get-started block: only commands that work today (`puddle login`, `puddle`,
    `puddle submit --last --blind`); no install command until there is a release.

## Pages (design file, real data)

1. **Shell** (`site-shell.tsx`): status-bar header `≋ modelpuddle / <crumb>`, nav Challenges and
   Connected CLIs (the latter only when signed in). Right side: signed in shows `<name> · Sign
   out` (the sign-out is the existing POST form, styled as a link/button); signed out shows
   `Sign in` to `/auth/google/start`. Footer: `server-graded, self-reported` and privacy link.
2. **Home** (`app/page.tsx`): hero with Sign in with Google (signed out) or a signed-in line;
   Get started block; How it works (4 steps, true copy); Challenges table from the DB: status,
   ID, title, difficulty tag (from `challenges.difficulty`), acceptance (% and `N of M`), Best
   Blind (grouped, or `·`), featured model.
3. **Challenge** `/c/<id>` (`app/c/[id]/page.tsx`): left column with id, title, difficulty,
   description, Challenge facts (mode Agentic, featured model, public test count if the server
   knows it (otherwise omit), hidden tests `server only`, patch scope from the challenge's
   allowed paths if stored (otherwise omit), harness version from `challenges.harness_version`,
   acceptance), Play it block, the immutability note. Right column: Blind/Informed tabs with
   their explanations, model tags (real models on that board; featured first, selected one
   highlighted; they are the existing `?board=&model=` links), the leaderboard in the design's
   row style (rank, player, First Solve badge, tokens big with in/out below, token gauge
   relative to the largest total shown, turns, model + quant, date, View) and the P3-09 history
   rows (`N more runs`, failed in red) in the design's style. **Record history**: every time
   the best score on this board and model improved, oldest first (date, player, tokens, First
   solve on the first, and the improvement as `(-N)`), computed from real passing runs. Keep
   the phone behavior from P3-09b (only the table scrolls sideways).
4. **Run** `/r/<id>` (`app/r/[id]/page.tsx`): back link to the challenge, `Run by <name>` with
   First Solve when true, meta line (challenge, model + quant, mode, run id), verdict box
   (pass or fail with public/hidden counts), Run summary (tokens with in/out and
   `self-reported`, human turns, rank on its board and model if passing, submitted date and
   harness version), Conversation from the real trace in the design's layout (`❯ YOU` blocks;
   model blocks with text, tool calls as collapsed `<details>` showing tool, path and a short
   summary with output inside, the test result line; a per-model-turn ledger in the side
   column: that response's prompt/completion tokens and the running total), Final patch.
5. **Connect** (`app/cli/connect/page.tsx`) and **Connected CLIs** (`app/settings/cli/page.tsx`):
   the design's layout around the EXISTING forms and data (real device label, email, created and
   last-used dates, working Revoke).
6. **404** (`app/not-found.tsx`) for unknown challenges, runs and paths.

## Tests and proof

All existing tests must still pass; update copy assertions where wording changed, but keep every
behavioral assertion (board separation, First Solve per board, history, relabelling, CSRF,
escaping, no email, CSP). Add tests: signed-in header shows name and a working sign-out form,
signed-out header shows Sign in; home lists the real challenge with its difficulty; record
history computes improvements correctly; run page ledger totals match the trace; model and user
text is escaped on every page; CSP has no inline script/style and only adds `font-src 'self'`.
The reviewer will check every page in a real browser at desktop and phone width and run the real
CLI login through the Connect page.

## Rules

No commits, never touch the server, no new Go dependencies, no em dashes anywhere. Clean-
environment `go vet ./...` and `go test ./...`
(`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`).
Work fast but completely: the owner wants this live today.

## Report

Changes per file, test output, and anything from the design you left out and why.
