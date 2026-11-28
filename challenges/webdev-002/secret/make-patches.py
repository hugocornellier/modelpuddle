"""Generates every webdev-002 patch fixture from the snippets below.

Run with `python3 -I secret/make-patches.py`; it rewrites secret/*.patch from repo/src.
"""
import os
import re
import shutil
import subprocess
import sys
import tempfile

CHALLENGE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
REFS = "src/engine/references.ts"
GRAPH = "src/engine/graph.ts"
BOOK = "src/engine/workbook.ts"

# --- references.ts -----------------------------------------------------------

RANGE_OLD = """        if (target !== undefined) {
          keys.add(cellKey(target, current.start));
          keys.add(cellKey(target, current.end));
        }
"""
IMPORT_OLD = 'import { formatAddress, type CellAddress } from "./address";\n'
IMPORT_RANGE_CELLS = 'import { formatAddress, rangeCells, type CellAddress } from "./address";\n'

RANGE_CELLS = """        if (target !== undefined) {
          for (const address of rangeCells({ start: current.start, end: current.end })) {
            keys.add(cellKey(target, address));
          }
        }
"""
RANGE_LOOPS = """        if (target !== undefined) {
          const top = Math.min(current.start.row, current.end.row);
          const bottom = Math.max(current.start.row, current.end.row);
          const left = Math.min(current.start.col, current.end.col);
          const right = Math.max(current.start.col, current.end.col);
          for (let row = top; row <= bottom; row++) {
            for (let col = left; col <= right; col++) {
              keys.add(cellKey(target, { row, col }));
            }
          }
        }
"""
RANGE_ONE_COLUMN = """        if (target !== undefined) {
          const top = Math.min(current.start.row, current.end.row);
          const bottom = Math.max(current.start.row, current.end.row);
          for (let row = top; row <= bottom; row++) {
            keys.add(cellKey(target, { row, col: current.start.col }));
          }
          keys.add(cellKey(target, current.end));
        }
"""
RANGE_UNSORTED = """        if (target !== undefined) {
          for (let row = current.start.row; row <= current.end.row; row++) {
            for (let col = current.start.col; col <= current.end.col; col++) {
              keys.add(cellKey(target, { row, col }));
            }
          }
          keys.add(cellKey(target, current.start));
          keys.add(cellKey(target, current.end));
        }
"""
RANGE_OWN_SHEET = """        if (target !== undefined) {
          for (const address of rangeCells({ start: current.start, end: current.end })) {
            keys.add(cellKey(sheetId, address));
          }
        }
"""

# --- graph.ts ----------------------------------------------------------------

AFFECTED_OLD = """  /**
   * The changed cells followed by every cell that reads them, directly or
   * through other formulas. Each cell appears once.
   */
  affectedBy(changed: Iterable<CellKey>): CellKey[] {
    const seen = new Set<CellKey>();
    const queue: CellKey[] = [];
    for (const cell of changed) {
      if (!seen.has(cell)) {
        seen.add(cell);
        queue.push(cell);
      }
    }
    for (let index = 0; index < queue.length; index++) {
      for (const dependent of this.dependentsOf(queue[index])) {
        if (!seen.has(dependent)) {
          seen.add(dependent);
          queue.push(dependent);
        }
      }
    }
    return queue;
  }
"""
AFFECTED_DFS = """  /**
   * The changed cells and every cell that reads them, directly or through
   * other formulas, each once. Every cell comes after the cells it reads,
   * except where cells read each other in a cycle.
   */
  affectedBy(changed: Iterable<CellKey>): CellKey[] {
    const visited = new Set<CellKey>();
    const finished: CellKey[] = [];
    const visit = (cell: CellKey): void => {
      if (visited.has(cell)) {
        return;
      }
      visited.add(cell);
      for (const dependent of this.dependentsOf(cell)) {
        visit(dependent);
      }
      finished.push(cell);
    };
    for (const cell of changed) {
      visit(cell);
    }
    return finished.reverse();
  }
"""
AFFECTED_DFS_UNGUARDED = """  /**
   * The changed cells and every cell that reads them, directly or through
   * other formulas, each once. Every cell comes after the cells it reads.
   */
  affectedBy(changed: Iterable<CellKey>): CellKey[] {
    const finished = new Set<CellKey>();
    const order: CellKey[] = [];
    const visit = (cell: CellKey): void => {
      for (const dependent of this.dependentsOf(cell)) {
        visit(dependent);
      }
      if (!finished.has(cell)) {
        finished.add(cell);
        order.push(cell);
      }
    };
    for (const cell of changed) {
      visit(cell);
    }
    return order.reverse();
  }
"""

