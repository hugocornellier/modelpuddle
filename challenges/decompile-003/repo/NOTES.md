# Translation notes

Translate the five functions in src/station.cpp from the original 32-bit PowerPC machine code.

- reference/asm/<function>.asm is the real machine code of one function (one file each).
- reference/decompiled.c holds Ghidra's drafts. A reviewer checked them against the machine
  code: the drafts of acc_add, avg4 and crc8 each have exactly one wrong line (three in
  total), and Ghidra failed on minmax and pack, so those two have no draft.
- reference/functions.tsv lists the functions with their addresses and sizes.
- The five functions do not call each other. Each can be done on its own.

## Rules
- Translate what the code does, including quirks. Do not improve the logic.
- Portable C++17 with fixed-width types (int32_t, uint32_t, ...); plain C constructs are fine.
  Use the struct fields and the ACC_* names from include/station.h; its comments give each
  field's byte offset. Only files under src/ can be edited.
- Replace each function's TODO comment with your translation.

## Reading the PowerPC
Registers and calls
- Arguments arrive in r3, r4, r5, ...; the result goes in r3. Pointers are 4 bytes. `blr`
  returns; `beqlr` returns only when the last compare gave "equal".
- An argument narrower than 32 bits arrives already widened: uint8_t and uint16_t
  zero-extended, int8_t and int16_t sign-extended.
- `li rD, n` loads a sign-extended 16-bit constant; `mr rD, rS` copies a register.
- `lis rD, h` loads h << 16. A following `addi rD, rD, n` adds n as a signed 16-bit value,
  so `lis r3, 0x1235` then `addi r3, r3, -0x5433` makes 0x1234ABCD (the high half is one
  more than you might expect when the low half is 0x8000 or more).

Loads and stores (offsets are in bytes)
- `lbz` loads 1 byte zero-extended, `lhz` 2 bytes zero-extended, `lha` 2 bytes
  sign-extended, `lwz` 4 bytes. `lbzx rD, rA, rB` loads the byte at rA + rB.
- `stb` stores the low 1 byte of a register, `sth` the low 2 bytes, `stw` all 4. A store
  never touches the bytes next to it.
- `lwz r5, 4(r3)` reads the field at byte offset 4 of the struct r3 points to.

Arithmetic
- `add rD, rA, rB` is rA + rB; `addi rD, rA, n` is rA + n.
- `subf rD, rA, rB` is rB - rA. The operands are reversed compared with the name.
- `extsb rD, rS` sign-extends the low byte of rS to 32 bits; `extsh` the low halfword.
- The carry bit CA links two words of a wider value:
  - `addc rD, rA, rB`: rD = rA + rB, and CA = 1 when the unsigned sum overflows 32 bits.
  - `adde rD, rA, rB`: rD = rA + rB + CA (and sets CA again).
  - `addze rD, rA`: rD = rA + CA.
  - `subfc` and `subfe` are the subtracting forms (CA = 1 means no borrow).
- `srawi rD, rS, k` is an arithmetic shift right (rS >> k with the sign copied in). It sets
  CA = 1 when rS is negative and any 1 bit was shifted out. So `srawi r3, r3, 2` followed
  by `addze r3, r3` is C's signed `r3 / 4`, rounding toward zero, while `srawi` alone is
  `r3 >> 2`, rounding toward minus infinity (-5 >> 2 is -2, -5 / 4 is -1).
- `srawi rD, rS, 31` gives the sign word of rS: 0xFFFFFFFF when rS is negative, else 0.
  That is the high word of rS sign-extended to 64 bits.
- Integer arithmetic wraps at 32 bits (your build uses -fwrapv). There are no floats.

Logic
- `and`, `or`, `xor` work on registers; `andc rD, rA, rB` is rA & ~rB.
- `ori`, `xori` take a 16-bit unsigned constant. `andi. rD, rS, n` is rS & n, and
  `andis. rD, rS, n` is rS & (n << 16); both also compare the result with 0 (see below).

Rotates and masks. PowerPC numbers bits from the top: bit 0 is 0x80000000, bit 31 is 0x1.
- `rlwinm rD, rS, sh, mb, me`: rotate rS left by sh, then keep only bits mb to me.
  Example: `rlwinm r4, r3, 4, 20, 27` keeps bits 20-27, the mask 0x00000FF0, so it is
  (r3 << 4) & 0xFF0. Count the mask from the bit numbers every time; a mask that is one bit
  wider or narrower is a different function.
- Short names: `slwi rD, rS, k` is rS << k, `srwi rD, rS, k` is rS >> k (unsigned),
  `clrlwi rD, rS, k` clears the top k bits (keeps the low 32 - k), `rotlwi rD, rS, k`
  rotates left by k (bits that leave the top come back in at the bottom).
- `rlwimi rD, rS, sh, mb, me`: rotate rS left by sh and insert bits mb to me of the result
  into rD; every other bit of rD keeps its old value. Example: `rlwimi r5, r4, 8, 16, 23`
  puts the low byte of r4 into bits 8-15 of r5 (mask 0x0000FF00): r5 = (r5 & ~0xFF00) |
  ((r4 << 8) & 0xFF00). A chain of rlwimi builds a word field by field, and a field that no
  later insert overwrites keeps whatever the first instruction put there.

Compares and branches
- `cmpw rA, rB` and `cmpwi rA, n` compare as signed; `cmplw` and `cmplwi` compare as
  unsigned. Each sets the condition bits LT, GT, EQ for "rA against the second operand".
- A dot form (`andi.`, `andis.`, `rlwinm.`) compares its result with 0 the same way.
- `blt`, `bgt`, `beq`, `bge`, `ble`, `bne` branch when LT, GT, EQ, not LT, not GT, not EQ.
  So `cmpw r4, r5` then `bge L` jumps to L when r4 >= r5 (signed), and the next instruction
  runs only when r4 < r5.

Loops
- `mtctr rN` loads the count register; `bdz L` decrements it and branches when it reaches
  0, `bdnz L` when it does not. `mtctr` with 8 then one `bdz` per pass runs 8 passes.
- clang rotates loops: a test such as `cmplwi r4, 0` then `beq` skips the loop when the count
  is 0, the first `b` jumps into the middle of the loop, and the loop test sits at the
  bottom or top of the body rather than where a C `for` would put it. Follow the branches
  rather than the order of the lines.

## Working method
- Work one function at a time. Read its asm file and its draft (if any), translate it, run
  run_tests, and fix that function until its public test passes.
- For acc_add, avg4 and crc8, find the one wrong draft line by checking each draft line
  against the listing, and translate from the listing, not the draft.
- For minmax and pack, check each load and store width, each compare (signed or
  unsigned) and each mask against the listing once.
- Then move on. You are done when all five pass run_tests and you have found the three
  wrong draft lines. Re-reading a file does not change it.

## The tests
run_tests builds your code, then runs every function twice on the same inputs: once as the
original machine code in a PowerPC emulator and once as your C++. Each function has one
test, named after it, with edge cases plus 200 random cases of typical data. The return
value, every field of the Acc and every byte of each buffer are compared, so a field the
original does not write must keep its old value. A function passes when all of its cases
match. A failure message gives the exact input and both results.

The final grade runs the same cases and more over the full input range of every argument
and field. Every one is compared with the original in the same way.
