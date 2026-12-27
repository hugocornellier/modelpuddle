# decompile-006 trace: hidden tests, traps, wrong fixes and gates

The ticket is description.md plus repo/NOTES.md (shipped to the player). Grade config:
secret/tests/grade/config.json (seed 2, 300 random cases per targeted test); module
secret/tests/grade/grade_bmu.py. The seven public-named grade tests replay every public case
(edges plus the 200 seed-1 random cases), so a translation that passes run_tests passes them.

## Ticket sentences

- D1 (description.md): "There are no decompiler drafts: translate from the listing."
- D2 (description.md): "run_tests runs the original code in an emulator next to your C++ on
  typical inputs only, and a function passes when every case matches."
- D3 (description.md): "The final grade runs the full input range of every argument and
  struct field (negative values, zero, carries, every bit pattern), so passing run_tests is
  not enough: match the listing exactly at every width, sign and carry."
- H1 (include/bmu.h): "A struct field's type (and a pointed-to element's type) gives its size
  only: whether the code reads it as signed or unsigned is in the listing. Argument and
  return types are exact." and "n is at most 32".
- N1 (NOTES.md, The tests): "The final grade runs those cases and many more over the FULL
  range of every argument and field (negative values, zero, carries, every bit pattern,
  counts from 0 to 32)".
- N2 (NOTES.md crib): exact semantics, no idiom recipes, for every instruction in the
  listings: argument extension, li/lis/ori/xori, lbz/lha/lhz/lwz/lhzu/stb/stw, add/addi/neg/
  subfic, mullw/mulhw/mulhwu, extsb, CA for addc/adde/addze/subfic/srawi, cntlzw (32 for 0),
  and/or/xor/andi., slw (6-bit amount), srwi, clrlwi, rotlw (5-bit amount), rotlwi, IBM bit
  numbering, rlwinm, rlwimi, MASK with the wrap rule and examples (MASK(8,19), MASK(30,1):
  no listing uses either mask), cr0 and the signed / unsigned compares, the branches, mtctr
  and bdz.

## Functions and levels

| # | Function | Level | Instructions | Readings that decide the hidden tests |
|---|---|---|---|---|
| 1 | tag_word | easy | 7 | extsb of temp then a 10-bit field (MASK(14,23)); prev & 0xFF (clrlwi 24); cell in the top byte |
| 2 | mv_mean | easy | 11 | lha (signed); off arrives sign-extended; srawi 2 + addze rounds toward zero |
| 3 | e_add | medium | 25 | addc/adde with the srawi-31 sign word of d; the limit compare: cmpw on the high words (signed), cmplw on the low words (unsigned) when the high words are equal, >= (bge) |
| 4 | bal_mask | medium | 22 | n == 0 returns 0 before the loop; lhzu from v - 2 reads v[0] first; element 0 ends the loop with the mask so far (beqlr); cmplw of the zero-extended element against the sign-extended lim, bit set when greater (ble skips) |
| 5 | e_step | expert | 29 | the product (int16)ma * dt * mv in 64 bits (lha, mulhwu plus the srawi-31 * dt fix-up, then times mv); the divide by 4096 rounds toward zero (bias 0xFFF from srawi 31 / srwi 20, added with addc/adde, so the bias carries into the high word), the 64-bit arithmetic shift by 12 (rotlwi + rlwimi + srawi); the 64-bit add onto E; SIGN = bit 31 of old_hi ^ new_hi (rlwimi 5, MASK(27,27)) |
| 6 | soc_scale | expert | 16 | y = x + 18 for x >= 0, x - 18 for x < 0 (srwi 31 / srawi 31 / xori / add), 32-bit wrapping; mulhw 0x38E38E39 then srawi 3 is floor(y * 0x38E38E39 / 2^35), which is floor(y / 36) except y = -36k gives -k - 1 (36 * 0x38E38E39 = 2^35 + 4); clamps q <= -200 to -200 and q >= 1000 to 1000 |
| 7 | fault_pack | expert | 24 | rotlw by k & 31 (k = 0 and k >= 32 included); idx = 31 - cntlzw(r & -r) (-1 for r = 0); fault = (fault & 0x0FFFFFF0) | (rotl(r, 4) & 0xF000000F) (rlwimi 4, MASK(28,3) wraps); ZERO = bit 5 of ((k & 0x20) | cntlzw(w << (k & 31))) (rlwinm + cntlzw + or + rlwimi 27,31,31: set when k & 32 or when w shifted left by k & 31 is 0); LOW = r < the NEW fault word, unsigned (the cmplw comes after the rlwimi) |

