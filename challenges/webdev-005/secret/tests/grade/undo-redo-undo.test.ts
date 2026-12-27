import { expect, it } from "vitest";

import { carets, openNote } from "./support";

it("puts the cursor back at the removed text when undoing again after a redo", () => {
  const { session, type, keys } = openNote("Call the plumber\nBuy milk");
  session.click(16);
  type(" today");
  expect(session.text).toBe("Call the plumber today\nBuy milk");

  keys("Mod-z");
  expect(session.text).toBe("Call the plumber\nBuy milk");
  expect(carets(session)).toEqual([16]);

  session.click(0);
  keys("Mod-Shift-z");
  expect(session.text).toBe("Call the plumber today\nBuy milk");

  keys("Mod-z");
  expect(session.text).toBe("Call the plumber\nBuy milk");
  expect(carets(session)).toEqual([16]);
});
