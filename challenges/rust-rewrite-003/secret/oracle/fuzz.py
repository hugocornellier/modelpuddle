#!/usr/bin/env python3
"""Maintainer only. Compares two oracle programs on random cases.
Usage: fuzz.py <program-a> <program-b> <cases> [seed]
Prints the number of cases, how many parsed, and every difference (first 20)."""
import random, re, subprocess, sys

BIN = "* % %% + - <? >? = == != < <= > >= ~= ~!= ~< ~<= ~> ~>= & && | || ^ ^^".split()
LOGIC = "& && | || ^ ^^".split()
VARS = ["a", "b", "c", "d", "e", "buff.x_2.up", "floor", "Ceil"]
NUMS = ["0", "1", "2", "3", "0.5", "1.", "007", "2.75", "10", "1000000000", "1000000001", "0.1", "0.3"]
VALUES = ["0", "1", "2", "-1", "3", "0.5", "-0.5", "-0", "nan", "inf", "-inf", "1e9", "1000000000.5", "7", "-2.5"]
SOUP = list("()+-*%@&|^~=!<>?. _ab1290F") + ["floor(", "CEIL(", "~!", "<?", ">?", "~!=", "a", "b", "1", ")", "é", "#"]


def expr(r, depth, logic):
    if depth == 0 or r.random() < 0.15:
        return r.choice(VARS[:5]) if r.random() < 0.7 else r.choice(VARS + NUMS)
    k = r.random()
    if k < 0.12:
        return r.choice("+-!@") + expr(r, depth - 1, logic)
    if k < 0.17:
        return r.choice(["floor", "ceil", "Floor", "CEIL"]) + "(" + expr(r, depth - 1, logic) + ")"
    if k < 0.35:
        return "(" + expr(r, depth - 1, logic) + ")"
    ops = LOGIC if r.random() < logic else BIN
    return expr(r, depth - 1, logic) + r.choice(ops) + expr(r, depth - 1, logic)


def script(r, values_only=False):
    steps = [f"{v}={r.choice(VALUES)}" for v in VARS if r.random() < 0.7]
    if values_only:
        return " ".join(steps + ["E"] + [f"{r.choice(VARS[:5])}={r.choice(VALUES)}" for _ in range(4)] + ["E"])
    for _ in range(r.randint(2, 14)):
        k, v = r.random(), r.choice(VARS[:5])
        if k < 0.4: steps.append(f"{v}={r.choice(VALUES)}")
        elif k < 0.7: steps.append("E")
        elif k < 0.8: steps.append(v + "!")
        elif k < 0.83: steps.append(v + "?")
        elif k < 0.95: steps += ["O", "k"]
        else: steps += ["o", "k"]
    return " ".join(steps + ["E", "o", "k", "E"])


def case(r):
    if r.random() < 0.25:
        text = "".join(r.choice(SOUP) for _ in range(r.randint(0, 9)))
    else:
        text = expr(r, r.randint(1, 5), r.choice([0.2, 0.9]))
    return f"{r.choice('PAAA')}\t{text}\t{script(r)}"


def pick(r, kind):
    """One case for generate.py: (mode, text, script)."""
    if kind == "text":
        return "T", "".join(r.choice(SOUP) for _ in range(r.randint(2, 10))), ""
    if kind == "plain":
        return "P", expr(r, r.randint(2, 4), 0.2), script(r, True)
    return "A", expr(r, r.randint(2, 4), 0.9 if kind == "logic" else 0.3), script(r)


def normal(line):
    head, tab, results = line.rpartition("\t")
    return head + tab + re.sub(r"(?<![\w.])-?(?:\d[\d.]*(?:e[+-]?\d+)?|inf)(?![\w.])", lambda m: repr(float(m[0])), results)


def main():
    a, b, count = sys.argv[1], sys.argv[2], int(sys.argv[3])
    r = random.Random(int(sys.argv[4]) if len(sys.argv) > 4 else 1)
    cases = [case(r) for _ in range(count)]
    data = ("\n".join(cases) + "\n").encode()
    out = [subprocess.run([p], input=data, stdout=subprocess.PIPE, check=True).stdout.decode().split("\n") for p in (a, b)]
    # Numbers are compared as values: C++ and Rust print the same double in different ways.
    out = [[normal(l) for l in o] for o in out]
    # The original prints a warning line for an unexpected token; it is not a result line.
    out = [[l for l in o if not l.startswith("Unexpected token")] for o in out]
    if len(out[0]) != len(out[1]) or len(out[0]) != count + 1:
        sys.exit(f"line counts differ: {len(out[0])} {len(out[1])} for {count} cases")
    diff = [i for i in range(count) if out[0][i] != out[1][i]]
    for i in diff[:20]:
        print(cases[i], out[0][i], out[1][i], sep="\n  ")
    parsed = sum(l.split("\t")[2] == "ok" for l in out[0][:count])
    print(f"{count} cases, {parsed} parsed, {len(diff)} differences")
    sys.exit(bool(diff))


if __name__ == "__main__":
    main()
