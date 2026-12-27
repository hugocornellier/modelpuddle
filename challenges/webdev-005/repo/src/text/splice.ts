import { TextBuffer } from "./buffer";

/**
 * A run of a splice: either `keep` characters that stay as they are, or a
 * place where `cut` characters are removed and `put` is written instead.
 */
export type Run = KeepRun | ChangeRun;
export interface KeepRun {
  readonly keep: number;
}
export interface ChangeRun {
  readonly cut: number;
  readonly put: string;
}

/** One replacement in the coordinates of the text before the edit. */
export interface Replacement {
  readonly from: number;
  readonly to: number;
  readonly insert: string;
}

/** A changed region, in old (`from`/`to`) and new (`newFrom`/`newTo`) offsets. */
export interface Region {
  readonly from: number;
  readonly to: number;
  readonly newFrom: number;
  readonly newTo: number;
}

/**
 * Which way an offset leans when text is written exactly where it sits:
 * -1 stays in front of the new text, 1 moves past it.
 */
export type Lean = -1 | 1;

function isKeep(run: Run): run is KeepRun {
  return "keep" in run;
}

/** Collects runs, merging neighbours of the same type. */
class RunWriter {
  readonly runs: Run[] = [];

  keep(count: number): void {
    if (count <= 0) {
      return;
    }
    const last = this.runs[this.runs.length - 1];
    if (last !== undefined && isKeep(last)) {
      this.runs[this.runs.length - 1] = { keep: last.keep + count };
    } else {
      this.runs.push({ keep: count });
    }
  }

  change(cut: number, put: string): void {
    if (cut <= 0 && put === "") {
      return;
    }
    const last = this.runs[this.runs.length - 1];
    if (last !== undefined && !isKeep(last)) {
      this.runs[this.runs.length - 1] = { cut: last.cut + cut, put: last.put + put };
    } else {
      this.runs.push({ cut, put });
    }
  }
}

/** Walks runs while parts of the current run are used up. */
class RunReader {
  private index = 0;
  keep = 0;
  cut = 0;
  put = "";

  constructor(private readonly runs: readonly Run[]) {
    this.settle();
  }

  /** Loads the next run once the current one is used up. */
  settle(): void {
    while (this.keep === 0 && this.cut === 0 && this.put === "" && this.index < this.runs.length) {
      const run = this.runs[this.index++];
      if (isKeep(run)) {
        this.keep = run.keep;
      } else {
        this.cut = run.cut;
        this.put = run.put;
      }
    }
  }
}

/**
 * An edit to a whole note: what to keep, remove and write, from start to end.
 * A splice knows the length of the text it applies to, can move offsets from
 * the old text to the new one, and can be undone against the old text.
 */
export class Splice {
  private constructor(readonly runs: readonly Run[]) {}

  /**
   * Builds a splice from replacements on a text of `length` characters.
   * Replacements may come in any order but must not overlap; several
   * insertions at one offset are written in the order given.
   */
  static build(length: number, replacements: readonly Replacement[]): Splice {
    const sorted = replacements
      .map((replacement, order) => ({ replacement, order }))
      .sort((left, right) => left.replacement.from - right.replacement.from || left.order - right.order)
      .map((entry) => entry.replacement);
    const writer = new RunWriter();
    let position = 0;
    for (const { from, to, insert } of sorted) {
      if (from < position || to < from || to > length) {
        throw new RangeError(`Bad replacement ${from}..${to} in a text of ${length}`);
      }
      writer.keep(from - position);
      writer.change(to - from, insert);
      position = to;
    }
    writer.keep(length - position);
    return new Splice(writer.runs);
  }

  /** Length of the text this splice applies to. */
  get lengthBefore(): number {
    let total = 0;
    for (const run of this.runs) {
      total += isKeep(run) ? run.keep : run.cut;
    }
    return total;
  }

  /** Length of the text this splice produces. */
  get lengthAfter(): number {
    let total = 0;
    for (const run of this.runs) {
      total += isKeep(run) ? run.keep : run.put.length;
    }
    return total;
  }

