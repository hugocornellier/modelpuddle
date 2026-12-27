# Maintainer notes

Draft easy challenge using the `go` kind. Only `repo/src/` is editable.
The locked `repo/go.mod` declares `module example.com/todos`, `go 1.27`,
and no requirements. Harness 0.1.3-dev, context window 65536, and request
cap 60 match python-001. There are no external packages or downloads at test time.

The starting package defines page 1 and size 10 as defaults and returns
HTTP 400 for non-numeric or non-positive page or size. The bug is confined
to `pageItems`: later pages begin one item too early. Public tests cover
the first two pages with size 3. The full suite includes those exact tests,
several sizes across all pages, partial and empty pages, oversized pages,
defaults, and the existing invalid-query behavior.

`scripts/run-tests.sh public <workspace>` implements the fixed tools protocol.
It checks the exact Go version, copies the workspace to a temporary directory,
deletes every submitted `*_test.go`, installs only the selected suite into
`src/`, and runs `go test -json -count=1 -timeout=10s ./src`. The embedded,
standard-library Go converter writes the Python reporter's Vitest report shape
to `VITEST_JSON_OUTPUT` (or stdout). Failed, skipped, incomplete, and zero-test
runs fail. Build errors produce a failed assertion and bounded diagnostics.
Environment errors exit 2. Suite files and the wrapper used by grading come
from the image and the read-only input, never from submitted test files.
No extra public bundle directories are needed.

Every run fixes `GOTOOLCHAIN=local`, empty `GOFLAGS`, `GOPROXY=off`,
`GOSUMDB=off`, `GO111MODULE=on`, `CGO_ENABLED=0`, `TZ=UTC`, and
`LC_ALL=C.UTF-8`. It also disables Go user configuration, workspaces, and
experimental overrides. `GOCACHE`, `GOPATH`, and `GOTMPDIR` are private to
the run. If the runtime has `pkg/puddle-cache`, the wrapper copies that
warmed cache before testing. It never writes back to the shared cache.
The base image builds the standard library cache in advance. Tests use
no clock, randomness, network, or map iteration order in output.

Use the CLI-managed Go 1.27.3 runtime, released 2026-10-19. It is the latest
patch on the newest supported line satisfying the two-week age rule on
2026-11-22: Go 1.27.4 was released 2026-11-10 and is too new.
Source: https://go.dev/doc/devel/release.

`cli/internal/challenge/gostd.go` downloads the official archive, verifies its
compiled SHA-256 before safe extraction, checks executable `bin/go`, and
renames the staging tree into:

```text
${PUDDLE_HOME:-$HOME/.puddle}/runtimes/go-1.27.3-<os>-<arch>/bin
```

Supported pairs are darwin/arm64, darwin/amd64, linux/amd64, and linux/arm64.
Unsupported platforms fail clearly; setup never falls back to system Go.
Archive hashes come from https://go.dev/dl/?mode=json&include=all, retrieved
2026-11-22, and are never fetched beside an archive during setup:

| Archive | SHA-256 |
| --- | --- |
| go1.27.3.darwin-arm64.tar.gz | dd3908cf20959d798c1e06ebe5b72213f0505ce01373b40ce3110975a6cd99c2 |
| go1.27.3.darwin-amd64.tar.gz | b6f8e931e4ab497fcde6da8ae4499a58f9d258e55c8a80824a516eae5950a750 |
| go1.27.3.linux-amd64.tar.gz | 65efbc80fdc1fa2cd2631cad5b481777a68e8725f34e89f50fc6ac714e379b40 |
| go1.27.3.linux-arm64.tar.gz | a06e99309dbcbdca1a8ccd2282c3ee146e55930886e26b4f1193269587165f49 |

After runtime setup, set `GO_BIN` to its absolute bin directory:

```sh
GO_BIN=/absolute/path/to/runtime/bin challenges/go-001/scripts/verify.sh
PATH=/absolute/path/to/runtime/bin:$PATH VITEST_JSON_OUTPUT=/absolute/path/report.json challenges/go-001/scripts/run-tests.sh public /absolute/path/workspace
```

The verifier uses a fresh repo per patch and applies with
`patch -p1 --fuzz=0 --batch`. It checks assertion rows, exact nonzero counts,
summary fields, diagnostics, and exit codes for both suites:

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

The first sorted invalid fix is the admin self-test's separating fix. It
special-cases page 2 while leaving later pages broken. The second returns
null past the end. The extra injection case adds `src/zz_test.go` containing
a passing dummy and `TestMain` that exits 0, without fixing the stub.

`server/deploy/go-base.Dockerfile` pins
`golang:1.27.3-bookworm@sha256:025eefc1e8dbe63201734a72aaa0a55d7a077f2d8410432f8ae2f3e939f32871`.
Its comments record the Docker Hub registry API platform-manifest lookup and
raw-byte digest verification. If patch is absent it installs only Debian
patch 2.7.6-7 for amd64, SHA-256
`8c6d49b771530dbe26d7bd060582dc7d2b4eeb603a20789debc1ef4bbbc4ef67`,
from the bookworm Packages index. There is no unpinned apt resolution.

Docker is unavailable on the implementation Mac. The owner must build the
linux/amd64 base as `modelpuddle-go-base:1`, build the challenge image without
pulling, apply every patch with GNU patch, run solution/invalid grading under
the real container limits as UID/GID 10001:10001, then deploy and publish.
Run the actual service sandbox self-test:

```sh
sudo /usr/local/lib/modelpuddle/grader-selftest.sh /var/lib/modelpuddle/import/go-001
```

Confirm catalog filtering and the downloaded bundle digest afterward. Local
fake-Docker tests verify build arguments and context contents only.
