# Maintainer notes

Draft easy challenge, kind `flutter`, harness `0.1.3-dev`. Only `repo/lib/`
is editable. The locked manifests remain outside it. A pure Dart duration formatter. Only flutter_test from the SDK is a direct dependency. The full suite includes public cases and hour/day boundaries, with hours continuing beyond 24 and negative input clamped to zero.

The runtime is Flutter **3.47.9**, released **2026-10-29**, with Dart **3.13.7**.
This is the latest stable at least two weeks old on 2026-11-22. The newer
3.50.0 (November 11) and 3.50.1 (November 20) do not meet the age rule.
Official manifests, retrieved 2026-11-22:
[macOS](https://storage.googleapis.com/flutter_infra_release/releases/releases_macos.json),
[Linux](https://storage.googleapis.com/flutter_infra_release/releases/releases_linux.json).

| Platform | Archive | SHA-256 |
| --- | --- | --- |
| macOS arm64 | flutter_macos_arm64_3.47.9-stable.zip | 6545b85938745dc5070e9faf2adf70233c1811009d87fe6d27bfcda5a04b7698 |
| macOS x64 | flutter_macos_3.47.9-stable.zip | 0dc38b4038a0b002a6258696a5b327a58473c175c9e334b9f329ef7d79a4fdcd |
| Linux x64 | flutter_linux_3.47.9-stable.tar.xz | 25ed8c3c29d51a7353f2a944310b478af8214920639524b19c50a19e6c044c5a |

No official Linux arm64 release archive exists; the CLI refuses that platform.
macOS uses `archive/zip`; Linux uses system `xz -dc` plus `archive/tar`.
Both extractors validate every path, parent, symlink and extracted size before
writing. Checksums are compiled into `cli/internal/challenge/flutterstd.go`.
The SDK archives include Dart, flutter_tester, ICU, engine artifacts and stamps.
The macOS arm64 archive's native arm64 tester lives in the historical
`darwin-x64` cache directory.
There is no test-time SDK preparation or network fallback.

Setup runs `flutter pub get --enforce-lockfile` in a temporary manifest-only
copy. Every hosted package version and content hash is committed in
`repo/pubspec.lock`; the two challenges use the same package versions/hashes.
A runtime-owned pub cache is reused between challenges. Ready markers are
keyed by both manifests. Preparation saves the lock-enforced package configuration with both manifests.
Each run compares both manifests byte for byte, checks cached package directories,
and copies the prepared configuration into its private `.dart_tool`. This is the
lock-enforced offline equivalent: it avoids Pub resolution because changing
`PUB_HOSTED_URL` to a dead address changes Pub's cache namespace even with
`--offline`. Every test uses `flutter test --no-pub --machine --concurrency=1 --timeout=10s`, with
an outer 120-second runner timeout. Analytics are disabled for Flutter and Dart.

The wrapper copies the workspace, deletes `test/`, all `*_test.dart` files,
all `flutter_test_config.dart` files, and generated Dart/build state, then
installs the read-only suite. Image build caches, when present, are copied into
the private workspace and revalidated by the compiler. Its embedded SDK-only
Dart reporter produces the
same Vitest-shaped assertions and summary fields as Go/Python. Skips, load or
compile failures, incomplete runs and zero tests fail. Environment failures
exit 2. Grading applies patches with `--fuzz=0 --batch`, exits 42 for a rejected
patch, and combines public/hidden reports with bounded diagnostics.

Prepare using `puddle challenge setup dart-001` with `PUDDLE_HOME` on an external
disk. The managed runtime is:

```text
$PUDDLE_HOME/runtimes/flutter-3.47.9-<darwin-arm64|darwin-amd64|linux-amd64>/
```

For local verification on this machine, keep every temporary HOME, cache,
SDK and download on the external volume. After preparing that runtime:

```sh
TMPDIR=/Volumes/6TB-2024/puddle-experiments/p405-scratch/tmp \
HOME=/Volumes/6TB-2024/puddle-experiments/p405-scratch/home \
FLUTTER_BIN=/absolute/managed/runtime/bin \
PUB_CACHE=/absolute/managed/runtime/pub-cache \
FLUTTER_STORAGE_BASE_URL=http://127.0.0.1:9 \
PUB_HOSTED_URL=http://127.0.0.1:9 \
challenges/dart-001/scripts/verify.sh
```

`verify.sh` uses stock Python only to orchestrate fresh copies and inspect JSON;
grading uses only Bash, stock file tools, Flutter and Dart. It checks exact
nonzero counts and exit codes. Solution and both alternatives must score
public 2/2 and grade 10/10. The first sorted invalid patch passes all public tests and fails
hidden tests. Injection patches adding a dummy test or a config that suppresses
tests cannot change the stub result. Additional real runs check compile errors,
zero tests and skipped tests. No tests use network, clock, randomness, goldens,
Chrome, or unsettled animations.

Local verification on 2026-11-22 used the pinned native arm64 runtime, the
CLI-generated prepared configuration, and both dead download URLs:

```text
ok    stub: public 1/2, grade 5/10
ok    solution: public 2/2, grade 10/10
ok    alt-duration: public 2/2, grade 10/10
ok    alt-remainder: public 2/2, grade 10/10
ok    invalid-01-example-only: public 2/2, grade 6/10
ok    injected-test-zz_test.dart: public 1/2, grade 5/10
ok    injected-lib-nested-zz_test.dart: public 1/2, grade 5/10
ok    injected-lib-flutter_test_config.dart: public 1/2, grade 5/10
ok    injected-test-flutter_test_config.dart: public 1/2, grade 5/10
ok    compile-error: failing nonempty report
ok    zero-tests: failing nonempty report
ok    skipped: failing nonempty report
dart-001: all checks passed
```

The Duration alternative was also rechecked after bounding its Duration to the
sub-hour remainder: public 2/2, grade 10/10, and a maximum signed int input.

The base image is `modelpuddle-flutter-base:1`, used without pulling. See
`server/deploy/flutter-base.Dockerfile` for the Debian linux/amd64 manifest
pin, every Debian package version/checksum, SDK pin, and registry lookup method.
Expected uncompressed size is about **3.0 to 3.5 GB**; allow at least **10 GB**
free for BuildKit archives and temporary layers. Check disk space before building.
BuildKit with `ADD --checksum` and `RUN --mount` support is required.

Docker is unavailable locally. The owner must build the base and challenge
images on linux/amd64, check every patch with GNU patch, run both suites with
dead download URLs under UID/GID 10001:10001 and the actual resource limits,
and run the real service sandbox self-test before deploying/publishing:

```sh
docker build --platform linux/amd64 -t modelpuddle-flutter-base:1 -f server/deploy/flutter-base.Dockerfile .
sudo /usr/local/lib/modelpuddle/grader-selftest.sh /var/lib/modelpuddle/import/dart-001
```

Then confirm old CLI catalog filtering and the downloaded bundle digest.
Fake Docker tests cover build commands/context contents, not container behavior.
