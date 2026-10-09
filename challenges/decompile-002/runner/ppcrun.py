#!/usr/bin/env python3
"""Runs the challenge's PowerPC machine image (runner/image.bin, described by image.json)
under Unicorn, one function call at a time.

Layout: the image at its link base; a stack; a scratch region for the test's buffers; and a
return address the emulator stops at. Calls follow the 32-bit PowerPC SysV ABI: integer and
pointer arguments in r3..r10, the result in r3, LR holding the return address.
"""
import json
import pathlib

from unicorn import UC_ARCH_PPC, UC_MODE_32, UC_MODE_BIG_ENDIAN, Uc, UcError
from unicorn import ppc_const as P

RETURN_ADDR = 0x7FFF0000
STACK_BASE, STACK_SIZE = 0x7F000000, 0x100000
SCRATCH_BASE, SCRATCH_SIZE = 0x7D000000, 0x400000
GPR = [getattr(P, f"UC_PPC_REG_{i}") for i in range(32)]


class PPC:
    def __init__(self, runner_dir):
        d = pathlib.Path(runner_dir)
        meta = json.loads((d / "image.json").read_text())
        code = (d / meta["code"]).read_bytes()
        self.base = meta["base"]
        self.symbols = {name: v["address"] for name, v in meta["symbols"].items()}
        uc = Uc(UC_ARCH_PPC, UC_MODE_32 | UC_MODE_BIG_ENDIAN)
        uc.mem_map(self.base, max((len(code) + 0xFFF) & ~0xFFF, 0x1000))
        uc.mem_write(self.base, code)
        uc.mem_map(STACK_BASE, STACK_SIZE)
        uc.mem_map(SCRATCH_BASE, SCRATCH_SIZE)
        uc.mem_map(RETURN_ADDR & ~0xFFF, 0x1000)
        self.uc = uc
        self.high = SCRATCH_BASE
        self.reset_scratch()

    def reset_scratch(self):
        """Zero the scratch used so far; the next alloc starts at the bottom again."""
        if self.high > SCRATCH_BASE:
            self.uc.mem_write(SCRATCH_BASE, b"\0" * (self.high - SCRATCH_BASE))
        self.top = SCRATCH_BASE

    def alloc(self, data):
        addr = (self.top + 15) & ~15
        data = bytes(data)
        if addr + len(data) > SCRATCH_BASE + SCRATCH_SIZE:
            raise MemoryError("scratch exhausted")
        self.uc.mem_write(addr, data)
        self.top = addr + len(data)
        self.high = max(self.high, self.top)
        return addr

    def read(self, addr, n):
        return bytes(self.uc.mem_read(addr, n))

    def call(self, name, args, max_insns=20_000_000):
        """Call the image's function `name` with integer/pointer args; returns r3."""
        if name not in self.symbols:
            raise KeyError(f"no function {name} in the image")
        if len(args) > 8:
            raise ValueError("at most 8 register arguments are supported")
        uc = self.uc
        sp = STACK_BASE + STACK_SIZE - 0x1000
        uc.mem_write(sp, b"\0" * 0x400)
        for i, a in enumerate(args):
            uc.reg_write(GPR[3 + i], a & 0xFFFFFFFF)
        uc.reg_write(GPR[1], sp)
        uc.reg_write(P.UC_PPC_REG_LR, RETURN_ADDR)
        uc.reg_write(P.UC_PPC_REG_MSR, 0x2000)
        try:
            uc.emu_start(self.symbols[name], RETURN_ADDR, timeout=10_000_000, count=max_insns)
        except UcError as e:
            raise RuntimeError(f"the original faulted: {e} at pc={uc.reg_read(P.UC_PPC_REG_PC):#x}") from None
        if uc.reg_read(P.UC_PPC_REG_PC) != RETURN_ADDR:
            raise RuntimeError("the original did not return within the instruction budget")
        return uc.reg_read(GPR[3])
