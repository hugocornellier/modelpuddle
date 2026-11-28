"""Maintainer only: mutation check of the reference fix against the hidden suite.

Run with the prepared Flutter runtime on PATH (see the README), from anywhere:
    PATH=<runtime bin>:$PATH PUB_CACHE=<runtime pub-cache> python3 -I -B secret/mutation/mutate.py

Builds the reference tree (repo + secret/solution.patch), then makes one mutant
per rule and occurrence in the code the fix touches or relies on (the row
wiring, the id lookups, the tile's note field and callbacks), runs
scripts/run-tests.sh grade on each, and reports killed, survived and the
declared equivalent mutants. Fails unless at least 90% of the non-equivalent
mutants are killed and every declared equivalent really survives.
Runs one test process at a time.
"""

from pathlib import Path
import json
import os
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[2]
SCREEN = "lib/src/basket_screen.dart"
MODEL = "lib/src/shopping_list.dart"
TILE = "lib/src/widgets/item_tile.dart"

RULES = {
    SCREEN: [
        ("      key: ValueKey(item.id),\n", ""),
        ("ValueKey(item.id)", "ValueKey(item.name)"),
        ("ValueKey(item.id)", "ValueKey(item.note)"),
        ("ValueKey(item.id)", "ValueKey(item.quantity)"),
        ("ValueKey(item.id)", "ObjectKey(item)"),
        ("list.toggle(item.id)", "list.toggle(item.id + 1)"),
        ("list.toggle(item.id)", "list.remove(item.id)"),
        ("list.remove(item.id)", "list.toggle(item.id)"),
        ("list.remove(item.id)", "list.remove(item.id - 1)"),
        ("list.setQuantity(item.id, quantity)", "list.setQuantity(item.id, quantity + 1)"),
        ("list.setQuantity(item.id, quantity)", "list.setQuantity(1, quantity)"),
        ("list.setNote(item.id, note)", "list.setNote(1, note)"),
        ("list.setNote(item.id, note)", "list.setNote(item.id, '')"),
        ("_buildRow(shown[index])", "_buildRow(shown[0])"),
        ("_buildRow(shown[index])", "_buildRow(list.items[index])"),
        ("final shown = _options.apply(list.items);", "final shown = list.items;"),
    ],
    MODEL: [
        ("_items.firstWhere((item) => item.id == id)", "_items.firstWhere((item) => item.id != id)"),
        ("_items.firstWhere((item) => item.id == id)", "_items.lastWhere((item) => item.id == id)"),
        ("_items.firstWhere((item) => item.id == id)", "_items[id - 1]"),
        ("_items.firstWhere((item) => item.id == id)", "_items.first"),
        ("_items.removeWhere((item) => item.id == id);", "_items.removeWhere((item) => item.id != id);"),
        ("_items.removeWhere((item) => item.id == id);", "_items.removeAt(id - 1);"),
        ("_items.removeWhere((item) => item.id == id);", "_items.remove(_byId(id));"),
        ("_items.removeWhere((item) => item.id == id);", "_items.removeLast();"),
        ("item.ticked = !item.ticked;", "item.ticked = true;"),
        ("item.ticked = !item.ticked;", ""),
        ("_byId(id).note = note;", "_byId(id).note = '';"),
        ("_byId(id).note = note;", "_items.first.note = note;"),
        ("    item.quantity = clamped;\n", ""),
        # An empty block, not a deletion: clearTicked's `if (...) notifyListeners();`
        # would otherwise become a compile error and count as killed.
        ("notifyListeners();", "{}"),
    ],
    TILE: [
        ("TextEditingController(text: widget.item.note)", "TextEditingController()"),
        ("onChanged: (_) => widget.onToggle(),", "onChanged: null,"),
        ("            onChanged: widget.onNoteChanged,\n", ""),
        ("onPressed: widget.onRemove,", "onPressed: widget.onToggle,"),
        ("onChanged: widget.onQuantityChanged,", "onChanged: (_) {},"),
        ("value: item.ticked,", "value: false,"),
        ("value: item.quantity,", "value: 1,"),
    ],
}

