"""Differential tests for track.cpp (see runner/difftest.py). A case is one Track (last,
check, count, flags, spare) plus the function's other arguments; the return value, the whole
struct and every buffer are compared after the call. These are typical inputs: readings
within about half a billion of each other, counters below their limit, and byte sequences
that track_put itself writes."""
from difftest import Buf, FunctionTest, Int

TRACK = "iIHBB"
CHECKS = [0, 1, 0x80000000, 0xFFFFFFFF, 0x12345678, 0x0BADF00D]
DELTAS = [0, 1, -1, 2, -2, 63, -64, 64, -65, 100, -100, 8191, -8192, 8192, -8193, 0xFFFFF, -0x100000,
          0x7FFFFFF, -0x8000000, 0x8000000, -0x8000001, 0x1FFFFFFF, -0x20000000]
LASTS = [0, 1, -1, 1000, -1000, 0x0FFFFFFF, -0x10000000]


def encode(d):
    """The bytes track_put writes for a delta d (a 32-bit signed value)."""
    z = ((d << 1) ^ (d >> 31)) & 0xFFFFFFFF
    out = []
    while z >= 0x80:
        out.append((z & 0x7F) | 0x80)
        z >>= 7
    out.append(z)
    return out


def fill(r, data, size=8):
    return list(data) + [r.getrandbits(8) for _ in range(size - len(data))]


def rlast(r):
    k = r.random()
    if k < 0.5:
        return r.randint(-1000, 1000)
    if k < 0.8:
        return r.randint(-0x100000, 0x100000)
    return r.randint(-0x10000000, 0x10000000)


def rdelta(r):
    k = r.random()
    if k < 0.3:
        return r.randint(-64, 64)
    if k < 0.55:
        return r.randint(-10000, 10000)
    if k < 0.75:
        return r.randint(-0x200000, 0x200000)
    if k < 0.9:
        return r.randint(-0x20000000, 0x20000000)
    return r.choice(DELTAS)


def rtrack(r, last=None, count=None):
    flags = r.getrandbits(8) if r.random() < 0.25 else r.randrange(4)
    if count is None:
        count = r.randint(0, 20) if r.random() < 0.5 else r.randint(0, 0xFFF0)
    return [rlast(r) if last is None else last, r.getrandbits(32), count, flags, r.getrandbits(8)]


def check_cases():
    out = []
    data = [[0] * 8, [0xFF] * 8, list(range(1, 9)), [0x80, 0x7F, 0x01, 0xFE, 0x55, 0xAA, 0x10, 0xEF]]
    for check in CHECKS:
        for p in data:
            for n in (0, 1, 2, 5, 8, -1, -8, -0x80000000):
                out.append(dict(check=check, p=p, n=n))
    return out


def track_edges():
    out = []
    for last in LASTS:
        for count, flags in ((0, 0), (0x1234, 3), (0xFFFE, 0xFC)):
            out.append([last, 0x12345678, count, flags, 0x5A])
    return out


def put_cases():
    return [dict(t=t, out=[0xEE] * 8, value=t[0] + d) for t in track_edges() for d in DELTAS]


def get_cases():
    return [{"t": t, "in": encode(d) + [0xEE] * (8 - len(encode(d))), "value": [0x7EADBEEF]} for t in track_edges() for d in DELTAS]


def rcheck(r):
    return dict(check=r.getrandbits(32), p=fill(r, []), n=r.randint(-2, 8))


def rput(r):
    t = rtrack(r)
    return dict(t=t, out=fill(r, []), value=t[0] + rdelta(r))


def rget(r):
    return {"t": rtrack(r), "in": fill(r, encode(rdelta(r))), "value": [r.randint(-0x80000000, 0x7FFFFFFF)]}


def check_test(name="track_check", edge=check_cases, rnd=rcheck):
    return FunctionTest(name, "track_check", "t_track_check", lambda c: [Int(c["check"]), Buf("p", "8B", c["p"]), Int(c["n"])],
                        ret="u32", edge=edge, rnd=rnd)


def put_test(name="track_put", edge=put_cases, rnd=rput):
    return FunctionTest(name, "track_put", "t_track_put", lambda c: [Buf("t", TRACK, c["t"]), Buf("out", "8B", c["out"]), Int(c["value"])],
                        ret="i32", edge=edge, rnd=rnd)


def get_test(name="track_get", edge=get_cases, rnd=rget):
    return FunctionTest(name, "track_get", "t_track_get", lambda c: [Buf("t", TRACK, c["t"]), Buf("in", "8B", c["in"]), Buf("value", "i", c["value"])],
                        ret="i32", edge=edge, rnd=rnd)


TESTS = [check_test(), put_test(), get_test()]
