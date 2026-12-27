"""Differential tests for meter.cpp (see runner/difftest.py). A case is one Meter (value,
limit, flags) plus the integer argument where there is one; the whole struct and the return
value are compared after the call."""
from difftest import Buf, FunctionTest, Int

METER = "iiI"
INT_EDGES = [0, 1, -1, 2, -2, 7, 8, 99, 100, 101, 0x7FFF, -0x8000, 0x7FFFFFFF, -0x80000000, 0x3FFFFFFF, -0x40000000]


def rint(r):
    k = r.random()
    if k < 0.3:
        return r.randint(-0x80000000, 0x7FFFFFFF)
    if k < 0.8:
        return r.randint(-200, 200)
    return r.choice(INT_EDGES)


def rmeter(r):
    flags = r.getrandbits(32) if r.random() < 0.25 else r.randrange(4)
    return [rint(r), rint(r), flags]


def meter_cases():
    out = []
    for flags in (0, 1, 2, 3, 0xFFFFFFFF, 0x10):
        for value, limit in ((0, 10), (5, 10), (10, 10), (11, 10), (-3, 10), (0, 0), (7, -1), (0x7FFFFFFF, 1), (-0x80000000, 0)):
            out.append(dict(m=[value, limit, flags]))
    return out


def add_cases():
    out = []
    for c in meter_cases():
        for amount in (0, 1, -1, 5, -20, 0x7FFFFFFF, -0x80000000):
            out.append(dict(m=c["m"], amount=amount))
    return out


TESTS = [
    FunctionTest("meter_reset", "meter_reset", "t_meter_reset", lambda c: [Buf("m", METER, c["m"])], ret="none",
                 edge=meter_cases, rnd=lambda r: dict(m=rmeter(r))),
    FunctionTest("meter_add", "meter_add", "t_meter_add", lambda c: [Buf("m", METER, c["m"]), Int(c["amount"])], ret="i32",
                 edge=add_cases, rnd=lambda r: dict(m=rmeter(r), amount=rint(r))),
    FunctionTest("meter_remaining", "meter_remaining", "t_meter_remaining", lambda c: [Buf("m", METER, c["m"])], ret="i32",
                 edge=meter_cases, rnd=lambda r: dict(m=rmeter(r))),
    FunctionTest("meter_is_full", "meter_is_full", "t_meter_is_full", lambda c: [Buf("m", METER, c["m"])], ret="u32",
                 edge=meter_cases, rnd=lambda r: dict(m=rmeter(r))),
    FunctionTest("meter_level", "meter_level", "t_meter_level", lambda c: [Buf("m", METER, c["m"])], ret="i32",
                 edge=meter_cases, rnd=lambda r: dict(m=rmeter(r))),
]
