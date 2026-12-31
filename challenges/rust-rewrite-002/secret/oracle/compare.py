"""compare.py A B: integers and bools must be equal, floats close (1e-13)."""
import re
import sys


def load(path):
    text = open(path, encoding="utf-8").read()
    found = re.findall(r"// (\w+)\n|const (\w+): \[(\w+); \d+\] = \[(.*?)\];", text, re.S)
    section, out = "", {}
    for sec, name, kind, body in found:
        if sec:
            section = sec
            continue
        out[section, name] = kind, [v.strip() for v in body.split(",") if v.strip()]
    return out


a, b = load(sys.argv[1]), load(sys.argv[2])
assert a.keys() == b.keys() and a
worst, moved = 0.0, 0
for key, (kind, left) in a.items():
    right = b[key][1]
    assert len(left) == len(right), key
    for x, y in zip(left, right):
        if x == y:
            continue
        assert kind == "f64", (key, x, y)
        x, y = float(x), float(y)
        error = abs(x - y) / max(1.0 if key[1] != "CDF_TAIL" else 0.0, abs(x))
        assert error < 1e-13, (key, x, y)
        worst, moved = max(worst, error), moved + 1
print(f"ok    {sys.argv[2].split('/')[-1]}: integers equal, {moved} floats differ, worst {worst:.1e}")
