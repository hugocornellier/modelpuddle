# decompile-003 maintainer notes

"Station": five small, independent helpers from a weather station's firmware, over one 20-byte
accumulator struct and raw sensor buffers (296-byte image, 74 instructions). It replaces
decompile-002, whose failures came from running out of time or context rather than from wrong
fixes. Design: bench-v2/pilots/DECOMPILE-REDESIGN-2026-12-13.md, Candidate A. Source:
secret/source/station.c (MIT, ours, written for this challenge).

| Function | Instructions | Draft | Trap (hidden unless noted) |
|---|---|---|---|
| acc_add | 16 | one wrong line: the carry (CARRY4) dropped from the high word | 64-bit total in two words (addc, adde with the srawi sign word); the 16-bit count wraps and sets ACC_WRAP |
| avg4 | 10 | one wrong line: loads typed as ushort | lha sign extension; srawi + addze is `/ 4` (toward zero), not `>> 2` |
| crc8 | 22 | one wrong line: no 8-bit mask after the shift | visible on typical data: the per-step mask (rlwinm 1,24,30); bit order |
| minmax | 18 | none (Ghidra failed) | the limit compare is cmplw on the sign-extended sample; ACC_HIGH is bit 0x20 (rlwimi 5,26,26) |
| pack | 8 | none (Ghidra failed) | subf order (lo - hi, visible), extsb then a 12-bit field (0xFFF << 4), flags >> 28 through rotlwi + rlwimi |

Spoiler, what the grade checks that run_tests does not: public inputs stay typical (samples 0
to 0x7FFF, totals that never carry, counters at most 0xFFF0, a threshold above every sample,
lo >= hi with a step under 128). The grade adds carries and borrows, the counter at 0xFFFF,
negative samples, thresholds of 0x80000000 and more and negative samples against them, and
steps that are negative as 8-bit values. A literal copy of the three drafts (with correct
minmax and pack) fails public crc8 only, and grade acc_add, avg4, crc8, acc_add_carry and
avg4_negative.

## Rebuild

From the repo root (tools/ppc unchanged; any Python with capstone and, for Ghidra, pyghidra):

    PPC_TOOLS_PYTHON=tools/ppc/venv/bin/python sh tools/ppc/build.sh challenges/decompile-003
    python3 challenges/decompile-003/scripts/split-listing.py challenges/decompile-003
    sh tools/ppc/ghidra_decompile.sh challenges/decompile-003    # needs a pyghidra venv

build.sh writes runner/image.bin, runner/image.json, repo/reference/listing.asm,
repo/reference/functions.tsv and secret/module.elf. split-listing.py splits listing.asm into
repo/reference/asm/<function>.asm (one file per function) and removes it. Ghidra's raw output
is correct in all five functions; the shipped decompiled.c is that output with three lines
changed (acc_add drops `+ (uint)CARRY4(uVar2,v)`, avg4's loads become `(uint)(ushort)`, crc8's
`(uVar1 & 0x7f) << 1` becomes `uVar1 << 1`), minmax and pack replaced by "decompilation
failed" stubs, and a two-line header. Ghidra refuses a project path with a `.`-prefixed
element, so from a worktree under `.claude/worktrees/` run ghidra_decompile.py from a copy
outside it.

## Tests and checks

- Public: tests/public/test_station.py (5 tests, one per function, named after it: edges plus
  200 seed-1 random cases each).
- Grade: secret/tests/grade/grade_station.py, config secret/tests/grade/config.json (10 tests:
  the 5 public names with every public case plus 1000 seed-2 full-range cases, and one
  targeted test per hidden trap: acc_add_carry, acc_add_count_wrap, avg4_negative,
  minmax_threshold_high_bit, pack_delta_sign).
- `PPC_PYTHON=<python with unicorn> scripts/verify.sh`: the readable repo passes
  scripts/size-check.sh (54,000 bytes in all, 11,000 per file), the stub scores 0/5 and 0/10,
  the solution and both alt-fixes score 5/5 and 10/10, each of the 13 invalid fixes fails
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
- The admin selftest picks the first sorted invalid fix, 01-crc8-no-mask, which fails both
  public and hidden (checkInvalidTranslation requires that).
- difficulty is the template's placeholder for an unlabelled draft; set it from pilot data.

## Originality

station.c, the tests, the ticket and every fix were written from scratch for this challenge.
CRC-8 with polynomial 0x31 is a public, widely documented checksum; no code was taken from
any firmware or other program, and the PowerPC is compiled here from our own C.
