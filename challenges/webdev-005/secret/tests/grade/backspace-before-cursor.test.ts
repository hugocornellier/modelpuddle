import { expect, it } from "vitest";

import { carets, openNote } from "./support";

it("brings the cursor back to the right place after undoing and redoing a backspace run", () => {
  const { session, keys } = openNote("Call the plumber today\nBuy milk");
  session.click(22);
  keys("Backspace", "Backspace", "Backspace", "Backspace", "Backspace", "Backspace");
  expect(session.text).toBe("Call the plumber\nBuy milk");
  expect(carets(session)).toEqual([16]);

  session.click(0);
  keys("Mod-z");
  expect(session.text).toBe("Call the plumber today\nBuy milk");
  expect(carets(session)).toEqual([22]);

  session.click(0);
  keys("Mod-Shift-z");
  expect(session.text).toBe("Call the plumber\nBuy milk");
  expect(carets(session)).toEqual([16]);

  session.click(0);
  keys("Mod-z");
  expect(session.text).toBe("Call the plumber today\nBuy milk");
  expect(carets(session)).toEqual([22]);
});
