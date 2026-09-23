# Brief P3-13: model-agnostic boards, one test result, generated usernames, profile pages

Owner's calls (2026-09-23), in their words where it matters:

- The featured model: "every challenge needs to be model agnostic ... remove that and don't hint towards
  that. just remove it entirely".
- Tests: "for user facing purposes ... consolidate public and hidden tests and just show to the user: 'All
  Tests Passed'", and on the run page no ` · public 3/3 · hidden 6/6`. No "public" or "hidden" wording
  anywhere a player reads.
- Names: "when a user signs in with google ... it shouldnt use or show their real name ... automatically
  assign you a random username in this format RandomverbRandomnoun123 where 123 = random numbers like 512,
  9639 ... EVERY user that registers is given a name in this format. the user has the option to CHANGE this
  through either their profile page or a settings panel".
- "profile pages with a github/leetcode style activity chart".

Finish Part A completely (tests green) before starting Part B.

## Part A: model-agnostic boards and one test result

1. Remove the featured model from every page and every piece of copy: the challenge fact, the
   `FEATURED · <model>` tag, the home-page column, titles, tooltips, and API.md prose. Nothing may suggest a
   preferred or default model. Keep the `challenges.featured_model` column and the `featured_model` key in
   challenge.yaml (the challenge format is frozen), but never read it for display or defaults. `admin
   publish` must accept a challenge.yaml without the key.
