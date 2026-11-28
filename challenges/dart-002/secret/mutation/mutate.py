"""Maintainer only: mutation check of the reference fix against the hidden suite.

Run with the pinned runtime, from anywhere:
    PATH=<runtime bin>:$PATH PUB_CACHE=<runtime>/pub-cache python3 -I -B secret/mutation/mutate.py

Builds the reference tree (repo + secret/solution.patch), then makes one mutant
per rule and occurrence in the code the fix touches or relies on: range
expansion in referencedCells, CellRange.cells, the recalculation order, cycle
detection, and the sheet's recalculate, undo and redo paths. Runs
scripts/run-tests.sh grade on each mutant, one at a time, and reports killed,
survived and the declared equivalent mutants. Fails unless at least 90% of the
non-equivalent mutants are killed and every declared equivalent really survives.
"""

from pathlib import Path
import json
import os
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[2]
REFERENCES = "lib/src/references.dart"
ADDRESS = "lib/src/address.dart"
GRAPH = "lib/src/graph.dart"
SHEET = "lib/src/sheet.dart"

# (file, region start, region end, rules). Each rule replaces one occurrence
# of the old text inside the region.
TARGETS = [
    (REFERENCES, "Set<CellAddress> referencedCells(", "/// The function names", [
        ("i + 2 < tokens.length", "i + 1 < tokens.length"),
        ("i + 2 < tokens.length", "i + 3 < tokens.length"),
        ("tokens[i + 1].kind == TokenKind.colon", "tokens[i + 1].kind != TokenKind.colon"),
        ("tokens[i + 1].kind == TokenKind.colon &&", "tokens[i + 1].kind == TokenKind.colon ||"),
        ("tokens[i + 2].kind == TokenKind.cell", "true"),
        ("tokens[i + 2].kind == TokenKind.cell", "tokens[i + 2].kind != TokenKind.cell"),
        ("cells.addAll(CellRange(cell, end).cells);", "cells.addAll([cell, end]);"),
        ("cells.addAll(CellRange(cell, end).cells);", "cells.add(cell);"),
        ("cells.addAll(CellRange(cell, end).cells);", "cells.add(end);"),
        ("CellRange(cell, end)", "CellRange(cell, cell)"),
        ("CellRange(cell, end)", "CellRange(end, end)"),
        ("CellRange(cell, end).cells", "CellRange(cell, end).cells.skip(1)"),
        ("CellRange(cell, end).cells", "CellRange(cell, end).cells.take(1)"),
        ("      i += 2;\n", ""),
        ("      cells.add(cell);\n", ""),
    ]),
    (ADDRESS, "Iterable<CellAddress> get cells sync*", "/// The smallest range", [
        ("row <= end.row", "row < end.row"),
        ("column <= end.column", "column < end.column"),
        ("var row = start.row", "var row = start.row + 1"),
        ("var column = start.column", "var column = start.column + 1"),
        ("yield CellAddress(row, column);", "yield CellAddress(row, start.column);"),
        ("yield CellAddress(row, column);", "yield CellAddress(start.row, column);"),
    ]),
    (GRAPH, "List<CellAddress> recalcOrder(", "/// [cells] ordered", [
        ("final seen = <CellAddress>{changed};", "final seen = <CellAddress>{};"),
        ("if (seen.add(reader)) visit(reader);", "if (!seen.contains(reader)) visit(reader);"),
        ("if (seen.add(reader)) visit(reader);", "seen.add(reader);"),
        ("      finished.add(cell);\n", ""),
        ("    finished.removeLast();\n", ""),
        ("finished.removeLast();", "finished.removeAt(0);"),
        ("return finished.reversed.toList();", "return finished;"),
        ("return finished.reversed.toList();", "return finished.reversed.skip(1).toList();"),
        ("for (final reader in dependentsOf(cell)) {\n        if (seen.add(reader)) visit(reader);\n      }\n      finished.add(cell);",
         "finished.add(cell);\n      for (final reader in dependentsOf(cell)) {\n        if (seen.add(reader)) visit(reader);\n      }"),
    ]),
    (GRAPH, "bool isInCycle(", "/// The formula cells to recalculate", [
        ("if (next == cell) return true;", "if (next == cell) return false;"),
        ("final pending = [...precedentsOf(cell)];", "final pending = [cell];"),
        ("if (seen.add(next)) pending.addAll(precedentsOf(next));", "seen.add(next);"),
    ]),
    (SHEET, "bool undo()", "/// Saves [input] as the content", [
        ("(edit.address, edit.before)", "(edit.address, edit.after)"),
        ("(edit.address, edit.after)", "(edit.address, edit.before)"),
        ("    for (final (address, _) in inputs) {\n      _recalculateFrom(address);\n    }\n", ""),
        ("_recalculateFrom(address);", "_refresh(address, _evaluate(address));"),
    ]),
    (SHEET, "CellValue _evaluate(", "void _refresh(", [
        ("        if (_graph.isInCycle(address)) return ErrorValue.cycle;\n", ""),
        ("    _refresh(changed, _evaluate(changed));\n", ""),
        ("_graph.recalcOrder(changed))", "_graph.recalcOrder(changed).reversed)"),
        ("_graph.recalcOrder(changed))", "_graph.recalcOrder(changed).skip(1))"),
        ("_graph.recalcOrder(changed))", "_graph.dependentsOf(changed))"),
        ("_graph.recalcOrder(changed))", "_graph.allDependents(changed))"),
    ]),
    (SHEET, "void setCell(", "/// Clears every cell", [
        ("    _recalculateFrom(address);\n", ""),
        ("_store(address, input);\n    _recalculateFrom(address);", "_recalculateFrom(address);\n    _store(address, input);"),
    ]),
]

