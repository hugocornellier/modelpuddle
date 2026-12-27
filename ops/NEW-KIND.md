# Adding a challenge kind

The kind registries are `server/kinds.go` and
`cli/internal/challenge/kinds.go`. Keep their names in sync. Adding a kind
must not change existing challenge bundles, grading scripts, catalog JSON,
model-facing tools, harness configuration, or version numbers.

## 1. Register the server format

- Add one `challengeKind` entry to `challengeKinds` in `server/kinds.go`.
  Set `Name`, `ValidNodeVersion`, `RequiredPaths`, `BundleDirs`,
  `ImageSource`, `ImageTarget`, `ImagePaths`, `BaseImage`, `Dockerfile`,
  `PullBase`, `GradingScript`, and `CheckInvalidFix` explicitly.
- `ValidNodeVersion` validates the existing `node_version` metadata slot.
  Webdev requires an exact numeric `major.minor.patch`; decompile requires
  an empty value. A different runtime need not use that slot. Additional
  metadata would require a separate schema change in both programs.
- `RequiredPaths` lists paths that must exist at publish. Common metadata
  rules still require a safe ID, title, harness version, a description file
  at the challenge root, and exactly `allowed_paths: [src/]`. Flutter uses
  exactly `[lib/]`; both metadata and patch validation enforce this exception.
- The public bundle always contains `challenge.yaml`, `description.md`,
  executable `scripts/run-tests.sh`, `repo/`, and `tests/public/`.
  `BundleDirs` adds whole directory trees, such as decompile's `runner/`.
  Use an explicit empty slice when there are no extras. Bundle construction
  excludes repo directories named `node_modules`, `.git`, and `dist`,
  normalizes archive headers and modes, and rejects secret or grade-test
  paths, symlinks, and special files. Maintainer files do not belong in any
  public tree.
- Image context paths are relative to `ImageSource` within the challenge.
  `ImageTarget` is the directory to copy them into in the build context.
  `ImagePaths` accepts exact paths, tree prefixes ending in `/`, or `*`
  for all release files. These are image inputs, separate from the public
  bundle allowlist. Never include `secret/` in an image.

## 2. Supply the images and grading script

- Add `server/deploy/<kind>-base.Dockerfile` with pinned runtime packages,
  compilers, `patch`, and everything needed without network access. Build
  and tag that base on the droplet outside the grader service sandbox.
  The grader service cannot reach the network. Follow
  `server/deploy/decompile-base.Dockerfile` and the base-build step in
  `ops/publish-decompile-001.sh`; those scripts are examples for the owner
  to adapt and run during deployment.
- Set `BaseImage` to that local tag and `PullBase: false`. Add
  `server/deploy/<kind>.Dockerfile` with `FROM {base_image}`; the embedded
  Dockerfile loader substitutes the registry's base tag. All
  `deploy/*.Dockerfile` files are embedded automatically. Make the image
  usable as UID/GID `10001:10001`, with the writable repo at `/work/repo`.
  Include dependencies in the base or build context rather than fetching
  them in the sandbox.
- Existing webdev is a compatibility exception: its entry keeps
  `BaseImage: "node:{node_version}-slim"`, `PullBase: true`, and its original
  apt/npm build steps. Changing it to a new local base would be a separate
  behavior change. Decompile already uses `modelpuddle-decompile-base:1`
  without pulling. This refactor does not alter either build.
- Supply a grading script constant in a new server Go file and reference it
  in `GradingScript`. Existing scripts remain in `server/grader.go`.
  `dockerGrade` runs `sh -c <script> grader /input`, from `/work/repo`,
  with no network, as user `10001:10001`, under the existing resource caps.
  `/input` is read-only and contains `final.patch`, `public/`, and `grade/`.
  Apply patches with `patch -p1 --fuzz=0 --batch`; exit 42 on apply failure.
  Emit a JSON object with `public` and `hidden` Vitest-compatible reports
  on stdout. Send bounded diagnostic logs to stderr. Both test sets must
  report nonzero totals to pass; keep the full suite inclusive of public
  cases. The script must arrange each kind's test layout itself.
- `CheckInvalidFix` checks the self-test's invalid result. Webdev expects
  public success and hidden failure; decompile expects failures in both.
  Reuse a matching checker or provide a checker with the new entry.
  A good solution must always pass both sets.
- Challenge image tags remain common:
  `modelpuddle-challenge-<id>:<first 16 hex characters of content hash>`.
  No edits to publish, bundle, grader, or admin dispatch should be needed.

## 3. Register the CLI runtime

- Append one entry in `cli/internal/challenge/kinds.go`, keeping the existing
  order. Set `Name`, `ValidCatalogNodeVersion`, `ValidReadyNodeVersion`,
  `BundleDirs`, `ReadyRuntime`, `PrepareRuntime`, and `PublicTestCommand`.
  Use an explicit empty `BundleDirs` slice if appropriate. Extra trees are
  automatically accepted by the archive extractor's shared allowlist.
