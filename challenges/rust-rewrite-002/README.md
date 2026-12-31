# Maintainer notes

Graded challenge of the `rust` kind, category Rust Rewrite, difficulty medium.
The model gets the random number code of SimulationCraft in C++ (`repo/cpp/`)
and ports it to Rust in `repo/src/`, the only editable folder. The crate
`simc-rng` is edition 2024, std only, with no build script and a minimal
`Cargo.lock`. Status: draft, not published, no model has run it yet.

This folder is under the GPL-3.0 (`LICENSE`), unlike the rest of the
repository. `NOTICE.md` names the source commit and lists every change to the
C++.

The server bundle packs only `challenge.yaml`, `description.md`,
`scripts/run-tests.sh`, `repo/` and `tests/public/`, so `LICENSE` and
`NOTICE.md` do not reach players with it. The licence text cannot sit in
`repo/` either: its 35,147 bytes are above the limit of 11,000 per file. The
description, `Cargo.toml`, `src/lib.rs` and every C++ header comment name the
licence and the source. Solve this before publishing.

## The task

The C++ is `engine/util/rng.hpp` and `rng.cpp`, plus the part of
`timespan.hpp` that they use: three engines (xorshift128, xoshiro256+,
xorshift1024) seeded with SplitMix64, and `basic_rng_t` with uniform numbers,
rolls, ranges, shuffles, normal, truncated normal, exponential and
exponentially modified normal values for doubles, unsigned integers and
`timespan_t`. The Rust starting code declares the whole API with `todo!()`
bodies, so a half finished port compiles and scores the parts it has.

Most of it is a direct translation. A careful reader of the C++ gets these
right, a quick port often does not:

| C++ behaviour | Wrong fix |
| --- | --- |
| `xorshift1024_t::seed` leaves the position `p` alone | 02 |
| Integer and `timespan_t` ranges use `floor`, other times truncate | 03, 08 |
| `seed` keeps the saved gauss value, `reset` and `reseed` clear it | 04 |
| `gauss_b` for times has the lower bound 0, for doubles minus infinity | 05 |
| `exgauss` for times truncates each part, for integers the sum | 06, 11 |
| `truncated_gauss_t` keeps its first CDF values when a setting changes | 07 |
| Certain results draw nothing (`roll`, `gauss_ab`, `gauss` with stddev 0) | 09 |
| `real` uses the low 52 bits, ranges go through a double | none |

The original has two debug asserts that forbid changing a `truncated_gauss_t`
after its first use. They are cut here (see `NOTICE.md`), and one hidden test
(`truncated_changed_after_use`) checks what a release build does then.

## Tests

Public: 5 tests in `rng.rs`. Hidden: 40 tests in four files, one topic per
test, so that partial ports land on different counts.

| File | Tests | Topic |
| --- | --- | --- |
| `engine.rs` | 5 | raw streams, seeding, names |
| `uniform.rs` | 10 | `real`, rolls, ranges, pick, shuffle, `reseed` |
| `normal.rs` | 15 | CDF and inverse, gauss family, exponential, unsigned |
| `timespan.rs` | 10 | every `timespan_t` function, `TruncatedGauss` |

The names of the hidden tests do not tell the answer, and no test needs a
certain private field.

## Expected values

`secret/oracle/oracle.cpp` prints every value, compiled against the unmodified
files of the pinned commit. `secret/oracle/regenerate.sh` (needs those files,
`SHA256SUMS` pins them):

1. builds the oracle on the original files and on `repo/cpp` and compares the
   output byte by byte: equal;
2. does the same for x86-64 under Rosetta: equal, and also equal to arm64;
3. moves every `log` and `exp` result by +4 and by -4 units in the last place:
   all integers, times and bools stay the same, 60 and 61 doubles move, by at
   most 1e-15;
4. compares the values in the test files with the oracle's, or writes them
   there with `--write`.

Why macOS and Linux x86-64 agree:

- Engines, `real`, rolls, ranges and shuffles use integers, IEEE `+ - *`,
  `floor` and nothing from a math library. The tests compare them exactly.