## Public inputs (tests/public/test_bmu.py), typical data only

| Test | Typical data |
|---|---|
| tag_word | temp 0 to 60, any cell, prev 0 to 0xFF |
| mv_mean | samples 3000 to 4200 (edges also 1 to 4), off 0 to 20 |
| e_add | e_hi 0 to 3, e_lo below 0x7FFF0000, d 0 to 0xFFFF, limits far away or plainly above or below |
| bal_mask | 1 to 8 elements from 1 to 0x7FFF, lim 0 to 0x7FFF, n = the element count |
| e_step | ma 0 to 2000, mv 3000 to 4200, dt 0 to 100, E small |
| soc_scale | x 0 to 30000 |
| fault_pack | w 1 to 0xFFFF, k 0 to 8, fault below 0x01000000 |

## Grade tests

| Grade test | Inputs | Reading | Enforces |
|---|---|---|---|
| tag_word ... fault_pack (7) | every public case | everything typical | D2 |
| tag_word_negative_temp | temp 0x80 to 0xFF | extsb, 10-bit field | D3, H1, N2 |
| tag_word_prev_bits | prev any 32-bit value, temp 0 to 0x7F | clrlwi 24 | D3, N2 |
| mv_mean_signed_loads | samples 0x8000 and up, off making the sum a multiple of 4 | lha | D3, H1, N2 |
| mv_mean_round | small positive samples, off -1 to -128 (negative sums with remainders) | off sign-extended; srawi + addze | D3, N2 |
| e_add_carry | e_lo near 0xFFFFFFFF, d that carries, limit far | addc/adde carry | D3, N2 |
| e_add_negative | d 0x80000000 and up, e_hi 1 and up, limit far | the srawi-31 sign word, borrow | D3, N2 |
| e_add_limit_sign | d = 0, high words differing in the sign bit | cmpw on the high words | D3, N2 |
| e_add_limit_low | d = 0, equal high words, low words across 0x80000000 and equal | cmplw on the low words, >= | D3, N2 |
| bal_mask_zero_stop | one element 0 anywhere | beqlr ends the loop | D3, N1 |
| bal_mask_count | n = 0 (with nonzero elements present), 1, 2, 31, 32 | the n == 0 guard, CTR loop, bits 0 to 31 | N1, H1 |
| bal_mask_limit_sign | lim -0x8000 to -1, or elements 0x8000 and up | cmplw of lhz element against the sign-extended lim | D3, H1, N2 |
| e_step_signed_current | ma 0x8000 and up, dt a multiple of 4096 (no rounding) | lha, mulhwu + sign fix-up | D3, H1, N2 |
| e_step_round | negative product not a multiple of 4096, low word below 0xFFFFF000 | the bias: rounds toward zero | D3, N2 |
| e_step_small_negative | -4096 < product < 0 (result 0; low word at or above 0xFFFFF000) | the bias carry into the high word (addc/adde) | D3, N2 |
| e_step_long_dt | ma >= 0, dt 0x10000 to 0xFFFFFFFF | dt unsigned, the full 64-bit product | D3, N2 |
| e_step_sign_flag | E near 0, 0x7FFFFFFF:FFFFFFFF, 0x80000000:0, -1 | SIGN = old_hi ^ new_hi bit 31, flag bit 0x10, other flags kept | D3, N2 |
| soc_scale_negative | x -7100 to -1, never 18 - 36k | the -18 bias for negative x; floor, not trunc | D3, N2 |
| soc_scale_half | x = 18 - 36k (y = -36k) | the magic's -k - 1 at exact negative multiples | D3, N2 |
| soc_scale_range | x beyond both clamps and at the 32-bit ends | clamps, y wraps at INT_MAX / INT_MIN | D3, N2 |
| fault_pack_rotate | w with the top bit set, k 1 to 31, 32 and up, 0xFFFFFFFF | rotlw, k & 31 | D3, N2 |
| fault_pack_wrap | k = 0, w whose bits 31 and 27 agree, any fault | the wrapped mask: both nibbles of rotl(r, 4) | D3, N2 |
| fault_pack_zero | w = 0 with k 0, 1, 31, 32; k with bit 5 set and w nonzero; w whose set bits all shift out (0x80000000 by 1, 0xFFFF0000 by 16, 0x100 by 24, 0xF0000000 by 0xFFFFFFC4); random: w = 0, k with bit 5, top-s-bits w | idx -1, ZERO from the 6-bit k and the plain shift | D3, N2 |
| fault_pack_compare | k = 0, w and fault on both sides, top bits set | LOW: unsigned r < the new fault | D3, N2 |

