# decompile-001 maintainer notes

"Meter": five tiny functions over a 12-byte struct (reset leaving one field alone, an add
gated by a flag that sets another flag at a limit, a clamped difference, a flag test, a
two-threshold mapping). Rung 1 of the ladder: field reads and writes, flags and comparisons,
no loops, no calls, no bit tricks. Source: secret/source/meter.c (MIT, ours). Rebuild with
tools/ppc/build.sh and tools/ppc/ghidra_decompile.sh; check with scripts/verify.sh
(PPC_PYTHON=tools/ppc/venv/bin/python). The grade set is secret/tests/grade/config.json.

The player's library never runs in the test process: puddle_report.py builds runner/host.cpp,
and difftest.py sends each test's inputs to that child process, which answers with the outputs
and exits before the emulator runs, so no expected result exists while the player's code runs.
On top of that, check_imports rejects a translation that imports any C symbol outside the
runtime allowlist (dlsym, exit, printf and so on); the grade set fails closed without nm,
which the base image gets through g++ and binutils.
