#!/usr/bin/env python3
"""listing.py image.bin symbols.txt image.json listing.asm functions.tsv

Writes the emulator's image description (base, symbols with sizes), the Capstone listing of
every function, and the function table. Symbols come from `llvm-nm -S` on the linked ELF."""
import json
import sys

from capstone import CS_ARCH_PPC, CS_MODE_32, CS_MODE_BIG_ENDIAN, Cs

BASE = 0x10000000
image_path, symbols_path, json_path, listing_path, tsv_path = sys.argv[1:6]
code = open(image_path, "rb").read()
funcs = []
for line in open(symbols_path):
    parts = line.split()
    if len(parts) == 4 and parts[2] in ("T", "t"):
        funcs.append((int(parts[0], 16), int(parts[1], 16), parts[3]))
funcs.sort()
md = Cs(CS_ARCH_PPC, CS_MODE_32 | CS_MODE_BIG_ENDIAN)
names = {a: n for a, _, n in funcs}
with open(listing_path, "w") as out, open(tsv_path, "w") as tsv:
    tsv.write("address\tsize\tname\n")
    for addr, size, name in funcs:
        tsv.write(f"0x{addr:08x}\t{size}\t{name}\n")
        out.write(f"; ==== {name} @ 0x{addr:08x} size {size}\n")
        body = code[addr - BASE:addr - BASE + size]
        for ins in md.disasm(body, addr):
            note = ""
            if ins.mnemonic in ("bl", "b") and ins.op_str.startswith("0x"):
                target = int(ins.op_str, 16)
                if target in names:
                    note = f"  ; {names[target]}"
            out.write(f"0x{ins.address:08x}: {ins.mnemonic:<8} {ins.op_str}{note}\n")
        out.write("\n")
json.dump({"base": BASE, "code": "image.bin", "size": len(code),
           "symbols": {n: {"address": a, "size": s} for a, s, n in funcs}}, open(json_path, "w"), indent=1)
print(f"{len(funcs)} functions, {len(code)} bytes")
