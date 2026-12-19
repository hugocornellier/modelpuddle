# Lumen watering rota: wrong slot counts and rejected durations

`rota` is the small library that the Lumen irrigation controller uses to plan
watering. A `Series` is a repeating watering slot, a `Rota` combines several
series with blackouts (times when the water is off), and `duration` reads the
times that people type into the controller's settings.

Two bugs were reported from the field this week:

1. **A slot that is already running is not counted.** The series
   `Series::new(0, 10, 4)` has the slots `0..4`, `10..14`, `20..24` and so on.
   `count(Span::new(2, 12).unwrap())` returns `1`, but the window `2..12`
   overlaps two slots (`0..4` and `10..14`), so it must return `2`.
2. **A plain number is rejected.** `duration("90")` returns
   `Err(Error::Invalid)` and so does `duration("1h30")`. They must return
   `Ok(90)` and `Ok(3630)`: the last part may leave out its unit.

Fix the library in `src/`.

## The specification

The rules at the top of `src/lib.rs` and the doc comment on each public item
are the specification. The two reports above are only the bugs that someone
happened to notice: the hidden tests check every stated rule of every public
function, including the ones no report mentions, with inputs of their own.
Code that already follows the rules must keep doing so.

Every result is exact, and no function panics on any input. `Cargo.toml` turns
on overflow checks in both the debug and the release profile, so an arithmetic
overflow panics in either build, and a panic counts as a failed test. Where a
result cannot be an `i64`, the function returns `Error::Overflow` instead.

The tests run with `cargo test` in the debug profile, one test at a time, with
a time limit for the whole suite. Only std is available; do not add
dependencies, build scripts, `unsafe` code or threads, and do not change the
public API.
