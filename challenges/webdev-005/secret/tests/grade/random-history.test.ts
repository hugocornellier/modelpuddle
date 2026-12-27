import { expect, it } from "vitest";

import { carets, openNote } from "./support";

/** Small seeded random numbers, so every run sees the same sequences. */
function seeded(seed: number) {
  let state = seed >>> 0;
  const next = () => {
    state = (state + 0x6d2b79f5) >>> 0;
    let t = state;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
  return {
    below: (count: number) => Math.floor(next() * count),
    chance: (p: number) => next() < p,
  };
}

/** One contiguous change: replace text[from, to) with insert. */
interface Change {
  from: number;
  to: number;
  insert: string;
}

function applyChange(text: string, change: Change): string {
  return text.slice(0, change.from) + change.insert + text.slice(change.to);
}

function invert(text: string, change: Change): Change {
  return { from: change.from, to: change.from + change.insert.length, insert: text.slice(change.from, change.to) };
}

/**
 * Where a cursor goes when the change is made: text written right at it puts
 * it after that text; removed text around it or after it pulls it to where
 * that text was, ending up after anything written in its place.
 */
function follow(offset: number, change: Change): number {
  if (offset < change.from) {
    return offset;
  }
  if (offset === change.from && change.to > change.from) {
    return offset;
  }
  if (offset <= change.to) {
    return change.from + change.insert.length;
  }
  return offset + change.insert.length - (change.to - change.from);
}

/** A step on the model's lists: the change it makes and where it leaves the cursor. */
interface ModelStep {
  change: Change;
  caret: number;
}

function runSequence(seed: number, operations: number): void {
  const random = seeded(seed);
  const letters = "abcdefghij";
  let text = "";
  for (let index = 0; index < 30; index++) {
    text += index % 10 === 9 ? "\n" : letters[random.below(letters.length)];
  }
  const note = openNote(text);
  const { session } = note;
  const undoList: ModelStep[] = [];
  const redoList: ModelStep[] = [];

  const take = (from: ModelStep[], to: ModelStep[], key: string, label: string) => {
    const step = from.pop();
    note.keys(key);
    if (step === undefined) {
      expect(session.text, label).toBe(text);
      return;
    }
    const opposite = invert(text, step.change);
    text = applyChange(text, step.change);
    to.push({ change: opposite, caret: follow(step.caret, opposite) });
    expect(session.text, label).toBe(text);
    expect(carets(session), label).toEqual([step.caret]);
  };

  for (let operation = 0; operation < operations; operation++) {
    const label = `seed ${seed}, operation ${operation}`;
    const roll = random.below(100);
    if (roll < 45) {
      const at = random.below(text.length + 1);
      session.click(at);
      let change: Change;
      const kind = random.below(3);
      if (kind === 0) {
        let insert = "";
        for (let count = 1 + random.below(4); count > 0; count--) {
          insert += letters[random.below(letters.length)];
        }
        note.type(insert);
        change = { from: at, to: at, insert };
      } else if (kind === 1) {
        const count = 1 + random.below(3);
        note.keys(...Array<string>(count).fill("Delete"));
        change = { from: at, to: Math.min(text.length, at + count), insert: "" };
      } else {
        const count = 1 + random.below(3);
        note.keys(...Array<string>(count).fill("Backspace"));
        change = { from: Math.max(0, at - count), to: at, insert: "" };
      }
      if (change.to > change.from || change.insert !== "") {
        undoList.push({ change: invert(text, change), caret: at });
        redoList.length = 0;
        text = applyChange(text, change);
      }
      expect(session.text, label).toBe(text);
      note.wait(2_000);
      continue;
    }
    if (random.chance(0.5)) {
      session.click(random.below(text.length + 1));
    }
    if (roll < 75) {
      take(undoList, redoList, "Mod-z", `${label} (undo)`);
    } else {
      take(redoList, undoList, "Mod-Shift-z", `${label} (redo)`);
    }
    expect(session.canUndo, label).toBe(undoList.length > 0);
    expect(session.canRedo, label).toBe(redoList.length > 0);
  }
}

it("keeps text and cursor right over random typing, deleting, undo and redo", () => {
  for (let seed = 1; seed <= 40; seed++) {
    runSequence(seed, 80);
  }
});
