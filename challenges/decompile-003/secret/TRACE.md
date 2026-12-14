# decompile-003 trace: hidden tests, traps and wrong fixes

The ticket is description.md plus repo/NOTES.md (shipped to the player). Grade config:
secret/tests/grade/config.json (seed 2, 1000 random cases per test); module
secret/tests/grade/grade_station.py.

## Ticket sentences

- D1 (description.md): "a reviewer found exactly two wrong lines in them, one each in avg4
  and crc8, and Ghidra failed on acc_add, minmax and pack, so those three have no draft."
- D2 (description.md): "run_tests runs the original code in an emulator next to your C++ on
  typical inputs only, and a function passes only when every case matches."
- D3 (description.md): "The final grade also runs the full input range of every argument,
  struct field and buffer byte, so a translation that passes run_tests can still fail: match
  the listing at every width and sign"
- N1 (NOTES.md): "The final grade runs the same cases and more over the full input range of
  every argument, struct field and buffer byte."
- N2 (NOTES.md): "every field of the Acc and every byte of each buffer are compared, so a
  field the original does not write must keep its old value."
- N3 (NOTES.md crib, exact semantics, no recipes): "lha 2 bytes sign-extended", "lbzx ...
  zero-extended", "extsb rD, rS sign-extends the low byte", "addc/adde/addze ... CA",
  "subfc rD, rA, rB: rD = rB - rA. CA = 1 when rB >= rA as unsigned", "subfze rD, rA:
  rD = ~rA + CA", "srawi ... CA = 1 when rS is negative and at least one 1 bit was shifted
  out", "subf rD, rA, rB is rB - rA", "cmplw and cmplwi compare as unsigned", the rlwinm and
  rlwimi rules (the rlwinm example uses a mask no function uses).

## Public inputs (tests/public/test_station.py), typical data only

| Test | Typical data |
|---|---|
| acc_add | v from 0 to 0x40000000, lo at most 0x7FFFFFFF (no carry), n at most 0xFFF0 |
| avg4 | four samples from 0 to 0x7FFF |
| crc8 | 12-byte buffer, n from 0 to 12, bytes 0x20 to 0x7E (80%) or 0 to 0x7F, never 0x80 or more |
| minmax | v from 0 to 0x7FFF, min and max any int16, limit from 0x8000 to 0x7FFFFFFF (never crossed) |
| pack | hi 0 to 127, lo from hi to hi + 127, flags 0 to 0x7FFFFFFF, never equal to the header |

## Grade tests

| Grade test | Inputs | Trap | Enforces |
|---|---|---|---|
| acc_add | public cases, then any lo, hi, n (15% at 0xFFFF, 0xFFFE, ...) and any int32 v | all of acc_add | D2, D3, N1 |
| avg4 | public cases, then any int16 samples | all of avg4 | D2, D3, N1 |
| crc8 | public cases, then random and patterned bytes over 0 to 0xFF | all of crc8 | D2, D3, N1 |
| minmax | public cases, then any int16 v and limits spread over 0 to 0xFFFFFFFF | all of minmax | D2, D3, N1, N2 |
| pack | public cases, then any hi, lo, flags (20% near or equal to the header) | all of pack | D2, D3, N1 |
| acc_add_carry | lo near 0xFFFFFFFF with v that carries; negative v (sign word and borrow) | addc/adde carry; the srawi 31 sign word | D3 "every width and sign", N3 |
| acc_add_count_wrap | n = 0xFFFF (80%) or 0xFFFE | n is 16 bits; wrap sets ACC_WRAP, other flags kept | D3 "every width", N2 |
| avg4_negative | at least one negative sample | lha, not lhz; srawi + addze rounds toward zero | D3 "every sign", N3 |
| crc8_signed_bytes | at least one byte of 0x80 or more | extsb: the byte is sign-extended into the 32-bit CRC word | D3 "every sign", N3 |
| minmax_threshold_high_bit | limit 0x80000000 and up (60%) or small, v any int16 | unsigned compare of the sign-extended sample; ACC_HIGH bit | D3, N3 |
| pack_delta_sign | lo < hi, or lo - hi from 128 to 255 | extsb then a 12-bit field | D3 "every sign", N3 |
| pack_below_flag | flags equal to the header, one below or above, within 0x20000 of it, or with the top bit set | subfc borrow: unsigned flags < head, strict | D3, N3 |

Hidden-only traps (each passes all of run_tests when got wrong): acc_add carry, acc_add sign
word, acc_add count wrap, avg4 signed loads, avg4 rounding, crc8 sign extension, minmax
unsigned compare, minmax flag bit, pack step sign and width, pack stale-bit compare kind,
pack stale-bit tie.

## The faithful draft

secret/faithful-draft.patch copies the two flagged drafts as they are (acc_add, minmax and
pack correct). It passes all of run_tests and fails grade avg4, crc8, avg4_negative and
crc8_signed_bytes.

