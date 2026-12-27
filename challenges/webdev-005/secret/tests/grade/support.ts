import { press } from "../src/session/keymap";
import { EditSession } from "../src/session/session";

/** A note open in an editing session with a fake clock that starts at 1000 ms. */
export function openNote(text: string) {
  let now = 1_000;
  const session = new EditSession({ text, clock: () => now });
  return {
    session,
    /** Lets time pass, as between two key presses. */
    wait(ms: number) {
      now += ms;
    },
    /** Presses each key in turn, 100 ms apart (a steady typist). */
    keys(...keys: string[]) {
      for (const key of keys) {
        press(session, key);
        now += 100;
      }
    },
    /** Types the text one key per character, 100 ms apart. */
    type(text: string) {
      for (const char of text) {
        press(session, char);
        now += 100;
      }
    },
  };
}

/** Caret offsets of every cursor, in order. */
export function carets(session: EditSession): number[] {
  return session.cursors.heads;
}

/** Every cursor as [anchor, head], in order. */
export function selections(session: EditSession): [number, number][] {
  return session.cursors.all.map((cursor) => [cursor.anchor, cursor.head]);
}

/** Every cursor as [from, to], in order, whichever way it was selected. */
export function ranges(session: EditSession): [number, number][] {
  return session.cursors.all.map((cursor) => [cursor.from, cursor.to]);
}
