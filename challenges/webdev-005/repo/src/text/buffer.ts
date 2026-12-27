/** One line of a note, without its line break. */
export interface LineInfo {
  /** 1-based line number. */
  readonly number: number;
  /** Offset of the first character of the line. */
  readonly from: number;
  /** Offset just past the last character of the line (before the break). */
  readonly to: number;
  readonly text: string;
}

/**
 * The text of a note. Buffers never change: every edit makes a new one, so
 * the history can keep old buffers around cheaply.
 */
export class TextBuffer {
  private readonly lineStarts: readonly number[];

  private constructor(private readonly content: string) {
    const starts = [0];
    for (let index = 0; index < content.length; index++) {
      if (content.charCodeAt(index) === 10) {
        starts.push(index + 1);
      }
    }
    this.lineStarts = starts;
  }

  static of(text: string): TextBuffer {
    return new TextBuffer(text.replace(/\r\n?/g, "\n"));
  }

  static readonly empty = new TextBuffer("");

  get length(): number {
    return this.content.length;
  }

  get lineCount(): number {
    return this.lineStarts.length;
  }

  slice(from: number, to: number = this.length): string {
    return this.content.slice(this.clamp(from), this.clamp(to));
  }

  charAt(offset: number): string {
    return this.content.charAt(offset);
  }

  /** Pulls an offset into the range 0..length. */
  clamp(offset: number): number {
    return Math.max(0, Math.min(this.length, Math.round(offset)));
  }

  /** The line that contains the given offset. */
  lineAt(offset: number): LineInfo {
    const target = this.clamp(offset);
    let low = 0;
    let high = this.lineStarts.length - 1;
    while (low < high) {
      const middle = (low + high + 1) >> 1;
      if (this.lineStarts[middle] <= target) {
        low = middle;
      } else {
        high = middle - 1;
      }
    }
    return this.line(low + 1);
  }

  /** Line by 1-based number. */
  line(number: number): LineInfo {
    if (number < 1 || number > this.lineStarts.length) {
      throw new RangeError(`No line ${number} in a note of ${this.lineStarts.length} lines`);
    }
    const from = this.lineStarts[number - 1];
    const to = number < this.lineStarts.length ? this.lineStarts[number] - 1 : this.content.length;
    return { number, from, to, text: this.content.slice(from, to) };
  }

  /** Offset of a 1-based line and 0-based column, clamped to the line. */
  offsetOf(lineNumber: number, column: number): number {
    const line = this.line(Math.max(1, Math.min(this.lineCount, lineNumber)));
    return Math.min(line.to, line.from + Math.max(0, column));
  }

  toString(): string {
    return this.content;
  }
}
