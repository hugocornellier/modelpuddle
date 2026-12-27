#!/bin/sh
# build.sh <challenge dir>: compiles secret/source/*.c to a flat PowerPC image under
# runner/ (image.bin + image.json), and writes repo/reference/listing.asm and functions.tsv.
set -eu
C=$(CDPATH= cd "$1" && pwd)
T=$(CDPATH= cd "$(dirname "$0")" && pwd)
LLVM=/opt/homebrew/opt/llvm/bin
PY=${PPC_TOOLS_PYTHON:-"$T/venv/bin/python"}
B=$(mktemp -d)
"$LLVM/clang" --target=powerpc-unknown-linux-gnu -O1 -fwrapv -ffreestanding -fno-builtin -fno-pic -fno-pie \
  -fno-asynchronous-unwind-tables -fno-stack-protector -fomit-frame-pointer -fno-jump-tables \
  -Wall -Wextra -c "$C"/secret/source/*.c -o "$B/module.o"
"${LLD:-/opt/homebrew/opt/lld/bin/ld.lld}" -static -T "$T/linker.ld" -o "$B/module.elf" "$B/module.o"
"$LLVM/llvm-objcopy" -O binary "$B/module.elf" "$C/runner/image.bin"
"$LLVM/llvm-nm" -S --defined-only "$B/module.elf" > "$B/symbols.txt"
"$PY" -I "$T/listing.py" "$C/runner/image.bin" "$B/symbols.txt" "$C/runner/image.json" "$C/repo/reference/listing.asm" "$C/repo/reference/functions.tsv"
cp "$B/module.elf" "$C/secret/module.elf"
rm -rf "$B"
echo "built $(wc -c < "$C/runner/image.bin") bytes of PowerPC code"
