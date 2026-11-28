import { expect, it } from "vitest";

import { typed } from "./support";

it("updates a long chain of formulas typed from the end of the chain back", () => {
  const book = typed([
    ["A1", "1"],
    ["B6", "=B5+A1"],
    ["B5", "=B4+A1"],
    ["B4", "=B3+A1"],
    ["B3", "=B2+A1"],
    ["B2", "=B1+A1"],
    ["B1", "=A1"],
  ]);
  expect(book.getValue("Sheet1", "B6")).toBe(6);
  book.setCell("Sheet1", "A1", "2");
  expect(
    ["B1", "B2", "B3", "B4", "B5", "B6"].map((address) => book.getValue("Sheet1", address)),
    "B1:B6 after changing A1 to 2",
  ).toEqual([2, 4, 6, 8, 10, 12]);
});
