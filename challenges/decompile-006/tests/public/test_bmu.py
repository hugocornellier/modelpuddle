"""Differential tests for bmu.cpp (see runner/difftest.py). One test per function, named after
it. A Bmu is e_hi, e_lo, lim_hi, lim_lo, fault, ma, mv, temp, cell, spare, flags; the return
value, the whole Bmu and every buffer are compared after the call. Typical inputs only:
energy counts and limits far below 2^63 that never carry between words, small positive steps,
readings and temperatures, sample lists with no zero entry, small fault words and shifts."""
from difftest import Buf, FunctionTest, Int

BMU = "IIIIIHHBBBB"
MASK32 = 0xFFFFFFFF
KEYS = ("e_hi", "e_lo", "lim_hi", "lim_lo", "fault", "ma", "mv", "temp", "cell", "spare", "flags")


def bmu(**kw):
    d = dict(e_hi=1, e_lo=0x1000, lim_hi=2, lim_lo=0x2000, fault=0x00345670, ma=100, mv=3700, temp=25,
             cell=3, spare=0x5A, flags=0)
    d.update(kw)
    return [d[k] for k in KEYS]


def rbmu(r, **kw):
    d = dict(e_hi=r.randint(0, 3), e_lo=r.randint(0, 0x7FFF0000), lim_hi=r.randint(0, 3),
             lim_lo=r.randint(0, 0x7FFFFFFF), fault=r.randint(0, 0xFFFFFF), ma=r.randint(0, 2000),
             mv=r.randint(3000, 4200), temp=r.randint(0, 60), cell=r.getrandbits(8), spare=r.getrandbits(8),
             flags=r.getrandbits(8))
    d.update(kw)
    return [d[k] for k in KEYS]


def tag_edges():
    return [dict(b=bmu(temp=t, cell=c), prev=p) for t in (0, 1, 25, 60) for c in (0, 7, 0xFF) for p in (0, 0x5A, 0xFF)]


def rtag(r):
    return dict(b=rbmu(r), prev=r.getrandbits(8))


def mean_edges():
    return [dict(v=v, off=o) for v in ([3700] * 4, [3000, 3100, 3200, 3301], [4200, 4199, 4198, 4197], [1, 2, 3, 4])
            for o in (0, 1, 2, 3, 20)]


def rmean(r):
    return dict(v=[r.randint(3000, 4200) for _ in range(4)], off=r.randint(0, 20))


def add_edges():
    return [dict(b=bmu(e_hi=h, e_lo=lo, lim_hi=2, lim_lo=0x10000, flags=f), d=d) for h, lo in ((0, 0), (1, 0x1000), (2, 0x8000), (3, 5))
            for d in (0, 1, 0x100, 0xFFFF) for f in (0, 0xFF)]


def radd(r):
    return dict(b=rbmu(r), d=r.randint(0, 0xFFFF))


def bal_edges():
    return [dict(v=v, n=len(v), lim=l) for v in ([3700], [3600, 3700, 3800], [1, 2, 3, 4, 5, 6, 7, 8]) for l in (0, 3, 3700, 0x7FFF)]


def rbal(r):
    n = r.randint(1, 8)
    return dict(v=[r.randint(1, 0x7FFF) for _ in range(n)], n=n, lim=r.randint(0, 0x7FFF))


def step_edges():
    return [dict(b=bmu(ma=a, mv=v), dt=t) for a in (0, 1, 100, 2000) for v in (3000, 4200) for t in (0, 1, 10, 100)]


def rstep(r):
    return dict(b=rbmu(r), dt=r.randint(0, 100))


def soc_edges():
    return [dict(x=x) for x in (0, 1, 17, 18, 19, 35, 36, 53, 54, 1000, 3600, 29999)]


def rsoc(r):
    return dict(x=r.randint(0, 30000))


def fault_edges():
    return [dict(b=bmu(fault=f, flags=g), w=w, k=k) for w in (1, 0x10, 0xFFFF, 0x1234) for k in (0, 1, 8)
            for f, g in ((0x00345670, 0), (0x00000100, 0xFF))]


def rfault(r):
    return dict(b=rbmu(r), w=r.randint(1, 0xFFFF), k=r.randint(0, 8))


def w32(v):
    return v & MASK32 if v >= 0 else (v + (1 << 32)) & MASK32


def tag_test(name="tag_word", edge=tag_edges, rnd=rtag):
    return FunctionTest(name, "tag_word", "t_tag_word", lambda c: [Buf("b", BMU, c["b"]), Int(c["prev"])],
                        ret="u32", edge=edge, rnd=rnd)


def mean_test(name="mv_mean", edge=mean_edges, rnd=rmean):
    return FunctionTest(name, "mv_mean", "t_mv_mean", lambda c: [Buf("v", "4H", c["v"]), Int(w32(c["off"]))],
                        ret="i32", edge=edge, rnd=rnd)


def add_test(name="e_add", edge=add_edges, rnd=radd):
    return FunctionTest(name, "e_add", "t_e_add", lambda c: [Buf("b", BMU, c["b"]), Int(c["d"])],
                        ret="none", edge=edge, rnd=rnd)


def bal_test(name="bal_mask", edge=bal_edges, rnd=rbal):
    return FunctionTest(name, "bal_mask", "t_bal_mask",
                        lambda c: [Buf("v", f"{max(len(c['v']), 1)}H", c["v"] or [0]), Int(c["n"]), Int(w32(c["lim"]))],
                        ret="u32", edge=edge, rnd=rnd)


def step_test(name="e_step", edge=step_edges, rnd=rstep):
    return FunctionTest(name, "e_step", "t_e_step", lambda c: [Buf("b", BMU, c["b"]), Int(c["dt"])],
                        ret="none", edge=edge, rnd=rnd)


def soc_test(name="soc_scale", edge=soc_edges, rnd=rsoc):
    return FunctionTest(name, "soc_scale", "t_soc_scale", lambda c: [Int(w32(c["x"]))], ret="i32", edge=edge, rnd=rnd)


def fault_test(name="fault_pack", edge=fault_edges, rnd=rfault):
    return FunctionTest(name, "fault_pack", "t_fault_pack", lambda c: [Buf("b", BMU, c["b"]), Int(c["w"]), Int(c["k"])],
                        ret="i32", edge=edge, rnd=rnd)


TESTS = [tag_test(), mean_test(), add_test(), bal_test(), step_test(), soc_test(), fault_test()]
