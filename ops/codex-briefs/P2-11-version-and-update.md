# Brief P2-11: CLI version, `puddle update`, and release builds

Owner's calls (2026-09-23): players install with `curl -fsSL https://modelpuddle.com/install.sh | sh` (macOS and
Linux for now), and "there to be a puddle --update option which checks modelpuddle for the latest update and updates and
installs properly". The server side (install script, download routes) is a separate brief (P3-16); this one is `cli/`.

## 1. Version

- `var version = "dev"` in `cmd/puddle`, set at release time with `-ldflags "-X main.version=<v>"`.
- `puddle --version` and `puddle version` print `puddle <version> (harness <harness version>)`.
- Do not change the harness or anything the model sees: harness stays `0.1.2-dev`, token counts must not move.

## 2. Release artifacts (built by a script, served by the server)

`cli/scripts/release.sh <version>` (bash 3.2, stock macOS tools only) builds with `CGO_ENABLED=0 -trimpath` and the
ldflags for darwin/arm64, darwin/amd64, linux/amd64, linux/arm64 into `cli/dist/<version>/`:

- `puddle-<os>-<arch>.gz` (gzip of the single binary, `gzip -9 -n` so it is reproducible),
- `latest.json`: `{"version":"<v>","builds":{"darwin-arm64":{"file":"<v>/puddle-darwin-arm64.gz","sha256":"<of the
  .gz>","size":<bytes of the .gz>}, ...}}`,
- `latest-<os>-<arch>.txt`, one line `<version> <file> <sha256> <size>` (so the shell installer needs no JSON parser).

It refuses a version that is not `MAJOR.MINOR.PATCH`, refuses to overwrite an existing `dist/<version>`, and never talks
to the server. `cli/dist/` is gitignored.

## 3. `puddle update` (alias `puddle --update`)

- Fetches `https://modelpuddle.com/download/latest.json` (base URL from the existing server setting, so tests can point
  it at a fake server), 10 s timeout.
- Compares semver with its own version. Same or older: `puddle <v> is up to date.` Newer: download the file for this
  OS/arch, check size and sha256 of the `.gz` before decompressing, decompress, check it is a non-empty executable, write
  it next to the real executable (`os.Executable` with symlinks resolved), chmod 0755, and rename it over the old one
  (atomic). Print `Updated puddle <old> -> <new>.`
- Any failure leaves the installed binary untouched and prints one plain sentence. If the executable's directory is not
  writable, say so and suggest re-running the install command.
- A `dev` build refuses: `This is a development build; install a release with: curl -fsSL https://modelpuddle.com/install.sh | sh`.
- `puddle update --check` only reports.
- Unsupported OS/arch: a plain sentence.

## 4. Update notice

On interactive start (TUI and plain play, never script mode, never `--version`), at most once per 24 hours (timestamp
in `$PUDDLE_HOME`), with a 1.5 s timeout and silent on any error: if a newer version exists, print one line
`puddle <new> is available. Run: puddle update`. It must never delay start by more than the timeout or change a run.

## Tests

Fake HTTP server (validating what it receives): newer version installs and the new bytes are in place; same version is
a no-op; a wrong sha256 or size is refused and the old binary is byte-identical afterwards; truncated gzip refused;
malformed manifest refused; dev build refuses; unwritable directory message; `--check` changes nothing; the notice
appears at most once per 24 h and never in script mode; `--version` output. `release.sh` in a temp copy: four files,
manifest hashes match the files, reproducible (two runs give identical bytes), refuses a bad version and an existing
dir. Script mode still gives exactly 9,636 tokens.

## Rules

No commits, never touch the server, never write or delete `cli/build/puddle`, nothing that talks to Ollama or to
modelpuddle.com (tests use fakes), no new dependencies, no em dashes. Finish with clean-environment `go vet ./...` and
`go test -count=1 ./...` (`env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"`)
and report changes per file.
