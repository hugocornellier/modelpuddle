import { expect, it } from "vitest";

import { carets, openNote } from "./support";

it("puts the cursor after the text a redo brings back, wherever I clicked before", () => {
  const { session, type, keys } = openNote("Call the plumber\nBuy milk");
  session.click(16);
  type(" today");
  session.click(0);

  keys("Mod-z");
  expect(session.text).toBe("Call the plumber\nBuy milk");
  expect(carets(session)).toEqual([16]);

  keys("Mod-Shift-z");
  expect(session.text).toBe("Call the plumber today\nBuy milk");
  expect(carets(session)).toEqual([22]);

  keys("Mod-z");
  expect(carets(session)).toEqual([16]);

  session.click(25);
  keys("Mod-Shift-z");
  expect(session.text).toBe("Call the plumber today\nBuy milk");
  expect(carets(session)).toEqual([22]);
});
