import { expect, it } from "vitest";

import { openNote, ranges } from "./support";

it("selects the old word on undo and the typed word on redo after typing over a selection", () => {
  const { session, type, keys } = openNote("Call the plumber\nBuy milk");
  session.click(11);
  keys("Mod-d");
  expect(ranges(session)).toEqual([[9, 16]]);
  type("doctor");
  expect(session.text).toBe("Call the doctor\nBuy milk");

  session.click(0);
  keys("Mod-z");
  expect(session.text).toBe("Call the plumber\nBuy milk");
  expect(ranges(session)).toEqual([[9, 16]]);

  session.click(0);
  keys("Mod-Shift-z");
  expect(session.text).toBe("Call the doctor\nBuy milk");
  expect(ranges(session)).toEqual([[9, 15]]);

  session.click(0);
  keys("Mod-z");
  expect(session.text).toBe("Call the plumber\nBuy milk");
  expect(ranges(session)).toEqual([[9, 16]]);
});
