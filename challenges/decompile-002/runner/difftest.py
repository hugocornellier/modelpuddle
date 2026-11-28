#!/usr/bin/env python3
"""Differential tests: the original PowerPC function (ppcrun, Unicorn) against the player's
C++ build (a shared library of extern "C" wrappers), same inputs, compared result by result.
Byte order is handled here: buffers are packed big-endian for the PowerPC side and native for
the host, from the same Python values.

The player's library never runs in this process. runner/host (host.cpp) loads it in a child
process that receives only each case's inputs and returns only its outputs, and it has exited
before the original runs, so the child cannot read the expected results from anywhere."""
import os
import random
import re
import signal
import struct
import subprocess
import tempfile

import ppcrun

HOST_TIMEOUT = 5  # under puddle_report.FUNCTION_TIMEOUT; a real host run takes milliseconds, and five grade tests call track_get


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


class HostError(Exception):
    """The player's process failed as a whole (crash, hang or early exit)."""


class FunctionTest:
    """One function: `sym` in the image, `host` the extern "C" wrapper; args(case) lists Buf
    and Int items in call order; ret is "u32", "i32" or "none"; every Buf is compared after
    the call unless `compare` names a subset."""

    def __init__(self, name, sym, host, args, ret="u32", edge=None, rnd=None, compare=None):
        self.name, self.sym, self.host, self.args, self.ret = name, sym, host, args, ret
        self.edge, self.rnd, self.compare = edge or (lambda: []), rnd, compare

    def request(self, items):
        """The host's request line: the wrapper's name and the inputs, nothing else."""
        parts = [self.host]
        for it in items:
            parts.append("b" + struct.pack("<" + it.fmt, *it.values).hex() if isinstance(it, Buf) else f"i{s32(it.value)}")
        return " ".join(parts)

    def run(self, emu, items, hres, hraw):
        addrs, pargs = {}, []
        for it in items:
            if isinstance(it, Buf):
                addrs[it.name] = emu.alloc(struct.pack(">" + it.fmt, *it.values))
                pargs.append(addrs[it.name])
            else:
                pargs.append(u32(it.value))
        r3 = emu.call(self.sym, pargs)
        pbufs = {it.name: struct.unpack(">" + it.fmt, emu.read(addrs[it.name], it.size)) for it in items if isinstance(it, Buf)}
        bufs = [it for it in items if isinstance(it, Buf)]
        hbufs = {it.name: raw for it, raw in zip(bufs, hraw)}
        mism = []
        if self.ret != "none":
            pv, hv = (u32(r3), u32(hres)) if self.ret == "u32" else (s32(r3), s32(hres))
            if pv != hv:
                mism.append(f"return value: original {pv:#x}, yours {hv:#x}" if self.ret == "u32" else f"return value: original {pv}, yours {hv}")
        for it in bufs:
            if self.compare is not None and it.name not in self.compare:
                continue
            hv = struct.unpack("<" + it.fmt, hbufs[it.name])
            pv = pbufs[it.name]
            if pv != hv:
                offs = element_offsets(it.fmt)
                diffs = [i for i in range(len(pv)) if pv[i] != hv[i]]
                parts = [f"{it.name}+{offs[i]:#x}: original {pv[i]:#x}, yours {hv[i]:#x}" for i in diffs[:4]]
                if len(diffs) > 4:
                    parts.append(f"{len(diffs) - 4} more fields differ")
                mism.append("; ".join(parts))
        return mism


def run_host(host, lib, lines, nbufs):
    """Runs every request in one child process; returns [(r3, [raw bytes per Buf])]."""
    with tempfile.TemporaryDirectory(prefix="decompile-host-") as cwd:
        try:
            p = subprocess.run([host, lib], input="".join(ln + "\n" for ln in lines), capture_output=True,
                               text=True, timeout=HOST_TIMEOUT, cwd=cwd, env={"PATH": "/usr/bin:/bin"})
        except subprocess.TimeoutExpired:
            raise HostError(f"timed out after {HOST_TIMEOUT} s (an endless loop?)")
    if p.returncode < 0:
        raise HostError(f"your code crashed the test process ({signal.Signals(-p.returncode).name})")
    out = p.stdout.splitlines()
    if p.returncode != 0 or len(out) != len(lines):
        raise HostError(f"your code ended the test process early (exit status {p.returncode}, "
                        f"{len(out)} of {len(lines)} cases answered)")
    results = []
    for ln, n in zip(out, nbufs):
        f = ln.split(" ")
        if len(f) != n + 1:
            raise HostError("your code wrote to the test process's output")
        results.append((int(f[0]), [b"" if x == "-" else bytes.fromhex(x) for x in f[1:]]))
    return results


class Runner:
    def __init__(self, runner_dir, host, lib):
        self.runner_dir, self.host, self.lib = runner_dir, os.path.abspath(host), os.path.abspath(lib)

    def run_test(self, test, n_random, seed):
        rnd = random.Random(seed)
        cases = list(test.edge()) + [test.rnd(rnd) for _ in range(n_random)]
        items = [test.args(case) for case in cases]
        nbufs = [sum(isinstance(it, Buf) for it in its) for its in items]
        answers = run_host(self.host, self.lib, [test.request(its) for its in items], nbufs)
        # The original runs only now, after the player's process has exited.
        emu = ppcrun.PPC(self.runner_dir)
        fails = []
        for i, (case, its, (hres, hraw)) in enumerate(zip(cases, items, answers)):
            emu.reset_scratch()
            mism = test.run(emu, its, hres, hraw)
            if mism:
                fails.append((i, case, mism))
        return len(cases) - len(fails), len(cases), fails
