import { expect, it } from "vitest";

import { carets, openNote } from "./support";

it("moves the cursor along with text that undo and redo change before it", () => {
  const { session, keys } = openNote("Groceries\nBuy milk");
  session.click(14);
  keys("Tab");
  expect(session.text).toBe("Groceries\n  Buy milk");
  expect(carets(session)).toEqual([16]);

  session.click(0);
  keys("Mod-z");
  expect(session.text).toBe("Groceries\nBuy milk");
  expect(carets(session)).toEqual([14]);

  session.click(0);
  keys("Mod-Shift-z");
  expect(session.text).toBe("Groceries\n  Buy milk");
  expect(carets(session)).toEqual([16]);

  session.click(0);
  keys("Mod-z");
  expect(session.text).toBe("Groceries\nBuy milk");
  expect(carets(session)).toEqual([14]);
});