Hidden-only traps (each passes all of run_tests when got wrong): every targeted test above.

## Invalid fixes (secret/invalid-fixes, full sources in secret/full/invalid-*.cpp)

Each passes or fails public as listed and fails exactly the listed grade tests; verify.sh
checks every one. All but 01- pass public 7/7.

| Fix | Wrong reading | Grade fails |
|---|---|---|
| 01-tag-cell-low-byte | cell shifted by 16 (selftest pick: fails public and hidden) | tag_word, tag_word_negative_temp, tag_word_prev_bits (public: tag_word) |
| tag-temp-zero-extend | extsb dropped | tag_word_negative_temp |
| tag-temp-byte-mask | an 8-bit temp field | tag_word_negative_temp |
| tag-prev-unmasked | prev not masked | tag_word_prev_bits |
| mean-unsigned-loads | lhz instead of lha | mv_mean_signed_loads |
| mean-floor-shift | >> 2 (addze ignored) | mv_mean_round |
| mean-unsigned-offset | off zero-extended | mv_mean_round |
| add-no-carry | carry not passed to the high word | e_add_carry, e_add_negative |
| add-step-zero-extend | d zero-extended (sign word dropped) | e_add_negative |
| add-unsigned-compare | the 64-bit compare unsigned | e_add_limit_sign |
| add-signed-low-compare | low words compared signed | e_add_limit_low |
| add-strict-compare | > instead of >= | e_add_limit_low |
| bal-continue | a zero element skipped, not the end | bal_mask_zero_stop |
| bal-no-count-guard | do/while: n = 0 runs once | bal_mask_count |
| bal-signed-compare | signed compare of element and lim | bal_mask_limit_sign |
| bal-signed-load | element sign-extended (lha read) | bal_mask_limit_sign |
| step-floor-shift | >> 12 (the bias ignored) | e_step_round, e_step_small_negative |
| step-bias-no-carry | the bias added to the low word without the carry | e_step_small_negative |
| step-current-unsigned | ma zero-extended (lhz read) | e_step_signed_current, e_step_round, e_step_small_negative, e_step_sign_flag |
| step-dt-signed | dt sign-extended | e_step_long_dt |
| step-32bit-product | the product kept in 32 bits | e_step_signed_current, e_step_round, e_step_long_dt, e_step_sign_flag |
| step-flag-new-sign | SIGN from the new high word only | e_step_sign_flag |
| step-flag-shift | SIGN as (old ^ new) << 5 masked (wrong source bit) | e_step_sign_flag |
| soc-trunc-div | y / 36 (round toward zero) | soc_scale_negative, soc_scale_half, soc_scale_range |
| soc-floor-div | exact floor(y / 36) | soc_scale_half, soc_scale_range |
| soc-bias-always-plus | +18 for every x | soc_scale_negative, soc_scale_half, soc_scale_range |
| soc-no-wrap | y computed in 64 bits | soc_scale_range |
| fault-shift-not-rotate | w << k | fault_pack_rotate, fault_pack_zero |
| fault-wrap-as-shift | (r << 4) & 0xF000000F: the bottom nibble lost | fault_pack_rotate, fault_pack_wrap, fault_pack_zero, fault_pack_compare |
| fault-index-zero | idx 0 for r = 0 | fault_pack_zero |
| fault-zero-flag-never | ZERO never set | fault_pack_zero |
| fault-zero-unshifted | ZERO = (w == 0), the cntlzw read as an is-zero of the argument | fault_pack_zero |
| fault-zero-count-5bit | ZERO = (w << (k & 31)) == 0, the k & 0x20 term dropped | fault_pack_zero |
| fault-compare-old | LOW against the old fault word | fault_pack_rotate, fault_pack_wrap, fault_pack_zero, fault_pack_compare |
| fault-signed-compare | LOW compared signed | fault_pack_rotate, fault_pack_zero, fault_pack_compare |

