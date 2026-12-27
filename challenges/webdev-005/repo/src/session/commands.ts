import { Cursor, CursorSet } from "../cursor/cursor";
import type { LineInfo } from "../text/buffer";
import { Splice, type Replacement } from "../text/splice";
import { wordAt } from "../text/words";
import type { EditSession } from "./session";

/** A command returns false when it had nothing to do. */
export type Command = (session: EditSession) => boolean;

interface Span {
  from: number;
  to: number;
}

/** Sorts spans and merges those that overlap or touch. */
function mergeSpans(spans: readonly Span[]): Span[] {
  const sorted = [...spans].sort((left, right) => left.from - right.from);
  const merged: Span[] = [];
  for (const span of sorted) {
    const last = merged[merged.length - 1];
    if (last !== undefined && span.from <= last.to) {
      last.to = Math.max(last.to, span.to);
    } else {
      merged.push({ ...span });
    }
  }
  return merged;
}

/** Lines touched by any cursor, each once, in order. */
function touchedLines(session: EditSession): LineInfo[] {
  const buffer = session.buffer;
  const numbers = new Set<number>();
  for (const cursor of session.cursors.all) {
    const first = buffer.lineAt(cursor.from).number;
    let last = buffer.lineAt(cursor.to).number;
    if (last > first && buffer.lineAt(cursor.to).from === cursor.to) {
      last--;
    }
    for (let number = first; number <= last; number++) {
      numbers.add(number);
    }
  }
  return [...numbers].sort((left, right) => left - right).map((number) => buffer.line(number));
}

/** Types `text` at every cursor, replacing selected text. */
export function typeText(session: EditSession, text: string): boolean {
  if (text === "") {
    return false;
  }
  const replacements = session.cursors.all.map((cursor) => ({ from: cursor.from, to: cursor.to, insert: text }));
  writeAtCursors(session, replacements);
  return true;
}

/** Applies typing at the cursors and leaves a caret after the text written at each. */
function writeAtCursors(session: EditSession, replacements: readonly Replacement[]): void {
  const splice = Splice.build(session.buffer.length, replacements);
  const cursors = session.cursors.map((cursor) => Cursor.at(splice.carry(cursor.to, 1)));
  session.edit({ replacements, kind: "typing", cursors });
}

/** Breaks the line at every cursor, keeping the line's indentation and list marker. */
export const insertNewline: Command = (session) => {
  const buffer = session.buffer;
  const replacements = session.cursors.all.map((cursor) => {
    const line = buffer.lineAt(cursor.from);
    const lead = /^(\s*)((?:[-*] (?:\[[ x]\] )?)?)/.exec(line.text)!;
    const marker = lead[2].replace("[x]", "[ ]");
    const onlyMarker = line.text.length === lead[0].length && marker !== "";
    if (onlyMarker && cursor.to === line.to) {
      return { from: line.from, to: line.to, insert: "" };
    }
    return { from: cursor.from, to: cursor.to, insert: `\n${lead[1]}${marker}` };
  });
  writeAtCursors(session, replacements);
  return true;
};

function deleteSpans(session: EditSession, spanFor: (cursor: Cursor) => Span): boolean {
  const spans = mergeSpans(session.cursors.all.map((cursor) => (cursor.isCaret ? spanFor(cursor) : cursor)));
  const replacements: Replacement[] = spans
    .filter((span) => span.to > span.from)
    .map((span) => ({ from: span.from, to: span.to, insert: "" }));
  if (replacements.length === 0) {
    return false;
  }
  session.edit({ replacements, kind: "deleting" });
  return true;
}

/** Backspace: removes the selection, or the character (or indent unit) before each caret. */
export const deleteBackward: Command = (session) => {
  const buffer = session.buffer;
  const unit = session.indentUnit;
  return deleteSpans(session, (cursor) => {
    const line = buffer.lineAt(cursor.head);
    const before = buffer.slice(line.from, cursor.head);
    if (before.length > 0 && /^ +$/.test(before) && unit.trim() === "") {
      const width = before.length % unit.length || unit.length;
      return { from: cursor.head - width, to: cursor.head };
    }
    return { from: Math.max(0, cursor.head - 1), to: cursor.head };
  });
};

