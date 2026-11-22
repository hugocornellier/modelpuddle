# ModelPuddle server API

Sign-in, CLI connection, challenge publishing, submissions, grading, and public leaderboards are implemented. The browserless device-code flow remains deferred. The one binary has separate `serve` and `grader` roles; the web role has no Docker access.

## Configuration and identity

All roles read `PUDDLE_ENV` (`dev` or `prod`), `PUDDLE_ADDR` (default `127.0.0.1:8080`), `PUDDLE_BASE_URL` (origin, no path), `PUDDLE_DATA_DIR` (absolute path), and `PUDDLE_GOOGLE_OAUTH_FILE` (Google Web application client JSON path). Production requires HTTPS. Only `serve` opens the Google client file at startup; its configured callback URI must match the base URL. The file is never served.

Users are keyed by the verified Google `sub`, not email. New users receive a random, case-insensitively unique username made from a verb, noun, and number. Google names are not requested, read, or stored, and later sign-ins preserve the ModelPuddle username. Browser sessions are HttpOnly, SameSite=Lax cookies, Secure in production, valid for 30 days. CLI tokens are independent of sessions and remain valid until revoked. Session IDs, CLI authorization codes, and CLI tokens are stored as SHA-256 hashes only.

Authentication and token exchange are rate limited in memory. In production, when the TCP peer is loopback Caddy, the limiter uses the last valid client IP in `X-Forwarded-For`; it ignores that header from non-loopback peers.

## Website sign-in

`GET /auth/google/start?next=<relative-path>` starts Google OpenID Connect authorization with `openid email`, state, S256 PKCE, and nonce. `next` defaults to `/`; it must be a same-origin relative path beginning with `/` and cannot be a network-path reference. The callback is `GET /auth/google/callback`, which verifies the ID token and creates the session, then redirects to `next`. Invalid state, tokens, or unverified email fail with HTTP 400. `POST /signout` requires the `csrf` form field and clears the session. In dev only, `GET /dev/login?as=alice|bob|carol` is available from a loopback client.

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

## CLI installation and release downloads

`GET /install.sh` serves the embedded POSIX shell installer as `text/plain; charset=utf-8` with `Cache-Control: no-cache`. Players run `curl -fsSL https://modelpuddle.com/install.sh | sh`. It supports macOS and Linux on arm64 and amd64, validates the release archive's size and SHA-256, installs into `${PUDDLE_INSTALL_DIR:-$HOME/.local/bin}`, and adds that directory to the appropriate shell profile only if it is absent from `PATH`. `PUDDLE_BASE_URL` overrides the download origin for tests.

Releases are read from `$PUDDLE_DATA_DIR/releases/` without a web server redeploy. `GET /download/latest.json` returns `application/json`; `GET /download/latest-<darwin|linux>-<arm64|amd64>.txt` returns `text/plain`. Both use `Cache-Control: no-cache`. `GET /download/<MAJOR.MINOR.PATCH>/puddle-<os>-<arch>.gz` returns `application/gzip` with `Cache-Control: public, max-age=31536000, immutable`. Unknown or unpublished files, invalid names, encoded paths, and symlinks return a plain HTTP 404. `ops/release.sh <version>` verifies local manifests and publishes a newer version to the droplet; the manager runs it separately from server deployment.

## Publishing challenges

