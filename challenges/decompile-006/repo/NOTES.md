# Translation notes

Translate the seven functions in src/bmu.cpp from 32-bit PowerPC machine code.
reference/asm/<function>.asm is one function's code; reference/functions.tsv lists them. They
do not call each other. The listing is the only source.

## Rules
- Translate what the code does, quirks included. Portable C++17, fixed-width types, the
  struct fields and BMU_* names of include/bmu.h (comments give byte offsets). Only src/
  can be edited. A field's C type gives its size, not its sign: the listing decides.

## Registers and calls
- Arguments in r3, r4, r5; result in r3. An int8_t or int16_t argument arrives sign-extended
  to 32 bits, a uint8_t or uint16_t one zero-extended. `mr rD, rS` copies; `li rD, n` loads
  n sign-extended from 16 bits. `lis rD, h` is rD = h << 16. `ori rD, rS, n` and
  `xori rD, rS, n` OR / XOR in the 16-bit unsigned n.

## Loads and stores (offsets in bytes)
- `lbz` 1 byte zero-extended, `lha` 2 bytes sign-extended, `lhz` 2 bytes zero-extended, `lwz`
  4 bytes. `stb`, `stw` store the low 1, 4 bytes and touch nothing else.
- `lhzu rD, d(rA)`: rA = rA + d first, then rD = the 2 bytes at the new rA, zero-extended.

## Arithmetic (all 32-bit, wrapping)
- `add rD, rA, rB` = rA + rB. `addi rD, rA, n` = rA + n (n sign-extended 16-bit).
  `neg rD, rA` = 0 - rA. `subfic rD, rA, n` = n - rA (n sign-extended 16-bit).
- `mullw rD, rA, rB`: the low 32 bits of rA * rB. `mulhw`: the high 32 bits of the 64-bit
  product of rA and rB as SIGNED values; `mulhwu`: the same with both as unsigned.
- `extsb rD, rS` sign-extends the low byte of rS.
- CA is one carry bit. `addc rD, rA, rB` = rA + rB; `adde rD, rA, rB` = rA + rB + CA; both
  set CA = 1 when the unsigned sum passes 0xFFFFFFFF, else 0. `addze rD, rA` = rA + CA (it
  sets CA the same way). `subfic` sets CA = 1 when rA <= n as unsigned 32-bit values, else 0.
- `srawi rD, rS, k`: arithmetic right shift (copies of the sign bit come in at the top), the
  same as C's >> on int32_t. It sets CA = 1 when rS is negative and at least one 1 bit was
  shifted out, else 0.
- `cntlzw rD, rS`: the number of leading zero bits of rS, 0 to 32 (32 when rS is 0).

## Logic, shifts, rotates and masks
- `xor`, `and`, `or` work on registers. `andi. rD, rS, n` = rS & n (n 16-bit unsigned) and
  sets cr0 (see compares).
- `slw rD, rS, rB` shifts left by the low 6 bits of rB: for 32 to 63 the result is 0.
  `srwi rD, rS, k` = rS >> k (unsigned). `clrlwi rD, rS, k` keeps the low 32 - k bits.
- `rotlw rD, rS, rB` rotates rS left by the low 5 bits of rB; `rotlwi rD, rS, k` by k. A
  rotate left by k moves bit i to bit (i + k) mod 32: bits leaving the top come in at the bottom.
- Bits are numbered from the top here: bit 0 is 0x80000000, bit 31 is 0x1.
- `rlwinm rD, rS, sh, mb, me`: rotate rS left by sh, then AND with MASK(mb, me).
- `rlwimi rD, rS, sh, mb, me`: rotate rS left by sh; the bits in MASK(mb, me) come from the
  rotated value, every other bit of rD keeps its old value:
  rD = (rD & ~MASK) | (rotl(rS, sh) & MASK).
- MASK(mb, me) with mb <= me has bits mb to me set: MASK(8, 19) = 0x00FFF000. With mb > me
  it wraps: bits mb to 31 and bits 0 to me are set. MASK(30, 1) = 0xC0000003.

## Compares and branches
- cr0 holds LT, GT, EQ. `cmpw rA, rB` and `cmpwi rA, n` compare as signed, `cmplw` and
  `cmplwi` (n 16-bit unsigned) as unsigned: LT, GT, EQ for "rA against rB". A dot form
  (`andi.`) sets them for its result against 0, as signed. No other instruction here
  writes cr0: a result stays until the next compare or dot form, even past other lines.
- `b L` always branches. `beq`, `blt`, `bgt`, `ble` (LT or EQ), `bge` (GT or EQ) branch when
  their condition holds; otherwise the next line runs. `blr` returns; `beqlr` and `bltlr`
  return when EQ / LT is set.
- `mtctr rS` copies rS into the counter CTR. `bdz L`: CTR = CTR - 1, then branch if CTR is 0.

## Working method
Work one function at a time: read its listing line by line, translate, run run_tests, and fix
that function until its test passes. Then check every load width, signed or unsigned
operation, carry, shift amount and mask against the listing once before moving on.

## The tests
run_tests runs each function as the original machine code in an emulator and as your C++, on
the same inputs, and compares the return value and every field of the Bmu. Each function
has one test (edge cases plus 200 random cases) using typical values only: small positive
readings, steps and temperatures, energy counts that never carry between words, sample
lists with no zero, small fault words. The final grade runs those cases and many more over
the FULL range of every argument and field (negative values, zero, carries, every bit
pattern, counts from 0 to 32), compared the same way. Passing run_tests does not mean
passing the grade: match the listing at every width, sign and carry.