/** Delete: removes the selection, or the character after each caret. */
export const deleteForward: Command = (session) =>
  deleteSpans(session, (cursor) => ({ from: cursor.head, to: Math.min(session.buffer.length, cursor.head + 1) }));

/** Tab: indents every line a cursor is on by one unit. */
export const indentMore: Command = (session) => {
  const replacements = touchedLines(session).map((line) => ({
    from: line.from,
    to: line.from,
    insert: session.indentUnit,
  }));
  session.edit({ replacements, kind: "other" });
  return true;
};

// --- moving ------------------------------------------------------------------

function moveEach(session: EditSession, extend: boolean, target: (cursor: Cursor) => Cursor | number): boolean {
  const next = session.cursors.map((cursor) => {
    const moved = target(cursor);
    const goal = typeof moved === "number" ? Cursor.at(moved) : moved;
    return extend ? new Cursor(cursor.anchor, goal.head, goal.goalColumn) : goal;
  });
  session.setCursors(next);
  return true;
}

export const moveLeft = (session: EditSession, extend = false): boolean =>
  moveEach(session, extend, (cursor) => (cursor.isCaret || extend ? Math.max(0, cursor.head - 1) : cursor.from));

export const moveRight = (session: EditSession, extend = false): boolean =>
  moveEach(session, extend, (cursor) =>
    cursor.isCaret || extend ? Math.min(session.buffer.length, cursor.head + 1) : cursor.to,
  );

function moveVertically(session: EditSession, extend: boolean, delta: number): boolean {
  const buffer = session.buffer;
  return moveEach(session, extend, (cursor) => {
    const line = buffer.lineAt(cursor.head);
    const column = cursor.goalColumn ?? cursor.head - line.from;
    const number = line.number + delta;
    if (number < 1) {
      return Cursor.at(0, column);
    }
    if (number > buffer.lineCount) {
      return Cursor.at(buffer.length, column);
    }
    return Cursor.at(buffer.offsetOf(number, column), column);
  });
}

export const moveUp = (session: EditSession, extend = false): boolean => moveVertically(session, extend, -1);
export const moveDown = (session: EditSession, extend = false): boolean => moveVertically(session, extend, 1);

export const moveLineStart = (session: EditSession, extend = false): boolean =>
  moveEach(session, extend, (cursor) => {
    const line = session.buffer.lineAt(cursor.head);
    const indent = line.from + /^\s*/.exec(line.text)![0].length;
    return cursor.head === indent ? line.from : indent;
  });

export const moveLineEnd = (session: EditSession, extend = false): boolean =>
  moveEach(session, extend, (cursor) => session.buffer.lineAt(cursor.head).to);

export const selectAll: Command = (session) => {
  session.setCursors(CursorSet.of([new Cursor(0, session.buffer.length)]));
  return true;
};

/** Selects the word at each caret. */
export const selectWord: Command = (session) => {
  session.setCursors(
    session.cursors.map((cursor) => {
      const word = wordAt(session.buffer, cursor.head);
      return new Cursor(word.from, word.to);
    }),
  );
  return true;
};

function addCursorVertically(session: EditSession, delta: number): boolean {
  const buffer = session.buffer;
  const main = session.cursors.main;
  const line = buffer.lineAt(main.head);
  const number = line.number + delta;
  if (number < 1 || number > buffer.lineCount) {
    return false;
  }
  const column = main.goalColumn ?? main.head - line.from;
  session.setCursors(session.cursors.add(Cursor.at(buffer.offsetOf(number, column), column)));
  return true;
}

export const addCursorBelow: Command = (session) => addCursorVertically(session, 1);

/** Escape: back to the main cursor alone. */
export const singleCursor: Command = (session) => {
  if (session.cursors.size === 1) {
    return false;
  }
  session.setCursors(session.cursors.onlyMain());
  return true;
};

export const undo: Command = (session) => session.undo();
export const redo: Command = (session) => session.redo();
