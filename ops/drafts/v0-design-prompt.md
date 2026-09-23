Design the website for **ModelPuddle** (modelpuddle.com). It is live in early testing with a bare, unstyled UI; I want a real design.

Attached: `modelpuddle-logo.svg` (the logo) and screenshots of our terminal app `puddle` (`tui-play.png`, `tui-home.png`). The website should feel like the TUI's sibling.

## What ModelPuddle is

A competitive puzzle site for people who drive local AI coding models. A player picks a challenge: a small broken repo with a plain-English bug report, like "The settings page keeps re-requesting the user's profile from the server. It should request it once per user." They fix it by chatting with a model running on their own machine (Ollama) through `puddle`. The player never edits code and has no file viewer: they only see code the model chooses to show. When the public tests pass, they submit. Our server replays the patch on a pristine copy of the repo and runs hidden tests in a sandbox. Passing runs are ranked by **tokens used**, then **human turns**, then submission time (ties go to the earliest). Every passing run is public and replayable. Reading how other people steered a small model is the main point of the site; the leaderboard is what makes people want to watch and try.

Think LeetCode's structure (problem list, difficulty, acceptance rate, per-problem leaderboard, First Solve badges), except the "solution" is a conversation instead of code, and the score is how few tokens it took. Code golf for prompting.

## The feeling