# --- workbook.ts -------------------------------------------------------------

EVAL_OLD = """    for (const key of formulas) {
      if (cyclic.has(key)) {
        continue;
      }
      const record = this.recordByKey(key)!;
      record.value = evaluateCell(record.formula!, this.context(splitCellKey(key).sheetId));
    }
  }
"""
EVAL_KAHN = """    const pending = new Set(formulas.filter((key) => !cyclic.has(key)));
    const waiting = new Map<CellKey, number>();
    for (const key of pending) {
      let count = 0;
      for (const read of this.graph.precedentsOf(key)) {
        if (pending.has(read)) {
          count++;
        }
      }
      waiting.set(key, count);
    }
    const ready = [...pending].filter((key) => waiting.get(key) === 0);
    while (ready.length > 0) {
      const key = ready.shift()!;
      const record = this.recordByKey(key)!;
      record.value = evaluateCell(record.formula!, this.context(splitCellKey(key).sheetId));
      for (const dependent of this.graph.dependentsOf(key)) {
        if (!pending.has(dependent)) {
          continue;
        }
        const left = waiting.get(dependent)! - 1;
        waiting.set(dependent, left);
        if (left === 0) {
          ready.push(dependent);
        }
      }
    }
  }
"""
EVAL_ON_DEMAND = """    const pending = new Set(formulas.filter((key) => !cyclic.has(key)));
    const compute = (key: CellKey): void => {
      if (!pending.delete(key)) {
        return;
      }
      for (const read of this.graph.precedentsOf(key)) {
        compute(read);
      }
      const record = this.recordByKey(key)!;
      record.value = evaluateCell(record.formula!, this.context(splitCellKey(key).sheetId));
    };
    for (const key of formulas) {
      compute(key);
    }
  }
"""
EVAL_FIXPOINT = """    const live = formulas.filter((key) => !cyclic.has(key));
    for (let pass = 0; pass <= live.length; pass++) {
      let moved = false;
      for (const key of live) {
        const record = this.recordByKey(key)!;
        const next = evaluateCell(record.formula!, this.context(splitCellKey(key).sheetId));
        if (pass === 0 || !valuesEqual(next, record.value)) {
          moved = true;
        }
        record.value = next;
      }
      if (!moved) {
        break;
      }
    }
  }
"""
VALUES_IMPORT_OLD = 'import { cellError, type Scalar } from "./values";\n'
VALUES_IMPORT_EQUAL = 'import { cellError, valuesEqual, type Scalar } from "./values";\n'

EVAL_TWICE = """    for (let pass = 0; pass < 2; pass++) {
      for (const key of formulas) {
        if (cyclic.has(key)) {
          continue;
        }
        const record = this.recordByKey(key)!;
        record.value = evaluateCell(record.formula!, this.context(splitCellKey(key).sheetId));
      }
    }
  }
"""
EVAL_SORTED = """    const position = (key: CellKey): [string, number, number] => {
      const { sheetId, address } = splitCellKey(key);
      const { row, col } = parseAddress(address)!;
      return [sheetId, row, col];
    };
    const ordered = [...formulas].sort((left, right) => {
      const [leftSheet, leftRow, leftCol] = position(left);
      const [rightSheet, rightRow, rightCol] = position(right);
      if (leftSheet !== rightSheet) {
        return leftSheet < rightSheet ? -1 : 1;
      }
      return leftRow - rightRow || leftCol - rightCol;
    });
    for (const key of ordered) {
      if (cyclic.has(key)) {
        continue;
      }
      const record = this.recordByKey(key)!;
      record.value = evaluateCell(record.formula!, this.context(splitCellKey(key).sheetId));
    }
  }
"""