- Implement the runtime provider in a new file in that package, or reuse
  existing callbacks. `PrepareRuntime` returns the runtime's `bin` directory
  and installs challenge dependencies; `ReadyRuntime` checks that a cached
  challenge can be reused and returns the same directory. Put managed
  runtimes under `Store.Home/runtimes` (normally `~/.puddle/runtimes`).
  Let common store code write `.puddle-ready` only after successful setup.
  Preserve progress messages, setup cleanup, and offline error behavior.
  Node downloads and checksum checks live in `node.go`; Python venv and
  pinned Unicorn setup live in `python.go`; callbacks live in `runtimes.go`.
- Public tests use the existing tools protocol:
  `scripts/run-tests.sh public <workspace>`. Record exactly those three
  arguments in `PublicTestCommand`. This field documents the fixed protocol;
  the model-facing tools still invoke it directly and remain untouched.
  New languages implement that wrapper rather than requiring a tools edit.
  It must use the supplied workspace, honor `VITEST_JSON_OUTPUT`, and write
  the same Vitest-compatible report shape. The CLI prepends the returned
  runtime `bin` to PATH. Exit 2 indicates an environment error.
  Flutter's ZIP and tar.xz archives exceed the shared 128 MiB runtime download
  default, so its provider uses a separate bounded 3 GiB download. Bundle and
  existing runtime limits remain unchanged. Linux extraction requires `xz`.
- `Load` checks registry membership and retains its existing common metadata
  checks. It intentionally does not add Node pin or file-layout checks.
  Catalog validation is stricter for registered kinds. Offline ready-list
  validation retains the existing Node pin check for webdev and permissive
  check for decompile. Unknown kinds retain the existing load error; legacy
  catalog validation alone still accepts an unknown kind with a Node pin.
- The request is built from the compiled registry in entry order. With the
  current entries it is exactly `?kinds=webdev,decompile`. Released 0.3.6
  binaries keep requesting those two kinds, so the server hides future
  kinds from them. Preserve the server's default webdev-only listing, its
  explicit comma-separated filter and `kinds=all`, and its JSON fields.
  Do not add a future kind to an old release's request or accept it at load.

## 4. Create the challenge

Use a new immutable ID `<kind>-NNN` and this layout:

```text
challenges/<kind>-NNN/
  challenge.yaml
  description.md
  repo/
    src/                    # the only player-editable tree
    ...                     # locked manifests and runtime inputs
  tests/public/
  scripts/
    run-tests.sh            # executable public-test wrapper
    verify.sh               # maintainer acceptance checks, never bundled
  <extra public trees>/     # exactly those in BundleDirs, e.g. runner/
  secret/
    tests/grade/
    solution.patch
    alt-fixes/*.patch
    invalid-fixes/*.patch
```

- Set explicit `kind`, `id`, `title`, `difficulty`,
  `description: description.md`, `public_tests: tests/public`,
  `grade_tests: secret/tests/grade`, `allowed_paths: [src/]`, and the current
  `harness_version` in `challenge.yaml`. Use `[lib/]` and keep patches within
  `lib/` for Flutter. Add `node_version` only as required
  by the entry. Optional context and request/reply caps retain their current
  meanings; do not bump the harness or CLI for this refactor.
- Provide a real solution, alternative valid fixes, and invalid fixes.
  `scripts/verify.sh` must run each on a fresh copy, verify exact nonzero
  test counts, check the stub fails, check all valid fixes pass both sets,
  and check the invalid fixes exhibit the intended failures. Do not rely
  solely on test-runner exit status or allow skipped tests to pass vacuously.
  Keep all patches within `src/`. Verify patch hunks with Linux GNU patch
  in the actual grading image as well as on macOS.
- `admin selftest` uses `secret/solution.patch` and prefers
  `secret/invalid-fixes/empty-dependencies.patch`, falling back to the first
  sorted `*.patch`. Ensure that chosen invalid fix matches `CheckInvalidFix`.
  The local verifier should exercise every alternative and invalid fix.
- Exclude macOS junk, caches, secrets, build output, and maintainer notes
  from public inputs. Publish rejects `.DS_Store` and `._*`. When the owner
  ships source with tar, use
  `COPYFILE_DISABLE=1 tar --no-mac-metadata --no-xattrs`.

## 5. Verify and hand off deployment

- Add validation, bundle allowlist and byte-compatibility tests, grading
  build/script tests, runtime setup/reuse/offline tests, and catalog tests
  for the new kind. The registry completeness tests and server/CLI name
  comparison must pass. Keep existing expectations unchanged.
- From each of `server/` and `cli/`, run:

  ```sh
  env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin" go vet ./...
  env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin" go test -count=1 ./...
  ```

- The owner builds the local base, deploys the server, and publishes the
  challenge. On the droplet, the owner must run:

  ```sh
  sudo /usr/local/lib/modelpuddle/grader-selftest.sh /var/lib/modelpuddle/import/<kind>-NNN
  ```

  This exercises the real service sandboxes, WAL sharing, publication,
  storage, and the good/invalid patches. A fake Docker command only proves
  arguments and context contents, never container behavior. Check the
  catalog filter and downloaded bundle digest afterward. Deployment and
  this droplet self-test are owner actions, not part of the local refactor.