- **Computer-y and precise, not a costume.** Terminal DNA shows up as: monospace for all data, a one-line status bar header, glyph markers, thin rules, tabular numbers, commands in copyable blocks, small-caps mono labels. It does NOT show up as: CRT scanlines, green-on-black, glowing text, typewriter animations, blinking cursors, ASCII-art banners, fake macOS window chrome on every card, or everything set in monospace.
- **Dense and scannable** like a good trading terminal or dashboard, with enough room to breathe. Numbers are the heroes.
- **Colourful where colour carries meaning** (pass/fail, difficulty, board, the model's name), quiet everywhere else.
- **Not LeetCode's look:** no orange, no code editor pane, no XP or streak clutter.

## Brand and colour

The logo: "model" in navy, "puddle" plus water ripples in teal, each a subtle vertical gradient (navy `#2d3044` to `#36384d`, teal `#4da5c6` to `#4698b9`). On dark backgrounds the navy "model" disappears, so on dark surfaces use a variant with "model" in `#f4f7fa` and "puddle" in teal (I will supply the SVG), or the compact text mark `≋ modelpuddle` in mono, as the TUI does.

Use these exact values (they come from the TUI) as CSS variables:

| Token | Hex | Use |
|---|---|---|
| navy | #2d3044 | brand, header bar, dark surfaces |
| navy-raised | #36384d | raised or selected rows on dark |
| teal | #4da5c6 | primary accent, links, model names, the `❯` prompt marker |
| teal-deep | #4698b9 | strong or pressed accent |
| green | #48b987 | passed, EASY |
| amber | #e5af58 | MEDIUM, warnings, DEV tag |
| red | #e76e78 | failed, HARD |
| white | #f4f7fa | text on dark |
| ink | #273044 | text on light |
| muted-dark | #aab8c8 | secondary text on dark |
| muted-light | #647184 | secondary text on light |
| border-dark | #526071 | rules on dark |
| border-light | #b9cdd8 | rules on light |
| selected-light | #d9eef5 | selected rows on light |

Dark is the primary look: a deep navy-black page background derived from the navy (around `#12141d` to `#171a26`, never pure black). Also provide a light theme, switched only by `prefers-color-scheme`. WCAG AA contrast in both.

## Typography

- **IBM Plex Mono** for the header and footer bars, IDs, numbers, token counts, model names, commands, tool calls, diffs, table cells, labels and small-caps section headings.
- **IBM Plex Sans** for prose: challenge descriptions, the model's replies, explanations, the privacy page.
- `font-variant-numeric: tabular-nums` on every number. Numbers right-aligned in tables. Always group thousands (6,835).
- Load fonts with `next/font` so they are self-hosted. No font CDN at runtime.

## Signature elements (make these the memorable part)

1. **Status bar header**, like the TUI's top line: a thin navy bar with a breadcrumb on the left (`≋ modelpuddle  /  challenges  /  abc-001`) and the account on the right (`Hugo Cornellier · Sign out`, or a `Sign in with Google` button). Nav: Challenges, Connected CLIs. Reserve a slot for an amber `DEV localhost:8080` tag shown on non-production servers.
2. **Status line footer**, like the TUI's bottom line: small mono `server-graded, self-reported  ·  harness 0.1.0-dev  ·  privacy`.
3. **The TUI glyph vocabulary, used consistently:** `≋` brand mark, `◆` before a model name, `❯` before the human's messages, `☷` list_files, `⌕` search, `▤` read_file, `✎` edit_file, `▶` run_tests, `✓` passed, `✗` failed, `·` as the separator everywhere.
4. **Token depth gauge** on leaderboard rows: a thin bar beside each token count showing that run's total relative to the board (the leader has the shortest bar), in two tones for prompt tokens (in) and completion tokens (out). A quiet water-depth metaphor.
5. **Token ledger on the replay page:** a gutter beside the conversation showing the tokens each model step cost (`in / out`) and the running total, like line numbers in an editor, so a reader sees exactly where the tokens went.
6. **Ripples:** the logo's ripple lines used as a very subtle motif in one or two places only (the First Solve badge, an empty state, a section divider).
7. **Verdict banners** like the TUI's: a full-width green `✓ PASSED · Blind · public 3/3 · hidden 6/6`, or red `✗ FAILED · Blind · public 3/3 · hidden 5/6`.

## Hard constraints (the real site is server-rendered Go templates behind a strict CSP)

Build it in Next.js + Tailwind so I can preview it, but treat it as a static mockup that will be ported to plain HTML templates and one CSS file:

- **No client-side JavaScript at all.** No `"use client"`, no `useState`, no event handlers, and no shadcn components that need JS (Dialog, Tabs, Popover, DropdownMenu, Tooltip, Toast, Command). Our Content Security Policy has no `script-src`.
- Tabs are plain links (`/c/abc-001?board=informed&model=qwen3:8b`) with `aria-current="page"` on the active one. Expand and collapse use native `<details>`/`<summary>`. Actions are plain `<form method="post">` buttons. No hover-only information.
- **No inline `style` attributes** (the CSP forbids them). For the depth gauge, use a fixed set of about 20 width classes so each bar maps to a static CSS class.
- No external images, icon fonts or CDNs. Icons are Unicode glyphs or inline SVG. No stock photos or illustrations.
- Everything written by a model or a player is untrusted plain text shown in `<pre>` or text nodes. Long lines must wrap (`overflow-wrap: anywhere`) and never break the layout. Player names come from Google accounts (any length, any script). Model names can be long, e.g. `hf.co/unsloth/Qwen3-Coder-30B-A3B-Instruct-GGUF:Q4_K_M`.
- All design tokens as CSS variables in `globals.css`, a small set of reusable components, all mock data in one `lib/mock.ts`.
- Semantic HTML: real `<table>` elements for boards, headings in order, visible focus rings. Colour is never the only signal: pass and fail always carry a glyph and a word.
- Mobile first-class at 375px: board tables collapse to rank, player and tokens, with the rest on a second line; no horizontal scrolling.

## Copy rules (these are product rules, keep them exactly)

- Say "tokens used". Never say "efficiency" or "efficient".
- Never say "verified". Token counts and model identity are "self-reported"; the patch is "server-graded". Show a small `self-reported` label next to token counts and model identity on run pages.
- Hidden tests are only ever shown as a count ("hidden 6/6"), never by name.
- **No em dashes anywhere in the UI.** Use periods, commas, colons, or the middle dot `·`.
- Sentence case, short plain sentences. Small-caps mono labels are fine (LEADERBOARD, RUN SUMMARY).
- Keep the headline exactly: "A place to get better at guiding local models."

## Pages

abc-001 and its numbers are real. The other challenges, players (alice, bob, carol, dave) and some numbers are mock data.

### 1. `/` Home

- **Hero:** the headline, one short sub line (for example "Pick a broken repo. Fix it by prompting a model on your own machine. Fewest tokens wins."), a `Sign in with Google` button, and a get-started command block:
  ```
  $ brew install puddle
  $ puddle login
  $ puddle                         # pick a challenge and start prompting
  $ puddle submit --last --blind
  ```
- **How it works**, four compact numbered steps: pick a challenge · prompt a local model (you see code only when the model shows it) · submit when the public tests pass (the server replays your patch and runs hidden tests) · ranked by tokens used, then turns, then time. Every passing run is public.
- **Challenges table, LeetCode style:** status (`✓` if the signed-in player has solved it), ID, title, difficulty (EASY green, MEDIUM amber, HARD red, mono caps), acceptance ("50.0%" with "1 of 2" beneath), best Blind score in tokens, featured model. A retired challenge is greyed with a RETIRED tag (challenges never change; a broken one is frozen and replaced under a new ID).
  - `abc-001` Stop repeated profile requests · EASY · 1 of 2 (50.0%) · 6,835 · qwen3:4b-instruct
  - `abc-002` Pagination skips the last page · EASY · 9 of 14 (64.3%) · 4,210 · qwen3:4b-instruct
  - `abc-003` Search fires twice per keystroke · MEDIUM · 5 of 17 (29.4%) · 11,902 · qwen3:8b
  - `abc-004` Dates drift a day in the picker · MEDIUM · 2 of 11 (18.2%) · 18,344 · qwen3:8b
  - `abc-005` Upload queue drops files under load · HARD · 1 of 9 (11.1%) · 41,077 · qwen3:8b
  - `abc-000` Settings page double fetch · EASY · RETIRED
- **Recent runs:** a short feed of the latest passing runs (player, challenge, tokens, turns, model, board, date).

### 2. `/c/abc-001` Challenge and leaderboard (one of the two most important pages)

Two columns on desktop (brief about 1/3 on the left, board about 2/3 on the right), stacked on mobile.

**Left, the brief:**
- `abc-001` in mono, the title "Stop repeated profile requests", an EASY tag.
- The description in sans: "The settings page keeps re-requesting the user's profile from the server. It should request it once per user."
- A mono key/value facts list, like the TUI's challenge screen:
  - Mode · Agentic: you see code only when the model shows it
  - Featured model · ◆ qwen3:4b-instruct
  - Public tests · 3
  - Hidden tests · server only
  - Patch may touch · src/ only
  - Harness · 0.1.0-dev (pinned to this challenge forever)
  - Acceptance · 1 of 2 submissions passed (50.0%)
- A "Play it" command block: `$ puddle` (then pick abc-001) and `$ puddle submit --last --blind`.
- A small note: "This challenge never changes. If it turns out to be broken, a fixed version ships under a new ID and this board is frozen."

**Right, the board:**
- **Board tabs:** Blind (the default and headline) and Informed, with a one-line explanation under the tabs:
  - Blind: "Prompts used no knowledge of the challenge code or other players' solutions."
  - Informed: "Prompts used knowledge of the challenge code or other players' solutions."
  - Then, muted: "Honor system. Every prompt is public, so anyone can check."
- **Model tabs:** the featured model first, marked "featured", then any other model with passing runs: `qwen3:4b-instruct` (featured), `qwen3:8b`, `gemma3:4b`.
- **Table columns:** Rank · Player (plus a First Solve badge on whoever made the first passing run on this board) · Tokens used (total large, `in / out` small beneath, depth gauge) · Turns · Model + quant · Date (YYYY-MM-DD) · Run (a "View" link to `/r/<id>`).
- **One row per player** (their best run). Under a player who has other runs, a `<details>` summary like "2 more runs" lists them newest first: `tokens (in / out) · turns · date · passed or failed · View`. Failed runs are marked failed in red and never ranked.
- **House baseline row:** a simple one-shot run posted by ModelPuddle, visually distinct (ghosted or dashed, a HOUSE tag, no rank number), not eligible for records.
- **Record history:** a compact timeline in the style of speedrun.com's world-record progression: each record holder in order, with date, tokens and margin (use a real minus sign: −698).
- **Empty state:** "No passing runs for this model yet." plus the command to play.

Mock Blind board, qwen3:4b-instruct:

| Rank | Player | Tokens (in / out) | Turns | Model + quant | Date |
|---|---|---|---|---|---|
| 1 | Hugo Cornellier · FIRST SOLVE | 6,835 (5,948 / 887) | 1 | qwen3:4b-instruct Q4_K_M | 2026-09-23 |
| 2 | alice | 7,204 (6,301 / 903) | 2 | qwen3:4b-instruct Q4_K_M | 2026-09-24 |
| 3 | bob | 8,912 (7,790 / 1,122) | 1 | qwen3:4b-instruct Q8_0 | 2026-09-24 |
| HOUSE | ModelPuddle house run | 9,636 (8,433 / 1,203) | 1 | qwen3:4b-instruct Q4_K_M | 2026-09-22 |
| 4 | carol | 12,410 (10,880 / 1,530) | 3 | qwen3:4b-instruct Q4_K_M | 2026-09-25 |

Hugo's "2 more runs": `7,533 (6,220 / 1,313) · 1 turn · 2026-09-23 · passed` and `94,853 (88,120 / 6,733) · 1 turn · 2026-09-23 · failed`.

Record history: 2026-09-23 Hugo Cornellier 7,533 (First Solve) → 2026-09-23 Hugo Cornellier 6,835 (−698).

Mock Informed board, qwen3:4b-instruct: 1 dave 1,143 (1,020 / 123) 1 turn · 2 alice 1,362 (1,198 / 164) 1 turn. (Informed scores are much lower because those players knew the fix; that is why Blind is the headline board.)

### 3. `/r/cIZyIcjyr3gDOKLKAt_jbWaY` Run page, the replay (the other most important page: this is the product)

**Header:**
- "Run by Hugo Cornellier" plus the First Solve badge.
- Meta line: `abc-001 · Stop repeated profile requests` (links to the board) · `◆ qwen3:4b-instruct Q4_K_M` · `Blind`.
- Verdict banner: `✓ PASSED · Blind · public 3/3 · hidden 6/6`.
- RUN SUMMARY block in mono, like the TUI's results screen: Tokens used 6,835 (5,948 in / 887 out) `self-reported` · Human turns 1 · Rank #1 on Blind, qwen3:4b-instruct · Submitted 2026-09-23 · Harness 0.1.0-dev.

**Conversation**, styled like the TUI transcript, one readable column:
- **Human messages:** `❯ YOU` label, the text in a highlighted block. These are what readers come to study and copy, so they stand out most and are easy to select.
- **Model replies:** `◆ qwen3:4b-instruct` label, prose in sans. Optional reasoning text goes in a collapsed `<details>` ("Thinking · 412 tokens").
- **Tool calls:** compact one-line rows like the TUI (`glyph  tool  path  summary`), each expandable with `<details>` to show arguments and output in a `<pre>`. Show edit_file as a small red/green diff, never as raw JSON.
- **Tests:** a small green or red strip (`✓ 3 passed, 0 failed, 3 total`).
- **Token ledger gutter:** per model step, `in / out` and the running total `Σ`.
- **Final patch** at the bottom: a unified diff with a file header, line numbers, and green and red lines.

Mock transcript (real, lightly shortened):

1. `❯ YOU`: fix this "The settings page keeps re-requesting the user's profile from the server. It should request it once per user."
2. `◆` "I'll help fix the issue where the settings page is re-requesting the user's profile. First, I'll look for files that might contain profile request logic." · `☷ list_files  src  5 files` (App.tsx, SettingsPage.tsx, api.ts, main.tsx, useProfile.ts) · ledger `627 / 63 · Σ 690`
3. `◆` "Let me search for "profile" in the relevant files." · `⌕ search  "profile" in src  10 matches` · ledger `790 / 58 · Σ 1,538`
4. `◆` "The issue is likely in the useProfile hook. Let me examine it." · `▤ read_file  src/useProfile.ts  38 lines` · ledger `1,010 / 112 · Σ 2,660`
5. `◆` "The effect uses `options` as a dependency, but `options` is recreated on every render, so the hook fetches the profile again and again. I'll depend on `userId` instead." · `✎ edit_file  src/useProfile.ts  1 edit` · ledger `1,480 / 516 · Σ 4,656`
6. `◆` "I've changed the dependency array from `[options]` to `[userId]`, so the profile is requested once per user. Let me run the tests." · `▶ run_tests  ✓ 3 passed, 0 failed` · ledger `2,041 / 138 · Σ 6,835`

Final patch:
```diff
--- a/src/useProfile.ts
+++ b/src/useProfile.ts
@@ -32,7 +32,7 @@ export function useProfile(userId: string) {
     return () => {
       cancelled = true;
     };
-  }, [options]);
+  }, [userId]);
 
   return { profile, isLoading, error };
 }
```

Also design the **owner-only failed variant**: a red verdict (`✗ FAILED · Blind · public 3/3 · hidden 5/6`) and a notice: "Only you can see this run. Failed runs are private."

### 4. `/cli/connect` Connect this CLI

A focused handshake card, like approving `gh auth login`: "Connect this CLI to you@example.com?", "Device: studio-mac.local", then "This lets puddle submit runs as you. You can revoke it any time in Connected CLIs." Buttons: Connect (teal, primary) and Cancel (quiet). Also a success state: "Connected. Return to your terminal; you can close this tab."

### 5. `/settings/cli` Connected CLIs

A list: device label, created date, last used, and a Revoke button (red outline). Empty state: "No connected CLIs. Run `puddle login` to connect one."

### 6. `/privacy`

A long-form prose page, about 68 characters per line, same header and footer.

### 7. 404

Mono, short, a link back to the challenges. A tiny ripple is fine here.

## Don'ts

- No hero illustrations, gradient blobs, glassmorphism, AI sparkles, or robot and brain imagery.
- No marketing filler: no testimonials, pricing, logo walls, fake stats or "Get started free".
- No features beyond this brief (no comments, votes, XP, streaks, avatar uploads).
- No em dashes.

## Deliverable

All pages above as routes with one shared layout, dark theme first with the light theme via `prefers-color-scheme`. Build the challenge page (`/c/abc-001`) and the run page (`/r/...`) first; they matter most.
