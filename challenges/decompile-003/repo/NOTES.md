# Translation notes

Translate the five functions in src/station.cpp from the original 32-bit PowerPC machine code.

- reference/asm/<function>.asm is the real machine code of one function (one file each).
- reference/decompiled.c holds Ghidra's drafts. A reviewer checked them against the machine
  code: the drafts of avg4 and crc8 each have exactly one wrong line (two in total), and
  Ghidra failed on acc_add, minmax and pack, so those three have no draft.
- reference/functions.tsv lists the functions with their addresses and sizes.
- The five functions do not call each other. Each can be done on its own.

## Rules
- Translate what the code does, including quirks. Do not improve the logic.
- Portable C++17 with fixed-width types (int32_t, uint32_t, ...); plain C constructs are fine.
  Use the struct fields and the ACC_* names from include/station.h; its comments give each
  field's byte offset. Only files under src/ can be edited.
- Replace each function's TODO comment with your translation.
- Work one function at a time.

## Reading the PowerPC
Registers and calls
- Arguments arrive in r3, r4, r5, ...; the result goes in r3. Pointers are 4 bytes. `blr`
  returns; `beqlr` returns only when the last compare gave "equal".
- An argument narrower than 32 bits arrives already widened: uint8_t and uint16_t
  zero-extended, int8_t and int16_t sign-extended.
- `li rD, n` loads n, a sign-extended 16-bit constant; `mr rD, rS` copies a register.

Loads and stores (offsets are in bytes)
- `lbz` loads 1 byte zero-extended, `lhz` 2 bytes zero-extended, `lha` 2 bytes
  sign-extended, `lwz` 4 bytes. `lbzx rD, rA, rB` loads the byte at rA + rB, zero-extended.
- `stb` stores the low 1 byte of a register, `sth` the low 2 bytes, `stw` all 4. A store
  never touches the bytes next to it.
- `lwz r5, 4(r3)` reads the field at byte offset 4 of the struct r3 points to.

Arithmetic and the carry bit CA (only the instructions that say so change CA)
- `add rD, rA, rB` is rA + rB; `addi rD, rA, n` is rA + n.
- `subf rD, rA, rB` is rB - rA. The operands are reversed compared with the name.
- `extsb rD, rS` sign-extends the low byte of rS to 32 bits.
- `addc rD, rA, rB`: rD = rA + rB. CA = 1 when the unsigned sum is 2^32 or more, else 0.
- `adde rD, rA, rB`: rD = rA + rB + CA. CA = 1 when that unsigned sum is 2^32 or more.
- `addze rD, rA`: rD = rA + CA. CA = 1 when that unsigned sum is 2^32 or more.
- `subfc rD, rA, rB`: rD = rB - rA. CA = 1 when rB >= rA as unsigned numbers, else 0.
- `subfze rD, rA`: rD = ~rA + CA (~ is bitwise not). CA = 1 when that unsigned sum is 2^32
  or more.
- `srawi rD, rS, k`: rS shifted right by k, the top filled with copies of its sign bit. CA = 1
  when rS is negative and at least one 1 bit was shifted out, else 0.
- `srwi rD, rS, k`: rS shifted right by k, the top filled with zeros.
- Integer arithmetic wraps at 32 bits (your build uses -fwrapv). There are no floats.

Logic
- `or`, `xor` work on registers. `ori`, `xori` take a 16-bit unsigned constant.
- `andi. rD, rS, n` is rS & n (n a 16-bit unsigned constant); `andis. rD, rS, n` is
  rS & (n << 16). Both also compare the result with 0 (see below).

Rotates and masks. PowerPC numbers bits from the top: bit 0 is 0x80000000, bit 31 is 0x1.
- `rlwinm rD, rS, sh, mb, me`: rotate rS left by sh (bits that leave the top come back in at
  the bottom), then keep only bits mb to me; the other bits of rD are 0. Example:
  `rlwinm r4, r3, 4, 20, 27` keeps bits 20-27, the mask 0x00000FF0, so it is
  (r3 << 4) & 0xFF0. A mask one bit wider or narrower is a different function.
- `rlwimi rD, rS, sh, mb, me`: rotate rS left by sh, then replace bits mb to me of rD with the
  same bits of the rotated value. Every other bit of rD keeps its old value.

Compares and branches
- `cmpw rA, rB` compares as signed; `cmplw rA, rB` and `cmplwi rA, n` compare as unsigned.
  Each sets the condition bits LT, GT, EQ for "rA against the second operand".
- A dot form (`andi.`, `andis.`) compares its result with 0 as signed, setting the same bits.
- `blt`, `beq`, `bge`, `ble` branch when LT, EQ, not LT, not GT. `b` always branches.
- `mtctr rN` loads the count register; `bdz L` decrements it and branches when it reaches 0.
- A branch can jump into the middle of a loop. Follow the branches, not the order of the
  lines.

## The tests
run_tests builds your code, then runs every function twice on the same inputs: once as the
original machine code in a PowerPC emulator and once as your C++. Each function has one
test, named after it, with edge cases plus 200 random cases of typical data. The return
value, every field of the Acc and every byte of each buffer are compared, so a field the
original does not write must keep its old value. A function passes when all of its cases
match. A failure message gives the exact input and both results.

The final grade runs the same cases and more over the full input range of every argument,
struct field and buffer byte. Every one is compared with the original in the same way, so a
translation that passes run_tests can still fail the grade.