# Mutant id -> why it cannot change any behaviour the ticket states.
EQUIVALENT = {
    SCREEN + ":ObjectKey(item)#1":
        "items are mutable objects that live as long as their line, so the object is as stable a key as its id",
    MODEL + ":_items.lastWhere((item) => item.id == id)#1":
        "ids are unique, so the first and the last match are the same item",
    MODEL + ":_items.remove(_byId(id));#1":
        "removes the same single item, found by the same unique id",
    MODEL + ":{}#5":
        "setNote without notifying: the note field already shows what was typed, nothing else on screen shows "
        "notes, and the next rebuild reads the stored note",
    MODEL + ":{}#6":
        "clearTicked without notifying: Clear ticked is not in the ticket and no grade test uses it",
}


def run_grade(workspace, report):
    env = dict(os.environ, VITEST_JSON_OUTPUT=str(report))
    run = subprocess.run([str(ROOT / "scripts/run-tests.sh"), "grade", str(workspace)],
                         env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
    if not report.is_file():
        raise SystemExit("environment error: " + run.stderr[-2000:])
    data = json.loads(report.read_text())
    if run.returncode == 2:
        raise SystemExit("environment error: " + run.stderr[-2000:])
    return data["numPassedTests"], data["numTotalTests"]


def main():
    with tempfile.TemporaryDirectory(prefix="puddle-mutate-") as temp:
        temp = Path(temp)
        ref = temp / "ref"
        shutil.copytree(ROOT / "repo", ref, ignore=shutil.ignore_patterns(".dart_tool", "build"))
        with (ROOT / "secret/solution.patch").open("rb") as patch:
            subprocess.run(["patch", "-p1", "--fuzz=0", "--batch"], cwd=ref, stdin=patch,
                           check=True, stdout=subprocess.PIPE)
        passed, total = run_grade(ref, temp / "ref.json")
        assert passed == total > 0, ("reference fix must pass", passed, total)

        killed, survived, equivalent, bad_equivalent = [], [], [], []
        seen = set()
        for path, rules in RULES.items():
            original = (ref / path).read_text()
            for old, new in rules:
                start = 0
                occurrence = 0
                while True:
                    at = original.find(old, start)
                    if at < 0:
                        break
                    occurrence += 1
                    start = at + len(old)
                    change = new.strip() or "del " + old.strip()
                    mutant_id = "%s:%s#%d" % (path, change, occurrence)
                    assert mutant_id not in seen, mutant_id
                    seen.add(mutant_id)
                    workspace = temp / "mutant"
                    if workspace.exists():
                        shutil.rmtree(workspace)
                    shutil.copytree(ref, workspace)
                    (workspace / path).write_text(original[:at] + new + original[start:])
                    ok, count = run_grade(workspace, temp / "mutant.json")
                    alive = ok == count
                    label = "%-8s %s  (%r -> %r) grade %d/%d" % (
                        "SURVIVED" if alive else "killed", mutant_id, old.strip(), new.strip(), ok, count)
                    if mutant_id in EQUIVALENT:
                        (equivalent if alive else bad_equivalent).append(mutant_id)
                        label = ("equiv    " if alive else "NOT-EQUIV") + label[8:]
                    elif alive:
                        survived.append(mutant_id)
                    else:
                        killed.append(mutant_id)
                    print(label, flush=True)
                if occurrence == 0:
                    raise SystemExit("rule matches nothing: %s %r" % (path, old))
        missing = set(EQUIVALENT) - seen
        assert not missing, ("declared equivalents that were never generated", missing)
        considered = len(killed) + len(survived)
        rate = len(killed) / considered
        print("\nmutants: %d, equivalent: %d, non-equivalent: %d, killed: %d, survived: %d, kill rate %.1f%%"
              % (len(seen), len(equivalent) + len(bad_equivalent), considered, len(killed), len(survived), 100 * rate))
        for mutant_id in survived:
            print("  survived: " + mutant_id)
        if bad_equivalent:
            raise SystemExit("declared equivalent but killed: %s" % bad_equivalent)
        if rate < 0.9:
            raise SystemExit("kill rate below 90%")


if __name__ == "__main__":
    main()
