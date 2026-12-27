import { expect, it } from "vitest";

import { openNote, selections } from "./support";

it("keeps a selection that starts where an indent comes back after the indent on redo", () => {
  const { session, keys } = openNote("Groceries\nBuy milk");
  session.click(14);
  keys("Shift-Home");
  expect(selections(session)).toEqual([[14, 10]]);
  keys("Tab");
  expect(session.text).toBe("Groceries\n  Buy milk");
  expect(selections(session)).toEqual([[16, 12]]);

  session.click(0);
  keys("Mod-z");
  expect(session.text).toBe("Groceries\nBuy milk");
  expect(selections(session)).toEqual([[14, 10]]);

  session.click(0);
  keys("Mod-Shift-z");
  expect(session.text).toBe("Groceries\n  Buy milk");
  expect(selections(session)).toEqual([[16, 12]]);

  session.click(0);
  keys("Mod-z");
  expect(session.text).toBe("Groceries\nBuy milk");
  expect(selections(session)).toEqual([[14, 10]]);
});
