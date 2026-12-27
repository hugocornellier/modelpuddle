import type { CellKey } from "./references";

const NONE: ReadonlySet<CellKey> = new Set();

/**
 * Which formula cells read which cells. Edges point from a cell to the
 * formulas that read it ("dependents"), and back ("precedents").
 */
export class DependencyGraph {
  private readonly precedents = new Map<CellKey, Set<CellKey>>();
  private readonly dependents = new Map<CellKey, Set<CellKey>>();

  /** Replaces everything `cell` reads. */
  setPrecedents(cell: CellKey, reads: Iterable<CellKey>): void {
    this.remove(cell);
    const next = new Set(reads);
    if (next.size === 0) {
      return;
    }
    this.precedents.set(cell, next);
    for (const read of next) {
      let readers = this.dependents.get(read);
      if (!readers) {
        readers = new Set();
        this.dependents.set(read, readers);
      }
      readers.add(cell);
    }
  }

  /** Forgets everything `cell` reads; formulas reading `cell` keep their edges. */
  remove(cell: CellKey): void {
    const previous = this.precedents.get(cell);
    if (!previous) {
      return;
    }
    for (const read of previous) {
      const readers = this.dependents.get(read);
      readers?.delete(cell);
      if (readers && readers.size === 0) {
        this.dependents.delete(read);
      }
    }
    this.precedents.delete(cell);
  }

  precedentsOf(cell: CellKey): ReadonlySet<CellKey> {
    return this.precedents.get(cell) ?? NONE;
  }

  dependentsOf(cell: CellKey): ReadonlySet<CellKey> {
    return this.dependents.get(cell) ?? NONE;
  }

  hasDependents(cell: CellKey): boolean {
    return this.dependentsOf(cell).size > 0;
  }

  /**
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

  /** The cells among `cells` that read themselves, directly or through each other. */
  findCycles(cells: Iterable<CellKey>): Set<CellKey> {
    const scope = new Set(cells);
    const cyclic = new Set<CellKey>();
    const index = new Map<CellKey, number>();
    const lowLink = new Map<CellKey, number>();
    const stack: CellKey[] = [];
    const onStack = new Set<CellKey>();
    let counter = 0;

    const connect = (cell: CellKey): void => {
      index.set(cell, counter);
      lowLink.set(cell, counter);
      counter++;
      stack.push(cell);
      onStack.add(cell);

      for (const read of this.precedentsOf(cell)) {
        if (!scope.has(read)) {
          continue;
        }
        if (!index.has(read)) {
          connect(read);
          lowLink.set(cell, Math.min(lowLink.get(cell)!, lowLink.get(read)!));
        } else if (onStack.has(read)) {
          lowLink.set(cell, Math.min(lowLink.get(cell)!, index.get(read)!));
        }
      }

      if (lowLink.get(cell) !== index.get(cell)) {
        return;
      }
      const component: CellKey[] = [];
      let member: CellKey;
      do {
        member = stack.pop()!;
        onStack.delete(member);
        component.push(member);
      } while (member !== cell);
      if (component.length > 1 || this.precedentsOf(cell).has(cell)) {
        component.forEach((item) => cyclic.add(item));
      }
    };

    for (const cell of scope) {
      if (!index.has(cell)) {
        connect(cell);
      }
    }
    return cyclic;
  }

  clear(): void {
    this.precedents.clear();
    this.dependents.clear();
  }
}
