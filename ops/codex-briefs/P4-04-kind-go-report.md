P4-04 is implemented locally on `feat/kind-go`. No commits, deployment,
remote server access, SSH, or dependency changes. Docker validation remains
for the owner. Existing webdev, decompile, and Python tests are unchanged.

Per-file changes:

| File | Change |
| --- | --- |
| `server/kinds.go` | Appends `go` after `python`; empty node_version, required suite paths, explicit bundle/image inputs, local base, no pull, Go grading script, separating invalid-fix checker. |
| `server/go_grader.go` | Applies patches with zero fuzz and exit 42 on failure; copies both trusted suites from read-only input; emits combined public/hidden JSON and bounded stderr. |
| `server/deploy/go-base.Dockerfile` | Pins Go image platform digest; conditionally installs checksum-pinned patch; disables downloads; warms standard library and test-support cache. |
| `server/deploy/go.Dockerfile` | Uses the local base, owned writable repo, and UID/GID 10001:10001. |
| `server/go_test.go` | Tests metadata, required paths, deterministic exact bundle/image allowlists, base/script selection, pins, environment, converter failure cases and diagnostics, registry order, and released-client catalog exclusion. Shared completeness and server/CLI name tests also pass. |
| `cli/internal/challenge/kinds.go` | Appends Go runtime callbacks and the fixed three-argument test protocol. |
| `cli/internal/challenge/gostd.go` | Official platform-specific archives, compiled hashes, staging, safe extraction, executable check, atomic rename, version/platform reuse, clear unsupported-platform errors. |
| `cli/internal/challenge/gostd_test.go` | Fake-download tests for all four pins, checksum refusal, unsupported platform, executable and archive safety, cleanup, install/reuse, ready marker, and offline behavior. |
| `challenges/go-001/challenge.yaml` | Draft easy Go challenge with allowed_paths [src/], harness 0.1.3-dev, context 65536, cap 60. |
| `challenges/go-001/description.md` | User-visible duplicate-page report, defaults, empty-page behavior, and existing invalid-input behavior. |
| `challenges/go-001/repo/go.mod` | Locked module example.com/todos, Go 1.27, no require lines. Kept outside editable src/. |
| `challenges/go-001/repo/src/todos.go` | Small deterministic in-memory list and HTTP handler with the intended off-by-one bug in pageItems. |
| `challenges/go-001/tests/public/todos_test.go` | Two httptest cases: first page and non-repeating second page. |
| `challenges/go-001/secret/tests/grade/todos_test.go` | Includes both public cases plus coverage of all pages for multiple sizes, partial page, past end as [], large size, defaults, and invalid queries. Eight tests total. |
| `challenges/go-001/scripts/run-tests.sh` | Exact runtime guard; fixed environment; private cache/GOPATH/build temp; warmed-cache copy; deletes all workspace *_test.go before installing suite; pinned go test with JSON, count 1 and timeout; embedded stdlib Vitest converter. |
| `challenges/go-001/scripts/verify.sh` | Executable pinned-Go verifier; fresh copy for every patch, exact assertion and summary counts, statuses, diagnostics and exits; includes hostile TestMain injection. |
| `challenges/go-001/secret/solution.patch` | Correct page offset. |
| `challenges/go-001/secret/alt-fixes/page-offset.patch` | Equivalent arithmetic style. |
| `challenges/go-001/secret/alt-fixes/slice-window.patch` | Advances a window one page at a time. |
| `challenges/go-001/secret/invalid-fixes/01-page-two-only.patch` | Public-passing special case for page 2; fails later pages. First sorted fix matches CheckInvalidFix. |
| `challenges/go-001/secret/invalid-fixes/02-null-past-end.patch` | Correct offset but null past the end; public passes and hidden fails. |
| `challenges/go-001/README.md` | Maintainer protocol, runtime instructions, counts, pins/sources and droplet handoff. Excluded from public bundle. |
| `ops/codex-briefs/LOG.md` | P4-04 implementation and verification entry. |
| `ops/codex-briefs/P4-04-kind-go-report.md` | This report. |

