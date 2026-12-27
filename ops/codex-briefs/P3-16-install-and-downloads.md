# Brief P3-16: remove Patch scope, install script, release downloads

Owner's calls (2026-09-23): "remove the 'patch scope' from the challenges", and players install the CLI with
`curl -fsSL https://modelpuddle.com/install.sh | sh` (macOS and Linux for now). The CLI side (`puddle update`, release
builds) is P2-11: its `cli/scripts/release.sh` produces `<version>/puddle-<os>-<arch>.gz`, `latest.json` and
`latest-<os>-<arch>.txt` (one line: `<version> <file> <sha256 of the .gz> <size>`). This brief is `server/` plus
`ops/release.sh`.

## 1. Patch scope

Remove the `Patch scope` row from the challenge facts (the grader still enforces the allowed paths; only the display
goes).

## 2. Downloads

- Releases live on disk in `<data dir>/releases/` (so publishing a CLI release never needs a server deploy):
  `latest.json`, `latest-<os>-<arch>.txt`, `<version>/puddle-<os>-<arch>.gz`.
- `GET /download/latest.json` (`application/json`) and `GET /download/latest-<os>-<arch>.txt` (`text/plain`), both
  `Cache-Control: no-cache`. `GET /download/<version>/puddle-<os>-<arch>.gz` (`application/gzip`,
  `Cache-Control: public, max-age=31536000, immutable`). Strict allowlist: version `^\d+\.\d+\.\d+$`, os `darwin|linux`,
  arch `arm64|amd64`; anything else 404; never follow symlinks or allow path traversal. 404 with a plain sentence when
  no release is published yet.

## 3. `GET /install.sh`

Embedded in the binary, served `text/plain; charset=utf-8`, `Cache-Control: no-cache`. POSIX `sh` (run by `sh`, `bash`
and `dash`; test with all three), `set -eu`, no `sudo`, no `jq`:

1. Detect OS (`uname -s`: Darwin, Linux) and arch (`uname -m`: arm64/aarch64 -> arm64, x86_64/amd64 -> amd64); anything
   else: a plain sentence and exit 1.
2. Fetch `https://modelpuddle.com/download/latest-<os>-<arch>.txt` with `curl -fsSL`; parse the four fields.
3. Download the `.gz` to a `mktemp -d` dir (removed on exit), check its size and sha256 (`shasum -a 256` on macOS,
   `sha256sum` on Linux; fail if neither exists), `gunzip`, `chmod 755`.
4. Install to `${PUDDLE_INSTALL_DIR:-$HOME/.local/bin}/puddle` (mkdir -p; replace atomically with a same-directory
   temp file and `mv`).
5. If that directory is not on `PATH`: append `export PATH="<dir>:$PATH"` once (guarded by a marker comment) to the
   profile of the user's shell (`$SHELL`: zsh -> `~/.zshrc`, bash -> `~/.bashrc` and, on macOS, `~/.bash_profile`,
   otherwise `~/.profile`), and print which file changed and that a new terminal (or `exec $SHELL`) picks it up.
6. Print `puddle <version> installed to <path>.` and `Run: puddle`.
7. The base URL is overridable with `PUDDLE_BASE_URL` for testing only.

## 4. Home page

The "Get started" block shows `curl -fsSL https://modelpuddle.com/install.sh | sh` first, then `puddle login`,
`puddle`, `puddle submit --last --blind`.

## 5. `ops/release.sh <version>` (the manager runs it; Codex must not)

Runs `cli/scripts/release.sh <version>` if `cli/dist/<version>` does not exist, verifies the manifest hashes locally,
copies the version dir to the droplet into `<data dir>/releases/<version>/` (owner `modelpuddle`, group `modelpuddle`,
files 0640, dirs 2750), then replaces `latest.json` and the four `latest-*.txt` atomically (temp + `mv`), and finally
fetches `https://modelpuddle.com/download/latest.json` and checks the version. Refuses to publish a version older than
or equal to the current latest. Uses `ssh deploy@146.190.218.146` and `sudo`, like `deploy/deploy.sh`; glob only
inside `sudo sh -c` (the deploy user cannot read the data dir).

## Tests

Challenge facts without Patch scope; download routes: types, cache headers, allowlist refusals (bad version, os, arch,
`..`, encoded slashes, symlink), 404 before any release; `install.sh` served with the right type; the home page command.
Install script, run for real against a local fake server under `sh`, `bash` and `dash` (dash if present, skip with a
note if not) in a temp HOME: installs and runs `--version`; a wrong sha256 or size aborts and installs nothing; an
unsupported uname aborts; PATH line appended once to the right profile and not twice on a second run; existing binary
replaced. `ops/release.sh`: shellcheck-clean if shellcheck exists; do not run it.

## Rules

No commits, never touch the server, no new dependencies, no inline styles or scripts in pages, no em dashes. Finish with
clean-environment `go vet ./...` and `go test -count=1 ./...` and report changes per file.
