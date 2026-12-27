import { expect, it } from "vitest";

import { carets, openNote } from "./support";

it("puts the cursor after text that comes back exactly where the cursor is", () => {
  const { session, keys } = openNote("Call the plumber today\nBuy milk");
  session.click(16);
  keys("Delete", "Delete", "Delete", "Delete", "Delete", "Delete");
  expect(session.text).toBe("Call the plumber\nBuy milk");
  expect(carets(session)).toEqual([16]);

  session.click(0);
  keys("Mod-z");
  expect(session.text).toBe("Call the plumber today\nBuy milk");
  expect(carets(session)).toEqual([16]);

  session.click(0);
  keys("Mod-Shift-z");
  expect(session.text).toBe("Call the plumber\nBuy milk");
  expect(carets(session)).toEqual([16]);

  session.click(0);
  keys("Mod-z");
  expect(session.text).toBe("Call the plumber today\nBuy milk");
  expect(carets(session)).toEqual([22]);
});