Run the administrative command `modelpuddle-server admin publish <challenge-dir>` as `modelpuddle-grader`. It copies the release into `$PUDDLE_DATA_DIR/challenges/<id>/`, including `secret/`, builds the grading image, and writes a public bundle into `$PUDDLE_DATA_DIR/bundles/`. Generated `repo/node_modules` and `.git` directories are omitted; macOS `._*` and `.DS_Store` files cause publication to fail with their names listed. The content hash covers all copied source files. Publishing the same ID with different content fails; publishing identical content is a no-op. Challenges have a `kind`: `webdev` (the default: a Node app whose tests Vitest runs; needs a pinned `node_version` and `repo/package.json` with its lockfile) or `decompile` (a PowerPC machine image under `runner/` with `image.bin`, `image.json`, `config.json` and `puddle_report.py`, graded by the challenge's own `scripts/run-tests.sh` in an image built `FROM modelpuddle-decompile-base:1` (Python 3, Unicorn and g++, built on the droplet from `deploy/decompile-base.Dockerfile` outside the grader's sandbox, which has no network; `ops/publish-decompile-001.sh` builds it); no `node_version`). The current challenge format supports `allowed_paths: [src/]`, `harness_version`, and an optional `context_window` (the model's context window in tokens, 0 to 1,048,576; absent or 0 means the harness default of 16,384) in `challenge.yaml`. The legacy model key is optional and ignored by the website.

`GET /api/challenges` returns HTTP 200, `Content-Type: application/json`, and `Cache-Control: no-cache`. It lists published challenges in ID order. Without a `kinds` query it lists only `webdev` challenges, which is all that CLIs before 0.3.5 can play; `?kinds=webdev,decompile` or `?kinds=all` lists the others too, each with its `kind` (a `decompile` entry has an empty `node_version`):

```json
{"challenges":[{"id":"abc-001","title":"...","difficulty":"easy","node_version":"22.20.0","bundle":"/download/challenges/abc-001-<first 16 hex of sha256>.tar.gz","sha256":"<64 lowercase hex>","size":12345,"context_window":16384,"kind":"webdev","tags":["lang-typescript","domain-web","task-bugfix"]}]}
```

`tags` contains tag IDs in the fixed Go vocabulary order (Language, Domain, Task), or `[]` when untagged. CLI 0.3.6 accepts this extra key: `cli/internal/challenge/store.go` decodes the catalog with `json.Unmarshal` into `[]Remote`, which ignores unknown fields; `validateRemote` checks only known fields.

The SHA-256 and size describe the exact compressed bundle bytes. `context_window` is the window the challenge runs with, in tokens (the harness default when the challenge sets none); the challenge page shows it as the "Context window" fact. `GET /download/challenges/<id>-<first 16 hex>.tar.gz` returns those bytes with `Content-Type: application/gzip` and `Cache-Control: public, max-age=31536000, immutable`. Invalid names, encoded paths, unknown challenges, unavailable bundles, and symlinks return a plain 404. If a published challenge has not been backfilled with bundle metadata, the list returns HTTP 503 `bundles_unavailable` until the admin builds bundles.

The deterministic archive contains only `challenge.yaml`, `description.md`, `repo/` without `node_modules/`, `.git/`, or `dist/`, `tests/public/`, the required regular file `scripts/run-tests.sh`, and for a `decompile` challenge `runner/`. It omits maintainer notes such as `README.md`, other top-level files, and every other script. It never contains `secret/`, grade-test paths declared by `grade_tests`, symlinks, or special files. Entries are sorted with mode 0755 for directories and `scripts/run-tests.sh`, mode 0644 for other files, and normalized owners and timestamps. These archive modes do not depend on the published files' modes. `admin build-bundles [--yes]` verifies the content hash and builds bundles for all existing published challenges. Without `--yes`, it prints the expected bundle hashes and sizes without changing files or rows; `--yes` stores them and updates the challenge metadata. Run the dry run and apply through `/usr/local/lib/modelpuddle/admin.sh grader build-bundles` after deploying this server version.

## Submitting runs

`POST /api/runs` requires `Authorization: Bearer pud_...` and `multipart/form-data` with exactly one of each field:

| Field | Type | Limit |
|---|---|---:|
| `challenge_id` | Text, immutable published ID | 64 bytes |
| `trace.jsonl` | UTF-8 JSON Lines file | 5 MiB |
| `final.patch` | UTF-8 unified diff file | 256 KiB |
| `mode` | Optional text: `blind` or `informed` | 65 bytes |

The entire request is limited to 6 MiB. Each field may appear at most once. Missing `mode` defaults to `informed` for older clients; any other value or a repeated `mode` returns HTTP 400 `invalid_request` and creates no run. Blind means the player's prompts used no knowledge of the challenge code or other players' solutions. Informed means they did; copying and improving a solution is allowed. The player declares the mode on every submission, including retries. This is an honor system, and an admin can correct the label later. The first trace event must be `{"event":"schema","version":1}`. The second must be `run.start` with the same `challenge_id` and with `harness_version` and `model_identity.name`. The final event must be `run.end` with `reason:"done"`, nonnegative `totals.prompt_tokens`, `totals.completion_tokens`, `totals.total_tokens`, `totals.human_turns`, and `final_patch_sha256` equal to the lowercase SHA-256 hex digest of the exact uploaded patch bytes. Prompt plus completion tokens must equal total tokens. Model quantization and digest come from `model_identity.quantization_level` and `model_identity.digest`.

The patch must touch only `src/` paths, use `a/` and `b/` unified-diff headers, and may not use absolute paths, `..`, symlinks, mode changes, or binary hunks. Validation happens before queueing. Scores and model identity are stored as **self-reported** values. `run.start.hardware`, when present, is an object with `chip` and `memory_gb`; the server stores a capped display string. `run.start.model_identity.total_params` and `active_params`, when present, are the model's parameter counts as the CLI measured them from the Ollama tensor shapes (vision tensors excluded, expert tensors scaled by experts used over experts available); `null` means unknown, and anything else must be a positive integer with `active_params` no larger than `total_params`. The server stores them and derives the run's nominal compute, `compute_flops = 2 × active_params × total_tokens`: the forward-pass FLOPs of the run counted as if nothing were cached, so it is the same on any hardware. When a trace carries no counts, the server fills them from its table of known models (`server/model_params.json`, generated with `puddle models params`) by digest, then by name; `admin backfill-compute [--yes]` does the same for stored runs. `run.start.model_identity.size_bytes`, when a positive integer, is stored as `runs.model_bytes`: the exact download bytes reported by Ollama `/api/tags` for that digest, including the vision projector and excluding the context (KV) cache. Missing, null, zero, or malformed sizes fall back to the same known-model table by digest, then name; an unknown model stays null. `admin backfill-model-size [--yes]` fills only NULL sizes in stored runs from their trace identity, then the table. Extra identity keys are accepted, so a CLI that sends `size_bytes` is compatible with the older server. `run.start.think`, when present, is a boolean saying whether the run used the model's thinking (the player's choice per run, on by default when the model supports it); it is stored and shown as a `thinking` tag on board rows and on the run page. Each `llm.response` may report `thinking_tokens`; the run page shows them per reply and in total. Each counted `llm.response` may report `prompt_eval_duration_ms` and `eval_duration_ms`. When both are present for every counted response, the server sums them as measured inference time, excluding load, typing, and tool time. If `run.end.totals.inference_ms` is present, it must equal that sum. Older traces use the sum of `llm.response.latency_ms` as a wall-clock estimate when available. The estimate includes model load.

