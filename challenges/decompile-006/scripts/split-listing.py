#!/usr/bin/env python3
"""split-listing.py <challenge dir>: splits repo/reference/listing.asm (written by
tools/ppc/build.sh) into one file per function, repo/reference/asm/<name>.asm, and removes the
combined listing, so each read returns one small function."""
import pathlib
import sys

ref = pathlib.Path(sys.argv[1]) / "repo" / "reference"
listing = ref / "listing.asm"
out = ref / "asm"
out.mkdir(exist_ok=True)
for old in out.glob("*.asm"):
    old.unlink()
for block in listing.read_text().strip().split("\n\n"):
    name = block.split()[2]
    (out / f"{name}.asm").write_text(block.strip() + "\n")
    print(f"{name}: {sum(1 for ln in block.splitlines() if ln.startswith('0x'))} instructions")
listing.unlink()
