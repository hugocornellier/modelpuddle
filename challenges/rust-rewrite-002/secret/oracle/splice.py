"""splice.py VALUES ROOT check|--write: the block between the marks of each test file."""
import re
import sys

values, root, mode = sys.argv[1:]
text = open(values, encoding="utf-8").read()
sections = dict(re.findall(r"// (\w+)\n(.*?)(?=// \w+\n|\Z)", text, re.S))
bad = False
for name, body in sections.items():
    path = f"{root}/tests/public/rng.rs" if name == "public" else f"{root}/secret/tests/grade/{name}.rs"
    old = open(path, encoding="utf-8").read()
    start, end = "// Values printed by the C++ code.\n", "// End of the C++ values.\n"
    assert old.count(start) == old.count(end) == 1, path
    new = old[: old.index(start) + len(start)] + body + old[old.index(end) :]
    if new == old:
        print(f"ok    {name}: test values are the oracle's")
    elif mode == "--write":
        open(path, "w", encoding="utf-8").write(new)
        print(f"wrote {name}")
    else:
        print(f"FAIL  {name}: test values differ from the oracle's")
        bad = True
sys.exit(bad)