- `sqrt` is exact in IEEE arithmetic. `log` and `exp` are not, and they differ
  between math libraries, normally in the last place only. Doubles that depend
  on them, and the two distribution functions, are compared with a tolerance
  of 1e-12, which is about 1,000 times the largest move in step 3.
- Times and integers made from such doubles are truncated. Step 3 shows that
  none of the tested ones is near a jump. The position in the stream after such
  calls is compared exactly.
- The oracle is built with `-ffp-contract=off`. Without it clang on arm64 joins
  `a * b + c` into one operation, which Rust and plain x86-64 builds never do.
- C++ leaves the order of the two draws in `gauss() + exponential()` open.
  clang goes from left to right, and the description says so.

Linux itself was not run. The x86-64 build under Rosetta uses Apple's math
library, and step 3 stands in for glibc.

## Sizes

`bash tools/size-check.sh challenges/rust-rewrite-002/repo`:

```
    9320  cpp/rng.cpp
    7270  cpp/rng_impl.hpp
    6531  cpp/rng.hpp
    5237  src/rng.rs
    2802  cpp/timespan.hpp
    1547  src/engine.rs
    1380  src/normal.rs
    1119  src/timespan.rs
     921  src/number.rs
     824  src/lib.rs
     180  Cargo.toml
     152  Cargo.lock
   37283  total in 12 files
limits: total 54000, per file 11000
ok: within limits
```

`Cargo.lock` is there because the `rust` kind requires it.

## Running

`scripts/run-tests.sh` is byte-identical to rust-005's.

```sh
RUST_BIN=/absolute/path/to/rust-1.100.1/bin TMPDIR=/absolute/scratch challenges/rust-rewrite-002/scripts/verify.sh
challenges/rust-rewrite-002/secret/oracle/regenerate.sh /absolute/simc /absolute/scratch
```

`verify.sh` puts everything it writes into one folder,
`$TMPDIR/rust-rewrite-002.XXXXXXXX`, and removes it when it ends, also after a
failure or Ctrl-C. Only a killed run or a reboot can leave one behind.

It uses a fresh copy of `repo/` per patch and checks exact counts for:

| State | Public | Hidden |
| --- | --- | --- |
| untouched repo | 0/5 | 0/40 |
| `solution.patch` | 5/5 | 40/40 |
| `alt-fixes/01-other-bit-work` | 5/5 | 40/40 |
| `alt-fixes/02-options-and-fused-polynomials` | 5/5 | 40/40 |
| `invalid-fixes/01-default-engine-only` | 5/5 | 35/40 |
| `invalid-fixes/02-seed-sets-position-to-zero` | 5/5 | 38/40 |
| `invalid-fixes/03-integers-round-toward-zero` | 5/5 | 38/40 |
| `invalid-fixes/04-seed-clears-saved-gauss` | 5/5 | 39/40 |
| `invalid-fixes/05-gauss-b-time-without-lower-bound` | 5/5 | 39/40 |
| `invalid-fixes/06-exgauss-time-truncates-the-sum` | 5/5 | 39/40 |
| `invalid-fixes/07-truncated-cdf-not-kept` | 5/5 | 39/40 |
| `invalid-fixes/08-range-time-rounds-toward-zero` | 5/5 | 39/40 |
| `invalid-fixes/09-draws-when-certain` | 5/5 | 37/40 |
| `invalid-fixes/10-inverse-without-last-step` | 5/5 | 35/40 |
| `invalid-fixes/11-unsigned-exgauss-truncates-twice` | 5/5 | 39/40 |
| `invalid-fixes/12-seven-traps-at-once` | 5/5 | 31/40 |

It then adds a test file to the repo, which must not change the counts, and
runs the server's grading script on the solution and on the first wrong fix.

2026-12-31, on macOS arm64: 10 of 10 runs in a row passed (87 to 115 s each),
and the folder loads with the CLI (`challenge.Load`, `CreateRun`) and with the
server (`readChallenge`, `buildChallengeBundle`). Not run on Linux.

## Open before publishing

- Give players `LICENSE` and `NOTICE.md` (see the top of this file).
- The category does not exist in the server yet.
- No model has run this challenge, so the label medium is a judgment.
