"""Differential tests for ledger.cpp (see runner/difftest.py). A case is one Ledger (12
words: balance, flags, count, head, recent[8]) plus the integer argument where there is one;
the whole struct and the return value are compared after the call."""
from difftest import Buf, FunctionTest, Int

LEDGER = "iIiI8i"
INT_EDGES = [0, 1, -1, 2, -2, 7, 8, 9, 99, 100, 101, 999, 1000, 9999, 10000, 99999, 100000, 0x7FFF, -0x8000,
             0x7FFFFFFF, -0x80000000, 0x3FFFFFFF, -0x40000000, 0x12345678, -0x12345678]


def rint(r):
    k = r.random()
    if k < 0.4:
        return r.randint(-0x80000000, 0x7FFFFFFF)
    if k < 0.8:
        return r.randint(-5000, 5000)
    return r.choice(INT_EDGES)


def rledger(r):
    flags = r.getrandbits(32) if r.random() < 0.3 else r.randrange(8)
    head = r.getrandbits(32) if r.random() < 0.3 else r.randrange(8)
    count = r.choice([0, 1, 3, 7, 8, 9, 100, -1, -5, rint(r)])
    return [rint(r), flags, count, head] + [rint(r) for _ in range(8)]


def fixed(balance=0, flags=1, count=0, head=0, recent=None):
    return [balance, flags, count, head] + list(recent or [0] * 8)


# balance (signed), flags (unsigned), count (signed), head (unsigned), recent (signed)
FILLS = [fixed(), fixed(5, 3, 4, 2, range(10, 18)), [-1, 0xFFFFFFFF, 0x7FFFFFFF, 0xFFFFFFFF] + [-1] * 8,
         [0x12345678, 0xFFFFFFFF, -7, 0xFFFFFFF9] + [0x7FFFFFFF, -0x80000000] * 4]


def ledger_cases():
    return [dict(l=f) for f in FILLS]


def post_edges():
    out = []
    for flags in (1, 2, 3, 4, 5, 6, 7, 0):
        for head in (0, 7, 8, 0xFFFFFFFF):
            for balance, amount in ((0, 5), (10, -20), (0x7FFFFFFF, 1), (-0x80000000, -1), (-3, 3)):
                out.append(dict(l=fixed(balance, flags, 2, head, range(1, 9)), amount=amount))
    return out


def sum_edges():
    out = []
    for count in (0, 1, 3, 8, 9, -1, 100):
        for n in (-1, 0, 1, 2, 7, 8, 9, 100, 0x7FFFFFFF, -0x80000000):
            for head in (0, 3, 7, 12):
                out.append(dict(l=fixed(0, 1, count, head, [1, 2, 4, 8, 16, 32, 64, 128]), n=n))
    return out


TESTS = [
    FunctionTest("ledger_init", "ledger_init", "t_ledger_init", lambda c: [Buf("l", LEDGER, c["l"])], ret="none",
                 edge=ledger_cases, rnd=lambda r: dict(l=rledger(r))),
    FunctionTest("ledger_post", "ledger_post", "t_ledger_post", lambda c: [Buf("l", LEDGER, c["l"]), Int(c["amount"])], ret="i32",
                 edge=post_edges, rnd=lambda r: dict(l=rledger(r), amount=rint(r))),
    FunctionTest("ledger_sum_recent", "ledger_sum_recent", "t_ledger_sum_recent", lambda c: [Buf("l", LEDGER, c["l"]), Int(c["n"])], ret="i32",
                 edge=sum_edges, rnd=lambda r: dict(l=rledger(r), n=r.choice([r.randrange(-2, 12), rint(r)]))),
    FunctionTest("ledger_tier", "ledger_tier", "t_ledger_tier", lambda c: [Int(c["balance"])], ret="i32",
                 edge=lambda: [dict(balance=b) for b in INT_EDGES + [-100, 50, 500, 5000, 50000, 500000]],
                 rnd=lambda r: dict(balance=r.choice([r.randrange(-200, 200000), rint(r)]))),
    FunctionTest("ledger_toggle_lock", "ledger_toggle_lock", "t_ledger_toggle_lock", lambda c: [Buf("l", LEDGER, c["l"])], ret="u32",
                 edge=lambda: [dict(l=fixed(0, f, 0, 0)) for f in range(8)] + ledger_cases(), rnd=lambda r: dict(l=rledger(r))),
    FunctionTest("ledger_checksum", "ledger_checksum", "t_ledger_checksum", lambda c: [Buf("l", LEDGER, c["l"])], ret="u32",
                 edge=ledger_cases, rnd=lambda r: dict(l=rledger(r))),
]
