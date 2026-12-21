# decompile-006 maintainer notes

"Battery monitor": seven small, independent helpers from a battery monitor's firmware, over one
28-byte state struct and a 16-bit sample buffer (536-byte image, 134 instructions, largest
function 29). Difficulty hard (built as very hard, labeled hard from the 40 minute pilot): two
easy functions (decompile-003 level), two medium (decompile-004's hardest) and three expert
functions in which two or three idioms interact.
Listing only: there are no decompiler drafts. Built on 2026-12-18 from a copy of
decompile-003 (runner and tools unchanged). Source: secret/source/bmu.c (MIT, ours, written
for this challenge).

| # | Function | Level | Instructions | Hidden tests | What decides the result |
|---|---|---|---|---|---|
| 1 | tag_word | easy | 7 | 3 | extsb then a 10-bit rlwimi field (temp sign bits land in bits 16 and 17), prev masked to 8 bits |
| 2 | mv_mean | easy | 11 | 3 | lha (signed samples), off sign-extended, srawi + addze (rounds toward zero) |
| 3 | e_add | medium | 25 | 5 | 64-bit add in addc/adde with the srawi-31 sign word; the limit compare is signed on the high word and unsigned on the low word, and >= |
| 4 | bal_mask | medium | 22 | 4 | CTR loop with lhzu (first element at v[0]), the zero element ends the loop (beqlr), unsigned compare against the sign-extended lim, n == 0 guard |
| 5 | e_step | expert | 29 | 6 | signed 16 x unsigned 32 x unsigned 16 product in 64 bits (mulhwu plus the sign fix-up), signed divide by 4096 with the bias (srawi/srwi then addc/adde) that rounds toward zero, the 64-bit shift built from rotlwi + rlwimi + srawi, and the SIGN flag from old_hi ^ new_hi |
| 6 | soc_scale | expert | 16 | 4 | the bias +-18 chosen by the sign, built from srwi/srawi/xori/add (wraps at the 32-bit ends), mulhw magic 0x38E38E39 with srawi 3 is a floor divide by 36 that gives -k-1 at y = -36k, clamps -200 and 1000 |
| 7 | fault_pack | expert | 24 | 5 | rotlw (k & 31, a rotate, not a shift), lowest set bit through neg/and + cntlzw (-1 for 0), a wrapping-mask rlwimi (r rotated by 4 into mask 0xF000000F), ZERO from bit 5 of (k & 0x20) | cntlzw(w << (k & 31)) (set when k & 32 or when the plain shift of w is 0), LOW from an unsigned compare against the NEW fault word |

Spoiler, what the grade checks that run_tests does not: public inputs stay typical (temp 0 to
60, positive samples and offsets, totals that never carry, limits far above the total, sample
buffers without zeros and with a limit below 0x8000, a positive current with dt below 0x10000,
x from 0 to 100000, k from 1 to 31 and fault words whose top nibble is small). The grade adds
negative temps and prev above 0xFF, negative samples and offsets with remainders, carries and
negative steps, limits that differ only in the sign bit or only in the low word, a zero
element in the middle, n == 0, lim from 0x8000 up, negative currents, small negative
products, dt from 0x80000000 up, results that cross the high word's sign, x just above
multiples of 36 below zero and at the 32-bit ends, k == 0 and k >= 32, w == 0, w whose bits all shift out, and fault
words on both sides of the rotated value.

## Rebuild

From the repo root (tools/ppc unchanged; any Python with capstone):

    PPC_TOOLS_PYTHON=<python with capstone> sh tools/ppc/build.sh challenges/decompile-006
    python3 challenges/decompile-006/scripts/split-listing.py challenges/decompile-006

build.sh writes runner/image.bin, runner/image.json, repo/reference/listing.asm,
repo/reference/functions.tsv and secret/module.elf. split-listing.py splits listing.asm into
repo/reference/asm/<function>.asm (one file per function) and removes it. There is no
Ghidra step: the challenge ships no draft C.

## Tests and checks

- Public: tests/public/test_bmu.py (7 tests, one per function, named after it: edges plus 200
  seed-1 random cases each, all typical).
- Grade: secret/tests/grade/grade_bmu.py, config secret/tests/grade/config.json (30 tests: the 7
  public names replaying every public case, and 23 targeted tests, each on one reading:
  tag_word_negative_temp, tag_word_prev_bits, mv_mean_signed_loads, mv_mean_round,
  e_add_carry, e_add_negative, e_add_limit_sign, e_add_limit_low, bal_mask_zero_stop,
  bal_mask_count, bal_mask_limit_sign, e_step_signed_current, e_step_round,
  e_step_small_negative, e_step_long_dt, e_step_sign_flag, soc_scale_negative,
  soc_scale_half, soc_scale_range, fault_pack_rotate, fault_pack_wrap, fault_pack_zero,
  fault_pack_compare). Targeted tests use edges plus 300 seed-2 random cases.
- `PPC_PYTHON=<python with unicorn> scripts/verify.sh`: the readable repo passes
  scripts/size-check.sh (15,000 bytes in all, 6,000 per file), the stub scores 0/7 and 0/30,
  the solution and the two alt-fixes score 7/7 and 30/30, each of the 35 invalid fixes fails
  exactly the tests listed in verify.sh, and the four broken fixes (does not build, crashes,
  imports a forbidden symbol, hangs) give valid reports within the runner's SET_BUDGET.
- secret/TRACE.md maps each grade test to the ticket and the trap, lists the wrong fixes,
  the fairness checks, the mutation run and the cold read. Full-source copies of every patch
  are in secret/full/ (patches are `diff -u` against repo/src/bmu.cpp). secret/dials/ holds
  ready patches to make the expert functions one step easier or harder.

## Publish notes

- Same image and runner as decompile-003: modelpuddle-decompile-base:1 (python:3.12-slim, g++,
  patch, unicorn 2.1.4). runner/difftest.py, ppcrun.py, host.cpp, puddle_report.py,
  scripts/run-tests.sh and scripts/grade-run.sh are byte-identical copies.
- The admin selftest picks the first sorted invalid fix, 01-tag-cell-low-byte, which fails both
  public and hidden (checkInvalidTranslation requires that).
- difficulty is hard (the server's label "hard"), from the 40 minute pilot of 2026-12-21 (3 seeds
  each at a 2,400 s limit: muse-glimmer-1.5:30b 3/3, all after the repair round; qwen4:35b-a3b
  2/3; gemma4:31b 0/3 at 18, 21 and 23 of 30). run_timeout_seconds: 2400 (40 minutes, the
  20/30/40 minute rule for hard challenges).

## Originality

bmu.c, the tests, the ticket and every fix were written from scratch for this challenge. The
battery monitor is made up; no code was taken from any firmware or other program, and the
PowerPC is compiled here from our own C.
