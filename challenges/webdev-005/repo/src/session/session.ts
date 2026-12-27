import { CursorSet } from "../cursor/cursor";
import { Timeline, type EditKind } from "../history/timeline";
import { TextBuffer } from "../text/buffer";
import { Splice, type Replacement } from "../text/splice";

export interface SessionOptions {
  readonly text?: string;
  /** Milliseconds; tests pass a fake clock. Defaults to Date.now. */
  readonly clock?: () => number;
  /** Edits of one kind closer together than this undo as one step. */
  readonly joinWithinMs?: number;
  readonly historyDepth?: number;
  /** What Tab inserts at the start of a line. Default two spaces. */
  readonly indentUnit?: string;
}

/** An edit as commands describe it. */
export interface EditRequest {
  readonly replacements: readonly Replacement[];
  /** The cursors after the edit, in the new text. Defaults to the old cursors carried along. */
  readonly cursors?: CursorSet;
  readonly kind?: EditKind;
  /** False for edits that should not be undoable (loading a note, say). */
  readonly undoable?: boolean;
}

export type SessionEvent =
  | { readonly type: "edit"; readonly splice: Splice }
  | { readonly type: "cursors" }
  | { readonly type: "undo" | "redo"; readonly splice: Splice };

export type Listener = (event: SessionEvent) => void;

/**
 * The editing state of one open note: its text, its cursors and its undo
 * history. Commands in commands.ts work on a session; a view listens to it.
 */
export class EditSession {
  private textBuffer: TextBuffer;
  private cursorSet: CursorSet;
  private readonly timeline: Timeline;
  private readonly clock: () => number;
  private readonly listeners = new Set<Listener>();
  readonly indentUnit: string;

  constructor(options: SessionOptions = {}) {
    this.textBuffer = TextBuffer.of(options.text ?? "");
    this.cursorSet = CursorSet.single(0);
    this.clock = options.clock ?? (() => Date.now());
    this.timeline = new Timeline({ joinWithinMs: options.joinWithinMs, depth: options.historyDepth });
    this.indentUnit = options.indentUnit ?? "  ";
  }

  get buffer(): TextBuffer {
    return this.textBuffer;
  }

  get text(): string {
    return this.textBuffer.toString();
  }

  get cursors(): CursorSet {
    return this.cursorSet;
  }

  get canUndo(): boolean {
    return this.timeline.canUndo;
  }

  get canRedo(): boolean {
    return this.timeline.canRedo;
  }

  /** Applies an edit, records it for undo and moves the cursors. */
  edit(request: EditRequest): Splice {
    const before = this.textBuffer;
    const cursorsBefore = this.cursorSet;
    const splice = Splice.build(before.length, request.replacements);
    if (splice.isIdentity) {
      if (request.cursors !== undefined) {
        this.setCursors(request.cursors);
      }
      return splice;
    }
    this.textBuffer = splice.applyTo(before);
    this.cursorSet = (request.cursors ?? cursorsBefore.carry(splice, 1)).clamp(this.textBuffer.length);
    if (request.undoable === false) {
      this.timeline.seal();
    } else {
      this.timeline.record({
        before,
        splice,
        cursorsBefore,
        kind: request.kind ?? "other",
        time: this.clock(),
      });
    }
    this.emit({ type: "edit", splice });
    return splice;
  }

  /** Moves the cursors without editing. Ends the current typing step. */
  setCursors(cursors: CursorSet): void {
    const next = cursors.clamp(this.textBuffer.length);
    this.timeline.seal();
    if (next.equals(this.cursorSet)) {
      return;
    }
    this.cursorSet = next;
    this.emit({ type: "cursors" });
  }

  /** Puts a single caret at `offset`, as a click does. */
  click(offset: number): void {
    this.setCursors(CursorSet.single(offset));
  }

  undo(): boolean {
    const restored = this.timeline.undo(this.textBuffer, this.cursorSet);
    if (restored === null) {
      return false;
    }
    this.textBuffer = restored.text;
    this.cursorSet = restored.cursors;
    this.emit({ type: "undo", splice: restored.splice });
    return true;
  }

  redo(): boolean {
    const restored = this.timeline.redo(this.textBuffer, this.cursorSet);
    if (restored === null) {
      return false;
    }
    this.textBuffer = restored.text;
    this.cursorSet = restored.cursors;
    this.emit({ type: "redo", splice: restored.splice });
    return true;
  }

  /** Replaces the whole text without an undo step, for example when the note is reloaded. */
  load(text: string): void {
    this.textBuffer = TextBuffer.of(text);
    this.cursorSet = CursorSet.single(0);
    this.timeline.clear();
    this.emit({ type: "cursors" });
  }

  subscribe(listener: Listener): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  private emit(event: SessionEvent): void {
    for (const listener of [...this.listeners]) {
      listener(event);
    }
  }
}
