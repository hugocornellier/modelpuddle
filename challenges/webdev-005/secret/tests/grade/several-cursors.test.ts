import { expect, it } from "vitest";

import { carets, openNote } from "./support";

it("puts every cursor back at its own edit after undo and redo", () => {
  const { session, type, keys } = openNote("milk\neggs\nbread");
  session.click(4);
  keys("Mod-Alt-ArrowDown", "Mod-Alt-ArrowDown", "End");
  expect(carets(session)).toEqual([4, 9, 15]);
  type(" x2");
  expect(session.text).toBe("milk x2\neggs x2\nbread x2");

  session.click(0);
  keys("Mod-z");
  expect(session.text).toBe("milk\neggs\nbread");
  expect(carets(session)).toEqual([4, 9, 15]);

  session.click(0);
  keys("Mod-Shift-z");
  expect(session.text).toBe("milk x2\neggs x2\nbread x2");
  expect(carets(session)).toEqual([7, 15, 24]);

  session.click(0);
  keys("Mod-z");
  expect(session.text).toBe("milk\neggs\nbread");
  expect(carets(session)).toEqual([4, 9, 15]);
});
