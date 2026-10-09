# Translation notes

Translate each function in src/meter.cpp from the original 32-bit PowerPC machine code.
reference/decompiled.c is Ghidra's pseudo-C: a draft that can be wrong or clumsy.
reference/listing.asm is the real machine code, so when the two disagree, the listing is
right. reference/functions.tsv lists the functions with their addresses and sizes.

## Rules
- Translate what the code does, including quirks. Do not improve the logic.
- Portable C++17 with fixed-width types (int32_t, uint32_t); plain C constructs are fine.
  Use the struct fields and the METER_* names from include/meter.h; its comments give each
  field's byte offset. Only files under src/ can be edited.
- Replace each function's TODO comment with your translation.

## Reading the PowerPC
- Arguments arrive in r3, r4, r5, ...; the result goes in r3. Pointers are 4 bytes.
- `lwz r5, 8(r3)` loads the 32-bit field at byte offset 8 of the struct r3 points to;
  `stw` stores one.
- `andi.`, `cmpw` and `cmpwi` set the condition register that the following `beq`, `bne`,
  `blt`, `bge`, `ble` or `bgt` tests; `cmplw` compares unsigned.
- The compiler likes branch-free forms: `srawi r4, r3, 31` makes a mask of r3's sign (all
  ones when negative) and `andc r3, r3, r4` is r3 AND NOT r4, so together they are
  `r3 < 0 ? 0 : r3`. `rlwinm rD, rS, 31, 31, 31` rotates right by one and keeps one bit: it
  extracts bit 1 of rS as 0 or 1.
- Integer arithmetic wraps at 32 bits (your build uses -fwrapv). There are no floats.

## Working method
- Read decompiled.c and listing.asm once in full (they are short). Re-reading them does not
  change them.
- After run_tests, fix the function it names. The failure message gives the exact input and
  both results, so compare your code against the listing for that input, then run again.

## The tests
run_tests builds your code, then runs every function twice on the same inputs: once as the
original machine code in a PowerPC emulator and once as your C++. Each function gets edge
cases plus 200 random cases. The return value and every field of the Meter are compared, so
a field the original does not write must keep its old value. A function passes when all of
its cases match.
