# decompile-003 trace: hidden tests, traps and wrong fixes

The ticket is description.md plus repo/NOTES.md (shipped to the player). Grade config:
secret/tests/grade/config.json (seed 2, 1000 random cases per test); module
secret/tests/grade/grade_station.py.

## Ticket sentences

- D1 (description.md): "a reviewer found exactly three wrong lines in them, one each in
  acc_add, avg4 and crc8, and Ghidra failed on minmax and pack"
- D2 (description.md): "a function passes only when every case matches."
- D3 (description.md): "The final grade also runs the full input range of every argument and
  struct field, so match the listing at every width and sign"
- N1 (NOTES.md): "The final grade runs the same cases and more over the full input range of
  every argument and field."
- N2 (NOTES.md): "every field of the Acc and every byte of each buffer are compared, so a
  field the original does not write must keep its old value."
- N3 (NOTES.md crib): "srawi r3, r3, 2 followed by addze r3, r3 is C's signed r3 / 4",
  "lha 2 bytes sign-extended", "cmplw and cmplwi compare as unsigned", "addc ... adde ...
  CA", "subf rD, rA, rB is rB - rA", "extsb", the rlwinm/rlwimi mask rules.

## Public inputs (tests/public/test_station.py)

| Test | Typical data |
|---|---|
| acc_add | v from 0 to 0x40000000, lo at most 0x7FFFFFFF (no carry), n at most 0xFFF0 |
| avg4 | four samples from 0 to 0x7FFF |
| crc8 | 12-byte buffer, any bytes, n from 0 to 12 |
| minmax | v from 0 to 0x7FFF, min and max any int16, limit from 0x8000 to 0x7FFFFFFF (never crossed) |
| pack | lo >= hi, lo - hi at most 127, any flags |

## Grade tests

| Grade test | Cases | Inputs | Trap | Enforces |
|---|---|---|---|---|
| acc_add | 272 + 1000 | public cases, then any lo, hi, n (15% at 0xFFFF, 0xFFFE, ...) and any int32 v | all of acc_add | D2, D3, N1 |
| avg4 | 209 + 1000 | public cases, then any int16 samples | all of avg4 | D2, D3, N1 |
| crc8 | 224 + 1000 | public cases, then random and patterned bytes | all of crc8 | D2, N1 |
| minmax | 300 + 1000 | public cases, then any int16 v and limits spread over 0 to 0xFFFFFFFF | all of minmax | D2, D3, N1, N2 |
| pack | 263 + 1000 | public cases, then any hi, lo, flags | all of pack | D2, D3, N1 |
| acc_add_carry | 55 + 1000 | lo near 0xFFFFFFFF with v that carries; negative v (sign word and borrow) | addc/adde carry; srawi 31 sign word | D3 "every width and sign", N3 |
| acc_add_count_wrap | 72 + 1000 | n = 0xFFFF (80%) or 0xFFFE | n is 16 bits; wrap sets ACC_WRAP, other flags kept | D3 "every width", N2 |
| avg4_negative | 12 + 1000 | at least one negative sample | lha, not lhz; `/ 4` rounds toward zero | D3 "every sign", N3 |
| minmax_threshold_high_bit | 189 + 1000 | limit 0x80000000 and up (60%) or small, v any int16 | unsigned compare of the sign-extended sample; ACC_HIGH bit | D3, N3 |
| pack_delta_sign | 30 + 1000 | lo < hi, or lo - hi from 128 to 255 | extsb then 12-bit field | D3 "every sign", N3 |

## The faithful draft

secret/faithful-draft.patch copies the three flagged drafts as they are (minmax and pack
correct). It fails public crc8 (the visible trap), and grade acc_add, avg4, crc8,
acc_add_carry and avg4_negative. acc_add_count_wrap passes: the draft's count logic is right.

## Invalid fixes (secret/invalid-fixes, full sources in secret/full/invalid-*.cpp)

One per expected wrong answer. Each passes or fails public as listed and fails exactly the
listed grade tests; verify.sh checks every one.