2. `/c/<id>` defaults to **All models**: one row per player (their best passing run across all models under
   the current sort), with the Model + quant column showing that run's model. The model filter lists `All
   models` first, then each model with a passing run on this board and sort, alphabetically. `?model=<name>`
   filters as today; no `model` parameter means All models. Record history, the `N more runs` history and the
   depth bars follow the selected filter (All models means across models). Board and sort links keep the
   filter, old `?model=` links keep working, and the run page's back link goes to the All models board for the
   run's mode.
3. One user-facing test result. The server suite (`secret/tests/grade`) contains every public test (true for
   abc-001 and abc-002; state this convention in API.md where results are described).
   - Passed: `All tests passed`. Failed: `N of M tests passed`, from the server suite's counts. No counts
     (rejected, invalid test report): `Tests could not run`.
   - A failed run whose public tests all passed adds one plain line: `Passed the included tests, but not the
     full suite.`
   - Run page header: `PASSED · All tests passed`, `FAILED · 5 of 6 tests passed`. Use the same wording
     everywhere a run's result appears (board history rows, run pages, home).
   - Challenge facts: replace the `Public tests` and `Hidden tests` rows with one `Tests` row:
     `3 included; the full suite runs when you submit` (3 = the public count).
   - The words "public" and "hidden" must not appear in any rendered user-facing page (assert it in tests).
     The API keeps `public_result` and `hidden_result` unchanged; the CLI reads them.
4. The Run column's `View` never breaks mid-word (it split as `Vie`/`w` when long hardware names squeezed the
   Fastest table at 1280 px).

## Part B: generated usernames and profile pages

5. **Generated names:** `Verb` + `Noun` + a number from 100 to 9999 (no leading zeros), for example
   `JuggleOtter512`, `DriftComet9639`, `SplashLantern207`. Built-in curated lists of at least 150 verbs and 150
   nouns: 3 to 7 letters, friendly, concrete, and clearly safe alone and in any pairing (no slurs, body parts,
   violence, weapons, drugs, politics, religion, bodily functions; read the lists and the riskiest pairings
   yourself). A few water and weather words suit the site. Use crypto/rand. Names are unique ignoring case:
   retry on collision, and add a case-insensitive unique index.
6. **Google sign-in never stores or shows the Google name.** A new account gets a generated name; later
   sign-ins never change the name. Remove every read and write of the `name` claim, and request only the scopes
   still needed (`openid email` if `profile` was only there for the name). Email and sub stay as today.
7. `admin assign-generated-names [--yes]` (dry run by default, prints `old -> new`) gives every existing user,
   real and demo, a generated name. `admin demo-user create` with no name generates one; an explicit name still
   works under the rules in item 8.
8. **Changing your name:** a signed-in player changes it on a settings page (reuse the existing account or
   Connected CLIs page if there is one, else `/settings`), linked from the signed-in header and from your own
   profile (`Change name`). Rules: 3 to 24 characters; letters, digits, `_` or `-`; starts with a letter;
   unique ignoring case; reserved names refused (admin, administrator, modelpuddle, puddle, root, system,
   support, staff, moderator, demo, anonymous, null, undefined, you, me, settings, login, logout). POST with the
   site's existing CSRF protection; clear error messages; success redirects to the new profile. No rate limit
   for now.
9. **Profile page `/u/<name>`** (case-insensitive lookup, redirect to the stored case, 404 when unknown):
   - Header: the name, the `demo` tag for demo players, `Joined <Mon YYYY>`.
   - Stat tiles in text colors (not the accent): Runs, Passed, Challenges solved, First Solves.
   - **Activity heatmap, GitHub style:** the 53 weeks ending today, in UTC; one cell per day; weeks are columns
     with Sunday on top; month labels above; Mon, Wed, Fri labels at the left; `N runs in the last year` above;
     a `Less [] [] [] [] [] More` legend below. Value = runs submitted that day, any result. Levels: 0, 1, 2 to
     3, 4 to 6, 7 or more. Every cell carries its exact value as a native tooltip (SVG `<title>` or a `title`
     attribute): `3 runs on Wed 23 Sep 2026`, `1 run on ...`, `No runs on ...`.
   - **Color:** one hue (the site's accent) in 4 non-empty steps ordered by lightness; on the dark theme more
     runs means brighter. The lowest non-empty step must clear 2:1 contrast against the page surface, so a
     single run is visible. Zero-run cells use a neutral surface tone with a subtle 1px border, never the hue.
     If the site has a light theme, give it its own steps rather than an automatic flip. Define the steps as CSS
     variables with a comment listing the hex values; the reviewer validates them.
   - **Not color-only:** the tooltips, the `N runs` total, and a `<details>` "Activity by day" list of the days
     with runs (date and count) as the table view.
   - **Rendered server-side** (inline SVG with classes, or a CSS grid). The CSP forbids inline styles and
     scripts: no `style=` attributes and no JS.
   - **Phone:** the heatmap sits in its own horizontal scroll box that opens on the most recent weeks, using
     CSS only (for example `direction: rtl` on the box and `ltr` inside). The page itself never scrolls
     sideways.
   - Below the heatmap: best result per challenge and board (tokens, time, model), then recent runs (date,
     challenge, board, result, tokens, time, link).
10. Every player name on the site (boards, histories, record history, run pages, home) links to `/u/<name>`.
11. Privacy page: we never store or show your Google name; your public name is the generated one or one you
    choose.

## Tests

Unit and handler tests for all of the above, including:

- All models ranking with a player whose best runs are on two models; filter links; old `?model=` links.
- No "featured", "public" or "hidden" in rendered user-facing pages.
- Result wording for passed, failed, failed after all public tests passed, and rejected runs.
- Name generation format, uniqueness under forced collisions, list sizes and character rules.
- Sign-in with a fake OIDC token that carries a name claim: the account gets a generated name, and the claim
  is stored nowhere. A second sign-in keeps the chosen name.
- Rename: every validation rule, CSRF, uniqueness ignoring case, reserved names.
- `assign-generated-names` dry run changes nothing; `--yes` renames everyone; a second run still works.
- Profile: 404, case redirect, the heatmap window and cell count, level boundaries, tooltip text, zero cells,
  week alignment across month and year boundaries, and no `style=` attribute anywhere in the markup.

## Rules

No commits, never touch the server, no new dependencies, no em dashes. Clean-environment `go vet ./...` and
`go test ./...`
(`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`).
Lessons that apply: fakes must validate what they receive (7); curl is not a browser (14), so list the checks
that need a real browser and the reviewer will run them.

## Report

Changes per file, the test output, the deploy steps (migration and admin commands), and the heatmap step hex
values for each theme.
