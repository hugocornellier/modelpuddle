import { expect, it } from "vitest";

import { typed } from "./support";

it("updates formulas placed above and left of the formulas they read", () => {
  const book = typed([
    ["D9", "3"],
    ["D8", "=D9*2"],
    ["A1", "=C5+D8"],
    ["C5", "=D8+1"],
  ]);
  expect(book.getValue("Sheet1", "A1")).toBe(13);
  book.setCell("Sheet1", "D9", "10");
  expect(book.getValue("Sheet1", "D8"), "D8 after changing D9").toBe(20);
  expect(book.getValue("Sheet1", "C5"), "C5 after changing D9").toBe(21);
  expect(book.getValue("Sheet1", "A1"), "A1 after changing D9").toBe(41);
});