Successful validation returns HTTP 202:

```json
{"run_id":"<id>","status":"queued","mode":"blind","permalink":"https://modelpuddle.com/r/<id>"}
```

The web role stores the run durably and leaves it `queued`. A separate `modelpuddle-server grader` process atomically claims one queued row at a time, revalidates its patch and published challenge hash, derives the image tag from the challenge ID and content hash, then grades. A mismatched stored image column rejects the job; that column is never passed to Docker. A fresh Docker container uses `--pull never`, no network, a non-root user, CPU/memory/PID/time limits, and only a read-only input mount. It runs the included and server suites in separate Vitest invocations, copying each set directly into `tests/` and counting results by invocation. The server suite contains every included test; this is a challenge publication convention for abc-001 and abc-002. Status becomes `passed` only if every included and server test passes; otherwise `failed`. Infrastructure errors or a patch that fails to apply produce `rejected` with an error code. On internal grading errors, the grader writes the first 200 lines of each Vitest invocation's output, cut to 500 bytes per line, to a mode-0600 `grader-output-*.txt` file in the run directory for the admin. Docker unavailability produces `docker_unavailable`, not a server crash. The API reports an in-progress `grading` database row as `queued` until it finishes.

`GET /api/runs/<id>` requires the submitting user's Bearer token. It returns HTTP 200 while queued and after grading:

```json
{
  "run_id":"<id>",
  "status":"failed",
  "mode":"blind",
  "inference_ms":12400,
  "inference_source":"measured",
  "permalink":"https://modelpuddle.com/r/<id>",
  "public_result":{"passed":3,"total":3},
  "hidden_result":{"passed":5,"total":6}
}
```

