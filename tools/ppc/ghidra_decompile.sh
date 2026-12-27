#!/bin/sh
# ghidra_decompile.sh <challenge dir>: writes repo/reference/decompiled.c from secret/module.elf.
set -eu
C=$(CDPATH= cd "$1" && pwd)
T=$(CDPATH= cd "$(dirname "$0")" && pwd)
export GHIDRA_INSTALL_DIR=${GHIDRA_INSTALL_DIR:-/opt/homebrew/opt/ghidra/libexec}
export JAVA_HOME=${JAVA_HOME:-/opt/homebrew/opt/openjdk@21}
PY=${PPC_GHIDRA_PYTHON:-"$T/venv/bin/python"}
rm -rf "$T/ghidra-project"   # a fresh project each time, so the right ELF is imported
"$PY" -I "$T/ghidra_decompile.py" "$C/secret/module.elf" "$C/repo/reference/decompiled.c" "$C/secret/ghidra-signatures.txt"
