# Translation notes

Translate each function in src/track.cpp from the original 32-bit PowerPC machine code.
reference/decompiled.c is Ghidra's pseudo-C: a draft that can be wrong or clumsy.
reference/listing.asm is the real machine code, so when the two disagree, the listing is
right. reference/functions.tsv lists the functions with their addresses and sizes.

## Rules
- Translate what the code does, including quirks. Do not improve the logic.
- Portable C++17 with fixed-width types (int32_t, uint32_t, uint16_t, uint8_t); plain C
  constructs are fine. Use the struct fields and the TRACK_* names from include/track.h; its
  comments give each field's byte offset. Only files under src/ can be edited.
- Replace each function's TODO comment with your translation. A `bl` in the listing is a call
  to the function named after it; call your own translation of it.

## Reading the PowerPC
- Arguments arrive in r3, r4, r5, ...; the result goes in r3. Pointers are 4 bytes.
- `lwz`, `lhz` and `lbz` load a 32-, 16- or 8-bit field (zero-extended) at a byte offset from
  a register: `lhz r4, 8(r30)` loads the 16-bit field at offset 8. `stw`, `sth` and `stb`
  store the low 32, 16 or 8 bits. `lbzu r5, 1(r4)` and `stbu r7, 1(r6)` first add the offset
  to the pointer register, then load or store there. `stbx r5, r4, r3` stores at r4 + r3.
- The prologue and epilogue (`mflr`, `stwu r1`, saving and restoring r26 to r31, `mtlr`) only
  keep registers across a call; they have no C counterpart.
- `cmpw`, `cmpwi` compare signed; `cmplw`, `cmplwi` compare unsigned. The dot forms
  (`andi.`, `andis.`, `extsb.`) also compare their result with 0, signed, for the branch
  that follows. `blelr` returns when the last compare was less or equal.
- `mtctr r5` ... `bdnz` is a counted loop: bdnz decrements the count register and branches
  while it is not zero.
- `slw`/`slwi` shift left, `srw`/`srwi` shift right filling with zeros, `sraw`/`srawi` shift
  right copying the sign bit. `rotlwi rD, rS, k` rotates left by k. `clrlwi rD, rS, k` clears
  the top k bits (keeps the low 32 - k). `andis. rD, rS, k` is rS AND (k << 16). `extsb`
  sign-extends the low byte. `neg` is 0 - r.
- Integer arithmetic wraps at 32 bits (your build uses -fwrapv). There are no floats.

## Working method
- Read decompiled.c and listing.asm once in full (they are short). Re-reading them does not
  change them.
- After run_tests, fix the function it names. The failure message gives the exact input and
  both results, so compare your code against the listing for that input, then run again.
- When run_tests passes, check each function against the listing once more for the inputs
  run_tests does not try (see below).

## The tests
run_tests builds your code, then runs every function twice on the same inputs: once as the
original machine code in a PowerPC emulator and once as your C++. Each function gets edge
cases plus 200 random cases of typical data: readings within about half a billion of each
other, counters below their limit, and byte sequences that track_put itself would write. The
return value, every field of the Track and every byte of each buffer (out and in are 8 bytes,
value is one int32_t) are compared, so a field or byte the original does not write must keep
its old value. A function passes when all of its cases match.

The final grade runs the same cases and more: readings and deltas over the full 32-bit range,
counters at their limit, and byte sequences track_put would never write, including malformed
ones. Every one is compared with the original in the same way.
