# Port a C++ random number generator to Rust

SimulationCraft is a combat simulator written in C++. The folder `cpp/` holds
its random number code: three engines, their seeding, and the functions that
turn raw bits into rolls, ranges, shuffles and normal or exponential values.
Port it to Rust so that a simulation gives **the same numbers for the same
seed**.

## What to write

The Rust API is already declared in `src/`, and every body that you must write
is a `todo!()`:

- `src/engine.rs`: `Xorshift128`, `Xoshiro256Plus` and `Xorshift1024`.
- `src/normal.rs`: `stdnormal_cdf`, `stdnormal_inv` and `TruncatedGauss`.
- `src/rng.rs`: `BasicRng`, the generator around an engine.

`src/timespan.rs` (the C++ `timespan_t`) and `src/number.rs` (the integer types
that the functions accept) are complete. C++ uses one name for several
functions, Rust cannot, so the comment on each Rust function names the C++
function that it ports.

Keep the public names and signatures. Private fields and helpers are yours to
change. Only std is available: no dependencies, build scripts or `unsafe` code.
You can edit files in `src/` only.

## What must match

The C++ code is the specification, also where it looks odd. For the same seed
and the same calls, in any order:

- Every function returns what the C++ returns.
- Every function draws as many numbers from the engine as the C++ draws, so
  the calls after it match too.
- State that the C++ keeps between calls is kept, and state that it clears is
  cleared.

Two details that the C++ text does not settle:

- In a sum such as `gauss(...) + exponential(...)`, the left side is computed
  first.
- Integers, times and doubles made with plain arithmetic must match exactly.
  The expected values were made without fused multiply-add, so `a * b + c`
  rounds twice, as in plain Rust. Doubles that depend on `log` or `exp`, and
  the results of the two normal distribution functions, may differ by 1e-12
  (relative, or absolute for values below 1; relative also for the far tail of
  `stdnormal_cdf`).

Failed `assert`s in the C++ mark calls that are not allowed. The tests make no
such calls.

## Tests

The public tests are a small sample. The hidden tests cover every function,
with values printed by the C++ code. They run with `cargo test` in the debug
profile, where integer overflow panics. A function that is still `todo!()`
fails only the tests that call it, but code that does not compile fails all of
them.

The C++ code is under the GNU GPL version 3, and so is every port of it.
