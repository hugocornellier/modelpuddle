# decompile-001 maintainer notes

"Meter": five tiny functions over a 12-byte struct (reset leaving one field alone, an add
gated by a flag that sets another flag at a limit, a clamped difference, a flag test, a
two-threshold mapping). Rung 1 of the ladder: field reads and writes, flags and comparisons,
no loops, no calls, no bit tricks. Source: secret/source/meter.c (MIT, ours). Rebuild with
tools/ppc/build.sh and tools/ppc/ghidra_decompile.sh; check with scripts/verify.sh
(PPC_PYTHON=tools/ppc/venv/bin/python). The grade set is secret/tests/grade/config.json.