| Fix | Wrong answer | Public fails | Grade fails |
|---|---|---|---|
| 01-crc8-no-mask | CRC kept as uint32 with no 8-bit mask (the draft's wrong line) | crc8 | crc8 |
| 02-crc8-reflected | bit order reversed (shift right, polynomial 0x8C) | crc8 | crc8 |
| acc-add-no-carry | carry dropped from the high word (the draft's wrong line) | - | acc_add, acc_add_carry |
| acc-add-unsigned-v | v zero-extended (sign word dropped) | - | acc_add, acc_add_carry |
| acc-add-count-int | count kept as int, so the wrap is never seen | - | acc_add, acc_add_count_wrap |
| avg4-unsigned-loads | loads as uint16 (the draft's wrong line) | - | avg4, avg4_negative |
| avg4-shift | `>> 2` instead of `/ 4` | - | avg4, avg4_negative |
| minmax-signed-limit | signed compare against the limit | - | minmax, minmax_threshold_high_bit |
| minmax-flag-bit | ACC_HIGH inserted one bit low (0x10) | - | minmax, minmax_threshold_high_bit |
| pack-reversed-subf | hi - lo instead of lo - hi | pack | pack, pack_delta_sign |
| pack-delta-zero-extend | step zero-extended from 8 bits | - | pack, pack_delta_sign |
| pack-delta-no-trunc | step kept as a full int (no 8-bit wrap) | - | pack, pack_delta_sign |
| pack-mask-off-by-one | 11-bit field (0x7FF) instead of 12 | - | pack, pack_delta_sign |

Not an invalid fix: masking crc8 once at the end instead of per step is equivalent
(secret/alt-fixes/crc8-mask-at-end.patch passes everything), as is adding the two words by
hand with an explicit carry (alt-fixes/acc-add-words.patch).

## Broken fixes (secret/broken-fixes)

| Fix | What it does | Public fails | Grade fails |
|---|---|---|---|
| build-error | names a field that does not exist | all 5 | all 10 |
| forbidden-import | calls abort() (import gate) | all 5 | all 10 |
| crash | writes through a null pointer in crc8 | crc8 | crc8 |
| hang | spins forever in minmax (host killed after 5 s) | minmax | minmax, minmax_threshold_high_bit |

## Mutation run

132 single-token mutants of secret/full/solution.cpp (operators, constants, integer types,
deleted lines), each built and run against the public and the grade set: 105 killed, 6 did
not build, 21 survived. A native brute-force check (every crc8 state and byte, every pack hi
and lo, every minmax sample against 300 limits, 20 million acc_add cases) shows all 21 give
the solution's bits on every input, so no test was added:

| Mutants | Line | Change | Why it is equivalent |
|---|---|---|---|
| 3, 4, 5, 6 | acc_add 64-bit add | int64_t and uint64_t swapped in the casts and in `t` | two's complement add, the same 64 bits; int32 to uint64 sign-extends either way |
| 12, 17 | acc_add stores | `(int32_t)` instead of `(uint32_t)` before the uint32 store | the same 32 bits are stored |
| 20, 24 | crc8 | `c` or `top` as int32_t | values stay within 0 to 0xFF |
| 21 | crc8 | loop index int32_t | n is a byte count of a real buffer, far below 2^31 |
| 25 | crc8 | `& 0xff` instead of `& 0xFE` | bit 0 of `c << 1` is always 0 |
| 81, 84 | minmax | `<=` and `>=` for min and max | on a tie it stores the same value |
| 89, 90, 91 | minmax limit compare | int32_t and uint32_t swapped in the casts and in `over` | the compare is unsigned either way (int16 to uint32 sign-extends); over is 0 or 1 |
| 96 | minmax flags | `(int8_t)` instead of `(uint8_t)` before the uint8 store | the same byte is stored |
| 103 | pack | the cast `(uint8_t)(lo - hi)` into `int8_t d` | d gets the same value; mutant 102 (d declared uint8_t) is killed by pack and pack_delta_sign |
| 113 to 116 | pack return | int32_t and uint32_t swapped in the field casts | the same bits once ORed as uint32 |
