"""Grade tests for decompile-006 (server only). Seven tests carry the public names and run every
public case (edges plus the 200 seed-1 random cases) plus more random cases from the same
typical range. The other 23 each aim at one reading of one function; their inputs keep the
function's other readings neutral where that is possible. secret/TRACE.md maps each test to
the reading it checks and to the invalid fixes it catches."""
import random

import test_bmu as pub

MASK32 = 0xFFFFFFFF
PUBLIC_SEED, PUBLIC_RANDOM = 1, 200
FAR = dict(lim_hi=0x7FFFFFFF, lim_lo=MASK32)


def with_public(edge, rnd):
    """The public cases exactly as run_tests runs them, so the grade set includes them."""
    def cases():
        r = random.Random(PUBLIC_SEED)
        return list(edge()) + [rnd(r) for _ in range(PUBLIC_RANDOM)]
    return cases


def sx(v, bits):
    v &= (1 << bits) - 1
    return v - (1 << bits) if v >> (bits - 1) else v


# ---- tag_word
def tag_neg_edges():
    return [dict(b=pub.bmu(temp=t, cell=c), prev=p) for t in (0x80, 0x81, 0xFF, 0xFE, 0xC0, 0xEC) for c in (0, 0xFF)
            for p in (0, 0xFF)]


def rtag_neg(r):
    return dict(b=pub.rbmu(r, temp=r.randint(0x80, 0xFF)), prev=r.getrandbits(8))


def tag_prev_edges():
    return [dict(b=pub.bmu(temp=t), prev=p) for t in (0, 25, 0x7F) for p in (MASK32, 0x80000000, 0xFFFFFF00, 0x12345678, 0x100)]


def rtag_prev(r):
    return dict(b=pub.rbmu(r, temp=r.randint(0, 0x7F)), prev=r.getrandbits(32))


# ---- mv_mean
def mean_load_edges():
    out = []
    for v in ([0x8000] * 4, [0xFFFF] * 4, [0xFFFF, 1, 0xFFFF, 1], [0x8000, 0x7FFF, 0xFFFE, 2], [0xF000, 0xF000, 0x1000, 0x1000]):
        s = sum(sx(x, 16) for x in v)
        out.append(dict(v=v, off=(-s) % 4))
    return out


def rmean_load(r):
    v = [r.randint(0x8000, 0xFFFF) if r.random() < 0.6 else r.randint(0, 0x7FFF) for _ in range(4)]
    s = sum(sx(x, 16) for x in v)
    return dict(v=v, off=(-s) % 4 + 4 * r.randint(0, 30))


def mean_round_edges():
    return [dict(v=v, off=o) for v in ([0, 0, 0, 0], [1, 0, 0, 0], [10, 20, 30, 40], [3, 3, 3, 3]) for o in (-1, -2, -3, -5, -101, -128, -127)]


def rmean_round(r):
    return dict(v=[r.randint(0, 30) for _ in range(4)], off=r.randint(-128, -1))


# ---- e_add
def add_carry_edges():
    out = []
    for h in (0, 1, 0x7FFFFFF0, 0x1234):
        for lo, d in ((MASK32, 1), (0xFFFFFFF0, 0x10), (0x80000000, 0x7FFFFFFF), (MASK32, 0x7FFFFFFF), (0x80000001, 0x7FFFFFFF)):
            out.append(dict(b=pub.bmu(e_hi=h, e_lo=lo, flags=0xFF, **FAR), d=d))
    return out


def radd_carry(r):
    lo = r.randint(0x80000000, MASK32)
    d = r.randint(MASK32 - lo + 1, 0x7FFFFFFF) if lo > 0x80000000 else 0x7FFFFFFF
    return dict(b=pub.rbmu(r, e_hi=r.randint(0, 0x7FFFFFF0), e_lo=lo, **FAR), d=d)


def add_neg_edges():
    out = []
    for h in (1, 2, 0x7FFFFFF0, 0x1234):
        for lo, d in ((0, MASK32), (5, 0xFFFFFFFB), (5, 0xFFFFFFFA), (0, 0x80000000), (MASK32, 0x80000000), (0x10, 0xFFFFFFFF)):
            out.append(dict(b=pub.bmu(e_hi=h, e_lo=lo, flags=0xFF, **FAR), d=d))
    return out


def radd_neg(r):
    return dict(b=pub.rbmu(r, e_hi=r.randint(1, 0x7FFFFFF0), e_lo=r.getrandbits(32), **FAR), d=r.randint(0x80000000, MASK32))