# Mutant id -> why it cannot change any behaviour the ticket states.
EQUIVALENT = {
    "references.dart:i + 1 < tokens.length#1":
        "the token list always ends with an end token, so when tokens[i + 1] is a colon tokens[i + 2] exists",
    "references.dart:i + 3 < tokens.length#1":
        "only differs for a formula that ends in a range outside any function, such as =B2:B13; a range of more"
        " than one cell is #VALUE! there whatever its cells hold, a case the ticket never describes",
    "references.dart:true#1":
        "only differs for text such as =A1:5 that does not parse; the ticket never describes such formulas",
    "references.dart:delete i += 2;#1":
        "the colon is skipped anyway and the far corner is already in the range",
    "graph.dart:delete finished.removeLast();#1":
        "the changed cell is then recalculated once more first, giving the value it was just given",
    "graph.dart:final seen = <CellAddress>{};#1":
        "the changed cell can only be reached again through a cycle; it is then listed twice and its value is #CYCLE! either way",
}


def mutants(text, rules, tag, region):
    start = text.index(region[0])
    end = text.index(region[1], start)
    for old, new in rules:
        index, count = start, 0
        while True:
            index = text.find(old, index, end)
            if index < 0:
                break
            count += 1
            label = new.strip().splitlines()[0] if new.strip() else "delete " + old.strip().splitlines()[0]
            yield "%s:%s#%d" % (tag, label, count), text[:index] + new + text[index + len(old):]
            index += len(old)
        assert count, (tag, "rule matches nothing", old)


def grade(workspace, temp):
    out = Path(temp) / "report.json"
    if out.exists():
        out.unlink()
    env = dict(os.environ, VITEST_JSON_OUTPUT=str(out))
    subprocess.run([str(ROOT / "scripts/run-tests.sh"), "grade", str(workspace)], env=env,
                   stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    report = json.loads(out.read_text(encoding="utf-8"))
    return report["numPassedTests"], report["numTotalTests"]


def main():
    with tempfile.TemporaryDirectory(prefix="dart-002-mutants-") as temp:
        ref = Path(temp) / "ref"
        shutil.copytree(ROOT / "repo", ref)
        with (ROOT / "secret/solution.patch").open("rb") as patch:
            subprocess.run(["patch", "-p1", "--fuzz=0", "--batch"], cwd=ref, stdin=patch, check=True,
                           stdout=subprocess.DEVNULL)
        passed, total = grade(ref, temp)
        assert passed == total == 16, ("reference does not pass", passed, total)
        plan = []
        for path, first, last, rules in TARGETS:
            text = (ref / path).read_text(encoding="utf-8")
            tag = Path(path).name
            plan += [(mid, path, mutated) for mid, mutated in mutants(text, rules, tag, (first, last))]
        ids = [mid for mid, _, _ in plan]
        assert len(ids) == len(set(ids)), "duplicate mutant ids"
        assert set(EQUIVALENT) <= set(ids), sorted(set(EQUIVALENT) - set(ids))
        work = Path(temp) / "work"
        killed, survived, equivalent = [], [], []
        for mid, path, text in plan:
            if work.exists():
                shutil.rmtree(work)
            shutil.copytree(ref, work)
            (work / path).write_text(text, encoding="utf-8")
            passed, total = grade(work, temp)
            alive = passed == total
            if mid in EQUIVALENT:
                assert alive, (mid, "declared equivalent but killed: fix the declaration")
                equivalent.append(mid)
            elif alive:
                survived.append(mid)
            else:
                killed.append(mid)
            print("%-9s %s" % ("equiv" if mid in EQUIVALENT else ("SURVIVED" if alive else "killed"), mid),
                  flush=True)
        real = len(killed) + len(survived)
        rate = 100.0 * len(killed) / real
        print("mutants %d, equivalent %d, non-equivalent %d, killed %d, survived %d, kill rate %.1f%%"
              % (len(plan), len(equivalent), real, len(killed), len(survived), rate))
        for mid in equivalent:
            print("  equivalent: %s (%s)" % (mid, EQUIVALENT[mid]))
        return 0 if rate >= 90.0 else 1


if __name__ == "__main__":
    sys.exit(main())
