# decompile-002 trace: hidden tests to ticket sentences

The ticket is description.md plus repo/NOTES.md (shipped to the player). Every grade test
below enforces a sentence quoted from one of them. Grade config: secret/tests/grade/config.json
(seed 2, 1000 random cases per test); module secret/tests/grade/grade_track.py.

## Ticket sentences

- D1 (description.md): "a function passes only when every case matches."
- D2 (description.md): "The final grade also runs inputs that run_tests does not: readings and
  deltas over the full 32-bit range, counters at their limit, and unusual or malformed byte
  sequences."
- D3 (description.md): "So match the listing in every branch and at every width, not only the
  cases run_tests shows."
- N1 (NOTES.md): "The final grade runs the same cases and more"
- N2 (NOTES.md): "every field of the Track and every byte of each buffer ... are compared, so a
  field or byte the original does not write must keep its old value."
- N3 (NOTES.md): "byte sequences track_put would never write, including malformed ones."

## Grade tests

| Grade test | Cases | Inputs | Enforces |
|---|---|---|---|
| track_check | 192 + 200 + 1000 | the public edges and the 200 seed-1 public cases, then 1000 seed-2 typical cases | N1, D1 |
| track_put | 483 + 200 + 1000 | as above, for track_put | N1, D1 |
| track_get | 483 + 200 + 1000 | as above, for track_get | N1, D1 |
| track_put_full_range | 30 + 1000 | last and value anywhere in int32, deltas of 2^30 and more, value - last that wraps | D2 "readings and deltas over the full 32-bit range", D3 |
| track_get_full_range | 34 + 1000 | encodings of deltas over the full range, last + delta that wraps past INT_MAX/INT_MIN | D2 "full 32-bit range", D3 |
| track_get_fifth_byte | 24 + 1000 | four continuation bytes then a final fifth byte 0x10..0x7F (bits above bit 31) | D2 "unusual ... byte sequences", N3 "byte sequences track_put would never write", D3 "at every width" |
| track_get_malformed | 9 + 1000 | five continuation bytes (60%) or arbitrary 8-byte buffers (40%) | D2 "malformed byte sequences", N3 "including malformed ones", N2 (last, count and *value untouched; check still updated) |
| track_put_count_limit | 90 + 1000 | count 0xFFFF with every flags pattern | D2 "counters at their limit" |
| track_get_count_limit | 90 + 1000 | count 0xFFFF, valid encodings | D2 "counters at their limit" |

Every case of every test is compared in full (return value, all Track fields, every buffer
byte), which is D1 plus N2.

## Wrong fixes (secret/invalid-fixes) and what catches them

| Fix | Mistake | Public | Grade fails |
|---|---|---|---|
| 01-zigzag-xor-low-bit | decode xors with (z & 1) instead of 0 - (z & 1) | 2/3 (track_get) | track_get, get_full_range, get_fifth_byte, get_malformed, get_count_limit (4/9) |
| 02-put-signed-zigzag | signed d and z in track_put: arithmetic z >>= 7, signed z >= 0x80 | 3/3 | track_put_full_range (8/9) |
| 03-get-signed-shift | decode with (int32_t)z >> 1 | 3/3 | get_full_range, get_fifth_byte, get_malformed (6/9) |
| 04-get-wide-accumulator | uint64_t accumulator, so bits above 31 of the fifth byte leak into bit 31 | 3/3 | get_fifth_byte, get_malformed (7/9) |
| 05-malformed-skips-check | the check word update moved after the malformed return | 3/3 | track_get_malformed (8/9) |
| 06-count-limit-int | count + 1 kept in an int32_t, so the wrap to 0 is never seen | 3/3 | put_count_limit, get_count_limit (7/9) |

01 fails both sets on purpose: the decompile kind's admin selftest (checkInvalidTranslation)
takes the first sorted invalid fix and requires it to fail public and hidden. 02 to 06 are the
separating fixes: they pass every public test and fail only the hidden tests listed.
04 and 03 also fail track_get_malformed because the 40% arbitrary buffers there include
valid five-byte encodings with high fifth-byte bits and wide deltas.

## Broken fixes (secret/broken-fixes)

A translation that does not build, crashes or calls code outside src/ is an ordinary failed
grade. verify.sh checks that each one still gives a report the grading server accepts (one
assertion per test, no suite without assertions) and fails the listed tests:

| Fix | What breaks | Public | Grade |
|---|---|---|---|
| build-error | uses a Track member that does not exist | 0/3 (build failed) | 0/9 |
| crash | track_get writes through a null pointer | 2/3 (track_get, SIGSEGV) | 4/9 (the five track_get tests) |
| forbidden-import | track_check calls abort() | 0/3 (import gate) | 0/9 |
| hang | track_get never returns | 2/3 (track_get, timed out) | 4/9 (the five track_get tests) |

Before Nov 28 the runner wrote a build failure as a suite with no assertions, which the server
rejects as invalid_test_report ("hidden ?/?"). All three qwen3:8b pilot seeds hit it with C++
that did not build. Now every function is reported failed with the build's message.

The hang fix used to take 60 s per track_get test (difftest.HOST_TIMEOUT), far past the
server's 120 s for the whole container, so it became grading_timeout. Each set now has a 50 s
budget, the host is killed after 5 s, and a test that would start after the budget is spent
is reported failed ("not run").

## Mutation (gate 3)

A line-level mutator over secret/full/solution.cpp (relational, arithmetic, shift, bitwise and
logical operators; every fixed-width type swapped for a wider, narrower or other-signed one;
each numeric constant +1, -1 and 0; each statement deleted) made 158 mutants, each graded
against the full grade set:

- 18 stillborn (do not build: signatures that no longer match include/track.h, and one
  deleted loop condition).
- 117 killed.
- 23 survived, all equivalent:
  - loop index or n as int64_t or uint32_t (values stay in 0..8): 012, 061, 062, 096, 097;
  - `|` to `^` in the rotate (the two halves have disjoint bits): 016;
  - `|=` to `^=` when accumulating 7-bit groups (disjoint bit ranges): 101;
  - `n < 5` to `n != 5` (n only counts up from 1): 116;
  - d, z or a cast in track_put as int32_t or uint64_t, where every value is reduced to 32
    bits before it is used (uint32 arithmetic, then truncation on assignment to uint32_t z
    or the uint8_t stores): 040 to 045, 051, 052, 053;
  - the `(uint8_t)` store casts as `(int8_t)` (same byte stored): 072, 083;
  - v or its cast in track_get as uint32_t or int64_t, where every use stores into int32_t
    (same bits): 144 to 147.

Killed 117 of 117 non-equivalent mutants (100%). No survivor needed a new test.

Rerun after the runner fix (Nov 28), with every fixed-width type swapped for each of the other
seven: 343 mutants, 123 stillborn, 163 killed, 57 survived, all equivalent (the classes above,
plus narrow types for loop indexes and byte counts that stay in 0..8, any cast on a store into
a uint8_t buffer, and narrow casts of the 0 or -1 sign mask). Every stillborn mutant now gives
a valid report that fails all 9 grade tests (the old runner gave all 123 an invalid report),
and no other mutant's result changed.