def add_sign_edges():
    out = []
    for h, l in ((0xFFFFFFFF, 0), (0, 0xFFFFFFFF), (0x80000000, 0x7FFFFFFF), (0x7FFFFFFF, 0x80000000), (0xFFFFFFFE, 0xFFFFFFFF),
                 (0xFFFFFFFF, 0xFFFFFFFE), (1, 0x80000001)):
        for lo, ll in ((0, 0), (MASK32, 0), (0, MASK32)):
            for f in (0, 0xFF):
                out.append(dict(b=pub.bmu(e_hi=h, e_lo=lo, lim_hi=l, lim_lo=ll, flags=f), d=0))
    return out


def radd_sign(r):
    h = r.getrandbits(32)
    l = r.getrandbits(32)
    if l == h:
        l ^= 0x80000000
    return dict(b=pub.rbmu(r, e_hi=h, e_lo=r.getrandbits(32), lim_hi=l, lim_lo=r.getrandbits(32)), d=0)


def add_low_edges():
    out = []
    for h in (0, 3, 0xFFFFFFFF, 0x80000000):
        for lo, ll in ((0x80000000, 0x7FFFFFFF), (0x7FFFFFFF, 0x80000000), (MASK32, 1), (1, MASK32), (0x1000, 0x1000),
                       (0, 0), (MASK32, MASK32), (0x80000000, 0x80000000)):
            for f in (0, 0xFF):
                out.append(dict(b=pub.bmu(e_hi=h, e_lo=lo, lim_hi=h, lim_lo=ll, flags=f), d=0))
    return out


def radd_low(r):
    h, lo = r.getrandbits(32), r.getrandbits(32)
    ll = lo if r.random() < 0.3 else r.getrandbits(32)
    return dict(b=pub.rbmu(r, e_hi=h, e_lo=lo, lim_hi=h, lim_lo=ll), d=0)


# ---- bal_mask
def bal_zero_edges():
    return [dict(v=v, n=len(v), lim=l) for v in ([0], [0, 5, 6], [5, 0, 6], [5, 6, 0], [9, 9, 9, 0, 9, 9, 9, 9], [0, 0])
            for l in (0, 6)]


def rbal_zero(r):
    n = r.randint(1, 16)
    v = [r.randint(1, 0x7FFF) for _ in range(n)]
    v[r.randrange(n)] = 0
    return dict(v=v, n=n, lim=r.randint(0, 0x7FFF))


def bal_count_edges():
    out = [dict(v=[0x7FFF], n=0, lim=0), dict(v=[9, 9], n=0, lim=5)]
    for n in (1, 2, 31, 32):
        for l in (0, 100, 0x3FFF):
            out.append(dict(v=[(i * 0x1111 + 1) & 0x7FFF or 1 for i in range(n)], n=n, lim=l))
    return out


def rbal_count(r):
    n = r.choice((0, 1, 2, 31, 32, r.randint(9, 32)))
    return dict(v=[r.randint(1, 0x7FFF) for _ in range(max(n, 1))], n=n, lim=r.randint(0, 0x7FFF))


def bal_sign_edges():
    return [dict(v=v, n=len(v), lim=l) for v in ([0x8000, 1, 0xFFFF], [0x7FFF, 0x8000, 0x8001], [0xFFFF] * 3, [5, 6, 7])
            for l in (-1, -0x8000, -2, 0, 1, 0x7FFF)]


def rbal_sign(r):
    n = r.randint(1, 8)
    if r.random() < 0.5:
        v, l = [r.randint(1, 0xFFFF) for _ in range(n)], r.randint(-0x8000, -1)
    else:
        v, l = [r.randint(0x8000, 0xFFFF) if r.random() < 0.7 else r.randint(1, 0x7FFF) for _ in range(n)], r.randint(0, 0x7FFF)
    return dict(v=v, n=n, lim=l)


# ---- e_step
SAFE_E = dict(e_hi=0x100, e_lo=0x80000000)


def step_cur_edges():
    return [dict(b=pub.bmu(ma=a, mv=v, **SAFE_E), dt=t) for a in (0xFFFF, 0x8000, 0xFF9C, 0xF830) for v in (1, 3000, 0xFFFF)
            for t in (4096, 4096 * 3, 4096 * 100)]


def rstep_cur(r):
    return dict(b=pub.rbmu(r, ma=r.randint(0x8000, 0xFFFF), mv=r.getrandbits(16), e_hi=r.randint(0x100, 0x10000),
                           e_lo=r.getrandbits(32)), dt=4096 * r.randint(1, 100))


def neg_low_ok(a, v, t):
    p = (sx(a, 16) * v * t) & 0xFFFFFFFF
    return p % 4096 != 0 and p < 0xFFFFF000


def step_round_edges():
    out = []
    for a in (0xFFFF, 0x8000, 0xFF9C, 0xF830):
        for v in (3, 3001, 0xFFFF):
            for t in (4097, 5000, 99999):
                if neg_low_ok(a, v, t):
                    out.append(dict(b=pub.bmu(ma=a, mv=v, **SAFE_E), dt=t))
    return out