Results are absent while queued. `inference_ms` and `inference_source` are present on every response and are `null` when no time is available. `model_bytes` is present on every response as an integer byte count, or `null` when unknown. `total_params`, `active_params` and `compute_flops` are present on every response and are `null` when the model's parameter count is unknown. The source is `measured` or `wall`. A rejected run also has `"error":{"code":"<machine-code>"}`. Hidden-test feedback includes counts only; no hidden test name, assertion, or log is returned. Unknown or other users' run IDs return HTTP 404 `run_not_found`.

Submission errors use the same `{"error":{"code","message"}}` shape as slice 1: HTTP 401 `unauthorized`, 400 `invalid_request` / `invalid_trace` / `invalid_patch`, 404 `challenge_not_found`, 413 `too_large`, and 500 `server_error`. Invalid submissions do not create a run.

## Public pages

`GET /` lists published challenges with acceptance rate over all submitted runs, the fastest measured Blind inference time, the least Blind nominal compute, and the best passing Blind token score, in that order. Missing values show `·`. `GET /c/<id>` defaults to the Blind board and the Fastest category. `?board=blind|informed&model=<name>&sort=time|compute|tokens&size=4|8|16|24|32` selects a board, model, and category; All models and `sort=time` are defaults. The categories are offered in the order Fastest, Least compute, Fewest tokens. Model size is a cumulative filter that combines with every board, category, and model tag. A selected `size` includes only runs with known `model_bytes <= size × 1,000,000,000`, before choosing each player's best run. Absent, empty, and invalid `size` values select Any size without error; unknown sizes appear only there. Size tabs are Any size, ≤ 4 GB, ≤ 8 GB, ≤ 16 GB, ≤ 24 GB, ≤ 32 GB. Board, ranking, size, and model tab links preserve the other selections. Model tags include only models with a passing run eligible for the current board, ranking, and size class. Both boards have a short explanation. Fastest ranks only passing runs with measured inference time; each player's fastest run ranks by inference time, tokens, then submission time. Fastest shows hardware because speed depends on the machine. Least compute ranks only passing runs with a known parameter count; each player's leanest run ranks by `compute_flops`, tokens, human turns, then submission time, shown in TFLOP (one decimal under 10) with the token total and active parameter count beneath. Fewest tokens ranks each player's best passing run by total tokens, human turns, then submission time. The board shows exactly one ranked row per player and no other run rows. A player with no passing run has no ranked row. Each profile lists the player's recent runs, including their other attempts. The board labels the `human_turns` score as `Prompts` and labels token splits as tokens in and tokens out. The board shows the model before the player, with the quantization in its own Quant column after the token score and a Size column immediately after Quant. Sizes use decimal GB with one decimal (2,497,293,803 bytes is `2.5 GB`); unknown sizes show `·`. Each model has a colour dot, assigned per challenge in order of first submission (the model filter tags carry the same dots); the palette has 12 colours. There is no First Solve badge. Record history lists every improvement in the selected category for the selected board, model, and size filters, oldest first. Player-facing results use the full server suite: `All tests passed`, `N of M tests passed`, or `Tests could not run`. A failed run that passed all included tests also says `Passed the included tests, but not the full suite.` The API retains separate `public_result` and `hidden_result` fields for the CLI. `GET /r/<id>` shows the run's declared mode, conversation, tool results, tests, patch, inference time, hardware, nominal compute with the parameter count (or that it was not recorded), model size with quantization (or `·` when unknown), its rank in each category, and a per-response token and inference ledger when available. Measured time is shown as `12.4 s` or `1 m 05 s`; wall estimates have a leading `~` and a tooltip explaining that they include model load. Passed and failed run pages are public; queued, grading, and rejected run pages are visible only to their owner signed in through the browser. Public pages show account display names, never account email addresses.

`modelpuddle-server admin backfill-compute [--yes]` fills missing parameter counts from stored traces, then the known-model table by digest and name. `modelpuddle-server admin backfill-model-size [--yes]` follows the same pattern for model size and fills only NULL `model_bytes`, never overwriting a recorded size. Both commands list each proposed change and unknown model, write nothing by default, and apply changes in one transaction with `--yes`. On the droplet, use `sudo /usr/local/lib/modelpuddle/admin.sh web backfill-model-size` and append `--yes` after reviewing the dry run. Migration 014 adds the nullable size column; backfill is separate from migration.

