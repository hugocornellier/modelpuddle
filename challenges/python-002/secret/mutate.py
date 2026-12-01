"""Mutation check for python-002's reference fix. Maintainer only.

    PATH=$PYTHON_BIN:$PATH python3 -I -B secret/mutate.py challenges/python-002

Applies secret/solution.patch to a fresh copy of repo/, then mutates the
code on the pricing path that the fix changes or relies on: weight parsing
(units.parse_weight, units._KILOGRAMS), the band lookup
(tiers.BandTable.band_for) and the parcel limit (packing.Parcel, pack).
Error messages inside raise statements, the comma decimal mark and the
fragile rule are left alone: the ticket says nothing about them, so the
hidden tests must not check them.

Each mutant replaces one operator, constant or call and runs the full grade
suite. A mutant is killed when any grade test fails or errors. Mutants
listed in EQUIVALENT cannot change any result reachable through checkout;
the script fails if one of them is killed (the reason is then wrong) or if
any other mutant survives the threshold.
"""

import ast
import copy
from decimal import Decimal, InvalidOperation
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

THRESHOLD = 0.90

# file -> {qualname: node filter}; the filter picks which nodes may be mutated.
TARGETS = {
    "units.py": {"parse_weight": "all", "_KILOGRAMS": "all"},
    "tiers.py": {"BandTable.band_for": "all"},
    "packing.py": {"Parcel.__init__": "weight", "Parcel.add": "weight", "Parcel.fits": "weight", "pack": "weight"},
}

EQUIVALENT = {
    "tiers.py:BandTable.band_for:Lt->LtE@value < 0":
        "a parcel never weighs 0: the catalog rejects weights <= 0 and every parcel holds an item",
    "tiers.py:BandTable.band_for:Lt->Eq@value < 0":
        "a parcel never weighs 0 or less, so the check never fires either way",
    "tiers.py:BandTable.band_for:Eq->GtE@position == len(self._bands)":
        "bisect never returns more than len(self._bands)",
    "tiers.py:BandTable.band_for:Eq->Gt@position == len(self._bands)":
        "position == len only for a parcel above the highest limit, and pack() never builds one "
        "(rates.py requires every zone to reach max parcel)",
}

COMPARE = [ast.Lt, ast.LtE, ast.Gt, ast.GtE, ast.Eq, ast.NotEq]
IDENTITY = [ast.Is, ast.IsNot]
BINOP = {ast.Add: ast.Sub, ast.Sub: ast.Add, ast.Mult: ast.Div, ast.Div: ast.Mult}
CALLS = {"bisect_left": "bisect_right", "bisect_right": "bisect_left", "Decimal": "float"}


def targets(tree, wanted):
    """(qualname, node) for each wanted function or module-level assignment."""
    for node in tree.body:
        if isinstance(node, ast.Assign) and len(node.targets) == 1 and isinstance(node.targets[0], ast.Name):
            if node.targets[0].id in wanted:
                yield node.targets[0].id, node
        elif isinstance(node, ast.FunctionDef) and node.name in wanted:
            yield node.name, node
        elif isinstance(node, ast.ClassDef):
            for item in node.body:
                name = node.name + "." + getattr(item, "name", "")
                if isinstance(item, ast.FunctionDef) and name in wanted:
                    yield name, item


def walk(node, context=""):
    """(node, context) for every node under node, not descending into raise
    statements. context is the source of the enclosing simple statement, or
    of the condition for nodes inside an if or while test."""
    for child in ast.iter_child_nodes(node):
        if isinstance(child, ast.Raise):
            continue
        if isinstance(child, (ast.If, ast.While)):
            here = ast.unparse(child.test)
        elif isinstance(child, ast.stmt) and not isinstance(child, (ast.For, ast.FunctionDef, ast.ClassDef)):
            here = ast.unparse(child)
        else:
            here = context
        yield child, here
        if isinstance(child, (ast.If, ast.While)):
            yield from walk_test(child, here)
        else:
            yield from walk(child, here)


def walk_test(node, test_context):
    """Children of an if or while: the test under test_context, the bodies on their own."""
    yield node.test, test_context
    yield from walk(node.test, test_context)
    for statement in node.body + node.orelse:
        yield from walk(_Block([statement]))


class _Block(ast.AST):
    _fields = ("body",)

    def __init__(self, body):
        self.body = body


