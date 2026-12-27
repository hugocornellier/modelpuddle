import type { Lean, Splice } from "../text/splice";

/**
 * One cursor. `anchor` is where a selection started and `head` is where the
 * blinking caret is; they are equal when nothing is selected.
 */
export class Cursor {
  /** Column the caret tries to keep when moving up and down. */
  readonly goalColumn: number | undefined;

  constructor(
    readonly anchor: number,
    readonly head: number,
    goalColumn?: number,
  ) {
    this.goalColumn = goalColumn;
  }

  static at(offset: number, goalColumn?: number): Cursor {
    return new Cursor(offset, offset, goalColumn);
  }

  get from(): number {
    return Math.min(this.anchor, this.head);
  }

  get to(): number {
    return Math.max(this.anchor, this.head);
  }

  get isCaret(): boolean {
    return this.anchor === this.head;
  }

  /** The same cursor in the text produced by `splice`. */
  carry(splice: Splice, lean: Lean): Cursor {
    const anchor = splice.carry(this.anchor, lean);
    const head = this.isCaret ? anchor : splice.carry(this.head, lean);
    return new Cursor(anchor, head);
  }

  clamp(length: number): Cursor {
    const fit = (offset: number) => Math.max(0, Math.min(length, offset));
    if (fit(this.anchor) === this.anchor && fit(this.head) === this.head) {
      return this;
    }
    return new Cursor(fit(this.anchor), fit(this.head));
  }

  equals(other: Cursor): boolean {
    return this.anchor === other.anchor && this.head === other.head;
  }
}

/**
 * Every cursor in a note, sorted by position, never overlapping. One of them
 * is the main cursor: the one the view scrolls to.
 */
export class CursorSet {
  private constructor(
    readonly all: readonly Cursor[],
    readonly mainIndex: number,
  ) {}

  static single(offset: number): CursorSet {
    return new CursorSet([Cursor.at(offset)], 0);
  }

  /**
   * Sorts the cursors and merges any that touch or overlap. `main` is the
   * index, in `cursors`, of the main cursor.
   */
  static of(cursors: readonly Cursor[], main = cursors.length - 1): CursorSet {
    if (cursors.length === 0) {
      throw new RangeError("A note needs at least one cursor");
    }
    const tagged = cursors
      .map((cursor, index) => ({ cursor, isMain: index === main }))
      .sort((left, right) => left.cursor.from - right.cursor.from || left.cursor.to - right.cursor.to);
    const merged: { cursor: Cursor; isMain: boolean }[] = [];
    for (const entry of tagged) {
      const last = merged[merged.length - 1];
      const overlaps =
        last !== undefined &&
        (entry.cursor.from < last.cursor.to ||
          (entry.cursor.from === last.cursor.to && (entry.cursor.isCaret || last.cursor.isCaret)));
      if (!overlaps) {
        merged.push({ ...entry });
        continue;
      }
      const from = Math.min(last.cursor.from, entry.cursor.from);
      const to = Math.max(last.cursor.to, entry.cursor.to);
      const backwards = entry.cursor.head < entry.cursor.anchor || last.cursor.head < last.cursor.anchor;
      last.cursor = backwards ? new Cursor(to, from) : new Cursor(from, to);
      last.isMain = last.isMain || entry.isMain;
    }
    const mainIndex = Math.max(
      0,
      merged.findIndex((entry) => entry.isMain),
    );
    return new CursorSet(
      merged.map((entry) => entry.cursor),
      mainIndex,
    );
  }

  get main(): Cursor {
    return this.all[this.mainIndex];
  }

  get size(): number {
    return this.all.length;
  }

  /** Caret offsets, in order. */
  get heads(): number[] {
    return this.all.map((cursor) => cursor.head);
  }

  /** The same cursors in the text produced by `splice`. */
  carry(splice: Splice, lean: Lean): CursorSet {
    return CursorSet.of(
      this.all.map((cursor) => cursor.carry(splice, lean)),
      this.mainIndex,
    );
  }

  /** Replaces every cursor through `change`, keeping the main one. */
  map(change: (cursor: Cursor) => Cursor): CursorSet {
    return CursorSet.of(this.all.map(change), this.mainIndex);
  }

  clamp(length: number): CursorSet {
    return CursorSet.of(
      this.all.map((cursor) => cursor.clamp(length)),
      this.mainIndex,
    );
  }

  /** Adds a cursor and makes it the main one. */
  add(cursor: Cursor): CursorSet {
    return CursorSet.of([...this.all, cursor], this.all.length);
  }

  /** Keeps only the main cursor. */
  onlyMain(): CursorSet {
    return new CursorSet([this.main], 0);
  }

  equals(other: CursorSet): boolean {
    return (
      this.mainIndex === other.mainIndex &&
      this.all.length === other.all.length &&
      this.all.every((cursor, index) => cursor.equals(other.all[index]))
    );
  }
}
