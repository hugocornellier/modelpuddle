# Notice

This folder (`challenges/rust-rewrite-002`) contains code from SimulationCraft
and works based on it. The whole folder is licensed under the GNU General
Public License, version 3. The text is in `LICENSE`, copied unchanged from
SimulationCraft. The rest of the ModelPuddle repository has its own licence.

- Project: SimulationCraft, <https://github.com/simulationcraft/simc>
- Commit: `b456fe1573fba7f6bed6eeaf079013d539c21462` (branch `midnight`,
  2026-12-31)
- Files taken and changed on 2026-12-31:
  - `engine/util/rng.hpp`, now `repo/cpp/rng.hpp` and `repo/cpp/rng_impl.hpp`
  - `engine/util/rng.cpp`, now `repo/cpp/rng.cpp`
  - `engine/util/timespan.hpp`, now `repo/cpp/timespan.hpp`
  - one constant, `m_pi`, from `engine/config.hpp`, now in `repo/cpp/rng.cpp`

GPL-3.0 covers the C++ files, the Rust starting code in `repo/src`, the
reference port, the alternative and wrong ports and the oracle in `secret/`,
the tests, whose expected values the C++ code printed, and any Rust port of
this C++ code, including the ones that models write.

The code comes without any warranty, see sections 15 and 16 of the licence.

## Changes to the C++

No line that computes a value was changed. `secret/oracle/regenerate.sh`
checks that the original files and these files print the same values.

All files:

- A note about the change was added to the header comment, and some blank lines
  were removed.
- Includes that are no longer needed were removed (`config.hpp`,
  `util/format.hpp` and some standard headers), and the standard headers that
  the files use were added. `util/timespan.hpp` became `timespan.hpp`.

`rng.hpp`, cut into `rng.hpp` (declarations) and `rng_impl.hpp` (the function
templates, included at the end of `rng.hpp`):

- Removed the `RNG_STREAM_DEBUG` output and its counter.
- Removed the debug call counter of `truncated_gauss_t` (`_count`, `count()`).
- Removed the `gauss<MEAN, STDDEV>()` overload with compile-time arguments.
- Removed the type `rng_t`, which is `basic_rng_t<xoshiro256plus_t>`.
- Moved the engine declarations before the function templates.
- Removed the doc comments for the file and the group, comments on
  definitions that repeat the ones on the declarations, a section title, the
  comment about floating point formats in `real()`, a speed remark and a link
  about shuffling. The engine credits are in `rng.cpp` only.

`rng.cpp`:

- Removed the `UNIT_TEST` program.
- Removed the debug call counter in `truncated_gauss_t::calculate_cdf()` and
  its `else` branch, which held only two asserts (that the settings did not
  change since the first call).
- Removed a section title, a remark on the speed of xoshiro256+ and a remark
  on confidence levels.
- Added the constant `m_pi` from `engine/config.hpp`.

`timespan.hpp`:

- Removed everything that the two other files do not use: conversions from and
  to seconds and minutes, `total_millis`, `zero`, `max`, all operators except
  `==`, `>=`, `+=` and `+`, the `_s` and `_min` literals, `sc_format_to`, the
  overflow asserts in `+=`, one `static_assert` and a comment about Qt.

## Notices of others inside the C++ code

These are kept in the C++ files:

- SplitMix64, xorshift128 and xorshift1024: Sebastiano Vigna. xoshiro256+:
  David Blackman and Sebastiano Vigna.
- Polar Box-Muller transformation: (c) Copyright 1994, Everett F. Carter Jr.
  Permission is granted by the author to use this software for any application
  provided this copyright notice is preserved.
- Normal distribution function: W. J. Cody. Its inverse: Peter J. Acklam.
