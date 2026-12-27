import type { TextBuffer } from "./buffer";

export type CharClass = "word" | "space" | "punct";

export function classify(char: string): CharClass {
  if (char === "" || /\s/.test(char)) {
    return "space";
  }
  return /[\p{L}\p{N}_'’]/u.test(char) ? "word" : "punct";
}

/** The word around `offset`, or an empty range when it sits between spaces. */
export function wordAt(buffer: TextBuffer, offset: number): { from: number; to: number } {
  const line = buffer.lineAt(offset);
  let from = offset;
  let to = offset;
  while (from > line.from && classify(buffer.charAt(from - 1)) === "word") {
    from--;
  }
  while (to < line.to && classify(buffer.charAt(to)) === "word") {
    to++;
  }
  return { from, to };
}

export function countWords(text: string): number {
  return text.split(/\s+/).filter((part) => /[\p{L}\p{N}]/u.test(part)).length;
}