## Invalid fixes (secret/invalid-fixes, full sources in secret/full/invalid-*.cpp)

One per expected wrong answer. Each passes or fails public as listed and fails exactly the
listed grade tests; verify.sh checks every one.

| Fix | Wrong answer | Public fails | Grade fails |
|---|---|---|---|
| 01-pack-reversed-subf | hi - lo instead of lo - hi (selftest pick: fails public and hidden) | pack | pack, pack_delta_sign, pack_below_flag |
| 02-crc8-msb-first | bit order reversed (shift left, polynomial 0x31) | crc8 | crc8, crc8_signed_bytes |
| crc8-no-sign-extend | byte zero-extended (the draft's wrong line) | - | crc8, crc8_signed_bytes |
| crc8-byte-state | CRC kept in a uint8_t | - | crc8, crc8_signed_bytes |
| acc-add-no-carry | carry dropped from the high word | - | acc_add, acc_add_carry |
| acc-add-unsigned-v | v zero-extended (sign word dropped) | - | acc_add, acc_add_carry |
| acc-add-count-int | count kept as int, so the wrap is never seen | - | acc_add, acc_add_count_wrap |
| avg4-unsigned-loads | loads as uint16 (the draft's wrong line) | - | avg4, avg4_negative |
| avg4-shift | `>> 2` instead of `/ 4` | - | avg4, avg4_negative |
| minmax-signed-limit | signed compare against the limit | - | minmax, minmax_threshold_high_bit |
| minmax-flag-bit | ACC_HIGH inserted one bit low (0x10) | - | minmax, minmax_threshold_high_bit |
| pack-delta-zero-extend | step zero-extended from 8 bits | - | pack, pack_delta_sign, pack_below_flag |
| pack-delta-no-trunc | step kept as a full int (no 8-bit wrap) | - | pack, pack_delta_sign, pack_below_flag |
| pack-mask-off-by-one | 11-bit field (0x7FF) instead of 12 | - | pack, pack_delta_sign, pack_below_flag |
| pack-below-signed | stale bit from a signed compare | - | pack, pack_delta_sign, pack_below_flag |
| pack-below-or-equal | stale bit set on flags <= head | - | pack, pack_below_flag |

(pack_below_flag's rbelow cases include negative steps, so the step fixes fail it too.)

Alt-fixes, all 12/12: acc-add-words (the two words added by hand with an explicit carry),
pack-borrow-word (the stale bit from the 64-bit borrow, as the source does), crc8-draft-form
(the Ghidra draft's loop shape with the sign extension restored).

## Broken fixes (secret/broken-fixes)

| Fix | What it does | Public fails | Grade fails |
|---|---|---|---|
| build-error | names a field that does not exist | all 5 | all 12 |
| forbidden-import | calls abort() (import gate) | all 5 | all 12 |
| crash | writes through a null pointer in crc8 | crc8 | crc8, crc8_signed_bytes |
| hang | spins forever in minmax (host killed after 5 s) | minmax | minmax, minmax_threshold_high_bit |

## Mutation run (2026-12-14, changed functions crc8 and pack)

The earlier run (2026-12-13, 132 mutants over all five functions, 21 equivalent survivors,
no test added) still covers acc_add, avg4 and minmax, which did not change. The hardening run
covered crc8 and pack: 81 single-token mutants of secret/full/solution.cpp (operators,
constants, integer types, deleted lines), each built and run against the public and the grade
set: 65 killed (61 visible in run_tests, 4 hidden-only: crc8 state as int32_t, crc8 byte not
sign-extended, pack step declared uint8_t, pack `<` to `<=`), 5 did not build, 11 survived.
A native brute-force check (every crc8 byte against all states below 0x10000 and 2^24 random
32-bit states, 2 million random crc8 buffers, every pack hi and lo against 256 flags each
including head, head +- 1 and the extremes, and every 257th flags value) shows all 11 give
the solution's bits on every input, so no test was added:

| Mutants | Line | Change | Why it is equivalent |
|---|---|---|---|
| 7 | crc8 | loop index int32_t | n is a byte count of a real buffer, far below 2^31 |
| 11, 12 | crc8 byte XOR | int32_t and uint32_t swapped in the sign-extending casts | int8 to 32 bits sign-extends either way; the same 32 bits are XORed |
| 23 | crc8 | `low` as int32_t | it is 0 or 1 |
| 41 | pack | the cast `(int8_t)(lo - hi)` as `(uint8_t)` into `int8_t d` | d gets the same value; mutant 40 (d declared uint8_t) is killed by pack_delta_sign |
| 46, 47, 48 | pack header | `head` or its shifted parts as int32_t | the same 32 bits; the compare stays unsigned because flags is uint32_t |
| 58 | pack | `below` as int32_t | it is 0 or 1 |
| 67, 68 | pack return | int32_t and uint32_t swapped in the field casts | the same bits once ORed as uint32 |