Expert functions have 6 (e_step), 4 (soc_scale) and 8 (fault_pack) public-passing invalid
fixes, each for a different misreading; easy and medium functions have 2 to 5 each.

## Broken fixes (secret/broken-fixes)

build-error (a misspelled field), crash (a null write in fault_pack), forbidden-import
(cstdlib abort in fault_pack), hang (an endless loop in soc_scale). Each gives a valid report
within SET_BUDGET; the hang's grade set takes about 23 s.

## Fairness (expert functions, and the rest)

- No undefined behaviour in secret/source/bmu.c for any tested input. e_add: e_hi is at most
  0x7FFFFFF0 whenever d is nonzero and positive, and at least 1 whenever d is negative, so the
  int64 add never overflows; the compare tests use d = 0. e_step: |ma * mv * dt| is at most
  32768 * 65535 * 0xFFFFFFFF < 2^63, the E add is unsigned. soc_scale: the bias add is
  unsigned and converted back (wraps by design), the magic product is int64; x >> 31 on a
  negative int32 is arithmetic on every compiler we use (and in the listing). fault_pack:
  every shift amount is masked to 0..31 (k & 32 is tested separately), __builtin_clz is never called with 0. bal_mask: n
  is at most 32 (H1) and every buffer holds max(n, 1) elements. mv_mean: the int sum cannot
  overflow.
- The solution (secret/full/solution.cpp) is UB-free the same way (its soc_scale bias add is
  unsigned).
- Two different correct translations pass every test: alt-1 (register-style: manual carries,
  a sign-bias compare, a branchless bal_mask, a bias e_step, mulhw then >> 3, ctz for the
  index) and alt-2 (64-bit arithmetic and division: an int64 limit compare, a lim < 0 branch in
  bal_mask, an abs-and-shift divide in e_step, y / 36 with the -36 adjustment in soc_scale,
  loops in fault_pack).
- Hidden expectations: the grade runs the PowerPC build in the emulator; the secret C compiled
  natively as the translation (scratch wrapper around secret/source/bmu.c) scores 7/7 and
  30/30, so the native source and the PowerPC build agree on every graded case.

## Mutation gate

258 mutants of secret/full/solution.cpp (scratch tool: every integer type swapped signed for
unsigned, every operator and compound assignment swapped, every constant moved by one and set
to 0, every statement deleted, every ternary forced; all seven functions). Each mutant was run
against the grade set. Lines of tag_word to soc_scale were run on the final source of those
lines; the soc_scale clamp mutants (lines 48 to 53) and every fault_pack mutant (lines 57 on)
were rerun after the soc edges and the fault_pack harden.