Pinned Go is **1.27.3**, released **2026-10-19**. On 2026-11-22 this is the
latest patch of the newest supported line that is at least two weeks old.
1.27.4 was released 2026-11-10 and is too recent.
Source: [Go release history and support policy](https://go.dev/doc/devel/release).

Official archive SHA-256 values, retrieved from
[Go's complete download JSON](https://go.dev/dl/?mode=json&include=all):

| Archive | SHA-256 |
| --- | --- |
| go1.27.3.darwin-arm64.tar.gz | dd3908cf20959d798c1e06ebe5b72213f0505ce01373b40ce3110975a6cd99c2 |
| go1.27.3.darwin-amd64.tar.gz | b6f8e931e4ab497fcde6da8ae4499a58f9d258e55c8a80824a516eae5950a750 |
| go1.27.3.linux-amd64.tar.gz | 65efbc80fdc1fa2cd2631cad5b481777a68e8725f34e89f50fc6ac714e379b40 |
| go1.27.3.linux-arm64.tar.gz | a06e99309dbcbdca1a8ccd2282c3ee146e55930886e26b4f1193269587165f49 |

The pinned linux/amd64 base is
`golang:1.27.3-bookworm@sha256:025eefc1e8dbe63201734a72aaa0a55d7a077f2d8410432f8ae2f3e939f32871`.
Source: Docker Hub registry API. Procedure: obtain a bearer token via GET
`https://auth.docker.io/token?service=registry.docker.io&scope=repository:library/golang:pull`;
GET `https://registry-1.docker.io/v2/library/golang/manifests/1.27.3-bookworm`
with OCI/Docker index Accept; select linux/amd64; GET that platform manifest
and verify SHA-256 of its raw response bytes against the selected digest.
The raw index, manifest and config evidence remains in scratch. Local base
tag `modelpuddle-go-base:1`, registry `PullBase: false`.

If patch is absent, the base installs Debian patch **2.7.6-7**, amd64, from
`https://deb.debian.org/debian/pool/main/p/patch/patch_2.7.6-7_amd64.deb`,
verified against SHA-256
`8c6d49b771530dbe26d7bd060582dc7d2b4eeb603a20789debc1ef4bbbc4ef67`.
Source: the patch stanza in the official bookworm
[Packages index](https://deb.debian.org/debian/dists/bookworm/main/binary-amd64/Packages.xz).
No package resolution or download takes place during grading.

Required clean-environment commands, each run from both server/ and cli/:

```sh
env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin" go vet ./...
env -i HOME="$HOME" PATH="/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin" go test -count=1 ./...
```

Both vet runs exited 0 with no output. Final server test output:

```text
ok  modelpuddle.com/server  14.056s
```

Final CLI test output (all packages passed):

```text
ok  modelpuddle.com/puddle/cmd/puddle          1.371s
ok  modelpuddle.com/puddle/internal/account    0.199s
ok  modelpuddle.com/puddle/internal/agent      15.141s
ok  modelpuddle.com/puddle/internal/challenge   1.427s
ok  modelpuddle.com/puddle/internal/harness     0.167s
ok  modelpuddle.com/puddle/internal/inference   0.104s
ok  modelpuddle.com/puddle/internal/ollama      0.165s
ok  modelpuddle.com/puddle/internal/provider    0.195s
ok  modelpuddle.com/puddle/internal/repl       15.111s
?   modelpuddle.com/puddle/internal/testutil    [no test files]
ok  modelpuddle.com/puddle/internal/tools      8.070s
ok  modelpuddle.com/puddle/internal/trace      0.164s
ok  modelpuddle.com/puddle/internal/tui       22.151s
ok  modelpuddle.com/puddle/internal/update    41.168s
ok  modelpuddle.com/puddle/internal/web        0.208s
ok  modelpuddle.com/puddle/internal/work       0.538s
```

The missing ignored TUI dependencies were restored with the exact command:

```sh
cp -Rc /Users/hugocornellier/modelpuddle/challenges/abc-001/repo/node_modules challenges/abc-001/repo/
```

Downloaded and SHA-256-verified the real official darwin/arm64 archive, safely
extracted it under scratch/home/runtimes/go-1.27.3-darwin-arm64, and warmed
its cache. Unit tests use only fake downloads. The exact verifier command was:

```sh
env -i HOME=/Users/hugocornellier/.claude-home/jobs/ce942df4/tmp/p404-scratch/home PATH=/Users/hugocornellier/.nvm/versions/node/v22.20.0/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin GO_BIN=/Users/hugocornellier/.claude-home/jobs/ce942df4/tmp/p404-scratch/home/runtimes/go-1.27.3-darwin-arm64/bin challenges/go-001/scripts/verify.sh
```

Its complete final output:

```text
ok    stub: public 1/2, grade 5/8
ok    solution: public 2/2, grade 8/8
ok    alt-page-offset.patch: public 2/2, grade 8/8
ok    alt-slice-window.patch: public 2/2, grade 8/8
ok    invalid-01-page-two-only.patch: public 2/2, grade 6/8
ok    invalid-02-null-past-end.patch: public 2/2, grade 6/8
ok    injected-TestMain: public 1/2, grade 5/8
go-001: all checks passed
```

Additional real-toolchain wrapper probes used generated suites in scratch,
with a clean environment and the same pinned runtime. They verified stdout
JSON, skipped/failed/empty/build/subtest cases, preserved compiler diagnostics,
and environment-error exits:

```text
ok    wrapper-pass: exit 0, 1/1
ok    wrapper-skip: exit 1, 0/1
ok    wrapper-failure: exit 1, 0/1
ok    wrapper-zero: exit 1, 0/1
ok    wrapper-build: exit 1, 0/1
ok    wrapper-subtest: exit 1, 0/2
ok    wrapper-wrong-version: exit 2
ok    wrapper-missing-workspace: exit 2
ok    wrapper-unwritable-report: exit 2
```

`git diff --check` passed. All new Go files were gofmt-formatted and new
files contain no em dashes. The scripts are mode 0755.

Scratch left at `/Users/hugocornellier/.claude-home/jobs/ce942df4/tmp/p404-scratch`
is approximately 569 MB: go-downloads.json, the verified official archive,
golang-index.json, golang-manifest.json, golang-config.json, home/ containing
the pinned runtime and warmed cache, and wrapper-cases/ containing generated
probe sources/scripts. Test-run temporary directories clean themselves up.

Docker is unavailable locally. On the droplet the owner still needs to build
the pinned linux/amd64 base and challenge image, verify every patch under GNU
patch, exercise good/invalid grading under the actual limits and UID/GID,
deploy/publish, then run:

```sh
sudo /usr/local/lib/modelpuddle/grader-selftest.sh /var/lib/modelpuddle/import/go-001
```

Finally verify catalog filtering and the downloaded bundle digest. Fake
Docker tests prove build inputs and flags, not container execution.
