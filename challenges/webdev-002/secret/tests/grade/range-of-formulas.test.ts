import { expect, it } from "vitest";

import { typed } from "./support";

it("updates a total over a range that holds formulas", () => {
  const book = typed([
    ["B1", "1"],
    ["B2", "2"],
    ["B3", "3"],
    ["D1", "=SUM(B1:C3)"],
    ["C1", "=B1*10"],
    ["C2", "=B2*10"],
    ["C3", "=B3*10"],
  ]);
  expect(book.getValue("Sheet1", "D1")).toBe(66);
  book.setCell("Sheet1", "B2", "5");
  expect(book.getValue("Sheet1", "C2"), "C2 after changing B2").toBe(50);
  expect(book.getValue("Sheet1", "D1"), "D1 after changing B2").toBe(99);
});