  /** True when applying the splice changes nothing. */
  get isIdentity(): boolean {
    return this.runs.every(isKeep);
  }

  applyTo(buffer: TextBuffer): TextBuffer {
    if (buffer.length !== this.lengthBefore) {
      throw new RangeError(`Splice expects ${this.lengthBefore} characters, the note has ${buffer.length}`);
    }
    let result = "";
    let position = 0;
    for (const run of this.runs) {
      if (isKeep(run)) {
        result += buffer.slice(position, position + run.keep);
        position += run.keep;
      } else {
        result += run.put;
        position += run.cut;
      }
    }
    return TextBuffer.of(result);
  }

  /**
   * The splice that takes the result of this one back to `before`, the text
   * this one was applied to.
   */
  reverse(before: TextBuffer): Splice {
    const writer = new RunWriter();
    let position = 0;
    for (const run of this.runs) {
      if (isKeep(run)) {
        writer.keep(run.keep);
        position += run.keep;
      } else {
        writer.change(run.put.length, before.slice(position, position + run.cut));
        position += run.cut;
      }
    }
    return new Splice(writer.runs);
  }

  /** This splice followed by `next`, as one splice. */
  then(next: Splice): Splice {
    if (this.lengthAfter !== next.lengthBefore) {
      throw new RangeError("Splices do not line up");
    }
    const out = new RunWriter();
    const first = new RunReader(this.runs);
    const second = new RunReader(next.runs);
    for (;;) {
      if (first.cut > 0) {
        out.change(first.cut, "");
        first.cut = 0;
      }
      if (second.put !== "") {
        out.change(0, second.put);
        second.put = "";
      }
      first.settle();
      second.settle();
      if (first.cut > 0 || second.put !== "") {
        continue;
      }
      const firstHas = first.keep > 0 || first.put !== "";
      const secondHas = second.keep > 0 || second.cut > 0;
      if (!firstHas && !secondHas) {
        break;
      }
      if (!firstHas || !secondHas) {
        throw new RangeError("Splices do not line up");
      }
      const step = Math.min(first.keep || first.put.length, second.keep || second.cut);
      if (first.keep > 0) {
        if (second.keep > 0) {
          out.keep(step);
        } else {
          out.change(step, "");
        }
        first.keep -= step;
      } else {
        if (second.keep > 0) {
          out.change(0, first.put.slice(0, step));
        }
        first.put = first.put.slice(step);
      }
      if (second.keep > 0) {
        second.keep -= step;
      } else {
        second.cut -= step;
      }
    }
    return new Splice(out.runs);
  }

  /**
   * Where an offset in the old text ends up in the new text. Text removed
   * around the offset pulls it to where that text was; text written exactly
   * at the offset puts it in front of or past the new text, as `lean` says.
   */
  carry(offset: number, lean: Lean): number {
    let oldPos = 0;
    let newPos = 0;
    for (const run of this.runs) {
      if (isKeep(run)) {
        if (offset < oldPos + run.keep) {
          return newPos + Math.max(0, offset - oldPos);
        }
        oldPos += run.keep;
        newPos += run.keep;
        continue;
      }
      if (run.cut === 0) {
        if (offset === oldPos && lean < 0) {
          return newPos;
        }
        newPos += run.put.length;
        continue;
      }
      const end = oldPos + run.cut;
      if (offset <= oldPos) {
        return newPos;
      }
      if (offset < end) {
        return lean < 0 ? newPos : newPos + run.put.length;
      }
      oldPos = end;
      newPos += run.put.length;
    }
    return newPos + (offset - oldPos);
  }

  /** The changed regions, in order. */
  regions(): Region[] {
    const found: Region[] = [];
    let oldPos = 0;
    let newPos = 0;
    for (const run of this.runs) {
      if (isKeep(run)) {
        oldPos += run.keep;
        newPos += run.keep;
      } else {
        found.push({ from: oldPos, to: oldPos + run.cut, newFrom: newPos, newTo: newPos + run.put.length });
        oldPos += run.cut;
        newPos += run.put.length;
      }
    }
    return found;
  }
}
