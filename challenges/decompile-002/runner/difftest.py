#!/usr/bin/env python3
"""Differential tests: the original PowerPC function (ppcrun, Unicorn) against the player's
C++ build (ctypes on a shared library of extern "C" wrappers), same inputs, compared result
by result. Byte order is handled here: buffers are packed big-endian for the PowerPC side and
native for the host, from the same Python values."""
import ctypes
import random
import re
import struct

import ppcrun


def s32(v):
    return ((v + 0x80000000) & 0xFFFFFFFF) - 0x80000000


def u32(v):
    return v & 0xFFFFFFFF


class Buf:
    """A pointer argument: a buffer of struct-packed values (fmt without byte order)."""

    def __init__(self, name, fmt, values):
        self.name, self.fmt, self.values = name, fmt, list(values)
        self.size = struct.calcsize("<" + fmt)


class Int:
    """A 32-bit integer argument."""

    def __init__(self, value):
        self.value = value


def element_offsets(fmt):
    offs, pos = [], 0
    for count, code in re.findall(r"(\d*)([xcbB?hHiIlLqQ])", fmt):
        n = int(count) if count else 1
        size = struct.calcsize("<" + code)
        for _ in range(n):
            if code != "x":
                offs.append(pos)
            pos += size
    return offs


RET = {"u32": ctypes.c_uint32, "i32": ctypes.c_int32, "none": None}


class FunctionTest:
    """One function: `sym` in the image, `host` the extern "C" wrapper; args(case) lists Buf
    and Int items in call order; ret is "u32", "i32" or "none"; every Buf is compared after
    the call unless `compare` names a subset."""

    def __init__(self, name, sym, host, args, ret="u32", edge=None, rnd=None, compare=None):
        self.name, self.sym, self.host, self.args, self.ret = name, sym, host, args, ret
        self.edge, self.rnd, self.compare = edge or (lambda: []), rnd, compare

    def run(self, emu, lib, case):
        items = self.args(case)
        addrs, pargs = {}, []
        for it in items:
            if isinstance(it, Buf):
                addrs[it.name] = emu.alloc(struct.pack(">" + it.fmt, *it.values))
                pargs.append(addrs[it.name])
            else:
                pargs.append(u32(it.value))
        r3 = emu.call(self.sym, pargs)
        pbufs = {it.name: struct.unpack(">" + it.fmt, emu.read(addrs[it.name], it.size)) for it in items if isinstance(it, Buf)}
        hbufs = {it.name: ctypes.create_string_buffer(struct.pack("<" + it.fmt, *it.values), it.size) for it in items if isinstance(it, Buf)}
        fn = lib[self.host]
        fn.restype = RET[self.ret]
        fn.argtypes = [ctypes.c_void_p if isinstance(it, Buf) else ctypes.c_int32 for it in items]
        hres = fn(*[ctypes.cast(hbufs[it.name], ctypes.c_void_p) if isinstance(it, Buf) else ctypes.c_int32(s32(it.value)) for it in items])
        mism = []
        if self.ret != "none":
            pv, hv = (u32(r3), u32(hres)) if self.ret == "u32" else (s32(r3), s32(hres))
            if pv != hv:
                mism.append(f"return value: original {pv:#x}, yours {hv:#x}" if self.ret == "u32" else f"return value: original {pv}, yours {hv}")
        for it in items:
            if not isinstance(it, Buf) or (self.compare is not None and it.name not in self.compare):
                continue
            hv = struct.unpack("<" + it.fmt, hbufs[it.name].raw[:it.size])
            pv = pbufs[it.name]
            if pv != hv:
                offs = element_offsets(it.fmt)
                diffs = [i for i in range(len(pv)) if pv[i] != hv[i]]
                parts = [f"{it.name}+{offs[i]:#x}: original {pv[i]:#x}, yours {hv[i]:#x}" for i in diffs[:4]]
                if len(diffs) > 4:
                    parts.append(f"{len(diffs) - 4} more fields differ")
                mism.append("; ".join(parts))
        return mism


class Runner:
    def __init__(self, runner_dir, shim):
        self.emu = ppcrun.PPC(runner_dir)
        self.lib = ctypes.CDLL(str(shim))

    def run_test(self, test, n_random, seed):
        rnd = random.Random(seed)
        cases = list(test.edge()) + [test.rnd(rnd) for _ in range(n_random)]
        fails = []
        for i, case in enumerate(cases):
            self.emu.reset_scratch()
            mism = test.run(self.emu, self.lib, case)
            if mism:
                fails.append((i, case, mism))
        return len(cases) - len(fails), len(cases), fails
