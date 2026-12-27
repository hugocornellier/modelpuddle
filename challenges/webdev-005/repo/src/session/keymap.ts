import * as commands from "./commands";
import type { EditSession } from "./session";

type Binding = (session: EditSession) => boolean;

/**
 * Key names follow KeyboardEvent.key with modifiers in front, in the order
 * Mod (Ctrl, or Cmd on a Mac), Alt, Shift: "Mod-Shift-z", "Shift-ArrowLeft".
 */
const bindings: Record<string, Binding> = {
  ArrowLeft: (session) => commands.moveLeft(session),
  ArrowRight: (session) => commands.moveRight(session),
  ArrowUp: (session) => commands.moveUp(session),
  ArrowDown: (session) => commands.moveDown(session),
  "Shift-ArrowLeft": (session) => commands.moveLeft(session, true),
  "Shift-ArrowRight": (session) => commands.moveRight(session, true),
  "Shift-ArrowUp": (session) => commands.moveUp(session, true),
  "Shift-ArrowDown": (session) => commands.moveDown(session, true),
  Home: (session) => commands.moveLineStart(session),
  End: (session) => commands.moveLineEnd(session),
  "Shift-Home": (session) => commands.moveLineStart(session, true),
  "Shift-End": (session) => commands.moveLineEnd(session, true),
  "Mod-a": commands.selectAll,
  "Mod-d": commands.selectWord,
  "Mod-Alt-ArrowDown": commands.addCursorBelow,
  Escape: commands.singleCursor,
  Enter: commands.insertNewline,
  Backspace: commands.deleteBackward,
  Delete: commands.deleteForward,
  Tab: commands.indentMore,
  "Mod-z": commands.undo,
  "Mod-Shift-z": commands.redo,
  "Mod-y": commands.redo,
};

/** Writes a key the way the bindings spell it, so "shift-mod-Z" finds "Mod-Shift-z". */
export function normalizeKey(key: string): string {
  const parts = key.split(/-(?!$)/);
  let name = parts.pop()!;
  const modifiers = new Set(parts.map((part) => part.toLowerCase()));
  const has = (...names: string[]) => names.some((modifier) => modifiers.has(modifier));
  if (name.length === 1) {
    name = name.toLowerCase();
  }
  return [
    has("mod", "ctrl", "cmd", "meta") ? "Mod-" : "",
    has("alt", "option") ? "Alt-" : "",
    has("shift") ? "Shift-" : "",
    name,
  ].join("");
}

/**
 * Handles a key press. Printable keys without Mod or Alt are typed; bound
 * keys run their command. Returns whether the key was used.
 */
export function press(session: EditSession, key: string): boolean {
  const normalized = normalizeKey(key);
  const binding = bindings[normalized];
  if (binding !== undefined) {
    return binding(session);
  }
  const printable = key.length === 1 ? key : /^Shift-(.)$/.exec(key)?.[1];
  if (printable !== undefined) {
    return commands.typeText(session, key.length === 1 ? key : printable.toUpperCase());
  }
  return false;
}
