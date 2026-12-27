import { expect, it } from "vitest";

import { carets, openNote } from "./support";

it("[regression] undoes a run of typing as one step and redoes it", () => {
  const { session, type, keys } = openNote("Buy milk");
  session.click(8);
  type(" and eggs");
  expect(session.text).toBe("Buy milk and eggs");

  keys("Mod-z");
  expect(session.text).toBe("Buy milk");
  expect(carets(session)).toEqual([8]);

  keys("Mod-Shift-z");
  expect(session.text).toBe("Buy milk and eggs");
});
