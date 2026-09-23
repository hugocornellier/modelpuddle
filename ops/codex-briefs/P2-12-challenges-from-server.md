# Brief P2-12: plain `puddle` works on a fresh machine

Owner ran the installed 0.1.0 and got `open ../challenges: no such file or directory`. A player's machine has no
challenge files, maybe no Node, certainly not Node 22.20.0, and no `node_modules`. PLAN section 3 decided the design:
puddle downloads each challenge and its pinned Node into `$PUDDLE_HOME` (venv-style), players never install Node.
The server side is P3-17 (same contract):

- `GET /api/challenges` -> `{"challenges":[{"id","title","difficulty","node_version","bundle","sha256","size"}]}`
- `GET <bundle>` -> gzipped tar with `challenge.yaml`, `description.md`, `repo/` (no node_modules), `tests/public/`,
  `scripts/`.

## 1. Where challenges come from

`--challenges <dir>` and `PUDDLE_CHALLENGES` keep working exactly as today (development). Otherwise (the new default)
the challenge browser lists the server's challenges (base URL from the existing server setting). With the server
unreachable, it lists the challenges already set up in `$PUDDLE_HOME` and says it is offline; with none, one plain
sentence (never `open ../challenges`).

## 2. First play of a challenge (one time, visible progress in the TUI and in plain/script mode)

1. Download the bundle to a temp file, check size and sha256, extract safely into
   `$PUDDLE_HOME/challenges/<id>-<16 hex>/` (reject absolute paths, `..`, links, devices; cap total size at 50 MB),
   rename into place atomically.
2. Node runtime `$PUDDLE_HOME/runtimes/node-v<ver>-<os>-<arch>/`: download
   `https://nodejs.org/dist/v<ver>/node-v<ver>-<darwin|linux>-<arm64|x64>.tar.gz`, verify it against that release's
   `SHASUMS256.txt` from nodejs.org, extract safely (Node tarballs contain symlinks inside the tree, e.g. `bin/npm`:
   allow only relative links that stay inside the runtime dir), rename into place atomically. Shared by all challenges
   that pin that version.
3. Dependencies: in the extracted `repo/`, run `<runtime>/bin/npm ci --ignore-scripts --no-audit --no-fund` with the
   runtime's `bin` first on PATH (install scripts off: a compromised package must not run code on the player's machine).
   Write a marker file on success; on failure remove the partial `node_modules` and show npm's last lines.
4. Every later start uses the ready copy with no network.

Everything that runs Node for a challenge (the `run_tests` tool, `scripts/run-tests.sh`, `verify.sh`) gets the runtime's
`bin` first on PATH, so the pinned version is used even if the machine has another Node or none.

## 3. Ollama

If Ollama is not reachable, show one plain message: puddle needs Ollama running locally (https://ollama.com), and a model
with tool support pulled (`ollama pull <model>`). Do not name or suggest any specific model (owner: no model may look
preferred).

## Constraints

- Nothing the model sees changes: harness stays `0.1.2-dev`, the system prompt, tools, tool outputs and trace are
  identical for the same challenge files (so a downloaded abc-001 gives the same tokens as the repo copy).
- The workspace copy made for each run must not include `node_modules` in anything the model can list or read if today
  it does not (check today's behavior and keep it identical).
- No new dependencies (archive/tar, compress/gzip, crypto/sha256 are stdlib). No em dashes.

## Tests

Fake servers that validate requests: list, download, sha256 or size mismatch refused and nothing left behind, unsafe tar
entries refused (absolute, `..`, escaping symlink, device), Node SHASUMS mismatch refused, npm failure cleans up, marker
makes the second start offline, offline listing, PATH for run_tests puts the runtime first, the Ollama message, and
`--challenges` unchanged. Do not contact nodejs.org, npm or modelpuddle.com in tests.

## Rules

No commits, never touch the server, never write or delete `cli/build/puddle` or `~/.local/bin/puddle`, nothing that talks
to Ollama. Clean-environment `go vet ./...` and `go test -count=1 ./...`; report changes per file and what the reviewer
must test for real (fresh HOME, no Node on PATH).