`modelpuddle-server admin backfill-inference [--yes]` reads stored traces and calculates inference time, source, and hardware for existing rows with no inference time. The default is a dry run. `--yes` writes the results. On the droplet, invoke it through `sudo /usr/local/lib/modelpuddle/admin.sh web backfill-inference` and append `--yes` after reviewing the dry run.

`modelpuddle-server admin set-run-mode <run-id> blind|informed [--yes]` prints the run details and proposed mode change. Without `--yes`, it changes nothing. With `--yes`, it changes the mode in one database transaction and refuses a run currently in `grading`. On the droplet, use `sudo /usr/local/lib/modelpuddle/admin.sh web set-run-mode <run-id> blind` for a dry run and append `--yes` to apply it. Existing runs migrated to this schema are `informed`.

## Challenge tags

`admin set-tags <challenge-id> <tag-id>... [--yes]` replaces the complete tag set in one transaction. Without `--yes`, it prints the current and proposed sets and writes nothing. `admin set-tags <challenge-id> --clear [--yes]` empties the set. Unknown challenge IDs and tag IDs are refused, with the unknown ID in the error. `admin tags [<challenge-id>]` lists tags in vocabulary order for all challenges or the specified one, including untagged challenges as `[]`.

Tags live only in the `challenge_tags` database table (migration 015), never in `challenge.yaml` or published files. They do not affect publishing, grading, bundles, or the content hash; republishing identical content preserves them. The vocabulary is the `challengeTagVocabulary` slice in `server/challenge_tags.go`; adding a tag takes one entry. Several tags from each group are allowed.

`GET /?tag=<tag-id>` filters the challenge list by one tag. Absent, empty, or unknown values select All with HTTP 200. The filter chips show All plus tags used by published challenges, in vocabulary order, and mark the selection. Card chips and the chips beside the difficulty badge on `/c/<id>` link to the filtered list. A known but unused tag gives a short empty message.

## Renaming a challenge

Challenge IDs are `<type>-<number>`: `webdev-001`, `decompile-001`; lowercase, three digits, a number never reused within a type. `modelpuddle-server admin rename-challenge <old-id> <new-id> [--yes]` gives a published challenge a new ID with its content, grading image, bundle and runs intact: the published copy is staged with the `id:` line of `challenge.yaml` rewritten (so the content hash changes), the image is tagged under the new name, the bundle is rebuilt, and one transaction inserts the new challenge row, moves the runs, deletes the old row and records the old ID in `challenge_aliases`; the self-test copy under `import/` follows. Without `--yes` it prints the plan. `GET /c/<old-id>` then redirects (301) to the new ID, query included. Run it as the grader (`sudo /usr/local/lib/modelpuddle/admin.sh grader rename-challenge abc-001 webdev-001`, then `--yes`), because it tags the Docker image. Run traces keep the challenge ID they were submitted under.

## Deleting a run

`modelpuddle-server admin delete-run <run-id> [--yes]` is a local administrative command, not an HTTP endpoint. It accepts only a 24-character URL-safe run ID. It prints the run ID, challenge, player display name, status, total tokens, model, and UTC submission time; it does not print the player's email or any token. Without `--yes`, it reports the planned deletion and makes no change. With `--yes`, it refuses a `grading` run, deletes the database row in a transaction, then removes `$PUDDLE_DATA_DIR/runs/<run-id>/` after checking that neither `runs/` nor the run directory is a symlink. If the row was already removed but its directory remains, `--yes` cleans up the directory. If both are absent, it exits nonzero. Removing a passing run immediately updates its board, which is computed from remaining rows.

On the droplet, use `sudo /usr/local/lib/modelpuddle/admin.sh web delete-run <run-id>` for a dry run and append `--yes` to delete. The wrapper also accepts `grader` instead of `web`; it runs the same admin command with the installed `modelpuddle-grader.service` sandbox. Both `admin.sh` and `grader-selftest.sh` read the installed unit's `[Service]` properties through `unit-run.sh`, so commands run with the same user, group, filesystem, and network restrictions as the selected service.

## Demo players (temporary)

