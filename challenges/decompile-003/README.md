# decompile-003 maintainer notes

"Station": five small, independent helpers from a weather station's firmware, over one 20-byte
accumulator struct and raw sensor buffers (316-byte image, 79 instructions). It replaces
decompile-002, whose failures came from running out of time or context rather than from wrong
fixes. Design: bench-v2/pilots/DECOMPILE-REDESIGN-2026-12-13.md, Candidate A, hardened on
2026-12-14 (difficulty hard). Source: secret/source/station.c (MIT, ours, written for this
challenge).

| Function | Instructions | Draft | Trap (all hidden) |
|---|---|---|---|
| acc_add | 16 | none (Ghidra failed) | 64-bit total in two words (addc, adde with the srawi 31 sign word); the 16-bit count wraps and sets ACC_WRAP |
| avg4 | 10 | one wrong line: loads typed as ushort | lha sign extension; srawi + addze rounds toward zero |
| crc8 | 23 | one wrong line: the byte XORed in zero-extended | extsb: bytes of 0x80 and more are sign-extended into the 32-bit CRC word and the right shifts walk the high bits down |
| minmax | 18 | none (Ghidra failed) | the limit compare is cmplw on the sign-extended sample; ACC_HIGH is bit 0x20 (rlwimi 5,26,26) |
| pack | 12 | none (Ghidra failed) | subf order (lo - hi), extsb then a 12-bit field, and the stale bit: an unsigned flags < head compare compiled branch-free as subfc + li 0 + subfze + subf (the carry idiom) |

Spoiler, what the grade checks that run_tests does not: public inputs stay typical (samples 0
to 0x7FFF, totals that never carry, counters at most 0xFFF0, a threshold above every sample,
crc8 bytes below 0x80, lo >= hi with a step under 128, flags below 0x80000000 and never equal
to the header). The grade adds carries and borrows, the counter at 0xFFFF, negative samples,
thresholds of 0x80000000 and more, crc8 bytes of 0x80 and more, negative 8-bit steps, and
flags equal to, just below and just above the header or with the top bit set. A literal copy
of the two drafts (with correct acc_add, minmax and pack) passes all of run_tests and fails
grade avg4, crc8, avg4_negative and crc8_signed_bytes.

On the carry idiom: clang -O1 turns every C compare form into cmplw plus a branch. Only the
borrow of an explicit 64-bit subtraction gives a branch-free form, and it comes out as
subfc + subfze rather than subfc + subfe. It is in pack.asm.

## Rebuild

From the repo root (tools/ppc unchanged; any Python with capstone and, for Ghidra, pyghidra):

    PPC_TOOLS_PYTHON=tools/ppc/venv/bin/python sh tools/ppc/build.sh challenges/decompile-003
    python3 challenges/decompile-003/scripts/split-listing.py challenges/decompile-003
    sh tools/ppc/ghidra_decompile.sh challenges/decompile-003    # needs a pyghidra venv

build.sh writes runner/image.bin, runner/image.json, repo/reference/listing.asm,
repo/reference/functions.tsv and secret/module.elf. split-listing.py splits listing.asm into
repo/reference/asm/<function>.asm (one file per function) and removes it. Ghidra's raw output
is correct in all five functions; the shipped decompiled.c is that output with two lines
changed (avg4's `(int)p[n]` loads become `(uint)(ushort)p[n]`, crc8's
`uVar1 ^ (int)(char)p[uVar2]` becomes `uVar1 ^ p[uVar2]`), acc_add, minmax and pack replaced
by "decompilation failed" stubs, and a two-line header. pyghidra needs a Python with the JIT
entitlement (a Homebrew python3.10 venv works); Apple's /usr/bin/python3 crashes the JVM with
SIGBUS. Ghidra refuses a project path with a `.`-prefixed
element, so from a worktree under `.claude/worktrees/` run ghidra_decompile.py from a copy
outside it.

## Tests and checks

- Public: tests/public/test_station.py (5 tests, one per function, named after it: edges plus
  200 seed-1 random cases each).
- Grade: secret/tests/grade/grade_station.py, config secret/tests/grade/config.json (12 tests:
  the 5 public names with every public case plus 1000 seed-2 full-range cases, and one
  targeted test per hidden trap: acc_add_carry, acc_add_count_wrap, avg4_negative,
  crc8_signed_bytes, minmax_threshold_high_bit, pack_delta_sign, pack_below_flag).
- `PPC_PYTHON=<python with unicorn> scripts/verify.sh`: the readable repo passes
  scripts/size-check.sh (54,000 bytes in all, 11,000 per file), the stub scores 0/5 and 0/12,
  the solution and the three alt-fixes score 5/5 and 12/12, each of the 16 invalid fixes fails
  exactly the tests listed in verify.sh, the faithful draft (secret/faithful-draft.patch)
  fails exactly its listed tests, and the four broken fixes (does not build, crashes, imports
  a forbidden symbol, hangs) give valid reports within the runner's SET_BUDGET.
- scripts/size-check.sh is generic: `size-check.sh <dir> <max total> <max per file>`.
- secret/TRACE.md maps each grade test to the ticket and the trap, lists the wrong fixes and
  records the mutation run. Full-source copies of every patch are in secret/full/ (patches
  are `diff -u` against repo/src/station.cpp).

## Publish notes

- Same image and runner as decompile-001 and decompile-002: modelpuddle-decompile-base:1
  (python:3.12-slim, g++, patch, unicorn 2.1.4). runner/difftest.py, ppcrun.py, host.cpp,
  puddle_report.py, scripts/run-tests.sh and scripts/grade-run.sh are byte-identical copies.
- The admin selftest picks the first sorted invalid fix, 01-pack-reversed-subf, which fails both
  public and hidden (checkInvalidTranslation requires that).
- difficulty is hard (set 2026-12-14 with the hardening); confirm it from pilot data.

## Originality

station.c, the tests, the ticket and every fix were written from scratch for this challenge.
CRC-8 with polynomial 0x31 is a public, widely documented checksum; no code was taken from
any firmware or other program, and the PowerPC is compiled here from our own C.
