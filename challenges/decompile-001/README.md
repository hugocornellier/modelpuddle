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

A translation that does not build (compile error, import gate) is an ordinary failed grade:
every function is reported failed with the build's message, never a suite with no assertions,
which the grading server rejects as invalid_test_report. The server gives one container 120 s
for both sets, so each set has a 50 s SET_BUDGET (build and every function), a hung host
process is killed after 15 s (difftest.HOST_TIMEOUT) and the functions after it still run.
verify.sh checks four broken fixes in secret/broken-fixes (build error, crash, forbidden
import, hang): each must fail exactly its listed functions, in a report the server accepts,
within the budget.