`admin demo-user create [<display-name>]` creates a synthetic account marked `demo`, with a `demo:` Google subject and an email under `.invalid`. Omitting the name generates one. An explicit name follows the same 3 to 24 character, case-insensitively unique username rules as the settings form. It prints the user ID and name. `admin demo-list` prints each demo player and their passed, failed, and total run counts.

`admin demo-submit <demo-display-name> blind|informed <run-dir>` imports `trace.jsonl` and `final.patch` from a directory below `$PUDDLE_DATA_DIR/import/`. It refuses real users, invalid modes, oversized files, and invalid submissions. It derives the challenge ID from the trace's `run.start`, then uses the same validation and durable `storeRun` path as `POST /api/runs`. It prints the queued run ID and permalink. The normal grader grades the queued run. The account is synthetic; the trace, patch, and grading result are real. Demo names are tagged on board rows, run histories, record histories, and run pages. A demo player's winning Best Blind score on the home page is tagged too.

`admin demo-purge [--yes]` lists every demo user and run. Without `--yes` it changes nothing. With `--yes` it refuses a grading demo run, deletes all demo run rows and demo users plus their sessions, CLI authorization codes, and CLI tokens in one transaction, then removes their run directories through the same symlink-safe directory checks as `delete-run`. Real users and their runs remain. Run this before launch. On the droplet, invoke these commands through `sudo /usr/local/lib/modelpuddle/admin.sh web ...`.


## Usernames and profiles

`GET /u/<name>` is a public profile. Lookup ignores case and redirects to the stored spelling. It shows the name and demo tag where applicable, join month, run and solve totals, best passing token result per challenge and board, and a full newest-first list of visible runs. Its activity chart has 53 UTC week columns ending with the current week; Sunday is the top cell. The chart counts every submitted run in its date window. Each past-day cell has an exact tooltip and the `Activity by day` details list is a text alternative. On phones the chart scrolls inside its own box, opening at the recent end.

`GET /settings` requires a browser session and shows the name and profile picture forms, plus a link to Connected CLIs. `POST /settings/name` requires that session and the normal CSRF token. Names must be 3 to 24 ASCII characters, start with a letter, use only letters, digits, `_` or `-`, avoid reserved names, and be unique without regard to case. Success redirects to `/u/<new-name>`. The signed-in avatar menu and the owner's profile link to settings.

Every user has a persistent default avatar color from a 12-color palette. Migration 008 assigns colors to existing users. New Google, dev, and demo accounts receive a cryptographically random color. `POST /settings/avatar` requires a browser session, a CSRF token, and one multipart `avatar` file. The entire request is limited to 2 MiB and uploads are limited to 10 attempts per user per hour. Only PNG and JPEG images with each dimension from 32 to 4096 pixels are accepted. JPEG EXIF orientation is applied before the server center-crops and resizes the picture to 256 by 256 pixels. The server stores only a re-encoded PNG, without the original file or its metadata. Invalid uploads re-render Settings with an error in the Profile picture section. Success redirects to `/settings?saved=avatar`. `POST /settings/avatar/remove` requires the same session and CSRF token, deletes the custom picture, and redirects to `/settings?saved=default`.

`GET /avatars/<sha256>.png` serves a stored custom picture as `image/png` with a content-addressed, immutable cache policy. Unknown hashes return 404. `GET /static/avatar-mark.svg` serves the default avatar mark. Public profiles and the signed-in header show the custom picture when one exists; otherwise they show the user's default color and mark. `admin remove-avatar <name> [--yes]` finds a user by case-insensitive name. Its default dry run prints the picture hash without changing it; `--yes` removes the picture. On the droplet, use `sudo /usr/local/lib/modelpuddle/admin.sh web remove-avatar <name>` for the dry run and append `--yes` to apply it.

`admin assign-generated-names [--yes]` prints every existing user's current name and proposed generated name. Without `--yes` it is a dry run; with `--yes` it renames all real and demo users in one transaction. It can be run again. Schema migration 007 adds a case-insensitive unique index. If legacy accounts have duplicate names, migration 007 gives later duplicates temporary unique names so the index can be installed; the admin command replaces them with generated names. On the droplet, run the wrapper as `sudo /usr/local/lib/modelpuddle/admin.sh web assign-generated-names` and append `--yes` after review.