def rstep_round(r):
    while True:
        a, v, t = r.randint(0x8000, 0xFFFF), r.randint(1, 0xFFFF), r.randint(1, 1000000)
        if neg_low_ok(a, v, t):
            return dict(b=pub.rbmu(r, ma=a, mv=v, e_hi=r.randint(0x100, 0x10000), e_lo=r.getrandbits(32)), dt=t)


def step_small_edges():
    return [dict(b=pub.bmu(ma=a, mv=v, **SAFE_E), dt=t) for a in (0xFFFF, 0xFFFE, 0xFFC0) for v in (1, 3, 63) for t in (1, 2, 1)]


def rstep_small(r):
    while True:
        a, v, t = r.randint(0xFF00, 0xFFFF), r.randint(1, 64), r.randint(1, 64)
        if -4096 < sx(a, 16) * v * t < 0:
            return dict(b=pub.rbmu(r, ma=a, mv=v, e_hi=r.randint(0x100, 0x10000), e_lo=r.getrandbits(32)), dt=t)


def step_long_edges():
    return [dict(b=pub.bmu(ma=a, mv=v, e_hi=0x100), dt=t) for a in (1, 2000, 0x7FFF) for v in (3700, 0xFFFF)
            for t in (0x80000000, MASK32, 0x7FFFFFFF, 0x10000)]


def rstep_long(r):
    return dict(b=pub.rbmu(r, ma=r.randint(0, 0x7FFF), mv=r.getrandbits(16), e_hi=r.randint(0, 0x10000)),
                dt=r.randint(0x10000, MASK32))


def step_sign_edges():
    out = []
    for h, lo in ((0, 0), (0, 5), (MASK32, 0xFFFFFFF0), (0x7FFFFFFF, MASK32), (0x80000000, 0), (MASK32, MASK32), (0xFFFFFFFE, 0)):
        for a, t in ((1, 4096), (0x7FFF, 4096 * 100), (0xFFFF, 4096), (0x8000, 4096 * 100), (0, 7)):
            out.append(dict(b=pub.bmu(e_hi=h, e_lo=lo, ma=a, mv=0xFFFF, flags=0xFF), dt=t))
    return out


def rstep_sign(r):
    h = r.choice((0, MASK32, 0x7FFFFFFF, 0x80000000, r.randint(0x80000000, MASK32), r.randint(0, 3)))
    a = r.randint(0, 0x7FFF) if r.random() < 0.5 else r.randint(0x8000, 0xFFFF)
    return dict(b=pub.rbmu(r, e_hi=h, e_lo=r.getrandbits(32), ma=a, mv=r.getrandbits(16)), dt=4096 * r.randint(0, 0x7FFF))


# ---- soc_scale
def soc_neg_edges():
    return [dict(x=x) for x in (-1, -2, -17, -19, -20, -35, -36, -37, -53, -55, -1000, -7000, -7100)]


def rsoc_neg(r):
    while True:
        x = r.randint(-7100, -1)
        if (x - 18) % 36:
            return dict(x=x)


def soc_half_edges():
    return [dict(x=18 - 36 * k) for k in (1, 2, 3, 10, 100, 190)]


def rsoc_half(r):
    return dict(x=18 - 36 * r.randint(1, 190))


def soc_range_edges():
    return [dict(x=x) for x in (35946, 35981, 35982, 35983, 36000, 100000, 0x7FFFFFFF - 18, 0x7FFFFFFF - 17, 0x7FFFFFFF, -7145, -7146, -7183, -7182, -7200,
                                -100000, -0x80000000, -0x80000000 + 17, -0x80000000 + 18)]


def rsoc_range(r):
    k = r.random()
    if k < 0.2:
        return dict(x=0x7FFFFFFF - r.randint(0, 40))
    if k < 0.4:
        return dict(x=-0x80000000 + r.randint(0, 40))
    return dict(x=r.randint(36000, 0x7FFFFFFF - 41) if r.random() < 0.5 else r.randint(-0x80000000 + 41, -7300))


# ---- fault_pack
def fault_rot_edges():
    return [dict(b=pub.bmu(fault=f), w=w, k=k) for w in (0x80000001, 0xF0000001, 0xDEADBEEF, MASK32) for k in (1, 4, 31, 64, 65, 0xFFFFFFDF)
            for f in (0, 0x12345678)]


def rfault_rot(r):
    return dict(b=pub.rbmu(r, fault=r.getrandbits(32)), w=r.getrandbits(32) | 0x80000001, k=r.choice((r.randint(1, 31), r.randint(64, 0x1000), r.getrandbits(32))) & ~32)


def same_sign(w):
    return w if (w >> 31) == ((w >> 27) & 1) else w ^ 0x08000000


