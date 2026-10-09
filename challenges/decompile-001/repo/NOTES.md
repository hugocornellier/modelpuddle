# Translation notes

Translate each function in src/ledger.cpp from the original 32-bit PowerPC machine code.
reference/decompiled.c is Ghidra's pseudo-C: a draft that can be wrong or clumsy.
reference/listing.asm is the real machine code, so when the two disagree, the listing is
right. reference/functions.tsv lists the functions with their addresses and sizes.

## Rules
- Translate what the code does, including quirks. Do not improve the logic.
- Portable C++17 with fixed-width types (int32_t, uint32_t); plain C constructs are fine.
  Use the struct fields and the LEDGER_* names from include/ledger.h; its comments give each
  field's byte offset. Only files under src/ can be edited.
- Delete a function's TODO line once it is translated. A function whose TODO line is still
  there counts as not done.

## Reading the PowerPC
- Arguments arrive in r3, r4, r5, ...; the result goes in r3. Pointers are 4 bytes.
- `lwz r5, 8(r3)` loads the 32-bit field at byte offset 8 of the struct r3 points to;
  `stw` stores one. `lwzx rD, rA, rB` loads from rA+rB. `lwzu rD, 4(rA)` is the update form:
  it adds 4 to rA first, then loads from the new address, so a loop that starts rA at the
  field before an array and does `lwzu` each time reads the array's elements in order.
- `mtctr rN` then a loop ending in `bdnz` is a counted loop that runs rN times.
- `rlwinm rD, rS, sh, mb, me` rotates rS left by sh and keeps bits mb..me (IBM numbering,
  bit 0 is the most significant), so it is a shift-and-mask; `clrlwi rD, rS, n` clears the
  top n bits (a mask of the low 32-n bits).
- Instructions ending in `.` (`andi.`, `add.`) also set the condition register that the
  following `beq`/`bne`/`blt` tests.
- Integer arithmetic wraps at 32 bits (your build uses -fwrapv). There are no floats.

## Working method
- Read decompiled.c and listing.asm once in full (about 120 lines each). Re-reading them
  does not change them.
- After run_tests, fix the function it names. The failure message gives the exact input and
  both results, so compare your code against the listing for that input, then run again.

## The tests
run_tests builds your code, then runs every function twice on the same inputs: once as the
original machine code in a PowerPC emulator and once as your C++. Each function gets edge
cases plus 200 random cases. The return value and every field of the Ledger are compared,
so a field the original does not write must keep its old value. A function passes when all
of its cases match.
