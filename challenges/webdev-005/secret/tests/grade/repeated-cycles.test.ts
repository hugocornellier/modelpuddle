import { expect, it } from "vitest";

import { carets, openNote } from "./support";

it("[regression] keeps the cursor at the edit through several undo and redo cycles", () => {
  const { session, type, keys } = openNote("Call the plumber\nBuy milk");
  session.click(16);
  type(" today");

  for (let round = 0; round < 3; round++) {
    keys("Mod-z");
    expect(session.text).toBe("Call the plumber\nBuy milk");
    expect(carets(session)).toEqual([16]);
    keys("Mod-Shift-z");
    expect(session.text).toBe("Call the plumber today\nBuy milk");
    expect(carets(session)).toEqual([22]);
  }
});
