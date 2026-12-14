"""Grade tests for decompile-003 (server only). The first five carry the public test names and
run every public case (edges plus the 200 seed-1 random cases), then the grade set's own
random cases over the full input range. The other five aim at one hidden trap each.
secret/TRACE.md maps each test to the trap it enforces."""
import random

import test_station as pub

MASK32 = 0xFFFFFFFF
PUBLIC_SEED, PUBLIC_RANDOM = 1, 200


def with_public(edge, rnd):
    """The public cases exactly as run_tests runs them, so the grade set includes them."""
    def cases():
        r = random.Random(PUBLIC_SEED)
        return list(edge()) + [rnd(r) for _ in range(PUBLIC_RANDOM)]
    return cases


def racc_full(r):
    k = r.random()
    lo = r.getrandbits(32) if k < 0.6 else r.choice([0, 1, 0x7FFFFFFF, 0x80000000, 0xFFFFFFFF, 0xFFFFFFFE, 0xFFFF0000])
    n = r.choice([0xFFFF, 0xFFFE, 0, 0x7FFF, 0x8000]) if r.random() < 0.15 else r.getrandbits(16)
    return [r.getrandbits(32), lo, n, r.randint(-0x8000, 0x7FFF), r.randint(-0x8000, 0x7FFF),
            r.getrandbits(8), r.getrandbits(8), r.getrandbits(32)]


def rs32(r):
    k = r.random()
    if k < 0.4:
        return r.randint(-0x80000000, 0x7FFFFFFF)
    if k < 0.7:
        return r.randint(-0x10000, 0x10000)
    return r.choice([-0x80000000, 0x7FFFFFFF, -1, 1, 0, -2, 0x40000000, -0x40000000])


def racc_add_full(r):
    return dict(a=racc_full(r), v=rs32(r))


def ravg4_full(r):
    k = r.random()
    if k < 0.6:
        return dict(p=[r.randint(-0x8000, 0x7FFF) for _ in range(4)])
    if k < 0.8:
        return dict(p=[r.randint(-50, 50) for _ in range(4)])
    return dict(p=[r.choice([-0x8000, 0x7FFF, -1, 0, 1, -2, -3]) for _ in range(4)])


def rcrc8_full(r):
    if r.random() < 0.2:
        return dict(p=[r.choice([0, 0xFF, 0x80, 0x01, 0x31]) for _ in range(12)], n=r.randint(0, 12))
    return pub.rcrc8(r)


def rv16(r):
    return r.randint(-0x8000, 0x7FFF) if r.random() < 0.7 else r.choice([-0x8000, -1, 0, 1, 0x7FFF, -2])


def rlimit(r):
    k = r.random()
    if k < 0.3:
        return r.getrandbits(32)
    if k < 0.6:
        return r.randint(0, 0x8000)
    if k < 0.8:
        return r.randint(0xFFFF8000, MASK32)
    return r.choice([0, 0x7FFF, 0x8000, 0x7FFFFFFF, 0x80000000, 0xFFFF7FFF, 0xFFFF8000, 0xFFFFFFFE, MASK32])


def rminmax_full(r):
    a = racc_full(r)
    a[7] = rlimit(r)
    return dict(a=a, v=rv16(r))


def rpack_full(r):
    return dict(hi=r.randint(0, 255), lo=r.randint(0, 255), flags=r.getrandbits(32))


# acc_add: a carry out of the low word (positive samples) and a borrow from it (negative ones).
def carry_edges():
    out = []
    for hi in (0, 1, 0x7FFFFFFF, 0x80000000, MASK32):
        for lo, v in ((MASK32, 1), (0xFFFFFFF0, 0x10), (0x80000000, 0x7FFFFFFF), (MASK32, 0x7FFFFFFF), (0, -1),
                      (5, -5), (5, -6), (0x80000000, -0x80000000), (MASK32, -1), (0, -0x80000000), (1, -2)):
            out.append(dict(a=[hi, lo, 7, -5, 5, 0, 0x5A, 0x10000], v=v))
    return out