| Function | Killed | No build | Survived (all proven equivalent) |
|---|---|---|---|
| tag_word | 19 | 1 | 4 |
| mv_mean | 22 | 1 | 0 |
| e_add | 24 | 2 | 8 |
| bal_mask | 12 | 1 | 6 |
| e_step | 30 | 4 | 9 |
| soc_scale | 27 | 2 | 9 |
| fault_pack | 64 | 5 | 8 |
| total | 198 | 16 | 44 |

Every one of the 44 survivors was compared with the solution by brute force (scratch
driver: soc_scale on all 2^32 inputs, every other function on 4,000,000 random-and-edge
states with 0, 1, INT_MIN, INT_MAX, 0x80000000, 0xFFFFFFFF, 0xFFF, 0x1000, 31, 32, 33, k from
0 to 63, zeros inside buffers; e_add on inputs that cannot overflow int64, as the grade does):
0 differences for each of the 44, so they are equivalent on every input the tests can reach.
They are: 32 signedness swaps on values that never cross the sign bit or are cast back, 3
uint8 to int8 swaps on a value stored back to a byte, 3 |= to ^= on a bit already cleared, the
magic 0x38E38E39 + 1 (160, same quotient for every 32-bit y), four clamp edits that give the
same result at the boundary (165 x <= 200 to x < 200, 167, 173, 175), and 196, the deleted
k &= 31 in fault_pack: equal only because the host's (arm64) shift instructions mask the count the same way
(the unmasked shift is UB in C, so this is not a missed reading, and no test can tell). One soc mutant (168, clamp 199) survived the first run and was killed by
the added soc_scale_range edges.

## Cold read

Fresh Agent (model opus, foreground) given only description.md and repo/ (NOTES.md, header,
stub, listings, functions.tsv), told to read only, run nothing and write e_step, soc_scale and
fault_pack in about 20 minutes. Its three functions were dropped into the solution's other
four and graded in scratch.

- Round 1 (fault_pack ZERO was cntlzw(w) >> 5): about 2 minutes, 15 of 15 expert grade tests
  (grade 30/30). So the expert functions were too easy for it, and fault_pack was hardened:
  ZERO now comes from bit 5 of (k & 0x20) | cntlzw(w << (k & 31)) (a 6-bit shift count seen
  through rlwinm, cntlzw, or and rlwimi), two more invalid fixes for its two natural
  misreadings, and a fault_pack_zero test rebuilt on the inputs where they differ. soc_scale
  got edges where truncation and the magic part at the clamp (35946, 35981, -7145, -7146).
- Round 2 (hardened): about 2 minutes, again 15 of 15 (grade 30/30). It read ZERO exactly,
  and named soc_scale (floor from mulhw without the sign fix-up) as its least sure reading.

Harden-and-repeat was used once, as the brief allows. Result: an Opus-class reader solves
all three expert functions from the listing and crib in one careful pass. The difficulty for
the board rests on the weaker models' reading of mulhw/srawi, addc/adde and the rlwimi
masks, not on anything an Opus reader misses. See secret/dials/ for harder settings.

## Gates (final form, 2026-12-18)

- verify.sh 10 of 10 in a row on commit 428ae94's challenge files (run times 243, 210, 197,
  200, 249, 227, 227, 205, 247, 308 s under shared machine load); every run "all checks passed".
- Grade set for the solution: about 4 s (limit 10 s).
- Size: readable 12,535 bytes (limit 15,000), largest file NOTES.md 4,857 (limit 6,000);
  scripts/size-check.sh and bench-v2/tools/size-check.sh both pass.
- challenge.yaml: status draft, difficulty very hard, harness_version 0.1.3-dev, context_window
  65536, max_requests_per_turn 60. Changed 2026-12-21 for the board: difficulty hard (from the
  40 minute pilot) and run_timeout_seconds 2400; nothing a model sees changed.