RANGE_FIX = [(REFS, IMPORT_OLD, IMPORT_RANGE_CELLS), (REFS, RANGE_OLD, RANGE_CELLS)]
ORDER_FIX = [(GRAPH, AFFECTED_OLD, AFFECTED_DFS)]

PATCHES = {
    "secret/solution.patch": RANGE_FIX + ORDER_FIX,
    "secret/alt-fixes/kahn-order.patch": [(REFS, RANGE_OLD, RANGE_LOOPS), (BOOK, EVAL_OLD, EVAL_KAHN)],
    "secret/alt-fixes/evaluate-on-demand.patch": RANGE_FIX + [(BOOK, EVAL_OLD, EVAL_ON_DEMAND)],
    "secret/alt-fixes/repeat-until-stable.patch": [
        (REFS, RANGE_OLD, RANGE_LOOPS),
        (BOOK, VALUES_IMPORT_OLD, VALUES_IMPORT_EQUAL),
        (BOOK, EVAL_OLD, EVAL_FIXPOINT),
    ],
    "secret/invalid-fixes/range-only.patch": RANGE_FIX,
    "secret/invalid-fixes/order-only.patch": ORDER_FIX,
    "secret/invalid-fixes/one-column-range.patch": [(REFS, RANGE_OLD, RANGE_ONE_COLUMN)] + ORDER_FIX,
    "secret/invalid-fixes/unsorted-range.patch": [(REFS, RANGE_OLD, RANGE_UNSORTED)] + ORDER_FIX,
    "secret/invalid-fixes/range-own-sheet.patch": [(REFS, IMPORT_OLD, IMPORT_RANGE_CELLS), (REFS, RANGE_OLD, RANGE_OWN_SHEET)]
    + ORDER_FIX,
    "secret/invalid-fixes/evaluate-twice.patch": RANGE_FIX + [(BOOK, EVAL_OLD, EVAL_TWICE)],
    "secret/invalid-fixes/sort-by-position.patch": RANGE_FIX + [(BOOK, EVAL_OLD, EVAL_SORTED)],
    "secret/invalid-fixes/no-cycle-guard.patch": RANGE_FIX + [(GRAPH, AFFECTED_OLD, AFFECTED_DFS_UNGUARDED)],
}


def build(out: str, edits) -> None:
    work = tempfile.mkdtemp()
    for side in ("a", "b"):
        shutil.copytree(os.path.join(CHALLENGE, "repo", "src"), os.path.join(work, side, "src"))
    for rel, old, new in edits:
        path = os.path.join(work, "b", rel)
        text = open(path).read()
        if text.count(old) != 1:
            sys.exit(f"{out}: snippet not found exactly once in {rel}:\n{old}")
        open(path, "w").write(text.replace(old, new))
    diff = subprocess.run(["diff", "-ruN", "a", "b"], cwd=work, capture_output=True, text=True).stdout
    diff = re.sub(r"^diff -ruN .*\n", "", diff, flags=re.M)
    diff = re.sub(r"^((?:---|\+\+\+) \S+)\t.*$", r"\1", diff, flags=re.M)
    if not diff:
        sys.exit(f"{out}: empty diff")
    target = os.path.join(CHALLENGE, out)
    os.makedirs(os.path.dirname(target), exist_ok=True)
    open(target, "w").write(diff)
    shutil.rmtree(work)
    print(f"{out}: {diff.count(chr(10))} lines")


for out, edits in PATCHES.items():
    build(out, edits)