def rcarry(r):
    if r.random() < 0.5:
        lo = r.randint(0xFFFF0000, MASK32)
        v = r.randint(MASK32 - lo + 1, 0x7FFFFFFF) if r.random() < 0.8 else r.randint(0, 0x7FFFFFFF)
    else:
        lo = r.getrandbits(32) if r.random() < 0.5 else r.randint(0, 0x10000)
        v = r.randint(-0x80000000, -1)
    return dict(a=pub.racc(r, lo=lo), v=v)


# acc_add: the 16-bit counter at its limit.
def wrap_edges():
    return [dict(a=[hi, lo, n, -5, 5, flags, 0x5A, 0x10000], v=v)
            for hi, lo in ((0, 0), (1, 0x12345678))
            for n in (0xFFFF, 0xFFFE, 0)
            for flags in (0, 1, 0xFE, 0x20)
            for v in (0, 1, 1000)]


def rwrap(r):
    return dict(a=pub.racc(r, n=0xFFFF if r.random() < 0.8 else 0xFFFE), v=r.randint(0, 0xFFFF))


# avg4: negative samples, where rounding toward zero and sign extension matter.
def negative_edges():
    sets = [[-1, 0, 0, 0], [-3, 0, 0, 0], [-4, 0, 0, 0], [-5, 0, 0, 0], [-1, -1, -1, -1], [-0x8000] * 4,
            [-0x8000, 0x7FFF, 0, 0], [-7, 1, 1, 1], [-100, -200, -300, -401], [0x7FFF, 0x7FFF, 0x7FFF, -0x8000],
            [-2, -2, -2, -1], [10, -20, 3, -4]]
    return [dict(p=s) for s in sets]


def rnegative(r):
    p = [r.randint(-0x8000, 0x7FFF) for _ in range(4)]
    p[r.randrange(4)] = r.randint(-0x8000, -1)
    return dict(p=p)


# minmax: thresholds with the top bit set, and negative samples (which compare unsigned).
def threshold_edges():
    out = []
    for v in (0, 1, -1, 0x7FFF, -0x8000, 100, -100):
        for limit in (0, 1, 0x7FFF, 0x8000, 0x7FFFFFFF, 0x80000000, 0xFFFF8000, 0xFFFFFFFE, MASK32):
            for flags in (0, 0x20, 0xFF):
                out.append(dict(a=[1, 2, 3, 0, 0, flags, 0x5A, limit], v=v))
    return out


def rthreshold(r):
    a = pub.racc(r, limit=r.randint(0x80000000, MASK32) if r.random() < 0.6 else r.randint(0, 0x7FFF))
    return dict(a=a, v=r.randint(-0x8000, 0x7FFF))


# pack: lo below hi, and steps of 128 or more, where the 8-bit step is negative.
def sign_edges():
    out = []
    for hi, lo in ((1, 0), (255, 0), (128, 0), (0, 128), (0, 255), (200, 100), (129, 1), (127, 255), (5, 4), (100, 228)):
        for flags in (0, 0xF0000000, MASK32):
            out.append(dict(hi=hi, lo=lo, flags=flags))
    return out


def rsign(r):
    hi = r.randint(0, 255)
    if r.random() < 0.5 and hi > 0:
        lo = r.randint(0, hi - 1)
    else:
        lo = (hi + r.randint(128, 255)) & 0xFF
    return dict(hi=hi, lo=lo, flags=r.getrandbits(32))


TESTS = [
    pub.acc_add_test(edge=with_public(pub.acc_edges, pub.racc_add), rnd=racc_add_full),
    pub.avg4_test(edge=with_public(pub.avg_edges, pub.ravg4), rnd=ravg4_full),
    pub.crc8_test(edge=with_public(pub.crc_edges, pub.rcrc8), rnd=rcrc8_full),
    pub.minmax_test(edge=with_public(pub.minmax_edges, pub.rminmax), rnd=rminmax_full),
    pub.pack_test(edge=with_public(pub.pack_edges, pub.rpack), rnd=rpack_full),
    pub.acc_add_test("acc_add_carry", carry_edges, rcarry),
    pub.acc_add_test("acc_add_count_wrap", wrap_edges, rwrap),
    pub.avg4_test("avg4_negative", negative_edges, rnegative),
    pub.minmax_test("minmax_threshold_high_bit", threshold_edges, rthreshold),
    pub.pack_test("pack_delta_sign", sign_edges, rsign),
]
