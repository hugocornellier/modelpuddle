# decompile-002 maintainer notes

"Ledger": six functions over one struct (init, a ring-buffer post with flag updates, a clamped
backwards sum over the ring, a threshold mapping, a lock toggle, an FNV-style checksum), 424
bytes of PowerPC, no calls, globals or floats. Rung 2 of the ladder: counted loops, a
pre-incrementing pointer walk (lwzu), a rotate-and-mask bit trick and a split 32-bit constant.
Source: secret/source/ledger.c (MIT, ours). Rebuild with tools/ppc/build.sh and
tools/ppc/ghidra_decompile.sh; check with scripts/verify.sh (PPC_PYTHON=tools/ppc/venv/bin/python).

Calibration (2026-10-09, as decompile-001 before the ladder was reordered): qwen3.8:27b with
thinking reached 4/6 with layman prompting (checksum hashed `head` too, the lock toggle dropped
a `>> 1`), then looped re-reading the listing until the 64K window filled; devstral-small-2 0/6.
