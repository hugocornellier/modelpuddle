import { expect, it } from "vitest";

import { carets, openNote, ranges } from "./support";

it("[regression] types over two selections that touch and undoes it in one step", () => {
  const { session, type, keys } = openNote("ab\ncd");
  session.click(0);
  keys("Mod-Alt-ArrowDown", "Shift-ArrowRight", "Shift-ArrowRight", "Shift-ArrowRight");
  expect(ranges(session)).toEqual([
    [0, 3],
    [3, 5],
  ]);

  type("xy");
  expect(session.text.startsWith("x")).toBe(true);
  expect(carets(session).every((caret) => caret > 0)).toBe(true);

  keys("Mod-z");
  expect(session.text).toBe("ab\ncd");
  expect(ranges(session)).toEqual([
    [0, 3],
    [3, 5],
  ]);
});
