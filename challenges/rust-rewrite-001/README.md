# Maintainer notes

Local draft of a graded challenge of the `rust` kind, built as easy: the first of the planned category
"Rust Rewrite" (slug `rust-rewrite`). The model gets real C++ from SimulationCraft and ports it to Rust; the
hidden tests compare the port with values that the original C++ printed. Only `repo/src/` is editable. The crate
`timespan` is edition 2024, std only, with no dependencies, no build script and a minimal `Cargo.lock`.

This folder is GPL-3.0, unlike the rest of the repository: see [NOTICE.md](NOTICE.md) and [LICENSE](LICENSE).

## The source

`engine/util/timespan.hpp` (6,760 bytes) and `engine/util/timespan.cpp` (460 bytes) at SimulationCraft commit
`b456fe1573fba7f6bed6eeaf079013d539c21462`, unmodified, in `repo/cpp/`. `timespan_t` is the engine's time type:
a whole number of milliseconds in an `int64_t`. It was chosen because it is short, needs nothing else from the
engine, holds no game data, and yet a careless port gives wrong results.

## The task

`repo/src/timespan.rs` has the whole public API with `todo!()` bodies, so the hidden tests always compile and a
partial port gets partial credit. What needs care:

- The C++ functions are templates, so `seconds * 1000` is computed in the type of `seconds`: `unsigned` wraps at
  2^32, `float` rounds to single precision before the cast. `time * number` is `int64_t` arithmetic for the
  integers, `float` for a `float` and `double` for a `double`.
- Casts to `int64_t` truncate toward zero.
- `total_seconds` multiplies by `1.0 / 1000`, which is not the same double as dividing by 1000 for every input.
- `Display` prints the double with three decimals: `-0.001` keeps its sign, and very large times show the
  rounding of the double.

Left out of the port: the literals (`_s` takes a `long double`, which is 80 bits wide on x86 and 64 on Apple
arm64, so its results depend on the platform) and the unary `+`. The description says so. It also says that
inputs without a defined result in C++ are not tested.

## Tests

Public: 7. Hidden: 39, one behaviour each, in one file:

| Group | Tests |
| --- | --- |
| from milliseconds, seconds, minutes and native values | 14 |
| constants, default and ordering | 1 |
| `total_seconds`, `total_minutes` (general and last bit) | 4 |
| sums, negation, remainder, ratio | 4 |
| scaling by a number (each number type, large times, number first) | 10 |
| assigning operators | 2 |
| text (general, negative, huge) | 3 |
| a few engine-style lines that use everything together | 1 |

Wrong ports that pass all the public tests, in `secret/invalid-fixes/`:

| Port | Hidden |
| --- | --- |
| untouched repo (public 0/7) | 0/39 |
| 01 casual port: 02, 05 and 06 together | 22/39 |
| 02 every number goes through `f64` | 26/39 |
| 03 `float` computed as `double` | 33/39 |
| 04 `unsigned` widened, so it does not wrap | 37/39 |
| 05 divides by 1000 and 60000 | 37/39 |
| 06 text made from the integer | 37/39 |
| 07 rounds down instead of toward zero | 28/39 |
| `solution.patch` and both `alt-fixes/` | 39/39 |

A further 27 one-line changes to the reference port were tried once with a script. The hidden tests caught 26. The
one that passed makes `i32` seconds wrap at 32 bits, which differs only where the C++ overflows a signed `int`
(undefined, so not tested).

## Expected values

`secret/oracle/oracle.cpp` includes the original header, is linked with the original `timespan.cpp`, and prints
the tables at the end of `secret/tests/grade/grade.rs`. The tests above the marker line are written by hand.

```sh
bash secret/oracle/fetch.sh /absolute/scratch/simc            # 9 pinned files, never the whole repository
mkdir -p /absolute/scratch/build
bash secret/oracle/regenerate.sh /absolute/scratch/simc /absolute/scratch/build --check
```

`regenerate.sh` first checks that `repo/cpp/` still equals the originals.

### Same values on every platform

- The tested code uses only integer arithmetic, `+ - * /` on `float` and `double`, and casts. IEEE 754 fixes the
  result of each one. No math library function is behind an expected value.
- The program is built without fast-math and with `-ffp-contract=off` (no fused multiply-add). It refuses to
  compile unless `float` and `double` are IEEE types evaluated in their own precision (`FLT_EVAL_METHOD` 0).
- The build uses the undefined-behaviour sanitizer and keeps the asserts, so a signed overflow or a cast out of
  range would stop it. None does.
- The time is an `int64_t` everywhere, and `int` and `unsigned` have 32 bits on both platforms.
- fmt and Rust both print three decimals from the exact value of the double. Inputs are written as the shortest
  decimal that reads back as the same number.
- Checked: Apple clang builds for arm64 (`-O0`, `-O2`) and for x86-64 (`-O0`, `-O2`, run under Rosetta) print
  identical tables. It was not run on a Linux machine.

## Sizes

`bash tools/size-check.sh challenges/rust-rewrite-001/repo`:

```text
    6760  cpp/timespan.hpp
    3657  src/timespan.rs
     465  cpp/README.md
     460  cpp/timespan.cpp
     200  src/lib.rs
     163  Cargo.toml
     152  Cargo.lock
   11857  total in 7 files
limits: total 54000, per file 11000
ok: within limits
```

`Cargo.lock` is there because the `rust` kind requires it.

## Checking

`scripts/run-tests.sh` is byte-identical to rust-001's.

```sh
RUST_BIN=/absolute/path/to/rust-1.100.1/bin TMPDIR=/absolute/scratch challenges/rust-rewrite-001/scripts/verify.sh
```

It checks exact counts and exit codes on a fresh copy of `repo/` for the untouched repo, the reference, both
alternative ports, the seven wrong ports and an added test file that must not count, then runs the server's
grading script on the reference and on the first wrong port.

2026-12-31, on macOS arm64: 10 of 10 runs in a row passed (41 to 93 s each), and the folder loads with the CLI
(`challenge.Load`, `CreateRun`) and with the server (`readChallenge`, `buildChallengeBundle`). Not run on Linux.

## Open before publishing

- The bundle that players download holds only `challenge.yaml`, `description.md`, `scripts/run-tests.sh`,
  `repo/` and `tests/public/` (`server/bundles.go`), so `LICENSE` and `NOTICE.md` are not in it. The GPL text is
  35,147 bytes, over the 11,000 byte limit for a file in `repo/`. `repo/cpp/README.md` names the source, the
  commit and the license with a link; the GPL asks for a copy of the license to go with the program, so the
  bundle should carry both files.
- The category does not exist in the server yet.
- No model has run this challenge, so the label easy is a judgment.
