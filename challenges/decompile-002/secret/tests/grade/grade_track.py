"""Grade tests for decompile-002 (server only). The first three are the public tests with the
public cases (edges plus the 200 seed-1 random cases) and then the grade set's own random
cases; the rest add the inputs the ticket says the grade also runs. secret/TRACE.md maps each
test to the ticket sentence it enforces."""
import random

import test_track as pub

INT_MIN, INT_MAX = -0x80000000, 0x7FFFFFFF
PUBLIC_SEED, PUBLIC_RANDOM = 1, 200


def s32(v):
    return ((v + 0x80000000) & 0xFFFFFFFF) - 0x80000000


def with_public(edge, rnd):
    """The public cases exactly as run_tests runs them, so the grade set includes them."""
    def cases():
        r = random.Random(PUBLIC_SEED)
        return list(edge()) + [rnd(r) for _ in range(PUBLIC_RANDOM)]
    return cases


def rfull(r):
    k = r.random()
    if k < 0.5:
        return r.randint(INT_MIN, INT_MAX)
    if k < 0.8:
        return r.choice([INT_MIN, INT_MAX, 0, -1, 1, 0x40000000, -0x40000000, 0x3FFFFFFF, -0x40000001])
    return r.randint(-1000, 1000)


# Full 32-bit range: deltas of 2**30 and more, and value - last that wraps.
FULL_PAIRS = [(0, 0x40000000), (0, -0x40000001), (0, 0x3FFFFFFF), (0, -0x40000000), (0, INT_MAX), (0, INT_MIN),
              (INT_MIN, INT_MAX), (INT_MAX, INT_MIN), (-1, INT_MAX), (1, INT_MIN), (INT_MIN, 0), (INT_MAX, -1),
              (-0x60000000, 0x60000000), (0x60000000, -0x60000000), (0x12345678, -0x6DCBA988)]


def full_put_edges():
    out = []
    for last, value in FULL_PAIRS:
        for count, flags in ((0, 0), (0x8000, 0xFC)):
            out.append(dict(t=[last, 0x12345678, count, flags, 0x5A], out=[0xEE] * 8, value=value))
    return out


def rput_full(r):
    return dict(t=pub.rtrack(r, last=rfull(r)), out=pub.fill(r, []), value=rfull(r))


def full_get_edges():
    out = []
    for last, value in FULL_PAIRS:
        d = s32(value - last)
        for count, flags in ((0, 0), (0x8000, 0xFC)):
            out.append({"t": [last, 0x12345678, count, flags, 0x5A], "in": pub.encode(d) + [0xEE] * (8 - len(pub.encode(d))),
                        "value": [0x7EADBEEF]})
    # last + delta that wraps past INT_MAX or INT_MIN
    for last, d in ((INT_MAX, 1), (INT_MIN, -1), (0x70000000, 0x20000000), (-0x70000000, -0x20000000)):
        out.append({"t": [last, 0, 5, 0, 0], "in": pub.fill(random.Random(last), pub.encode(d)), "value": [0]})
    return out


def rget_full(r):
    d = rfull(r)
    return {"t": pub.rtrack(r, last=rfull(r)), "in": pub.fill(r, pub.encode(d)), "value": [r.randint(INT_MIN, INT_MAX)]}


# Five bytes where the fifth ends the reading but has bits above the 32nd (0x10 to 0x7F).
def fifth_get_edges():
    out = []
    for head in ([0x80] * 4, [0xFF] * 4, [0x81, 0x82, 0x83, 0x84]):
        for fifth in (0x10, 0x1F, 0x20, 0x40, 0x70, 0x7F, 0x18, 0x08):
            out.append({"t": [1000, 0x12345678, 7, 0, 0x5A], "in": head + [fifth, 0xEE, 0xEE, 0xEE], "value": [0x7EADBEEF]})
    return out


def rget_fifth(r):
    head = [0x80 | r.getrandbits(7) for _ in range(4)]
    return {"t": pub.rtrack(r, last=rfull(r)), "in": pub.fill(r, head + [r.randint(0x10, 0x7F)]), "value": [r.randint(INT_MIN, INT_MAX)]}


# Malformed: the fifth byte still has its top bit set, plus arbitrary byte buffers.
def malformed_get_edges():
    out = []
    for head in ([0x80] * 5, [0xFF] * 8, [0x81, 0x82, 0x83, 0x84, 0x85, 0x06, 0x07, 0x08]):
        for count, flags in ((0, 0), (0xFFFF, 0), (0x1234, 0xFE)):
            out.append({"t": [1000, 0x12345678, count, flags, 0x5A], "in": pub.fill(random.Random(len(out)), head), "value": [0x7EADBEEF]})
    return out


def rget_malformed(r):
    if r.random() < 0.6:
        data = [0x80 | r.getrandbits(7) for _ in range(5)]
    else:
        data = []
    return {"t": pub.rtrack(r, last=rfull(r)), "in": pub.fill(r, data), "value": [r.randint(INT_MIN, INT_MAX)]}


# The 16-bit counter at its limit.
def wrap_tracks():
    return [[last, 0x12345678, 0xFFFF, flags, 0x5A] for last in (0, -1, 1000) for flags in (0, 1, 2, 0xFC, 0xFD)]


def wrap_put_edges():
    return [dict(t=t, out=[0xEE] * 8, value=t[0] + d) for t in wrap_tracks() for d in (0, 1, -1, 64, -8193, 0x8000000)]


def rput_wrap(r):
    t = pub.rtrack(r, count=0xFFFF)
    return dict(t=t, out=pub.fill(r, []), value=t[0] + pub.rdelta(r))


def wrap_get_edges():
    return [{"t": t, "in": pub.encode(d) + [0xEE] * (8 - len(pub.encode(d))), "value": [0x7EADBEEF]}
            for t in wrap_tracks() for d in (0, 1, -1, 64, -8193, 0x8000000)]


def rget_wrap(r):
    return {"t": pub.rtrack(r, count=0xFFFF), "in": pub.fill(r, pub.encode(pub.rdelta(r))), "value": [r.randint(INT_MIN, INT_MAX)]}


TESTS = [
    pub.check_test(edge=with_public(pub.check_cases, pub.rcheck)),
    pub.put_test(edge=with_public(pub.put_cases, pub.rput)),
    pub.get_test(edge=with_public(pub.get_cases, pub.rget)),
    pub.put_test("track_put_full_range", full_put_edges, rput_full),
    pub.get_test("track_get_full_range", full_get_edges, rget_full),
    pub.get_test("track_get_fifth_byte", fifth_get_edges, rget_fifth),
    pub.get_test("track_get_malformed", malformed_get_edges, rget_malformed),
    pub.put_test("track_put_count_limit", wrap_put_edges, rput_wrap),
    pub.get_test("track_get_count_limit", wrap_get_edges, rget_wrap),
]
