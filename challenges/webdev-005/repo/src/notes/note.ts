import { Cursor, CursorSet } from "../cursor/cursor";
import { EditSession, type SessionOptions } from "../session/session";
import { countWords } from "../text/words";

/** What the notes list stores for a note between visits. */
export interface SavedNote {
  readonly id: string;
  readonly text: string;
  /** Cursors as [anchor, head] pairs; the last pair is the main cursor. */
  readonly cursors?: readonly (readonly [number, number])[];
  readonly updatedAt: number;
}

/**
 * An open note: an editing session plus what the notes list shows about it.
 * The session does the editing; this class only reads it and saves it.
 */
export class Note {
  readonly session: EditSession;
  private changedAt: number;
  private readonly clock: () => number;

  constructor(
    readonly id: string,
    options: SessionOptions = {},
  ) {
    this.clock = options.clock ?? (() => Date.now());
    this.session = new EditSession(options);
    this.changedAt = this.clock();
    this.session.subscribe((event) => {
      if (event.type !== "cursors") {
        this.changedAt = this.clock();
      }
    });
  }

  /** Opens a saved note where the user left it. Undo starts empty. */
  static open(saved: SavedNote, options: Omit<SessionOptions, "text"> = {}): Note {
    const note = new Note(saved.id, { ...options, text: saved.text });
    if (saved.cursors !== undefined && saved.cursors.length > 0) {
      note.session.setCursors(CursorSet.of(saved.cursors.map(([anchor, head]) => new Cursor(anchor, head))));
    }
    note.changedAt = saved.updatedAt;
    return note;
  }

  /** The first line that has any text, without list or heading marks. */
  get title(): string {
    for (const line of this.session.text.split("\n")) {
      const plain = line.replace(/^\s*(?:#+\s*|[-*]\s+(?:\[[ x]\]\s*)?)/, "").trim();
      if (plain !== "") {
        return plain.length > 60 ? `${plain.slice(0, 59)}…` : plain;
      }
    }
    return "Untitled";
  }

  get wordCount(): number {
    return countWords(this.session.text);
  }

  get updatedAt(): number {
    return this.changedAt;
  }

  save(): SavedNote {
    return {
      id: this.id,
      text: this.session.text,
      cursors: [...this.session.cursors.all.filter((cursor) => cursor !== this.session.cursors.main), this.session.cursors.main].map(
        (cursor) => [cursor.anchor, cursor.head] as const,
      ),
      updatedAt: this.changedAt,
    };
  }
}
