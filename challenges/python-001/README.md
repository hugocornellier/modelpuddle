# Maintainer notes

This is a draft easy challenge using the `python` kind. Only `repo/src/`
is editable. The harness version (0.1.3-dev), context window (65536), and
request cap (60 per turn) match decompile-001. Reusing its explicit,
current settings avoids abc-001's historical TBD caps and gives small
models enough context for tool replies.

The shared Python unittest reporter is embedded in `scripts/run-tests.sh`.
Both challenges carry byte-identical wrappers. This keeps the fixed public
bundle allowlist unchanged, with no extra bundle directories. Grading uses
the wrapper baked into the image and the public and full test suites from
the read-only input mount. The full suite includes every public test.

Use the CLI-managed CPython 3.12.12, build 20251014, not macOS's Python.
After the CLI has prepared any python-kind challenge, its reusable bin is:

```text
${PUDDLE_HOME:-$HOME/.puddle}/runtimes/python-3.12.12-20251014-<platform>/bin
```

The platforms are `aarch64-apple-darwin`, `x86_64-apple-darwin`,
`x86_64-unknown-linux-gnu`, and `aarch64-unknown-linux-gnu`.
Set `PYTHON_BIN` to that absolute directory:

```sh
PYTHON_BIN=/absolute/path/to/runtime/bin challenges/python-001/scripts/verify.sh
PATH=/absolute/path/to/runtime/bin:$PATH VITEST_JSON_OUTPUT=/absolute/path/report.json challenges/python-001/scripts/run-tests.sh public /absolute/path/workspace
```

The verifier uses a fresh repo copy for each patch, applies it with
`patch -p1 --fuzz=0 --batch`, and checks exact nonzero assertion counts,
JSON summary counts, statuses, and exit codes. The solution and both
alternatives must score public 3/3 and grade 7/7. Each invalid fix has explicit expected
counts, passes public tests, and fails the full suite. The first sorted
invalid fix is the admin self-test's selected separating fix.

A plain Python 3.12.12 also works. Other 3.12 patches are intentionally
refused by the exact version guard. On this Mac, plain `python3` is 3.10.11
and `/usr/bin/python3` is 3.9.6, so plain-Python verification was not run.

Tests use only the standard library, with no pip, network, clock, random
inputs, locale-sensitive comparisons, or iteration-order dependencies.
The wrapper exports the grading environment and runs `python3 -I -B`.
Isolated mode ignores PYTHON* variables, so -B enforces no bytecode and
tests do not rely on PYTHONHASHSEED taking effect.

Docker is unavailable on the implementation Mac. The owner must build the
pinned base and challenge images on linux/amd64, verify GNU patch application
for every patch, and run the solution and selected invalid fix through the
real grading script and the droplet service self-test before publication.
The base pin and registry lookup procedure are in
`server/deploy/python-base.Dockerfile`; all four standalone archive hashes
and their GitHub release API source are in
`cli/internal/challenge/pythonstd.go`.
