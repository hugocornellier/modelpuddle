"""Differential tests for station.cpp (see runner/difftest.py). One test per function, named
after it. A case is the function's arguments (an Acc is hi, lo, n, min, max, flags, spare,
limit); the return value, the whole Acc and every buffer are compared after the call. These
are typical inputs: small non-negative samples, running totals and counters well below their
limits, an alarm threshold above every sample, short ASCII byte buffers, and radio words with a
small rising step and flags below 0x80000000."""
from difftest import Buf, FunctionTest, Int

ACC = "IIHhhBBI"
MASK32 = 0xFFFFFFFF


def racc(r, hi=None, lo=None, n=None, limit=None):
    return [r.getrandbits(32) if hi is None else hi,
            r.randint(0, 0x7FFFFFFF) if lo is None else lo,
            r.randint(0, 0xFFF0) if n is None else n,
            r.randint(-0x8000, 0x7FFF), r.randint(-0x8000, 0x7FFF),
            r.getrandbits(8), r.getrandbits(8),
            r.randint(0x8000, 0x7FFFFFFF) if limit is None else limit]


def acc_edges():
    out = []
    for hi in (0, 1, 0x7FFFFFFF, MASK32):
        for lo, v in ((0, 0), (0, 1), (5, 100), (0x7FFFFFFF, 0), (0x12345678, 0xFFFF), (0x40000000, 0x3FFFFFFF)):
            for n, flags in ((0, 0), (1, 0xFE), (0xFFF0, 0x01)):
                out.append(dict(a=[hi, lo, n, -5, 5, flags, 0x5A, 0x10000], v=v))
    return out


def racc_add(r):
    return dict(a=racc(r), v=r.randint(0, 0xFFFF) if r.random() < 0.7 else r.randint(0, 0x40000000))


def avg_edges():
    sets = [[0, 0, 0, 0], [1, 2, 3, 4], [1, 0, 0, 0], [3, 0, 0, 0], [0x7FFF] * 4, [0x7FFF, 0, 0, 1],
            [100, 200, 300, 401], [0x4000, 0x4000, 0x4000, 0x4000], [7, 7, 7, 6]]
    return [dict(p=s) for s in sets]


def ravg4(r):
    top = 0x7FFF if r.random() < 0.5 else 1000
    return dict(p=[r.randint(0, top) for _ in range(4)])


def crc_edges():
    data = [[0] * 12, [0x7F] * 12, list(range(1, 13)), [0x31, 0x40, 0x01, 0x7F, 0x7E, 0x55, 0x2A, 0x10, 0x42, 0x3D, 0x00, 0x20]]
    return [dict(p=p, n=n) for p in data for n in (0, 1, 2, 3, 8, 12)]


def rcrc8(r):
    return dict(p=[r.randint(0x20, 0x7E) if r.random() < 0.8 else r.randint(0, 0x7F) for _ in range(12)], n=r.randint(0, 12))


def minmax_edges():
    out = []
    for v in (0, 1, 0x7FFF, 100, 0x4000):
        for lo, hi in ((0, 0), (-0x8000, 0x7FFF), (5, 5), (-1, 1), (0x7FFF, -0x8000)):
            for flags in (0, 0x20, 0xFF, 0xDF):
                out.append(dict(a=[1, 2, 3, lo, hi, flags, 0x5A, 0x10000], v=v))
    return out


def rminmax(r):
    return dict(a=racc(r), v=r.randint(0, 0x7FFF) if r.random() < 0.7 else r.randint(0, 300))


def pack_edges():
    out = []
    for hi, lo in ((0, 0), (0, 1), (0, 127), (1, 128), (100, 200), (127, 254), (64, 64), (10, 137), (120, 121)):
        for flags in (1, 0xF, 0x10000000, 0x3FFFFFFF, 0x70000000, 0x7FFFFFFF, 0x12345678):
            out.append(dict(hi=hi, lo=lo, flags=flags))
    return out


def rpack(r):
    hi = r.randint(0, 127)
    return dict(hi=hi, lo=r.randint(hi, hi + 127), flags=r.randint(0, 0x7FFFFFFF))


def acc_add_test(name="acc_add", edge=acc_edges, rnd=racc_add):
    return FunctionTest(name, "acc_add", "t_acc_add", lambda c: [Buf("a", ACC, c["a"]), Int(c["v"])],
                        ret="none", edge=edge, rnd=rnd)


def avg4_test(name="avg4", edge=avg_edges, rnd=ravg4):
    return FunctionTest(name, "avg4", "t_avg4", lambda c: [Buf("p", "4h", c["p"])], ret="i32", edge=edge, rnd=rnd)


def crc8_test(name="crc8", edge=crc_edges, rnd=rcrc8):
    return FunctionTest(name, "crc8", "t_crc8", lambda c: [Buf("p", "12B", c["p"]), Int(c["n"])],
                        ret="u32", edge=edge, rnd=rnd)


def minmax_test(name="minmax", edge=minmax_edges, rnd=rminmax):
    return FunctionTest(name, "minmax", "t_minmax", lambda c: [Buf("a", ACC, c["a"]), Int(c["v"])],
                        ret="none", edge=edge, rnd=rnd)


def pack_test(name="pack", edge=pack_edges, rnd=rpack):
    return FunctionTest(name, "pack", "t_pack", lambda c: [Int(c["hi"]), Int(c["lo"]), Int(c["flags"])],
                        ret="u32", edge=edge, rnd=rnd)


TESTS = [acc_add_test(), avg4_test(), crc8_test(), minmax_test(), pack_test()]
