# Port the SimulationCraft time type to Rust

`timespan_t` is the time type of SimulationCraft, the World of Warcraft combat simulator. It holds a whole
number of milliseconds and converts from and to seconds and minutes. The original C++ is in
`cpp/timespan.hpp` and `cpp/timespan.cpp`.

Port it to Rust in `src/timespan.rs`. The public API is already there: every function whose body is
`todo!()` is yours to write. Keep the names, signatures and operators as they are. You may add methods to
the `Rep` trait, private helpers and new files in `src/`.

**The port must give the same results as the C++, bit for bit.** The hidden tests compare it with values
that the original C++ code printed. That code was built without fast-math: `float` and `double` follow plain
IEEE 754 arithmetic, as in Rust. Points to watch:

- The C++ functions are templates, so the type of the number matters. `i32` stands for `int`, `i64` for
  `int64_t`, `u32` for `unsigned`, `f32` for `float` and `f64` for `double`. Each expression, such as
  `seconds * 1000`, is computed in the type that the C++ rules give it, with that type's rounding or
  wraparound, and only then converted to milliseconds.
- `total_seconds`, `total_minutes` and `timespan / timespan` return doubles that are compared exactly.
- `Display` writes what `sc_format_to` writes: `{:.3f}` of the seconds.

The C++ literals (`5_s`, `100_ms`, `1_min`) and the unary `+` have no Rust version here; leave them out.
Inputs for which the C++ has no defined result (signed overflow, a double too large for an `int64_t`, an
integer division by zero) are not tested. No test divides by zero in any other way either: not by `0.0`, and
not a time by a zero time.

Only `std` is available: do not add dependencies, a build script or `unsafe` code. The tests run with
`cargo test` in the debug profile, where Rust panics on integer overflow.