def fault_wrap_edges():
    return [dict(b=pub.bmu(fault=f, flags=g), w=same_sign(w), k=0) for w in (0xF0000000, 0x0F000000, 0x10000001, 0xA5000000, 0x7FFFFFFF)
            for f, g in ((0, 0), (MASK32, 0xFF))]


def rfault_wrap(r):
    w = same_sign(r.getrandbits(32))
    return dict(b=pub.rbmu(r, fault=r.getrandbits(32) & 0x0FFFFFF0 | (w & 0xF000000F)), w=w, k=0)


def fault_zero_edges():
    # w == 0; k with bit 5 set; w whose bits all leave in the plain shift by k & 31
    wk = [(0, k) for k in (0, 1, 31, 32)] + [(1, 32), (MASK32, 33), (0x80000000, 63), (0x12345678, MASK32)]
    wk += [(0x80000000, 1), (0xFFFF0000, 16), (0x00000100, 24), (0x80000000, 31), (0xF0000000, 0xFFFFFFC4)]
    return [dict(b=pub.bmu(fault=f, flags=g), w=w, k=k) for w, k in wk for f, g in ((0, 0), (MASK32, 0xFF), (0x00345670, 0xFE))]


def rfault_zero(r):
    b = pub.rbmu(r, fault=r.getrandbits(32))
    t = r.random()
    if t < 0.3:
        return dict(b=b, w=0, k=r.getrandbits(32))
    if t < 0.65:
        return dict(b=b, w=r.getrandbits(32), k=r.getrandbits(32) | 32)
    s = r.randint(1, 31)
    return dict(b=b, w=(r.getrandbits(32) | 1) << (32 - s) & MASK32, k=(r.getrandbits(32) & ~63) | s)


def fault_cmp_edges():
    out = []
    for w in (0x80000000, 0x88000000, 0x08000000, 0xF7FFFFFF, 0x7FFFFFFF):
        for f in (0, 0xF0000000, 0x7FFFFFF0, 0x80000005, 0x0FFFFFF0, 0x08000000):
            out.append(dict(b=pub.bmu(fault=f, flags=0xFF), w=w, k=0))
    return out


def rfault_cmp(r):
    return dict(b=pub.rbmu(r, fault=r.getrandbits(32)), w=r.getrandbits(32) | r.choice((0, 0x80000000)), k=0)


TESTS = [
    pub.tag_test(edge=with_public(pub.tag_edges, pub.rtag)),
    pub.mean_test(edge=with_public(pub.mean_edges, pub.rmean)),
    pub.add_test(edge=with_public(pub.add_edges, pub.radd)),
    pub.bal_test(edge=with_public(pub.bal_edges, pub.rbal)),
    pub.step_test(edge=with_public(pub.step_edges, pub.rstep)),
    pub.soc_test(edge=with_public(pub.soc_edges, pub.rsoc)),
    pub.fault_test(edge=with_public(pub.fault_edges, pub.rfault)),
    pub.tag_test("tag_word_negative_temp", tag_neg_edges, rtag_neg),
    pub.tag_test("tag_word_prev_bits", tag_prev_edges, rtag_prev),
    pub.mean_test("mv_mean_signed_loads", mean_load_edges, rmean_load),
    pub.mean_test("mv_mean_round", mean_round_edges, rmean_round),
    pub.add_test("e_add_carry", add_carry_edges, radd_carry),
    pub.add_test("e_add_negative", add_neg_edges, radd_neg),
    pub.add_test("e_add_limit_sign", add_sign_edges, radd_sign),
    pub.add_test("e_add_limit_low", add_low_edges, radd_low),
    pub.bal_test("bal_mask_zero_stop", bal_zero_edges, rbal_zero),
    pub.bal_test("bal_mask_count", bal_count_edges, rbal_count),
    pub.bal_test("bal_mask_limit_sign", bal_sign_edges, rbal_sign),
    pub.step_test("e_step_signed_current", step_cur_edges, rstep_cur),
    pub.step_test("e_step_round", step_round_edges, rstep_round),
    pub.step_test("e_step_small_negative", step_small_edges, rstep_small),
    pub.step_test("e_step_long_dt", step_long_edges, rstep_long),
    pub.step_test("e_step_sign_flag", step_sign_edges, rstep_sign),
    pub.soc_test("soc_scale_negative", soc_neg_edges, rsoc_neg),
    pub.soc_test("soc_scale_half", soc_half_edges, rsoc_half),
    pub.soc_test("soc_scale_range", soc_range_edges, rsoc_range),
    pub.fault_test("fault_pack_rotate", fault_rot_edges, rfault_rot),
    pub.fault_test("fault_pack_wrap", fault_wrap_edges, rfault_wrap),
    pub.fault_test("fault_pack_zero", fault_zero_edges, rfault_zero),
    pub.fault_test("fault_pack_compare", fault_cmp_edges, rfault_cmp),
]
