# decompile-002 maintainer notes

"Track": a delta codec for a stream of sensor readings, three functions over a 12-byte struct
(464-byte image, about 116 instructions). track_check folds bytes into a rotate-xor check word;
track_put writes the zigzag-coded difference from the previous reading as LEB128 (seven bits
per byte, low bits first) and updates check, last and a 16-bit count with a wrap flag;
track_get reads one back, at most five bytes, and flags a malformed sequence. Rung 2 of the
ladder (medium): Meter's field reads, writes and flags, plus a loop, a call, shifts whose
signedness matters, a width limit and a counter wrap. Source: secret/source/track.c (MIT,
ours, written for this challenge).

Spoiler, what the grade checks that run_tests does not: put's zigzag and loop are unsigned
(z >= 2^31 must take five bytes); get's zigzag decode shifts logically; a fifth byte's bits
above bit 31 are dropped; a malformed sequence (five continuation bytes) still updates the
check word over all five bytes, sets TRACK_BAD, returns 0 and leaves last, count and *value
alone; the count wraps at 16 bits and the wrap (the listing tests bit 16 of count + 1 with
`andis.`) sets TRACK_WRAP. Public inputs stay typical: |delta| at most 2^29, count at most
0xFFF0, valid encodings only. Ghidra's draft is correct in every function (a literal
transcription scores 9/9); the hidden tests catch translations that "clean it up" and lose a
width or a branch.

## Rebuild

From the repo root:

    PPC_TOOLS_PYTHON=tools/ppc/venv/bin/python sh tools/ppc/build.sh challenges/decompile-002
    sh tools/ppc/ghidra_decompile.sh challenges/decompile-002    # needs a pyghidra venv

build.sh writes runner/image.bin, runner/image.json, repo/reference/listing.asm,
repo/reference/functions.tsv and secret/module.elf. Ghidra refuses a project path with a
`.`-prefixed element, so from a worktree under `.claude/worktrees/` run ghidra_decompile.py
from a copy outside it (with secret/module.elf and secret/ghidra-signatures.txt) and copy
the resulting decompiled.c into repo/reference/.

## Tests and checks

- Public: tests/public/test_track.py (3 tests: edges plus 200 seed-1 random cases each).
- Grade: secret/tests/grade/grade_track.py, config secret/tests/grade/config.json (9 tests:
  the 3 public ones with every public case plus 1000 seed-2 cases, and 6 that go past
  typical inputs). runner/puddle_report.py loads the grade config's "test_module" from the
  grade directory, so the hidden module never ships in the player's repo.
- Isolation: the player's library never runs in the test process. puddle_report.py builds
  runner/host.cpp, and difftest.py sends each test's inputs to that child process, which
  loads the library, answers with the outputs and exits before the emulator runs, so no
  expected result exists while the player's code runs. On top of that, check_imports
  rejects a translation whose objects import any C symbol outside the runtime allowlist
  (dlsym, exit, printf and so on); the grade set fails closed when the grader has no nm.
- `PPC_PYTHON=tools/ppc/venv/bin/python scripts/verify.sh`: the stub scores 0/3 and 0/9, the
  solution and both alt-fixes (rewritten, sized) score 3/3 and 9/9, and each invalid fix fails
  exactly the tests listed in verify.sh. Four broken fixes (secret/broken-fixes: one that
  does not build, one that crashes, one the import gate rejects, one that hangs) must still
  give a valid report that fails the listed tests, each set within the runner's SET_BUDGET,
  and every report is checked the way the grading server counts it (one assertion per test,
  no suite without assertions). The server gives one container 120 s for both sets, so each
  set has 50 s for its build and every test, and a hung host process is killed after 5 s
  (difftest.HOST_TIMEOUT; five grade tests call track_get). secret/TRACE.md maps each
  grade test to the ticket sentence it enforces, lists the wrong fixes and records the
  mutation run.
- Full-source copies of every patch are in secret/full/ (patches are made from them with
  `diff -u` against repo/src/track.cpp).

## Publish notes

- Same image as decompile-001: modelpuddle-decompile-base:1 (python:3.12-slim, g++, patch,
  unicorn 2.1.4). Nothing new is needed: the import gate needs nm, which Debian's gcc
  pulls in through binutils (the runner also tries `<gcc -dumpmachine>-nm`).
- The admin selftest picks the first sorted invalid fix, 01-zigzag-xor-low-bit, which fails
  both public and hidden (checkInvalidTranslation requires that). 02 to 06 pass public and
  fail only hidden tests.

## Originality

track.c, the tests, the ticket and every fix were written from scratch for this challenge.
Zigzag and LEB128 are public-domain encoding ideas; no code was taken from any codec, game,
firmware or other program, and the PowerPC is compiled here from our own C.