def mutations(node):
    """(label, apply) pairs for one AST node; apply mutates a copy in place."""
    if isinstance(node, ast.Compare):
        for i, op in enumerate(node.ops):
            group = COMPARE if type(op) in COMPARE else IDENTITY if type(op) in IDENTITY else []
            for new in group:
                if new is not type(op):
                    yield "{}->{}".format(type(op).__name__, new.__name__), lambda n, i=i, new=new: n.ops.__setitem__(i, new())
    elif isinstance(node, ast.BinOp) and type(node.op) in BINOP:
        new = BINOP[type(node.op)]
        yield "{}->{}".format(type(node.op).__name__, new.__name__), lambda n, new=new: setattr(n, "op", new())
    elif isinstance(node, ast.UnaryOp) and isinstance(node.op, ast.Not):
        yield "drop-not", None
    elif isinstance(node, ast.Constant) and type(node.value) in (int, float):
        yield "{!r}->{!r}".format(node.value, node.value + 1), lambda n: setattr(n, "value", n.value + 1)
        if node.value != 0:
            yield "{!r}->0".format(node.value), lambda n: setattr(n, "value", type(n.value)(0))
    elif isinstance(node, ast.Constant) and isinstance(node.value, str):
        try:
            number = Decimal(node.value)
        except InvalidOperation:
            return
        for new in (str(number * 10), str(number / 10)):
            yield "{!r}->{!r}".format(node.value, new), lambda n, new=new: setattr(n, "value", new)
    elif isinstance(node, ast.Call):
        func = node.func
        name = func.attr if isinstance(func, ast.Attribute) else func.id if isinstance(func, ast.Name) else None
        if name in CALLS:
            new = CALLS[name]
            yield "{}->{}".format(name, new), lambda n, new=new: (
                setattr(n.func, "attr", new) if isinstance(n.func, ast.Attribute) else setattr(n.func, "id", new))


class DropNot(ast.NodeTransformer):
    def __init__(self, target):
        self.target = target

    def visit_UnaryOp(self, node):
        self.generic_visit(node)
        return node.operand if node is self.target else node


def mutants(source, wanted):
    tree = ast.parse(source)
    for qualname, root in targets(tree, wanted):
        mode = wanted[qualname]
        for node, context in walk(root):
            if mode == "weight" and (isinstance(node, (ast.BoolOp, ast.UnaryOp)) or "weight" not in context):
                continue
            where = ast.unparse(node)
            for label, apply in mutations(node):
                index = list(ast.walk(tree)).index(node)
                clone = copy.deepcopy(tree)
                target = list(ast.walk(clone))[index]
                if apply is None:
                    clone = DropNot(target).visit(clone)
                else:
                    apply(target)
                yield "{}:{}@{}".format(qualname, label, where), ast.unparse(clone)


def run_grade(root, workspace, report):
    if report.exists():
        report.unlink()
    env = dict(os.environ, VITEST_JSON_OUTPUT=str(report))
    subprocess.run([str(root / "scripts/run-tests.sh"), "grade", str(workspace)], env=env,
                   stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=120)
    if not report.is_file():
        return None
    data = json.loads(report.read_text(encoding="utf-8"))
    return data["numPassedTests"], data["numTotalTests"]


def main():
    if sys.version_info[:3] != (3, 12, 12):
        print("set PATH so python3 is the pinned CPython 3.12.12", file=sys.stderr)
        return 2
    root = Path(sys.argv[1]).resolve()
    with tempfile.TemporaryDirectory(prefix="puddle-mutate-") as temp:
        temp = Path(temp)
        workspace = temp / "repo"
        shutil.copytree(root / "repo", workspace)
        with (root / "secret/solution.patch").open("rb") as patch:
            subprocess.run(["patch", "-p1", "--fuzz=0", "--batch"], cwd=workspace, stdin=patch, check=True,
                           stdout=subprocess.DEVNULL)
        report = temp / "report.json"
        package = workspace / "src" / "larder"
        baseline = run_grade(root, workspace, report)
        assert baseline is not None and baseline[0] == baseline[1], ("reference fix is not green", baseline)
        killed, survived, equivalent, wrong = [], [], [], []
        for name, wanted in TARGETS.items():
            path = package / name
            original = path.read_text(encoding="utf-8")
            # The unparsed but unmutated module must still be green.
            path.write_text(ast.unparse(ast.parse(original)) + "\n", encoding="utf-8")
            assert run_grade(root, workspace, report) == baseline, name + ": unparse changed behaviour"
            for label, source in mutants(original, wanted):
                key = name + ":" + label
                path.write_text(source + "\n", encoding="utf-8")
                result = run_grade(root, workspace, report)
                dead = result is None or result[0] < result[1]
                if key in EQUIVALENT:
                    (wrong if dead else equivalent).append(key)
                else:
                    (killed if dead else survived).append(key)
                status = "killed" if dead else "equiv" if key in EQUIVALENT else "SURVIVED"
                print("{:<9} {:>5}  {}".format(status, "error" if result is None else "{}/{}".format(*result), key))
            path.write_text(original, encoding="utf-8")
        scored = len(killed) + len(survived)
        rate = len(killed) / scored if scored else 0.0
        print()
        print("mutants: {} total, {} equivalent, {} scored".format(scored + len(equivalent) + len(wrong), len(equivalent), scored))
        print("killed {} of {} non-equivalent mutants ({:.1%}), threshold {:.0%}".format(len(killed), scored, rate, THRESHOLD))
        for key in equivalent:
            print("equivalent: {}  ({})".format(key, EQUIVALENT[key]))
        for key in survived:
            print("survived:   " + key)
        if wrong:
            print("listed as equivalent but killed: " + ", ".join(wrong))
        missing = set(EQUIVALENT) - set(equivalent) - set(wrong)
        if missing:
            print("listed as equivalent but not generated: " + ", ".join(sorted(missing)))
        return 0 if rate >= THRESHOLD and not wrong and not missing else 1


if __name__ == "__main__":
    sys.exit(main())
