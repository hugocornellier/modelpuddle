import type { CursorSet } from "../cursor/cursor";
import type { TextBuffer } from "../text/buffer";
import type { Splice } from "../text/splice";

/** What kind of edit a step came from; only steps of one kind are joined. */
export type EditKind = "typing" | "deleting" | "other";

/** One entry of the undo or redo list. */
export interface Step {
  /** Applying this to the current text takes the step back (or forward again). */
  readonly splice: Splice;
  /** The cursors to show once the step has been applied. */
  readonly cursors: CursorSet;
  readonly kind: EditKind;
  /** Clock time of the last edit in the step, in milliseconds. */
  readonly time: number;
}

/** A recorded edit, as the session reports it. */
export interface EditRecord {
  /** The text before the edit. */
  readonly before: TextBuffer;
  readonly splice: Splice;
  /** The cursors just before the edit. */
  readonly cursorsBefore: CursorSet;
  readonly kind: EditKind;
  readonly time: number;
}

/** The text and cursors after an undo or redo. */
export interface Restored {
  readonly text: TextBuffer;
  readonly cursors: CursorSet;
  /** The splice that was applied, from the old text to `text`. */
  readonly splice: Splice;
}

export interface TimelineOptions {
  /** Edits of one kind closer together than this join one step. Default 750. */
  readonly joinWithinMs?: number;
  /** Most undo steps kept. Default 200. */
  readonly depth?: number;
}

/**
 * Undo and redo for one note. Every edit becomes a step on the undo list
 * that holds the reverse splice; a run of typing (or of deleting) joins the
 * step before it while it continues without a pause or a cursor move.
 * Undoing a step moves its reverse onto the redo list, and the other way.
 */
export class Timeline {
  private readonly undoSteps: Step[] = [];
  private redoSteps: Step[] = [];
  /** Whether the next edit may join the last undo step. */
  private joinable = false;
  private readonly joinWithinMs: number;
  private readonly depth: number;

  constructor(options: TimelineOptions = {}) {
    this.joinWithinMs = options.joinWithinMs ?? 750;
    this.depth = Math.max(1, options.depth ?? 200);
  }

  get undoDepth(): number {
    return this.undoSteps.length;
  }

  get redoDepth(): number {
    return this.redoSteps.length;
  }

  get canUndo(): boolean {
    return this.undoSteps.length > 0;
  }

  get canRedo(): boolean {
    return this.redoSteps.length > 0;
  }

  /** Records an edit the user made. Any redo steps are dropped. */
  record(edit: EditRecord): void {
    if (edit.splice.isIdentity) {
      return;
    }
    const back = edit.splice.reverse(edit.before);
    const last = this.undoSteps[this.undoSteps.length - 1];
    if (
      this.joinable &&
      last !== undefined &&
      edit.kind !== "other" &&
      last.kind === edit.kind &&
      edit.time - last.time <= this.joinWithinMs
    ) {
      this.undoSteps[this.undoSteps.length - 1] = {
        splice: back.then(last.splice),
        cursors: last.cursors,
        kind: last.kind,
        time: edit.time,
      };
    } else {
      this.undoSteps.push({ splice: back, cursors: edit.cursorsBefore, kind: edit.kind, time: edit.time });
      if (this.undoSteps.length > this.depth) {
        this.undoSteps.shift();
      }
    }
    this.redoSteps = [];
    this.joinable = true;
  }

  /** Stops the next edit from joining the last step (after a cursor move, say). */
  seal(): void {
    this.joinable = false;
  }

  undo(text: TextBuffer, cursors: CursorSet): Restored | null {
    return this.take(this.undoSteps, this.redoSteps, text, cursors);
  }

  redo(text: TextBuffer, cursors: CursorSet): Restored | null {
    return this.take(this.redoSteps, this.undoSteps, text, cursors);
  }

  /** Forgets every step, for example after the note is reloaded. */
  clear(): void {
    this.undoSteps.length = 0;
    this.redoSteps = [];
    this.joinable = false;
  }

  /**
   * Applies the last step of `source` to `text` and files its reverse on
   * `target`, so the opposite command can take it back again.
   */
  private take(source: Step[], target: Step[], text: TextBuffer, cursors: CursorSet): Restored | null {
    const step = source.pop();
    if (step === undefined) {
      return null;
    }
    const restored = step.splice.applyTo(text);
    const again = step.splice.reverse(text);
    target.push({
      splice: again,
      cursors,
      kind: step.kind,
      time: step.time,
    });
    this.joinable = false;
    return { text: restored, cursors: step.cursors.clamp(restored.length), splice: step.splice };
  }
}
