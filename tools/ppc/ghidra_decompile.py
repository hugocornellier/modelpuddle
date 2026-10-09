#!/usr/bin/env python3
"""ghidra_decompile.py module.elf out.c [signatures.txt]: import the ELF into a throwaway Ghidra project
(tools/ppc/.ghidra), analyze, and write every function's pseudo-C, one section per function.
Run with a Python that has pyghidra, GHIDRA_INSTALL_DIR and JAVA_HOME set."""
import pathlib
import re
import sys

import pyghidra

elf, out = pathlib.Path(sys.argv[1]).resolve(), pathlib.Path(sys.argv[2])
proj = pathlib.Path(__file__).resolve().parent / "ghidra-project"
proj.mkdir(exist_ok=True)
pyghidra.start()
from ghidra.app.decompiler import DecompInterface  # noqa: E402
from ghidra.util.task import ConsoleTaskMonitor  # noqa: E402

sigs = pathlib.Path(sys.argv[3]).read_text().splitlines() if len(sys.argv) > 3 else []
with pyghidra.open_program(str(elf), project_location=str(proj), project_name="decompile", analyze=True,
                           language="PowerPC:BE:32:default", compiler="default") as flat:
    program = flat.getCurrentProgram()
    if sigs:
        # Apply the prototypes the player's header gives (names, plain int types), so the
        # pseudo-C shows every argument instead of guessing from register use.
        from ghidra.app.cmd.function import ApplyFunctionSignatureCmd
        from ghidra.app.util.cparser.C import CParserUtils
        from ghidra.app.services import DataTypeManagerService
        from ghidra.program.model.symbol import SourceType
        from jpype import JObject
        by_name = {str(f.getName()): f for f in program.getFunctionManager().getFunctions(True)}
        flat.start()
        try:
            for line in sigs:
                line = line.strip().rstrip(";")
                if not line:
                    continue
                name = line.split("(")[0].split()[-1].lstrip("*")
                sig = CParserUtils.parseSignature(JObject(None, DataTypeManagerService), program, line)
                if not ApplyFunctionSignatureCmd(by_name[name].getEntryPoint(), sig, SourceType.USER_DEFINED).applyTo(program):
                    raise RuntimeError("could not apply " + line)
        finally:
            flat.end(True)
    ifc = DecompInterface()
    ifc.openProgram(program)
    parts = []
    for f in program.getFunctionManager().getFunctions(True):
        if f.isThunk() or f.isExternal():
            continue
        res = ifc.decompileFunction(f, 60, ConsoleTaskMonitor())
        text = res.getDecompiledFunction().getC() if res.decompileCompleted() else "/* decompile failed */\n"
        text = re.sub(r"/\* WARNING: Unknown calling convention[^\n]*\n\n?", "", text)
        size = f.getBody().getNumAddresses()
        parts.append(f"// ==== {f.getName()} @ {f.getEntryPoint()} size {size}\n\n{text.strip()}\n\n")
    out.write_text("".join(parts))
print(f"{len(parts)} functions decompiled")
